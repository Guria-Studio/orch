package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/notify"
	"github.com/Guria-Studio/orch/internal/project"
	"github.com/Guria-Studio/orch/internal/state"
)

func toolLine(id, cmd string) string {
	return `{"type":"assistant","message":{"id":"msg_` + id + `","type":"message","role":"assistant","content":[{"type":"tool_use","id":"toolu_` + id + `","name":"Bash","input":{"command":"` + cmd + `"}}]}}` + "\n"
}

// watchFixture is one running attempt whose log is at the returned path. Its
// agent is a real child that does nothing — a sleep in its own process group,
// keyed by its pid like a spawned one — working in an empty worktree.
func watchFixture(t *testing.T) (*reapFixture, string) {
	t.Helper()
	f := newReapFixture(t, []model.Task{task("C-1", 1, "claude/opus")}, map[string]fakeResponse{}, SchedulerOptions{})
	f.s.Opts.Cfg.Watch = config.Defaults().Watch // liveness on, as shipped
	log := filepath.Join(t.TempDir(), "C-1.log")
	f.s.inFlight[idleChild(t)] = &InFlight{Task: task("C-1", 1, "claude/opus"), Attempt: 1,
		Route: model.RouteEntry{Backend: model.BackendClaude}, Spawned: &Spawned{}, Dispatch: Dispatch{LogPath: log, Cwd: t.TempDir()}}
	// The worktree is checked out well before the fork, as for a real attempt.
	before := time.Now().Add(-time.Hour)
	if err := os.Chtimes(attemptOf(f).Dispatch.Cwd, before, before); err != nil {
		t.Fatal(err)
	}
	attemptOf(f).StartedAt = time.Now()
	return f, log
}

// idleChild starts a process that uses no CPU and writes nothing, as the
// leader of its own group like a spawned agent, and returns its pid.
func idleChild(t *testing.T) int {
	t.Helper()
	cmd := exec.Command("sleep", "3600")
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		t.Fatalf("start the idle child: %v", err)
	}
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		_ = cmd.Wait()
	})
	return cmd.Process.Pid
}

// attemptOf is the fixture's one attempt.
func attemptOf(f *reapFixture) *InFlight {
	for _, e := range f.s.inFlight {
		return e
	}
	return nil
}

// TestWatchDoesNotStallASilentAgentWhoseFilesGrow reproduces tradex F7.7
// (#524): an agent spent an hour downloading 60 days of candles, writing
// nothing to its log while the data file grew to 163 MB. The watch called it
// stalled. Growing files are work: the attempt is waiting, with the evidence,
// and never stalled.
func TestWatchDoesNotStallASilentAgentWhoseFilesGrow(t *testing.T) {
	f, log := watchFixture(t)
	write(t, log, toolLine("a", "python scripts/fetch_candles.py --days 60"))
	data := filepath.Join(attemptOf(f).Dispatch.Cwd, "data", "candles.csv")
	write(t, data, "")
	ctx, now := context.Background(), time.Now()
	const perTick = 163 << 20 / 120 // 163 MB over an hour of 30 s watches
	for i := range 121 {
		if err := os.Truncate(data, int64(i*perTick)); err != nil {
			t.Fatal(err)
		}
		f.s.WatchAgents(ctx, now.Add(time.Duration(i)*watchInterval))
	}

	for _, ev := range f.backend.eventTypes("C-1") {
		if ev == EventAgentStalled {
			t.Fatalf("events = %v: a silent agent whose files grow is not stalled", f.backend.eventTypes("C-1"))
		}
	}
	extra := f.backend.eventExtra("C-1", "agent_waiting")
	if extra == nil {
		t.Fatalf("events = %v, want agent_waiting with the evidence", f.backend.eventTypes("C-1"))
	}
	if reason, _ := extra["reason"].(string); !strings.Contains(reason, "MB") {
		t.Errorf("reason = %q, want the growth in MB", reason)
	}
}

// TestWatchStallsASilentAgentThatDoesNothing is the other half of #524: no
// output, no CPU, no file growth is stuck, at stall_after_s as before.
func TestWatchStallsASilentAgentThatDoesNothing(t *testing.T) {
	f, log := watchFixture(t)
	write(t, log, toolLine("a", "make build"))
	write(t, filepath.Join(attemptOf(f).Dispatch.Cwd, "main.go"), "package main\n")
	ctx, now := context.Background(), time.Now()
	for i := range 21 {
		f.s.WatchAgents(ctx, now.Add(time.Duration(i)*watchInterval))
	}
	if got := f.backend.eventTypes("C-1"); len(got) != 1 || got[0] != EventAgentStalled {
		t.Fatalf("events = %v, want one agent_stalled at 10 silent minutes", got)
	}
}

