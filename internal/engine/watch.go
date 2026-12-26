package engine

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/Guria-Studio/orch/internal/notify"
	"github.com/Guria-Studio/orch/internal/providers"
)

// Events the agent watch records about a running attempt (#487): they say what
// the operator would otherwise learn at the timeout. Only a small task's agent
// is also stopped (cut.go).
const (
	EventAgentStalled = "agent_stalled"
	EventAgentLooping = "agent_looping"
	// EventAgentResumed closes an agent_stalled or an agent_waiting when the
	// log grows again, and an agent_looping when its call stops coming up, so
	// the last event says whether the agent is still stuck (#533).
	EventAgentResumed = "agent_resumed"
)

const (
	// watchInterval is how often the run loop reads the running logs.
	watchInterval = 30 * time.Second
	// watchTail is how much of a log one read looks at.
	watchTail = 64 << 10
	// loopWindow and loopRepeats: an attempt is looping when one tool call
	// (tool and target) fills loopRepeats of its last loopWindow calls, with
	// no file of its worktree changed between them.
	loopWindow, loopRepeats = 20, 5
	// loopOver: a loop has ended when its call fills at most loopOver of the
	// last loopWindow. Well under loopRepeats, so that a call that comes and
	// goes around the limit is one loop and not many.
	loopOver = 2
)

// agentWatch is what the watch remembers about one running attempt.
type agentWatch struct {
	size  int64
	since time.Time // when size last changed
	// lastActive is when the agent last showed work: its log grew, or its
	// processes or files moved (#524).
	lastActive time.Time
	// base is the liveness sample when the log went quiet, the start of the
	// evidence; prev the last one, which the next is compared with.
	base, prev *liveSample
	stalled    bool      // reported since the agent last showed work
	doing      string    // the last call before the stall reported
	answered   bool      // the model has written something in this attempt
	waitingAt  time.Time // when agent_waiting was last recorded; zero when not waiting
	loop       *toolCall // the call of the loop reported and not over, nil when none
	// loopedVague: a repeated vague call was recorded for the attempt. That is
	// its own flag, so ordinary edits do not use up the report of a real loop.
	loopedVague bool
	// tree is the worktree at the last look; from the log's size when it was
	// last seen changed, where the calls a loop counts begin; log the file
	// that size is of.
	tree *fileStats
	from int64
	log  os.FileInfo
}

