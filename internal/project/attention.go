package project

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/Guria-Studio/orch/internal/budget"
	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/state"
)

// What needs a person, decided once: the MCP server, the dashboard and the
// desktop show this list, as `orch wait` does, and none has rules of its own.

// AttentionReason is why something needs a person.
type AttentionReason string

const (
	// AttentionRunDied is the run itself: its process is gone, it never said
	// how it ended, and there is work left.
	AttentionRunDied AttentionReason = "run_died"
	// AttentionQuestion is a task blocked on its agent's question.
	AttentionQuestion AttentionReason = "question"
	// AttentionServerDown is a model server the live run paused: the tasks of
	// its routes wait for it. It is one item per server.
	AttentionServerDown AttentionReason = "server_down"
	// AttentionBlocked is a task blocked for any other reason.
	AttentionBlocked AttentionReason = "blocked"
	// AttentionStalled is an agent that shows no sign of life.
	AttentionStalled AttentionReason = "stalled"
	// AttentionLooping is an agent that keeps making the same call.
	AttentionLooping AttentionReason = "looping"
	// AttentionCIFailing is a task whose PR failed its CI and that is neither
	// done nor blocked.
	AttentionCIFailing AttentionReason = "ci_failing"
	// AttentionBudgetWait is a task held until its provider's budget resets.
	// It informs: nobody has to do anything.
	AttentionBudgetWait AttentionReason = "budget_wait"
)

// attentionOrder is the reasons from the most urgent to the least.
var attentionOrder = []AttentionReason{
	AttentionRunDied, AttentionQuestion, AttentionServerDown, AttentionBlocked,
	AttentionStalled, AttentionLooping, AttentionCIFailing, AttentionBudgetWait,
}

const (
	// AttentionLimit is how many items go on the wire.
	AttentionLimit = 50
	// attentionDetailMax is the longest detail, in characters.
	attentionDetailMax = 200
)

// AttentionItem is one thing that needs a person.
type AttentionItem struct {
	// TaskID and Title are "" for the run's own item: the screens word it.
	TaskID string          `json:"task_id"`
	Title  string          `json:"title"`
	Reason AttentionReason `json:"reason"`
	// Since is when it began to need them, "" when nothing says. It does not
	// move while nothing changes: a client compares it to know what is new.
	// The run's own item is compared by the run's id instead: another run's
	// clean-up can still correct when it died (RunEnd.LastTS).
	Since string `json:"since"`
	// Detail is one line. It never holds the text of a question.
	Detail string `json:"detail"`
}

// AttentionInput is what Attention decides from.
type AttentionInput struct {
	// Tasks are hydrated (Hydrate).
	Tasks []model.Task
	// CI is each task's ci_status.
	CI map[string]string
	// Last is each task's newest event. A sweep or an edit can write one
	// after the event that matters, so it is only read as what the task is
	// doing now, or as the reason of a block no comment explains.
	Last map[string]Event
	// Run is the latest run, nil when the project never ran.
	Run *RunInfo
	// ServerEvents is the route_paused and route_resumed rows since the oldest
	// live run started, oldest first.
	ServerEvents []Event
	Now          time.Time
}

// Attention lists what needs a person, the most urgent first: at most one
// item per task, one for a run that died with work left, and one per paused
// server of a live run, which names the task that found it: that task may have
// an item of its own too. Within a reason the newest goes first, then by task
// id. It is pure.
func Attention(in AttentionInput) []AttentionItem {
	var items []AttentionItem
	workLeft := false
	for _, t := range in.Tasks {
		switch t.Status {
		case model.StatusTodo, model.StatusInProgress, model.StatusBlocked:
			workLeft = true
		}
		item := taskAttention(t, in.CI[t.ID], in.Last[t.ID], in.Now)
		if item.Reason == "" {
			continue
		}
		item.TaskID, item.Title = t.ID, t.Title
		items = append(items, item)
	}
	items = append(items, serverAttention(in)...)
	if workLeft && in.Run != nil && in.Run.State == RunDied {
		items = append(items, AttentionItem{Reason: AttentionRunDied, Since: since(in.Run.EndedAt)})
	}
	slices.SortFunc(items, func(a, b AttentionItem) int {
		return cmp.Or(
			cmp.Compare(slices.Index(attentionOrder, a.Reason), slices.Index(attentionOrder, b.Reason)),
			cmp.Compare(b.Since, a.Since), // one spelling, so text order is time order
			cmp.Compare(a.TaskID, b.TaskID),
			cmp.Compare(a.Detail, b.Detail), // two servers one task found
		)
	})
	return items
}