// TestWatchLeavesAnExitedAgentAlone is #992: the task stays in flight while
// its work is verified, and a verify longer than stall_after_s was reported
// as a stuck agent, with advice to stop it. The agent here has exited, after
// repeating itself, so neither its silence nor its last calls say anything
// about a running one.
func TestWatchLeavesAnExitedAgentAlone(t *testing.T) {
	v := newBlockingVerifier()
	f, _ := verifyFixture(t, v, 2)
	write(t, filepath.Join(os.Getenv(FakeProviderEnv), string(model.BackendClaude), "C-1.out"),
		strings.Repeat(toolLine("a", "go test ./..."), loopRepeats+1)+okResponse().out+"\n")
	f.s.Opts.Cfg.Watch = config.Defaults().Watch
	ctx := context.Background()

	if _, err := f.s.Refill(ctx); err != nil {
		t.Fatalf("Refill: %v", err)
	}
	v.waitStarted(t)
	now := time.Now()
	for i := range 41 { // 20 silent minutes
		f.s.WatchAgents(ctx, now.Add(time.Duration(i)*watchInterval))
	}
	for _, ev := range f.backend.eventTypes("C-1") {
		if ev == EventAgentStalled || ev == EventAgentLooping || ev == EventAgentWaiting {
			t.Errorf("%s recorded for an agent that had exited; its work was being verified", ev)
		}
	}

	close(v.release)
	if _, err := f.s.DrainWait(ctx, 30*time.Second); err != nil {
		t.Fatalf("DrainWait: %v", err)
	}
}

// TestWatchFlagsALoopingAgent pins #487: an agent re-running one command is
// reported on the next watch, once.
func TestWatchFlagsALoopingAgent(t *testing.T) {
	f, log := watchFixture(t)
	var b strings.Builder
	for i := range 6 {
		b.WriteString(toolLine(string(rune('a'+i)), "go test ./..."))
	}
	write(t, log, b.String())

	now := time.Now()
	f.s.WatchAgents(context.Background(), now)
	f.s.WatchAgents(context.Background(), now.Add(watchInterval))

	if got := f.backend.eventTypes("C-1"); len(got) != 1 || got[0] != EventAgentLooping {
		t.Fatalf("events = %v, want one agent_looping", got)
	}
	if call := f.backend.eventExtra("C-1", EventAgentLooping)["call"]; call != "Bash go test ./..." {
		t.Errorf("call = %v, want the repeated command", call)
	}
}

// TestWatchFlagsASilentLogOnceUntilItGrows.
func TestWatchFlagsASilentLogOnceUntilItGrows(t *testing.T) {
	f, log := watchFixture(t)
	write(t, log, toolLine("a", "make build"))
	now := time.Now()
	ctx := context.Background()

	f.s.WatchAgents(ctx, now)
	f.s.WatchAgents(ctx, now.Add(9*time.Minute))
	if got := f.backend.eventTypes("C-1"); len(got) != 0 {
		t.Fatalf("events after 9 silent minutes = %v, want none", got)
	}
	f.s.WatchAgents(ctx, now.Add(10*time.Minute))
	f.s.WatchAgents(ctx, now.Add(15*time.Minute))
	if got := f.backend.eventTypes("C-1"); len(got) != 1 || got[0] != EventAgentStalled {
		t.Fatalf("events = %v, want one agent_stalled", got)
	}

	// The log grows again: the agent is back, and the timeline says so — a
	// stall with nothing after it would read as stuck forever (#533).
	write(t, log, toolLine("a", "make build")+toolLine("b", "make test"))
	f.s.WatchAgents(ctx, now.Add(16*time.Minute))
	if got := f.backend.eventTypes("C-1"); len(got) != 2 || got[1] != EventAgentResumed {
		t.Fatalf("events = %v, want agent_stalled then agent_resumed", got)
	}
	f.s.WatchAgents(ctx, now.Add(26*time.Minute))
	if got := f.backend.eventTypes("C-1"); len(got) != 3 || got[2] != EventAgentStalled {
		t.Fatalf("events = %v, want a second agent_stalled after the log grew and went silent again", got)
	}
}

// announced is the fixture's scheduler with a notifier that records.
func announced(f *reapFixture) *recordingNotifier {
	n := &recordingNotifier{}
	f.s.Notify = n
	return n
}

