package project_test

import (
	"context"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/project"
	"github.com/Guria-Studio/orch/internal/prompt"
	"github.com/Guria-Studio/orch/internal/state"
	"github.com/Guria-Studio/orch/internal/vcs"
)

const commentsPR = "https://github.com/o/r/pull/7"

// forgeAt is a forge whose PR is in one state.
type forgeAt struct{ *fakeMerger }

func (f forgeAt) PRState(string) (vcs.PRState, error) { return f.state, nil }

// branchSteer is a done T-1 with an open PR, in a repository that has
// orch/T-1 when branch is set.
func branchSteer(t *testing.T, pr vcs.PRState, branch bool) project.Steer {
	t.Helper()
	root := t.TempDir()
	gitOut(t, root, "init", "-q", "-b", "main")
	gitOut(t, root, "commit", "-q", "--allow-empty", "-m", "initial")
	if branch {
		gitOut(t, root, "branch", "orch/T-1")
	}
	steer := commentSteer(t, model.StatusDone)
	steer.Root, steer.BaseBranch = root, "main"
	steer.VCS.Provider, steer.Provider = "github", forgeAt{&fakeMerger{state: pr}}
	if err := steer.Backend.SetTaskPR(context.Background(), "T-1", commentsPR); err != nil {
		t.Fatal(err)
	}
	return steer
}

func send(t *testing.T, steer project.Steer, text string) (project.StopResult, prompt.Review) {
	t.Helper()
	res, err := steer.Comments(context.Background(), "T-1", []state.ReviewComment{lineNote(text)})
	if err != nil {
		t.Fatal(err)
	}
	return res, prompt.LatestReview(taskRow(t, steer.Backend).Comments)
}

// TestCommentsGoOnOverOpenWork: the PR is kept, nothing polls it, and Accept
// waits, until a run says the work is published.
func TestCommentsGoOnOverOpenWork(t *testing.T) {
	ctx := context.Background()
	steer := branchSteer(t, vcs.PROpen, true)
	_, review := send(t, steer, "rename it")
	row := taskRow(t, steer.Backend)
	if row.PRURL != commentsPR || row.CIStatus != "" {
		t.Errorf("pr = %q, ci = %q; want the PR kept and not polled", row.PRURL, row.CIStatus)
	}
	if !review.Continue || !review.Waiting || review.PR != commentsPR {
		t.Errorf("review = %+v", review)
	}
	if _, review = send(t, steer, "and this"); !review.Continue || len(review.Comments) != 2 {
		t.Errorf("second window: %+v", review)
	}
	if _, err := steer.Accept(ctx, "T-1"); err == nil || !strings.Contains(err.Error(), "comment") {
		t.Errorf("Accept = %v, want a refusal that says comments wait", err)
	}
	if got := taskRow(t, steer.Backend).Status; got != model.StatusTodo {
		t.Errorf("status = %s", got)
	}

	note := func(kind string) prompt.Review {
		if err := steer.Backend.AddNote(ctx, "T-1", state.Note{Author: "orch", Kind: kind}); err != nil {
			t.Fatal(err)
		}
		return prompt.LatestReview(taskRow(t, steer.Backend).Comments)
	}
	if got := note(state.NoteKindReviewWorked); got.Continue || !got.Waiting {
		t.Errorf("worked on, not published: %+v", got)
	}
	if got := note(state.NoteKindReviewPushed); got.Continue || got.Waiting {
		t.Errorf("published: %+v", got)
	}
}

func TestCommentsStartFromTheBase(t *testing.T) {
	for name, c := range map[string]struct {
		pr     vcs.PRState
		branch bool
		says   string
	}{
		"merged":    {pr: vcs.PRMerged, branch: true, says: "starts from the base, which has the merged work"},
		"closed":    {pr: vcs.PRClosed, branch: true, says: "will not have that code"},
		"no branch": {pr: vcs.PROpen, says: "will not have that code"},
	} {
		t.Run(name, func(t *testing.T) {
			steer := branchSteer(t, c.pr, c.branch)
			res, review := send(t, steer, "x")
			if review.Continue || taskRow(t, steer.Backend).PRURL != "" {
				t.Errorf("review = %+v, pr = %q", review, taskRow(t, steer.Backend).PRURL)
			}
			if !strings.Contains(res.Message, c.says) {
				t.Errorf("message = %q, want %q", res.Message, c.says)
			}
		})
	}
}

// Plain Send back is as it was: the PR is let go and nothing goes on.
func TestSendBackStartsOverAsBefore(t *testing.T) {
	steer := branchSteer(t, vcs.PROpen, true)
	if _, err := steer.SendBack(context.Background(), "T-1", "start over"); err != nil {
		t.Fatal(err)
	}
	row := taskRow(t, steer.Backend)
	if row.Status != model.StatusTodo || row.PRURL != "" || row.CIStatus != "" {
		t.Errorf("status = %s, pr = %q, ci = %q", row.Status, row.PRURL, row.CIStatus)
	}
	if got := prompt.LatestReview(row.Comments); got.Continue || got.Waiting {
		t.Errorf("review = %+v", got)
	}
}