// WatchAgents reads every running attempt's log, at most every watchInterval,
// and records agent_looping when the agent keeps making the same tool call
// with nothing changed in its worktree (once per loop) and, when the log has been silent for watch.stall_after_s,
// one of:
//
//   - agent_waiting: with watch.liveness on, its process group still uses CPU
//     or moves data, or files grow in its worktree or watch.data_dirs. The
//     event carries the evidence ("downloading data: +163 MB in 1h0m0s") and
//     is refreshed every stall_after_s while the wait lasts.
//   - agent_stalled: no sign of life for stall_after_s. Recorded once, again
//     only after the agent showed work and then stopped.
//
// Only what the current attempt wrote is read (InFlight.LogFrom).
//
// agent_stalled and agent_looping are also sent to the notification
// channels, once per episode, from one goroutine per call so that a webhook
// that does not answer never holds the loop. A repeated call that writes a
// file or a to-do list, or that has no known target, reads the same and may be
// other work: it is recorded once per attempt with vague set, which no reader
// takes for a loop (project.IsLoop), and sends nothing.
//
// agent_resumed closes a silence when the log grows again, and a loop when its
// call stops coming up or the worktree changes. An agent that has exited is not watched: its task stays
// in flight while the local verify runs (#992). Called from the run loop, which
// owns inFlight.
//
// ponytail: a 64 KiB tail read and a walk of its worktree (node_modules left
// out) per attempt every 30 s, and for a silent one a /proc scan and a second
// walk; at a few parallel tasks that is nothing. Watch the files if runs get much wider.
func (s *Scheduler) WatchAgents(ctx context.Context, now time.Time) {
	cfg := s.Opts.Cfg.Watch
	if !cfg.Enabled || (!s.lastWatch.IsZero() && now.Sub(s.lastWatch) < watchInterval) {
		return
	}
	s.lastWatch = now
	if s.watches == nil {
		s.watches = map[int]*agentWatch{}
	}
	for pid := range s.watches {
		if _, ok := s.inFlight[pid]; !ok {
			delete(s.watches, pid)
		}
	}
	stallAfter := time.Duration(cfg.StallAfterS) * time.Second
	var stuck []notify.AgentStuck
	for pid, e := range s.inFlight {
		if e.Spawned.Exited() || e.cut != nil {
			// The task is in flight until its work is verified, but there
			// is no agent left to be stuck (#992), or orch is ending it.
			continue
		}
		w := s.watches[pid]
		if w == nil {
			w = &agentWatch{since: now, lastActive: now}
			s.watches[pid] = w
		}
		tail, size, err := readTail(e.Dispatch.LogPath, watchTail, e.LogFrom)
		if err != nil {
			continue
		}
		if e.LogFrom < 0 {
			tail = nil // whose calls these are is not known
		}
		calls, changed := s.sinceChange(w, e, tail, size)
		w.answered = w.answered || modelAnswered(tail)
		resumed := false
		if size != w.size {
			if resumed = w.stalled || !w.waitingAt.IsZero(); resumed {
				silent := now.Sub(w.since)
				s.recordResumed(ctx, e, fmt.Sprintf("its log grew after %s of silence", silent.Round(time.Second)),
					map[string]any{"silent_s": int(silent.Seconds())})
			}
			w.size, w.since, w.lastActive = size, now, now
			w.stalled, w.waitingAt, w.base, w.prev = false, time.Time{}, nil, nil
		} else if cfg.Liveness && cfg.StallAfterS > 0 {
			cur := s.sampleLiveness(pid, e, now)
			if w.base == nil {
				w.base = &cur
			} else if active(*w.prev, cur, cfg.MinCPUPct) {
				w.lastActive = now
			}
			w.prev = &cur
		}
		if silent := now.Sub(w.since); cfg.StallAfterS > 0 && silent >= stallAfter {
			doing, ok := s.judgeSilence(ctx, e, w, tail, now, silent, stallAfter)
			if ok {
				w.doing = doing
			}
			cut := s.cutsSilence(e, w, now, stallAfter) && s.cutStuck(pid, e, causeStalled, w.doing, silent)
			if ok && !cut {
				stuck = append(stuck, stuckMessage(e, doing, silent, false))
			}
		}
		if w.loop != nil {
			n, over := loopEnded(calls, *w.loop)
			if over || changed {
				// The end of the silence says it already, and a stall that
				// is still on must stay the task's last word.
				if !resumed && !w.stalled {
					why := "it no longer repeats the same call: " + w.loop.String()
					if changed {
						why = "the files changed since it repeated: " + w.loop.String()
					}
					s.recordResumed(ctx, e, why, map[string]any{"reason": why})
				}
				w.loop = nil
			} else if resumed && n > loopOver {
				// The event that closed the silence is now the task's last and
				// says all is well. Not news, so no message.
				s.recordLoop(ctx, e, *w.loop, n)
			}
		}
		if call, n := repeatedCall(calls, false); w.loop == nil && n >= loopRepeats {
			w.loop = &call
			s.recordLoop(ctx, e, call, n)
			if !s.cutStuck(pid, e, causeLooping, call.full(), 0) {
				stuck = append(stuck, stuckMessage(e, call.full(), now.Sub(e.StartedAt), true))
			}
		} else if call, n := repeatedCall(tail, true); w.loop == nil && !w.loopedVague && n >= loopRepeats {
			w.loopedVague = true
			s.recordLoop(ctx, e, call, n)
		}
	}
	// Nothing waits for this goroutine when the run ends: a message decided in
	// the last moments before `orch run` exits can be lost, which is accepted.
	if notifier := s.Notify; notifier != nil && len(stuck) > 0 {
		s.sends.Add(1)
		go func() {
			defer s.sends.Done()
			for _, m := range stuck {
				notifier.AgentStuck(ctx, m)
			}
		}()
	}
}

// sinceChange samples e's worktree and is the part of tail written since it
// was last seen changed, and whether this look saw it change. A loop is counted
// there: the same call on other files is other work (F29.5).
//
// Nothing counts from before what orch cannot speak for: a first look at a
// worktree changed since the attempt started, a log cut or replaced, a
// worktree it cannot see whole (which is a change at every look).
func (s *Scheduler) sinceChange(w *agentWatch, e *InFlight, tail []byte, size int64) ([]byte, bool) {
	now := fileStats{Partial: true}
	if e.Dispatch.Cwd != "" {
		now = walkFiles(e.Dispatch.Cwd, s.Opts.StateDir, "node_modules")
	}
	changed := now.Partial || (w.tree != nil && (now.Sig != w.tree.Sig || now.Bytes != w.tree.Bytes || now.Count != w.tree.Count))
	info, err := os.Stat(e.Dispatch.LogPath)
	replaced := err == nil && w.log != nil && !os.SameFile(w.log, info)
	if changed || replaced || size < w.size || (w.tree == nil && !now.Touched.Before(e.StartedAt)) {
		w.from = size
	}
	if err == nil {
		w.log = info
	}
	w.tree = &now
	return tail[max(0, int64(len(tail))-(size-w.from)):], changed
}