// look is one watch of the agents, with its messages sent.
func look(f *reapFixture, at time.Time) {
	f.s.WatchAgents(context.Background(), at)
	f.s.sends.Wait()
}

// wantStuck fails unless what was sent is exactly want.
func wantStuck(t *testing.T, n *recordingNotifier, want ...notify.AgentStuck) {
	t.Helper()
	if got := n.stuckList(); !slices.Equal(got, want) {
		t.Fatalf("sent %+v\nwant %+v", got, want)
	}
}

// A stall sends one message per episode: the same silence is not news twice,
// and an agent that came back and stopped again is.
func TestASilentAgentSendsOneMessagePerEpisode(t *testing.T) {
	f, log := watchFixture(t)
	n := announced(f)
	lines := toolLine("a", "make deps") + toolLine("b", "make build")
	write(t, log, lines)
	now := time.Now()

	look(f, now)
	look(f, now.Add(9*time.Minute))
	wantStuck(t, n)
	look(f, now.Add(10*time.Minute))
	look(f, now.Add(25*time.Minute))
	first := notify.AgentStuck{TaskID: "C-1", Model: "claude/opus", Doing: "Bash make build", For: 10 * time.Minute}
	wantStuck(t, n, first)

	write(t, log, lines+toolLine("c", "make test"))
	look(f, now.Add(26*time.Minute))
	wantStuck(t, n, first) // writing again is no message
	look(f, now.Add(36*time.Minute))
	look(f, now.Add(40*time.Minute))
	second := first
	second.Doing = "Bash make test"
	wantStuck(t, n, first, second)
}

func TestALoopingAgentSendsOneMessagePerAttempt(t *testing.T) {
	f, log := watchFixture(t)
	n := announced(f)
	now := time.Now()
	e := attemptOf(f)
	e.StartedAt, e.Route.CLIModel = now.Add(-25*time.Minute), "claude-opus-4-6"
	calls := strings.Repeat(toolLine("a", "go test ./..."), loopRepeats+1)
	write(t, log, calls)

	look(f, now)
	write(t, log, calls+toolLine("a", "go test ./..."))
	look(f, now.Add(watchInterval))
	wantStuck(t, n, notify.AgentStuck{TaskID: "C-1", Model: "claude-opus-4-6",
		Doing: "Bash go test ./...", For: 25 * time.Minute, Looping: true})
}

// A silent log with growing files is work (#524): nobody is told.
func TestASilentAgentThatShowsWorkSendsNothing(t *testing.T) {
	f, log := watchFixture(t)
	n := announced(f)
	write(t, log, toolLine("a", "python scripts/fetch.py"))
	data := filepath.Join(attemptOf(f).Dispatch.Cwd, "data.csv")
	write(t, data, "")
	now := time.Now()
	for i := range 61 {
		if err := os.Truncate(data, int64(i)<<20); err != nil {
			t.Fatal(err)
		}
		look(f, now.Add(time.Duration(i)*watchInterval))
	}
	wantStuck(t, n)
}

func TestWatchOffSendsNothing(t *testing.T) {
	f, log := watchFixture(t)
	n := announced(f)
	f.s.Opts.Cfg.Watch.Enabled = false
	write(t, log, strings.Repeat(toolLine("a", "go test ./..."), loopRepeats+1))
	now := time.Now()
	look(f, now)
	look(f, now.Add(time.Hour))
	wantStuck(t, n)
}

// The message does not depend on there being a database to record in.
func TestWatchSendsWithNoBackend(t *testing.T) {
	f, log := watchFixture(t)
	n := announced(f)
	f.s.Backend = nil
	now := time.Now()
	attemptOf(f).StartedAt = now
	write(t, log, strings.Repeat(toolLine("a", "make build"), loopRepeats))
	look(f, now)
	look(f, now.Add(10*time.Minute))
	want := notify.AgentStuck{TaskID: "C-1", Model: "claude/opus", Doing: "Bash make build"}
	loop, stall := want, want
	loop.Looping = true
	stall.For = 10 * time.Minute
	wantStuck(t, n, loop, stall)
}

