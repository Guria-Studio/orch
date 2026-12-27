package project

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/Guria-Studio/orch/internal/guard"
	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/state"
)

// An agent that needs a decision only the operator can make asks it with
// orch_ask instead of guessing or giving up: the task is blocked on the
// question, the operator answers it, and the answer reaches the task's next
// attempt as an operator note. Never a secret: the answer is kept in the
// task's notes and sent to the model, so one that looks like a secret is
// refused, and so is a question that holds one.

// ErrNoOpenQuestion is an answer to a task that is not blocked on a question.
var ErrNoOpenQuestion = errors.New("no open question: the task is not blocked on one; `orch task note --retry` sends it a note instead")

// Question is what an agent asked the operator.
type Question struct {
	Text    string   `json:"text"`
	Options []string `json:"options,omitempty"`
}

// Option is the n-th option, counting from 1.
func (q Question) Option(n int) (string, error) {
	if n < 1 || n > len(q.Options) {
		return "", fmt.Errorf("option %d does not exist: the question has %d", n, len(q.Options))
	}
	return q.Options[n-1], nil
}

// AskWriter is the slice of the backend Ask needs.
type AskWriter interface {
	TransitionWith(ctx context.Context, id string, to model.Status, build func(model.Status, []json.RawMessage) ([]state.Note, error)) error
}

// questionReason is the block's reason. It names the command that shows the
// question, not the question: the reason is what the block notifications
// carry, and those channels may not be the operator's alone.
func questionReason(taskID string) string {
	return "waiting for the operator's answer to its agent's question (`orch task answer --id " + taskID + "` shows it)"
}

// Ask blocks a task on a question for the operator, in one write: the block,
// then the question and its options as the task's last comment, which is
// what makes it open.
func Ask(ctx context.Context, b AskWriter, taskID, question string, options []string, author string) error {
	question = strings.TrimSpace(question)
	if question == "" {
		return errors.New("the question is empty")
	}
	var opts []string
	for _, o := range options {
		if o = strings.TrimSpace(o); o != "" {
			opts = append(opts, o)
		}
	}
	if what := guard.Secret(question + "\n" + strings.Join(opts, "\n")); what != "" {
		return fmt.Errorf("the question holds %s: never ask for or pass a secret through orch_ask; orch_block naming the variable or file the operator should set", what)
	}
	return b.TransitionWith(ctx, taskID, model.StatusBlocked, func(model.Status, []json.RawMessage) ([]state.Note, error) {
		return []state.Note{
			{Author: author, Body: questionReason(taskID)},
			{Author: author, Body: question, Options: opts, Kind: state.NoteKindQuestion},
		}, nil
	})
}

// OpenQuestion is the question a task is blocked on: the task is blocked and
// its last comment is an agent's question. Anything written after it — an
// unblock, a note, an answer — closes it.
func OpenQuestion(status model.Status, comments []json.RawMessage) (Question, bool) {
	// A record of a decision is not a reply to the question.
	for len(comments) > 0 && isRecordOnly(comments[len(comments)-1]) {
		comments = comments[:len(comments)-1]
	}
	if status != model.StatusBlocked || len(comments) == 0 {
		return Question{}, false
	}
	var c struct {
		Kind    string   `json:"kind"`
		Body    string   `json:"body"`
		Options []string `json:"options"`
	}
	if json.Unmarshal(comments[len(comments)-1], &c) != nil || c.Kind != state.NoteKindQuestion {
		return Question{}, false
	}
	return Question{Text: c.Body, Options: c.Options}, true
}

// isRecordOnly: a note that only records what a person decided.
func isRecordOnly(comment json.RawMessage) bool {
	var c struct {
		Kind string `json:"kind"`
	}
	return json.Unmarshal(comment, &c) == nil && (c.Kind == state.NoteKindAllowed || c.Kind == state.NoteKindDecision)
}

// Answer answers the question a task is blocked on, in one write: the
// question and the answer become an operator note for its next attempt and
// the task goes back to todo — only if the question is still open when the
// write reads it, so two answers at once land once.
func (s Steer) Answer(ctx context.Context, taskID, answer string) (StopResult, error) {
	answer = strings.TrimSpace(answer)
	if answer == "" {
		return StopResult{}, errors.New("the answer is empty")
	}
	if what := guard.Secret(answer); what != "" {
		return StopResult{}, fmt.Errorf("that answer looks like %s: orch keeps answers in the task's notes and sends them to the model. Put the secret where the project reads it (.env, a secret store) and answer with where it is", what)
	}
	err := s.Backend.TransitionWith(ctx, taskID, model.StatusTodo, func(status model.Status, comments []json.RawMessage) ([]state.Note, error) {
		q, ok := OpenQuestion(status, comments)
		if !ok {
			return nil, ErrNoOpenQuestion
		}
		return []state.Note{
			{Author: OperatorAuthor, Kind: state.NoteKindAnswer, Body: "You asked: " + q.Text + " — the operator answered: " + answer},
			{Author: OperatorAuthor, Body: "answered by the operator", Decision: "answered", Via: s.via()},
		}, nil
	})
	if err != nil {
		return StopResult{}, fmt.Errorf("%s: %w", taskID, err)
	}
	return StopResult{TaskID: taskID, From: model.StatusBlocked, To: model.StatusTodo,
		Message: fmt.Sprintf("%s %s -> %s", taskID, model.StatusBlocked, model.StatusTodo)}, nil
}

// WithoutQuestions is a task's comments without its agents' questions and the
// operator's answers, which quote them, and without the line comments, which
// quote code: what a client's view of the task gets.
func WithoutQuestions(comments []json.RawMessage) []json.RawMessage {
	kept := make([]json.RawMessage, 0, len(comments))
	for _, c := range comments {
		var k struct {
			Kind string `json:"kind"`
		}
		if json.Unmarshal(c, &k) == nil && (k.Kind == state.NoteKindQuestion || k.Kind == state.NoteKindAnswer ||
			k.Kind == state.NoteKindReview || k.Kind == state.NoteKindReviewPushed || k.Kind == state.NoteKindAllowed || k.Kind == state.NoteKindDecision) {
			continue
		}
		kept = append(kept, c)
	}
	return kept
}