// judgeSilence decides what a log silent for stallAfter or more means: the
// agent is waiting on work that shows (#524), or it is stuck. It reports
// whether this is a new stall, and the last call the agent made before it.
func (s *Scheduler) judgeSilence(ctx context.Context, e *InFlight, w *agentWatch, tail []byte, now time.Time, silent, stallAfter time.Duration) (string, bool) {
	if idle := now.Sub(w.lastActive); idle >= stallAfter {
		if w.stalled {
			return "", false
		}
		w.stalled, w.waitingAt = true, time.Time{}
		what := fmt.Sprintf("its log has been silent for %s", silent.Round(time.Second))
		if s.Opts.Cfg.Watch.Liveness {
			what += fmt.Sprintf(", and its processes and files for %s", idle.Round(time.Second))
		}
		extra := map[string]any{"silent_s": int(silent.Seconds())}
		if e.Server != "" && s.Opts.Cfg.Watch.Liveness && s.cuts(e) {
			what += fmt.Sprintf("; its route has its own server, so orch cuts it only after %s of silence", serverStalls*stallAfter)
			extra["cut_after_s"] = int((serverStalls * stallAfter).Seconds())
		}
		s.recordWatch(ctx, e, EventAgentStalled, what, extra)
		last := ""
		if calls := toolCalls(tail); len(calls) > 0 {
			last = calls[len(calls)-1].full()
		}
		return last, true
	}
	if !w.waitingAt.IsZero() && now.Sub(w.waitingAt) < stallAfter {
		return "", false
	}
	w.stalled, w.waitingAt = false, now
	ev := evidence(*w.base, *w.prev)
	s.logger().Info("the agent is silent but working: "+ev.String(), "task", e.Task.ID)
	if s.Backend == nil {
		return "", false
	}
	extra := ev.extra()
	extra["attempt"], extra["reason"], extra["silent_s"] = e.Attempt, ev.String(), int(silent.Seconds())
	if err := s.Backend.AppendEngineEvent(ctx, s.Opts.RunID, EventAgentWaiting, e.Task.ID, string(e.Route.Backend), extra); err != nil {
		s.logger().Error("recording the agent watch event failed", "task", e.Task.ID, "err", err)
	}
	return "", false
}

func (s *Scheduler) recordWatch(ctx context.Context, e *InFlight, event, what string, extra map[string]any) {
	if extra["vague"] == true {
		s.logger().Info("the agent repeats a call, which may be ordinary work: "+what, "task", e.Task.ID)
	} else {
		s.logger().Warn("the agent may be stuck: "+what+"; `orch task stop --id ID` ends the attempt", "task", e.Task.ID)
	}
	if s.Backend == nil {
		return
	}
	extra["attempt"], extra["reason"] = e.Attempt, what
	if err := s.Backend.AppendEngineEvent(ctx, s.Opts.RunID, event, e.Task.ID, string(e.Route.Backend), extra); err != nil {
		s.logger().Error("recording the agent watch event failed", "task", e.Task.ID, "err", err)
	}
}

// recordLoop records agent_looping for a call made n times.
func (s *Scheduler) recordLoop(ctx context.Context, e *InFlight, call toolCall, n int) {
	extra := map[string]any{"call": call.String(), "repeats": n}
	if call.vague() {
		extra["vague"] = true
	}
	s.recordWatch(ctx, e, EventAgentLooping,
		fmt.Sprintf("it made the same call %d times in its last %d: %s", n, loopWindow, call), extra)
}

// stuckMessage is the message for a stalled or looping attempt.
func stuckMessage(e *InFlight, doing string, lasted time.Duration, looping bool) notify.AgentStuck {
	model := e.Route.CLIModel
	if model == "" {
		model = e.Task.Model
	}
	return notify.AgentStuck{TaskID: e.Task.ID, Model: model, Doing: doing, For: lasted, Looping: looping}
}

// toolCall is one tool call of the log, its target whole.
type toolCall struct{ tool, target string }

// String is the call cut as the activity shows it: what the event records.
func (c toolCall) String() string { return c.tool + " " + providers.Bound(c.target) }

// full is the call uncut: what the loop check compares, since two calls alike
// for as long as an event keeps are not one, and what a message is cleaned
// from before it is cut.
func (c toolCall) full() string { return c.tool + " " + c.target }