// Every attempt appends to one log, and opencode has no start step: what the
// attempt before did says nothing about this one.
func TestANewAttemptIsNotAnnouncedForTheOneBefore(t *testing.T) {
	const call = `{"type":"tool_use","part":{"tool":"bash","state":{"status":"completed","input":{"command":"npm test"}}}}` + "\n"
	f, log := watchFixture(t)
	n := announced(f)
	old := strings.Repeat(call, loopRepeats+1)
	write(t, log, old)
	now := time.Now()
	e := attemptOf(f)
	e.Attempt, e.StartedAt, e.LogFrom = 2, now, int64(len(old))

	look(f, now)
	look(f, now.Add(10*time.Minute))
	wantStuck(t, n, notify.AgentStuck{TaskID: "C-1", Model: "claude/opus", For: 10 * time.Minute})
	if got := f.backend.eventTypes("C-1"); !equalStrings(got, []string{EventAgentStalled}) {
		t.Fatalf("events = %v, want only the stall", got)
	}

	write(t, log, old+strings.Repeat(strings.Replace(call, "npm test", "go vet", 1), loopRepeats))
	look(f, now.Add(11*time.Minute))
	wantStuck(t, n, notify.AgentStuck{TaskID: "C-1", Model: "claude/opus", For: 10 * time.Minute},
		notify.AgentStuck{TaskID: "C-1", Model: "claude/opus", Doing: "bash go vet", For: 11 * time.Minute, Looping: true})
}

// With no known start the log cannot be told apart from an earlier attempt's:
// no loop is claimed, and a stall names no call.
func TestAnAttemptWithNoKnownStartNamesNoCall(t *testing.T) {
	f, log := watchFixture(t)
	n := announced(f)
	attemptOf(f).LogFrom = -1
	write(t, log, strings.Repeat(toolLine("a", "npm test"), loopRepeats+1))
	now := time.Now()
	look(f, now)
	look(f, now.Add(10*time.Minute))
	wantStuck(t, n, notify.AgentStuck{TaskID: "C-1", Model: "claude/opus", For: 10 * time.Minute})
}

// The dispatch remembers where its attempt's part of the log begins.
func TestADispatchRemembersWhereItsLogStarts(t *testing.T) {
	f := newReapFixture(t, []model.Task{task("C-1", 1, "claude/opus")},
		map[string]fakeResponse{"C-1": okResponse()}, SchedulerOptions{})
	const old = "an earlier attempt\n"
	write(t, LogPathFor(f.s.Opts.StateDir, "C-1"), old)
	ctx := context.Background()
	if _, err := f.s.Refill(ctx); err != nil {
		t.Fatalf("Refill: %v", err)
	}
	if e := attemptOf(f); e == nil {
		t.Error("nothing in flight")
	} else if e.LogFrom != int64(len(old)) {
		t.Errorf("LogFrom = %d, want %d", e.LogFrom, len(old))
	}
	if _, err := f.s.DrainWait(ctx, 30*time.Second); err != nil {
		t.Fatalf("DrainWait: %v", err)
	}
}

// The tail starts at the attempt's own output, and never with part of a line:
// half a line can be half a token.
func TestReadTailNeverStartsMidLine(t *testing.T) {
	log := filepath.Join(t.TempDir(), "x.log")
	write(t, log, "one\ntwo\nthree\n") // 14 bytes
	for _, tt := range []struct {
		name    string
		n, from int64
		want    string
	}{
		{"all of it", 64, 0, "one\ntwo\nthree\n"},
		{"a cut inside a line drops it", 8, 0, "three\n"},
		{"a cut at a line's start keeps it", 6, 0, "three\n"},
		{"two whole lines", 10, 0, "two\nthree\n"},
		{"from the attempt's start", 64, 4, "two\nthree\n"},
		{"from a start after a line cut short", 64, 5, "wo\nthree\n"},
		{"nothing written yet", 64, 14, ""},
		{"a log shorter than it was", 64, 99, "one\ntwo\nthree\n"},
		{"one line longer than the tail", 3, 0, ""},
	} {
		got, size, err := readTail(log, tt.n, tt.from)
		if err != nil || size != 14 || string(got) != tt.want {
			t.Errorf("%s: readTail = %q, %d, %v; want %q", tt.name, got, size, err, tt.want)
		}
	}
}

// toolUse is a claude log line calling tool on a file.
func toolUse(tool, path string) string {
	return `{"type":"assistant","message":{"content":[{"type":"tool_use","name":"` + tool + `","input":{"file_path":"` + path + `"}}]}}` + "\n"
}

