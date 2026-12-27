package project

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"

	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/state"
)

// What happens to a task after its agents were allowed something, as
// AllowedRetry answers it.
const (
	NextQueued    = "queued"     // the running `orch run` will take it
	NextRunNeeded = "run_needed" // no run is going
	NextWaiting   = "waiting"    // behind tasks that are not done
	NextRunning   = "running"    // the attempt running now is left alone
	NextQuestion  = "question"   // blocked on its agent's question
	NextHeld      = "held"       // a person blocked it
	NextBlocked   = "blocked"    // blocked, and not by a refusal
	NextBacklog   = "backlog"
	NextDone      = "done"
)

// RetryResult is what AllowedRetry did.
type RetryResult struct {
	TaskID     string   `json:"task_id"`
	Next       string   `json:"next"`
	WaitingFor []string `json:"waiting_for,omitempty"`
	Message    string   `json:"message"`
}

// AllowedRetry records the rules a person has just allowed and, when the task
// is blocked because of what it was refused (denied: its latest attempt was
// refused calls), puts it back in the queue. A running attempt is not
// interrupted, and a task a person or a question holds stays as it is. It
// grants nothing: the caller has checked the rules are granted. seen is Marks
// of the task's comments, taken before the refusals were read: a task that
// moved since is left as it is.
func (s Steer) AllowedRetry(ctx context.Context, taskID string, rules []string, denied bool, seen int) (RetryResult, error) {
	if err := s.Allowed(ctx, taskID, rules); err != nil {
		return RetryResult{}, err
	}
	t, err := s.Backend.Task(ctx, taskID)
	if err != nil {
		return RetryResult{}, fmt.Errorf("reading %s: %w", taskID, err)
	}
	res := func(next, message string) (RetryResult, error) {
		return RetryResult{TaskID: taskID, Next: next, Message: message}, nil
	}
	switch t.Status {
	case model.StatusInProgress:
		return res(NextRunning, taskID+" is running and is not interrupted; its next attempt has what you allowed")
	case model.StatusDone:
		return res(NextDone, taskID+" is done; later attempts of any task have what you allowed")
	case model.StatusBacklog:
		return res(NextBacklog, taskID+" is in the backlog; move it to todo to run it")
	case model.StatusBlocked:
		if _, ok := OpenQuestion(t.Status, t.Comments); ok {
			return res(NextQuestion, taskID+" is waiting for your answer to its agent's question")
		}
		if heldByPerson(t.Comments) {
			return res(NextHeld, taskID+" stays blocked: a person blocked it")
		}
		if !denied {
			return res(NextBlocked, taskID+" is blocked for another reason")
		}
		// The operator's plain move, so its attempts start over. Checked in the
		// move's own transaction: only the block read there is taken back.
		err := s.Backend.TransitionWith(ctx, taskID, model.StatusTodo, func(from model.Status, comments []json.RawMessage) ([]state.Note, error) {
			if from != model.StatusBlocked || !blockedByItsAgent(comments) || Marks(comments) != seen {
				return nil, errOtherBlock
			}
			return []state.Note{{Author: OperatorAuthor, Body: "queued again with the permissions allowed", Via: s.via()}}, nil
		})
		if errors.Is(err, errOtherBlock) {
			return res(NextBlocked, taskID+" is blocked for another reason")
		}
		if err != nil {
			return RetryResult{}, fmt.Errorf("queueing %s again: %w", taskID, err)
		}
	}
	waiting, err := s.waitingFor(ctx, taskID)
	if err != nil {
		return RetryResult{}, err
	}
	if len(waiting) > 0 {
		out, err := res(NextWaiting, taskID+" runs after "+strings.Join(waiting, ", "))
		out.WaitingFor = waiting
		return out, err
	}
	if RunLockHeld(s.StateDir) {
		return res(NextQueued, taskID+" is queued; the running orch run takes it")
	}
	return res(NextRunNeeded, taskID+" is queued; start orch run to run it")
}

var errOtherBlock = errors.New("not blocked by its agent")

// Marks counts the comments of a task that say something happened to it: all
// but the records of allowed rules.
func Marks(comments []json.RawMessage) (n int) {
	for _, c := range comments {
		if !isAllowedRecord(c) {
			n++
		}
	}
	return n
}

// blockedByItsAgent reports whether the block is the task's own agent's: the
// newest comment past the records of allowed rules and the notes for the agent
// is neither orch's, nor a person's, nor a decision or a question.
func blockedByItsAgent(comments []json.RawMessage) bool {
	for i := len(comments) - 1; i >= 0; i-- {
		if isAllowedRecord(comments[i]) {
			continue
		}
		var c struct {
			Author   string `json:"author"`
			Kind     string `json:"kind"`
			Decision string `json:"decision"`
		}
		if json.Unmarshal(comments[i], &c) != nil {
			return false
		}
		if c.Kind == state.NoteKindOperator {
			continue
		}
		return c.Kind == "" && c.Decision == "" && c.Author != "" && c.Author != "orch" && c.Author != OperatorAuthor
	}
	return false
}

// isAllowedRecord: the note of rules just allowed, which moves nothing. Other
// decision records do say where the task stands.
func isAllowedRecord(comment json.RawMessage) bool {
	var c struct {
		Kind string `json:"kind"`
	}
	return json.Unmarshal(comment, &c) == nil && c.Kind == state.NoteKindAllowed
}

// heldByPerson reports whether the newest note that records a decision, past
// the records of allowed rules, is a person blocking or holding the task, with
// no later move by anyone else.
func heldByPerson(comments []json.RawMessage) bool {
	for i := len(comments) - 1; i >= 0; i-- {
		if isAllowedRecord(comments[i]) {
			continue
		}
		var c struct {
			Author   string `json:"author"`
			Body     string `json:"body"`
			Kind     string `json:"kind"`
			Decision string `json:"decision"`
		}
		if json.Unmarshal(comments[i], &c) != nil {
			return false
		}
		// The run's own note of a hold it was asked for.
		if c.Author == "orch" && c.Body == HeldReason {
			return true
		}
		// A note for the agent moves nothing.
		if c.Kind == state.NoteKindOperator {
			continue
		}
		return c.Decision == "held" || c.Decision == "blocked"
	}
	return false
}

// waitingFor are the task's dependencies that are not done, from tasks.json
// and the database.
func (s Steer) waitingFor(ctx context.Context, taskID string) ([]string, error) {
	if s.TasksJSON == "" {
		return nil, nil
	}
	tasks, err := Load(ctx, s.Backend, s.TasksJSON)
	if err != nil {
		return nil, fmt.Errorf("reading the tasks: %w", err)
	}
	status := map[string]model.Status{}
	for _, t := range tasks {
		status[t.ID] = t.Status
	}
	i := slices.IndexFunc(tasks, func(t model.Task) bool { return t.ID == taskID })
	if i < 0 {
		return nil, nil
	}
	var out []string
	for _, dep := range tasks[i].Dependencies {
		if status[dep] != model.StatusDone {
			out = append(out, dep)
		}
	}
	return out, nil
}
