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
	"github.com/Guria-Studio/orch/internal/vcs"
	"github.com/Guria-Studio/orch/internal/worktree"
)

// LineComment is one comment on a line, as a front end sends it.
type LineComment = state.ReviewComment

// The limits of a batch of line comments, in characters.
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
// of a running attempt. Over work that is not merged the next attempt goes on
// on the task's branch and its PR, which nothing merges meanwhile.
func (s Steer) Comments(ctx context.Context, taskID string, batch []state.ReviewComment) (StopResult, error) {
	if err := checkComments(batch); err != nil {
		return StopResult{}, err
	}
	// A task that blocked itself can still have its agent at work.
	if err := s.notDispatched(ctx, taskID); err != nil {
		return StopResult{}, err
	}
	t, err := s.Backend.Task(ctx, taskID)
	if err != nil {
		return StopResult{}, fmt.Errorf("the comments were not sent: reading %s: %w", taskID, err)
	}
	pr, fromBase, err := s.goesOn(ctx, t)
	if err != nil {
		return StopResult{}, fmt.Errorf("the comments were not sent: %w", err)
	}
	goOn := fromBase == ""
	var from model.Status
	var waiting int
	err = s.Backend.TransitionWith(ctx, taskID, model.StatusTodo, func(status model.Status, comments []json.RawMessage) ([]state.Note, error) {
		if status == model.StatusInProgress {
			return nil, fmt.Errorf("%s is running: %w; stop it first", taskID, ErrRunOwnsTask)
		}
		from = status
		// The prompt carries the newest batch only, so one the task has not
		// been finished with since goes along: another window's, or the one
		// a failed attempt was working on.
		var earlier []state.ReviewComment
		if r := prompt.LatestReview(comments); r.Pending {
			earlier = r.Comments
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
		return []state.Note{{Author: OperatorAuthor, Kind: state.NoteKindReview, Review: all, Decision: "sent_back", Via: s.via(),
			Continue: goOn, PR: pr, KeepPR: goOn, HoldCI: goOn,
			Body: "Review comments:\n" + strings.Join(lines, "\n")}}, nil
	})
	if err != nil {
		return StopResult{}, fmt.Errorf("the comments were not sent: %w", err)
	}
	s.sentBack(ctx, taskID)
	msg := fmt.Sprintf("%d comment(s) sent; %s %s -> %s", len(batch), taskID, from, model.StatusTodo)
	if waiting > 0 {
		msg += fmt.Sprintf(", with the %d already waiting", waiting)
	}
	if !goOn {
		msg += ". " + fromBase
	}
	// A run renders a todo task's prompt before it records it as running.
	if from == model.StatusTodo && RunLockHeld(s.StateDir) {
		msg += fmt.Sprintf(". An orch run is going: if it was starting %s just now, that attempt does not have them; send them again when it ends", taskID)
	}
	return StopResult{TaskID: taskID, From: from, To: model.StatusTodo, Message: msg}, nil
}

// goesOn says whether the next attempt goes on over the task's branch: the PR
// open on it, or why it starts from the base instead. A forge that does not
// answer counts as an open PR: the run asks again before it dispatches.
func (s Steer) goesOn(ctx context.Context, t state.TaskRuntime) (pr, fromBase string, err error) {
	const lost = "the agent will not have that code"
	if pr = t.PRURL; pr == "" {
		if r := prompt.LatestReview(t.Comments); r.Pending {
			pr = r.PR
		}
	}
	if pr != "" {
		merged := MergeNoted(t.Comments, pr)
		p := s.Provider
		if p == nil && (s.VCS.Provider == "github" || s.VCS.Provider == "gitlab") {
			p = vcs.NewProvider(s.VCS)
		}
		var st vcs.PRState
		if !merged && p != nil {
			if got, err := p.PRState(pr); err == nil {
				st = got
			}
		}
		switch {
		case merged || st == vcs.PRMerged:
			return "", "Its PR is merged, so it starts from the base, which has the merged work", nil
		case st == vcs.PRClosed:
			return "", "Its PR is closed, so it starts from the base: " + lost, nil
		}
	}
	var has bool
	if s.Root != "" {
		if has, err = worktree.NewManager(s.Root, false).HasBranch(t.ID); err != nil {
			return "", "", fmt.Errorf("whether a branch of %s is left could not be told: %w", t.ID, err)
		}
	}
	if !has {
		return "", "No branch of it is left, so it starts from the base: unless the change is merged there, " + lost, nil
	}
	return pr, "", nil
}

// commentsWaiting refuses an Accept while line comments on the task have not
// been answered by published work.
func commentsWaiting(t state.TaskRuntime) error {
	r := prompt.LatestReview(t.Comments)
	if !r.Pending {
		return nil
	}
	return fmt.Errorf("%s is not accepted, and nothing was merged: %d line comment(s) wait for its agent, so merge after its next attempt publishes",
		t.ID, len(r.Comments))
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