// Editing one file five times, or rewriting a to-do list, shows one text for
// different work: the event stays, nobody is sent a message.
func TestARepeatedWriteSendsNothing(t *testing.T) {
	for name, line := range map[string]string{
		"claude edits":    toolUse("Edit", "a.go"),
		"claude writes":   toolUse("Write", "a.go"),
		"claude to-dos":   toolUse("TodoWrite", ""),
		"opencode edits":  `{"type":"tool_use","part":{"tool":"edit","state":{"status":"completed","input":{"filePath":"a.go"}}}}` + "\n",
		"codex edits":     `{"type":"item.completed","item":{"type":"file_change","changes":[{"path":"a.go"}]}}` + "\n",
		"a patch applied": toolUse("apply_patch", "a.go"),
		// No field the parser reads: five clicks on five things look alike.
		"clicks with no known target": toolUse("mcp__playwright__browser_click", ""),
		"task updates":                toolUse("TaskUpdate", ""),
	} {
		t.Run(name, func(t *testing.T) {
			f, log := watchFixture(t)
			n := announced(f)
			write(t, log, strings.Repeat(line, loopRepeats))
			look(f, time.Now())
			if got := f.backend.eventTypes("C-1"); !equalStrings(got, []string{EventAgentLooping}) {
				t.Fatalf("events = %v, want agent_looping as before", got)
			}
			wantStuck(t, n)
		})
	}
}

// Five edits of one file are ordinary work: they must not use up the one loop
// an attempt is told about.
func TestARepeatedWriteDoesNotSilenceALaterLoop(t *testing.T) {
	edits := strings.Repeat(toolUse("Edit", "a.go"), loopRepeats)
	cmds := strings.Repeat(toolLine("a", "make test"), loopRepeats)
	loopCalls := func(f *reapFixture) []string {
		f.backend.mu.Lock()
		defer f.backend.mu.Unlock()
		var calls []string
		for _, e := range f.backend.events {
			if e.eventType == EventAgentLooping {
				calls = append(calls, e.extra["call"].(string))
			}
		}
		return calls
	}
	for name, tt := range map[string]struct {
		looks []string // the log at each look
		want  []string // the calls of the agent_looping events
	}{
		"the edits first": {[]string{edits, edits + cmds, edits + cmds + cmds}, []string{"Edit a.go", "Bash make test"}},
		"both at once":    {[]string{edits + cmds, edits + cmds + cmds}, []string{"Bash make test"}},
		"calls with no known target first": {[]string{strings.Repeat(toolUse("TaskUpdate", ""), loopRepeats),
			strings.Repeat(toolUse("TaskUpdate", ""), loopRepeats) + cmds}, []string{"TaskUpdate ", "Bash make test"}},
	} {
		t.Run(name, func(t *testing.T) {
			f, log := watchFixture(t)
			n := announced(f)
			now := time.Now()
			attemptOf(f).StartedAt = now
			for i, lines := range tt.looks {
				write(t, log, lines)
				look(f, now.Add(time.Duration(i)*watchInterval))
			}
			if got := loopCalls(f); !slices.Equal(got, tt.want) {
				t.Errorf("agent_looping calls = %q, want %q", got, tt.want)
			}
			sent := n.stuckList()
			if len(sent) != 1 || sent[0].Doing != "Bash make test" || !sent[0].Looping {
				t.Errorf("sent %+v, want one loop message for the command", sent)
			}
		})
	}
}

// aSecondApart records like StateRecorder with each event a second after the
// one before: the database keeps one event of a type per task and second, and
// the looks these tests make in no time are 30 s apart in a run.
type aSecondApart struct {
	StateRecorder
	at time.Time
}

func (r *aSecondApart) AppendEngineEvent(ctx context.Context, runID, eventType, taskID, backend string, extra map[string]any) error {
	r.at = r.at.Add(time.Second)
	return r.Backend.AppendEvent(ctx, runID, state.Event{RunID: runID, EventType: eventType, TaskID: taskID, Backend: backend, TS: state.FormatTS(r.at), Extra: extra})
}

// onRecord is the fixture recording in a real database, and what a person is
// told of its task there, which is what every page and tool shows.
func onRecord(t *testing.T, f *reapFixture) (events func() []state.Event, attention func() []project.AttentionItem) {
	t.Helper()
	b := openBackend(t)
	f.s.Backend = &aSecondApart{StateRecorder: StateRecorder{Backend: b}, at: time.Now()}
	f.s.Opts.RunID = "run-1"
	ctx := context.Background()
	running := task("C-1", 1, "claude/opus")
	running.Status = model.StatusInProgress
	return func() []state.Event {
			all, err := b.AllEvents(ctx, 0)
			if err != nil {
				t.Fatal(err)
			}
			return all
		}, func() []project.AttentionItem {
			items, err := project.ReadAttention(ctx, b, []model.Task{running}, nil, time.Now())
			if err != nil {
				t.Fatal(err)
			}
			return items
		}
}