// writes says the tool writes a file or a to-do list (Edit, Write, TodoWrite,
// apply_patch), by the words of its name: letters inside one are not enough,
// as "patch" in dispatch.
func (c toolCall) writes() bool {
	var words strings.Builder
	var last rune
	for _, r := range c.tool {
		if unicode.IsUpper(r) && unicode.IsLower(last) {
			words.WriteByte(' ')
		}
		words.WriteRune(unicode.ToLower(r))
		last = r
	}
	return slices.ContainsFunc(strings.FieldsFunc(words.String(), func(r rune) bool {
		return strings.ContainsRune(" _-./", r)
	}), func(word string) bool {
		return slices.Contains([]string{"edit", "write", "patch", "todo", "multiedit", "todowrite"}, word)
	})
}

// vague says the call's text does not tell one piece of work from another: it
// writes, or the parser knows no target of it and it is only the tool's name.
func (c toolCall) vague() bool { return c.target == "" || c.writes() }

// toolCalls are the tool calls of the log's last attempt, in order.
func toolCalls(tail []byte) []toolCall {
	var calls []toolCall
	for _, line := range strings.Split(string(tail), "\n") {
		for _, st := range providers.FullActivityOf([]byte(line)) {
			switch st.Kind {
			case providers.StepStart:
				calls = calls[:0]
			case providers.StepTool:
				calls = append(calls, toolCall{st.Tool, st.Detail})
			}
		}
	}
	return calls
}

// lastCalls are the last loopWindow tool calls of the log's last attempt.
func lastCalls(tail []byte) []toolCall {
	calls := toolCalls(tail)
	return calls[max(len(calls)-loopWindow, 0):]
}

// loopEnded is how often a loop's call still comes up among the last calls,
// and whether the loop is over. It is not while fewer than loopRepeats other
// calls can be seen: one long output pushes the rest out of the tail.
func loopEnded(tail []byte, loop toolCall) (int, bool) {
	calls := lastCalls(tail)
	n := 0
	for _, c := range calls {
		if c.full() == loop.full() {
			n++
		}
	}
	return n, n <= loopOver && len(calls)-n >= loopRepeats
}

// repeatedCall is the tool call that comes up most often among the last
// loopWindow calls of the log's last attempt, and how often; vague picks the
// vague calls, or the others.
func repeatedCall(tail []byte, vague bool) (toolCall, int) {
	counts := map[string]int{}
	best, most := toolCall{}, 0
	for _, c := range lastCalls(tail) {
		if c.vague() != vague {
			continue
		}
		key := c.full()
		if counts[key]++; counts[key] > most {
			best, most = c, counts[key]
		}
	}
	return best, most
}

// readTail is the last n bytes of path from offset from on, and the file's
// whole size. When n cuts into what follows from, the line it cuts is dropped:
// half a line can be half a token. A log not written yet is empty, not an
// error.
func readTail(path string, n, from int64) ([]byte, int64, error) {
	f, err := os.Open(path) // #nosec G304 -- the engine's own log path
	if errors.Is(err, fs.ErrNotExist) {
		return nil, 0, nil
	}
	if err != nil {
		return nil, 0, err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return nil, 0, err
	}
	size := info.Size()
	if from < 0 || from > size { // unknown, or a log that was emptied since
		from = 0
	}
	off := min(max(size-n, from), size)
	cut := off > from && off < size
	if cut {
		off-- // to see whether the tail begins a line
	}
	buf := make([]byte, size-off)
	_, err = f.ReadAt(buf, off)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, 0, err
	}
	if cut {
		_, buf, _ = bytes.Cut(buf, []byte("\n"))
	}
	return buf, size, nil
}

// logSize is where an attempt about to start will begin writing in its task's
// log, or -1 when that cannot be known.
func logSize(path string) int64 {
	info, err := os.Stat(path)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		return 0
	case err != nil:
		return -1
	}
	return info.Size()
}

// recordResumed closes what the watch last said of an agent: a silence, whose
// extra has silent_s, or a loop, whose extra has the reason. It is not a
// warning: what it closes was the warning.
func (s *Scheduler) recordResumed(ctx context.Context, e *InFlight, why string, extra map[string]any) {
	s.logger().Info("the agent is moving again: "+why, "task", e.Task.ID)
	if s.Backend == nil {
		return
	}
	extra["attempt"] = e.Attempt
	if err := s.Backend.AppendEngineEvent(ctx, s.Opts.RunID, EventAgentResumed, e.Task.ID, string(e.Route.Backend), extra); err != nil {
		s.logger().Error("recording the agent watch event failed", "task", e.Task.ID, "err", err)
	}
}
