package project

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Guria-Studio/orch/internal/guard"
	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/prompt"
	"github.com/Guria-Studio/orch/internal/state"
)

// The limits of a batch of line comments, in characters.
// LineComment is one comment on a line, as a front end sends it.
type LineComment = state.ReviewComment

const (
	maxComments    = 30
	maxCommentText = 1000
	maxCommentCode = 200
	maxCommentPath = 500
)

// ErrTooManyComments: more would wait for the agent than one batch holds.
var ErrTooManyComments = errors.New("too many comments")

// Comments sends a task back to its agent with comments on lines of its
// change, a merged task too: one note with the batch, and the task to todo,
// in one write, so it is all there or none of it, and never behind the back
// of a running attempt.
func (s Steer) Comments(ctx context.Context, taskID string, batch []state.ReviewComment) (StopResult, error) {
	if err := checkComments(batch); err != nil {
		return StopResult{}, err
	}
	// A task that blocked itself can still have its agent at work.
	if err := s.notDispatched(ctx, taskID); err != nil {
		return StopResult{}, err
	}
	var from model.Status
	var waiting int
	err := s.Backend.TransitionWith(ctx, taskID, model.StatusTodo, func(status model.Status, comments []json.RawMessage) ([]state.Note, error) {
		if status == model.StatusInProgress {
			return nil, fmt.Errorf("%s is running: %w; stop it first", taskID, ErrRunOwnsTask)
		}
		from = status
		// The prompt carries the newest batch only, so one the task has not
		// been finished with since goes along: another window's, or the one
		// a failed attempt was working on.
		var earlier []state.ReviewComment
		if status != model.StatusDone {
			earlier = prompt.ReviewComments(comments)
		}
		waiting = len(earlier)
		all := append(slices.Clone(earlier), batch...)
		if len(all) > maxComments {
			return nil, fmt.Errorf("%w: %d already wait for %s's next attempt and %d more would pass %d; send them after it",
				ErrTooManyComments, waiting, taskID, len(batch), maxComments)
		}
		lines := make([]string, len(all))
		for i, c := range all {
			lines[i] = fmt.Sprintf("%s:%d %s", c.Path, c.Line, c.Text)
		}
		return []state.Note{{Author: OperatorAuthor, Kind: state.NoteKindReview, Review: all,
			Body: "Review comments:\n" + strings.Join(lines, "\n")}}, nil
	})
	if err != nil {
		return StopResult{}, fmt.Errorf("the comments were not sent: %w", err)
	}
	msg := fmt.Sprintf("%d comment(s) sent; %s %s -> %s", len(batch), taskID, from, model.StatusTodo)
	if waiting > 0 {
		msg += fmt.Sprintf(", with the %d already waiting", waiting)
	}
	// A run renders a todo task's prompt before it records it as running.
	if from == model.StatusTodo && RunLockHeld(s.StateDir) {
		msg += fmt.Sprintf(". An orch run is going: if it was starting %s just now, that attempt does not have them; send them again when it ends", taskID)
	}
	return StopResult{TaskID: taskID, From: from, To: model.StatusTodo, Message: msg}, nil
}

// checkComments refuses a batch the agent must not or cannot be given. It
// never repeats what it refuses.
func checkComments(batch []state.ReviewComment) error {
	if len(batch) == 0 || len(batch) > maxComments {
		return fmt.Errorf("send 1 to %d comments, not %d", maxComments, len(batch))
	}
	for i, c := range batch {
		var bad string
		switch {
		case strings.TrimSpace(c.Text) == "":
			bad = "has no text"
		case utf8.RuneCountInString(c.Text) > maxCommentText:
			bad = fmt.Sprintf("has more than %d characters of text", maxCommentText)
		case utf8.RuneCountInString(c.Code) > maxCommentCode:
			bad = fmt.Sprintf("quotes more than %d characters of code", maxCommentCode)
		case c.Path == "" || utf8.RuneCountInString(c.Path) > maxCommentPath || strings.ContainsFunc(c.Path, unicode.IsControl):
			bad = "has no usable path"
		case c.Line < 1:
			bad = "has no line number"
		case c.Side != "new" && c.Side != "old":
			bad = `has a side that is neither "new" nor "old"`
		}
		if bad == "" {
			if what := guard.Secret(c.Path + "\n" + c.Code + "\n" + c.Text); what != "" {
				bad = "holds " + what + ": orch keeps comments in the task's notes and sends them to the model. Say where the secret is, not what it is"
			}
		}
		if bad != "" {
			return fmt.Errorf("comment %d %s; none was sent", i+1, bad)
		}
	}
	return nil
}