// typesOf are the events' types, in order.
func typesOf(events []state.Event) []string {
	var out []string
	for _, e := range events {
		out = append(out, e.EventType)
	}
	return out
}

// Seven edits of one file are seven pieces of work that read the same. They
// are on record as vague, and nobody is told that the agent is stuck.
func TestEditsOfOneFileAreNotALoopToAnyone(t *testing.T) {
	f, log := watchFixture(t)
	n := announced(f)
	events, attention := onRecord(t, f)
	var logs strings.Builder
	f.s.Log = slog.New(slog.NewTextHandler(&logs, nil))
	var edits strings.Builder
	for i := range loopRepeats + 2 {
		fmt.Fprintf(&edits, `{"type":"assistant","message":{"content":[{"type":"tool_use","name":"Edit","input":{"file_path":"a.go","old_string":"v%d","new_string":"v%d"}}]}}`+"\n", i, i+1)
	}
	write(t, log, edits.String())
	look(f, time.Now())

	got := events()
	if len(got) != 1 || got[0].EventType != EventAgentLooping || got[0].Extra["vague"] != true {
		t.Fatalf("events = %v, want one agent_looping marked vague", typesOf(got))
	}
	if items := attention(); len(items) != 0 {
		t.Errorf("attention = %+v, want nothing for ordinary edits", items)
	}
	wantStuck(t, n)
	if out := logs.String(); !strings.Contains(out, "level=INFO") || !strings.Contains(out, "may be ordinary work") ||
		strings.Contains(out, "stuck") || strings.Contains(out, "task stop") {
		t.Errorf("logged %q, want an INFO line that says it may be ordinary work and no advice to stop it", out)
	}
}

// A loop is told until its call stops coming up, and one that starts later is
// told again.
func TestALoopEndsAndALaterOneIsToldAgain(t *testing.T) {
	f, log := watchFixture(t)
	n := announced(f)
	events, attention := onRecord(t, f)
	now := time.Now()
	attemptOf(f).StartedAt = now
	lines, at := "", now
	next := func(more string) {
		lines += more
		write(t, log, lines)
		look(f, at)
		at = at.Add(watchInterval)
	}
	others := func(name string, n int) string {
		var b strings.Builder
		for i := range n {
			b.WriteString(toolLine("o", fmt.Sprintf("cat %s%d", name, i)))
		}
		return b.String()
	}
	wantTypes := func(when string, want ...string) {
		t.Helper()
		if got := typesOf(events()); !slices.Equal(got, want) {
			t.Fatalf("%s: events = %v, want %v", when, got, want)
		}
	}
	looping := func(when string, want bool) {
		t.Helper()
		items := attention()
		if got := len(items) == 1 && items[0].Reason == project.AttentionLooping; got != want || len(items) > 1 {
			t.Fatalf("%s: attention = %+v, want a looping item: %v", when, items, want)
		}
	}

	next(strings.Repeat(toolLine("a", "make test"), loopRepeats))
	wantTypes("the loop", EventAgentLooping)
	looping("the loop", true)
	if vague, there := events()[0].Extra["vague"]; there {
		t.Errorf("a sure loop is marked vague: %v", vague)
	}

	// Its call still fills three of the last twenty: not over yet.
	next(others("a", loopWindow-loopOver-1))
	wantTypes("the call three times in the window", EventAgentLooping)
	looping("the call three times in the window", true)

	next(others("b", 1))
	wantTypes("the call twice in the window", EventAgentLooping, EventAgentResumed)
	looping("the loop is over", false)
	ended := events()[1].Extra
	if why, _ := ended["reason"].(string); !strings.Contains(why, "make test") {
		t.Errorf("the end's reason = %q, want the call it no longer repeats", why)
	}
	if _, there := ended["silent_s"]; there {
		t.Error("the end of a loop carries silent_s; there was no silence")
	}
	next(others("c", 3))
	wantTypes("the end is told once", EventAgentLooping, EventAgentResumed)

	next(strings.Repeat(toolLine("a", "make test"), loopRepeats))
	wantTypes("a second loop", EventAgentLooping, EventAgentResumed, EventAgentLooping)
	looping("a second loop", true)
	loop := notify.AgentStuck{TaskID: "C-1", Model: "claude/opus", Doing: "Bash make test", Looping: true}
	second := loop
	second.For = at.Add(-watchInterval).Sub(now)
	wantStuck(t, n, loop, second)
}