// liveRuns is the runs at work: the latest one, when it is, and the older
// ones that --task-locks leaves running.
func liveRuns(run *RunInfo) []LiveRun {
	if run == nil {
		return nil
	}
	if run.State != RunLive {
		return run.Others
	}
	return append([]LiveRun{{RunID: run.RunID, StartedAt: run.StartedAt}}, run.Others...)
}

// oldestStart is when the oldest of runs started, the zero time when one does
// not say.
func oldestStart(runs []LiveRun) time.Time {
	var oldest time.Time
	for i, r := range runs {
		at, ok := ParseTS(r.StartedAt)
		if !ok {
			return time.Time{}
		}
		if i == 0 || at.Before(oldest) {
			oldest = at
		}
	}
	return oldest
}

// serverReasons are route_paused's reasons a client can word. One of a newer
// orch is left out of the detail: a client shows that as it is, and a person
// never reads a code.
var serverReasons = map[string]bool{"down": true, "key": true, "failing": true}

// serverAttention is one item per server that a live run paused and nobody
// resumed. The pause of a run that is over says nothing: the next one probes
// again. The first pause of a server dates it, so another run that finds the
// same one does not make it new. The server is redacted where it is written.
func serverAttention(in AttentionInput) []AttentionItem {
	writers := map[string]bool{}
	for _, r := range liveRuns(in.Run) {
		writers[r.RunID] = true
	}
	paused := map[string]Event{}
	for _, e := range in.ServerEvents {
		server, _ := e.Extra["server"].(string)
		if server == "" {
			continue
		}
		switch _, held := paused[server]; {
		case e.EventType == "route_resumed":
			delete(paused, server)
		case e.EventType == "route_paused" && !held && writers[e.RunID]:
			paused[server] = e
		}
	}
	var items []AttentionItem
	for server, e := range paused {
		detail := server
		reason, _ := e.Extra["reason"].(string)
		if serverReasons[reason] {
			detail += " (" + reason + ")"
		}
		list, _ := e.Extra["routes"].([]any)
		routes := make([]string, 0, len(list))
		for _, r := range list {
			if name, ok := r.(string); ok {
				routes = append(routes, name)
			}
		}
		// A retry with a key still wrong names when its pause began.
		began, _ := e.Extra["since"].(string)
		if began == "" {
			began = e.TS
		}
		item := AttentionItem{TaskID: e.TaskID, Reason: AttentionServerDown, Since: since(began),
			Detail: detailLine(detail + ": " + strings.Join(routes, ", "))}
		if i := slices.IndexFunc(in.Tasks, func(t model.Task) bool { return t.ID == e.TaskID }); i >= 0 {
			item.Title = in.Tasks[i].Title
		}
		items = append(items, item)
	}
	return items
}

// taskAttention is the first reason that applies to t, "" when none does.
func taskAttention(t model.Task, ci string, last Event, now time.Time) AttentionItem {
	fromLast := func(reason AttentionReason) AttentionItem {
		why, _ := last.Extra["reason"].(string)
		return AttentionItem{Reason: reason, Since: since(last.TS), Detail: detailLine(why)}
	}
	switch t.Status {
	case model.StatusDone:
		return AttentionItem{}
	case model.StatusBlocked:
		if _, open := OpenQuestion(t.Status, t.Comments); open {
			return AttentionItem{Reason: AttentionQuestion, Since: commentedAt(t.Comments[len(t.Comments)-1])}
		}
		if why, comment := lastMove(t.Comments); why != "" {
			return AttentionItem{Reason: AttentionBlocked, Since: commentedAt(comment), Detail: detailLine(why)}
		}
		// Blocked in tasks.json, not by a move. An event with no reason, an
		// edit of the task, does not date the block.
		if item := fromLast(AttentionBlocked); item.Detail != "" {
			return item
		}
		return AttentionItem{Reason: AttentionBlocked}
	case model.StatusInProgress:
		if last.EventType == "agent_stalled" {
			return fromLast(AttentionStalled)
		}
		if IsLoop(last) {
			return fromLast(AttentionLooping)
		}
	}
	if ci == "failure" {
		// Since the move that left it out of blocked: no event says it, and
		// the newest one moves with every edit.
		_, comment := lastMove(t.Comments)
		return AttentionItem{Reason: AttentionCIFailing, Since: commentedAt(comment)}
	}
	if t.Status == model.StatusTodo {
		if w, ok := budget.WaitingOn(last, now); ok {
			return AttentionItem{Reason: AttentionBudgetWait, Since: since(last.TS), Detail: detailLine(w.Reason)}
		}
	}
	return AttentionItem{}
}

