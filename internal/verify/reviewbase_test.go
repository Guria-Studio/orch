package verify_test

import (
	"context"
	"os/exec"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/engine"
	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/verify"
)

// The base is the commit orch read, whatever the agent made main say.
func TestVerifyComparesAgainstTheRecordedCommit(t *testing.T) {
	dir := branchWithWork(t)
	base := mainOf(t, dir)
	gitIn(t, dir, "update-ref", "refs/heads/main", "HEAD")
	v := verify.Verifier{Cfg: config.Verify{Commands: []string{`test "$ORCH_CHANGED_FILES" = store.go`}, TimeoutS: 10}, Base: "main"}

	res := v.Verify(context.Background(), engine.VerifyRequest{TaskID: "T-1", Writer: model.BackendClaude, Dir: dir, BaseCommit: base})
	if res.Failure != "" || res.BaseSHA != base || res.Diff == nil || res.Diff.Files != 1 {
		t.Errorf("Verify = %q, base %q, diff %+v", res.Failure, res.BaseSHA, res.Diff)
	}
}

// Commits that leave nothing to read are not passed in silence.
func TestAnEmptyChangeWithCommitsSaysItWasNotReviewed(t *testing.T) {
	dir := branchWithWork(t)
	base := mainOf(t, dir)
	gitIn(t, dir, "rm", "-q", "store.go")
	gitIn(t, dir, "commit", "-qm", "take it back")
	fakeReviewer(t, "1", nil)
	v := verify.Verifier{Cfg: config.Verify{Review: true, Reviewer: "claude", TimeoutS: 30}, Base: "main", Once: engine.OneShot{}}

	res := v.Verify(context.Background(), engine.VerifyRequest{TaskID: "T-1", Writer: model.BackendCodex, Dir: dir, BaseCommit: base})
	if res.Failure != "" || !strings.Contains(res.ReviewUnavailable, "change nothing against its base") {
		t.Errorf("Verify = %q, review unavailable %q", res.Failure, res.ReviewUnavailable)
	}
}

func mainOf(t *testing.T, dir string) string {
	t.Helper()
	out, err := exec.Command("git", "-C", dir, "rev-parse", "main").Output() // #nosec G204 -- a temp repo
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimSpace(string(out))
}