// One call with a long output leaves few calls in the part of the log the
// watch reads: not seeing the loop there does not say it ended.
func TestALongOutputDoesNotEndALoop(t *testing.T) {
	f, log := watchFixture(t)
	loop := strings.Repeat(toolLine("a", "make test"), loopRepeats)
	write(t, log, loop)
	now := time.Now()
	look(f, now)
	write(t, log, loop+toolLine("b", "cat big.txt")+strings.Repeat("x", watchTail)+"\n"+toolLine("c", "ls"))
	look(f, now.Add(watchInterval))
	if got := f.backend.eventTypes("C-1"); !equalStrings(got, []string{EventAgentLooping}) {
		t.Errorf("events = %v, want the loop alone", got)
	}
}

// The newest event is what a page shows, so the one that closes a silence would
// hide a loop that goes on. The loop is recorded again and sent once.
func TestALoopThatOutlastsASilenceIsStillShown(t *testing.T) {
	f, log := watchFixture(t)
	n := announced(f)
	events, attention := onRecord(t, f)
	now := time.Now()
	attemptOf(f).StartedAt = now
	loop := strings.Repeat(toolLine("a", "make test"), loopRepeats)
	write(t, log, loop)
	look(f, now)
	look(f, now.Add(10*time.Minute))
	write(t, log, loop+toolLine("a", "make test"))
	look(f, now.Add(11*time.Minute))

	want := []string{EventAgentLooping, EventAgentStalled, EventAgentResumed, EventAgentLooping}
	if got := typesOf(events()); !slices.Equal(got, want) {
		t.Fatalf("events = %v, want %v", got, want)
	}
	if items := attention(); len(items) != 1 || items[0].Reason != project.AttentionLooping {
		t.Errorf("attention = %+v, want the loop that goes on", items)
	}
	told := notify.AgentStuck{TaskID: "C-1", Model: "claude/opus", Doing: "Bash make test"}
	first, stall := told, told
	first.Looping, stall.For = true, 10*time.Minute
	wantStuck(t, n, first, stall)
}

// Which tools write is read from the words of their names, not from letters
// inside them: dispatch holds "patch" and credit holds "edit".
func TestWhichToolsWrite(t *testing.T) {
	for tool, want := range map[string]bool{
		"Edit": true, "Write": true, "MultiEdit": true, "NotebookEdit": true, "TodoWrite": true,
		"edit": true, "write": true, "patch": true, "multiedit": true, "todowrite": true,
		"apply_patch": true, "write_file": true, "fs.write": true, "mcp__notes__todo-add": true,
		"mcp__ci__workflow_dispatch": false, "credit_check": false, "mcp__shop__get_credits": false,
		"Bash": false, "shell": false, "Read": false,
	} {
		if got := (toolCall{tool: tool}).writes(); got != want {
			t.Errorf("%s: writes = %v, want %v", tool, got, want)
		}
	}
}

// hook is a webhook that records the text of each message.
func hook(t *testing.T) (*notify.Notifier, func() []string) {
	t.Helper()
	var mu sync.Mutex
	var got []string
	srv := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		var m struct{ Text string }
		_ = json.NewDecoder(r.Body).Decode(&m)
		mu.Lock()
		defer mu.Unlock()
		got = append(got, m.Text)
	}))
	t.Cleanup(srv.Close)
	return notify.New(srv.URL, "", 30), func() []string {
		mu.Lock()
		defer mu.Unlock()
		return slices.Clone(got)
	}
}

// The activity parser cuts a call at 600 characters, and half a token is one no
// pattern knows: the watch cleans the call whole.
func TestATokenOverTheParsersCutDoesNotReachTheMessage(t *testing.T) {
	const head = "eyJhbGciOiJSUzI1NiIsInR5cCI6IkpXVCJ9"
	jwt := head + ".eyJ" + strings.Repeat("A1b2C3d4", 80) + "." + strings.Repeat("s1G2n3X4", 40)
	bearer := "curl -H 'Authorization: Bearer " + head + "." + strings.Repeat("A1b2C3d4", 55) + ".Zz9Zz9Zz9Zz9' x && "
	db := "psql postgres://app:Hunter2Hunter2"
	for name, cmd := range map[string]string{
		"a long JWT":        "JWT=" + jwt + " ./call.sh",
		"a password in URL": bearer + strings.Repeat("y", 600-len(bearer)-len(db)-1) + " " + db + "@db.internal/app",
	} {
		t.Run(name, func(t *testing.T) {
			f, log := watchFixture(t)
			n, got := hook(t)
			f.s.Notify = n
			write(t, log, toolLine("a", cmd))
			now := time.Now()
			look(f, now)
			look(f, now.Add(10*time.Minute))
			sent := got()
			if len(sent) != 1 || strings.Contains(sent[0], "eyJhbGci") || strings.Contains(sent[0], "Hunter2") {
				t.Errorf("sent %q, want one message with no part of a credential", sent)
			}
		})
	}
}

