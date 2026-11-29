package project

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/state"
)

// An agent that needs a decision only the operator can make asks it with
// orch_ask instead of guessing or giving up: the task is blocked on the
// question, the operator answers it, and the answer reaches the task's next
// attempt as an operator note.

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

const questionOptionsHeader = "Options:"

// AskWriter is the slice of the backend Ask needs.
type AskWriter interface {
	Transition(ctx context.Context, id string, to model.Status, note state.Note) error
	AddNote(ctx context.Context, id string, note state.Note) error
}

// Ask blocks a task on a question for the operator. The block's reason names
// the question, so the notification channels and the client page say what is
// waiting; the question itself is the task's last comment, which is what
// makes it open.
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
	if err := b.Transition(ctx, taskID, model.StatusBlocked, state.Note{
		Author: author, Body: "Question for the operator: " + question,
	}); err != nil {
		return err
	}
	body := question
	if len(opts) > 0 {
		body += "\n" + questionOptionsHeader + "\n- " + strings.Join(opts, "\n- ")
	}
	return b.AddNote(ctx, taskID, state.Note{Author: author, Body: body, Kind: state.NoteKindQuestion})
}

// OpenQuestion is the question a task is blocked on: the task is blocked and
// its last comment is an agent's question. Anything written after it — an
// unblock, a note — closes it.
func OpenQuestion(status model.Status, comments []json.RawMessage) (Question, bool) {
	if status != model.StatusBlocked || len(comments) == 0 {
		return Question{}, false
	}
	var c struct {
		Kind string `json:"kind"`
		Body string `json:"body"`
	}
	if json.Unmarshal(comments[len(comments)-1], &c) != nil || c.Kind != state.NoteKindQuestion {
		return Question{}, false
	}
	text, opts, _ := strings.Cut(c.Body, "\n"+questionOptionsHeader+"\n")
	q := Question{Text: strings.TrimSpace(text)}
	for _, line := range strings.Split(opts, "\n") {
		if o := strings.TrimSpace(strings.TrimPrefix(line, "- ")); o != "" {
			q.Options = append(q.Options, o)
		}
	}
	return q, true
}

// Answer answers the question a task is blocked on: the question and the
// answer become an operator note for its next attempt, and the task goes back
// to todo.
func (s Steer) Answer(ctx context.Context, taskID, answer string) (StopResult, error) {
	answer = strings.TrimSpace(answer)
	if answer == "" {
		return StopResult{}, errors.New("the answer is empty")
	}
	t, err := s.Backend.Task(ctx, taskID)
	if err != nil {
		return StopResult{}, fmt.Errorf("reading %s: %w", taskID, err)
	}
	q, ok := OpenQuestion(t.Status, t.Comments)
	if !ok {
		return StopResult{}, fmt.Errorf("%s: %w", taskID, ErrNoOpenQuestion)
	}
	if err := s.Note(ctx, taskID, "You asked: "+q.Text+" — the operator answered: "+answer); err != nil {
		return StopResult{}, err
	}
	return s.Move(ctx, taskID, model.StatusTodo, "answered by the operator")
}