// IsLoop says whether e reports an agent stuck in a loop. A vague one does not:
// its call reads the same for different work (five edits of one file), so it is
// on record and is no alert. An event from before the field counts as a loop.
func IsLoop(e Event) bool {
	return e.EventType == "agent_looping" && e.Extra["vague"] != true
}

// commentedAt is when an entry of a task's comments was written.
func commentedAt(comment json.RawMessage) string {
	var c struct {
		At string `json:"at"`
	}
	if json.Unmarshal(comment, &c) != nil {
		return ""
	}
	return since(c.At)
}

// since is ts in the one spelling of a time (state.FormatTS), "" when it
// cannot be read.
func since(ts string) string {
	at, ok := ParseTS(ts)
	if !ok {
		return ""
	}
	return state.FormatTS(at)
}

// detailLine is s in one line of at most attentionDetailMax characters.
func detailLine(s string) string {
	s = strings.Join(strings.Fields(s), " ")
	if r := []rune(s); len(r) > attentionDetailMax {
		return string(r[:attentionDetailMax-1]) + "…"
	}
	return s
}

// NeedsAttention is the list on the wire: at most AttentionLimit items, and
// how many there are.
type NeedsAttention struct {
	Items []AttentionItem `json:"items"`
	Total int             `json:"total"`
}

// CapAttention is items as they go on the wire. Its Items is never nil, so
// never null in JSON.
func CapAttention(items []AttentionItem) NeedsAttention {
	out := NeedsAttention{Items: items[:min(len(items), AttentionLimit)], Total: len(items)}
	if out.Items == nil {
		out.Items = []AttentionItem{}
	}
	return out
}

// AttentionReader is the slice of the backend ReadAttention needs.
type AttentionReader interface {
	StatusReader
	LastEventByTask(ctx context.Context, taskIDs []string) (map[string]Event, error)
	// ServerEvents is the project's route_paused and route_resumed rows from
	// since on, oldest first.
	ServerEvents(ctx context.Context, since time.Time) ([]Event, error)
}

// ReadAttention is Attention over a project's database. tasks are hydrated,
// run is ReadRun's. Many projects ask this every few seconds, so of the event
// log it reads only the open tasks' part, through its index (migration 018),
// and, while a run is live, the rows of the paused servers.
func ReadAttention(ctx context.Context, r AttentionReader, tasks []model.Task, run *RunInfo, now time.Time) ([]AttentionItem, error) {
	rows, err := Runtime(ctx, r)
	if err != nil {
		return nil, fmt.Errorf("read the CI states: %w", err)
	}
	ci := make(map[string]string, len(rows))
	for _, row := range rows {
		ci[row.ID] = row.CIStatus
	}
	open := []string{} // not nil, which would ask for every task's
	for _, t := range tasks {
		if t.Status != model.StatusDone {
			open = append(open, t.ID)
		}
	}
	last, err := r.LastEventByTask(ctx, open)
	if err != nil {
		return nil, fmt.Errorf("read the last event of each task: %w", err)
	}
	in := AttentionInput{Tasks: tasks, CI: ci, Last: last, Run: run, Now: now}
	if runs := liveRuns(run); len(runs) > 0 {
		if in.ServerEvents, err = r.ServerEvents(ctx, oldestStart(runs)); err != nil {
			return nil, fmt.Errorf("read the paused servers: %w", err)
		}
	}
	return Attention(in), nil
}