// heldNotifier holds every message until release is closed.
type heldNotifier struct {
	recordingNotifier
	entered chan string
	release chan struct{}
}

func (n *heldNotifier) AgentStuck(_ context.Context, a notify.AgentStuck) {
	n.entered <- a.TaskID
	<-n.release
}

// A webhook that never answers holds the messages of that look, one after the
// other, and not the run loop.
func TestAWebhookThatNeverAnswersDoesNotHoldTheLoop(t *testing.T) {
	f, log := watchFixture(t)
	n := &heldNotifier{entered: make(chan string, 2), release: make(chan struct{})}
	f.s.Notify = n
	cwd := t.TempDir()
	f.s.inFlight[idleChild(t)] = &InFlight{Task: task("C-2", 1, "claude/opus"), Attempt: 1, StartedAt: time.Now(),
		Route: model.RouteEntry{Backend: model.BackendClaude}, Spawned: &Spawned{}, Dispatch: Dispatch{LogPath: log, Cwd: cwd}}
	write(t, log, strings.Repeat(toolLine("a", "make build"), loopRepeats))

	looked := make(chan struct{})
	go func() {
		defer close(looked)
		f.s.WatchAgents(context.Background(), time.Now())
	}()
	select {
	case <-looked:
	case <-time.After(10 * time.Second): // a failing run's guard, not a wait
		close(n.release)
		<-looked
		t.Fatal("the watch waited for the webhook")
	}
	first := <-n.entered
	if len(n.entered) != 0 {
		t.Error("the second message did not wait for the first")
	}
	close(n.release)
	f.s.sends.Wait()
	if second := <-n.entered; second == first {
		t.Errorf("sent for %s twice", first)
	}
}

// TestWatchIsQuietOnRealRuns: the providers' captured runs raise nothing.
func TestWatchIsQuietOnRealRuns(t *testing.T) {
	logs, err := filepath.Glob("../providers/testdata/*/*/*.jsonl")
	if err != nil || len(logs) == 0 {
		t.Fatalf("no captures: %v", err)
	}
	f, _ := watchFixture(t)
	n := announced(f)
	for _, p := range logs {
		// The whole watch over the capture, as over a log just written.
		attemptOf(f).Dispatch.LogPath = p
		f.s.watches, f.s.lastWatch = nil, time.Time{}
		f.s.WatchAgents(context.Background(), time.Now())

		raw, err := os.ReadFile(p) // #nosec G304 -- fixed testdata path
		if err != nil {
			t.Fatal(err)
		}
		for _, vague := range []bool{false, true} {
			if call, n := repeatedCall(raw, vague); n >= loopRepeats {
				t.Errorf("%s: flagged %q x%d", p, call, n)
			}
		}
	}
	f.s.sends.Wait()
	wantStuck(t, n)
}

// TestWatchOffRecordsNothing.
func TestWatchOffRecordsNothing(t *testing.T) {
	f, log := watchFixture(t)
	f.s.Opts.Cfg.Watch.Enabled = false
	write(t, log, strings.Repeat(toolLine("a", "go test ./..."), 6))
	f.s.WatchAgents(context.Background(), time.Now())
	if got := f.backend.eventTypes("C-1"); len(got) != 0 {
		t.Fatalf("events = %v, want none", got)
	}
}

// TestTheWatchEventsAreOnesTheDatabaseTakes: the watch writes through
// state.Backend, whose event types are a closed list. agent_resumed (#533)
// was missing from it, so every "writing again" was refused at the write and
// the dashboard kept a resumed agent stalled; agent_waiting is #524's.
func TestTheWatchEventsAreOnesTheDatabaseTakes(t *testing.T) {
	rec := StateRecorder{Backend: openBackend(t)}
	for _, ev := range []string{EventAgentStalled, EventAgentLooping, EventAgentResumed, "agent_waiting"} {
		if err := rec.AppendEngineEvent(context.Background(), "run-1", ev, "B-020", "claude", map[string]any{"attempt": 1}); err != nil {
			t.Errorf("%s: %v", ev, err)
		}
	}
}
