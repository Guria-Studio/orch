package engine

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/Guria-Studio/orch/internal/vcs"
)

// A merge in a task's worktree is git's own, with what the repository
// configures. Where it holds other content than orch's merge of the same
// commits, the verify that follows includes the review, on every path that
// would otherwise skip it.

// driven gives file a merge driver of the repository's that runs command.
func driven(t *testing.T, root, file, command string) {
	t.Helper()
	gitRun(t, root, "config", "merge.mine.driver", command)
	write(t, filepath.Join(root, ".git", "info", "attributes"), file+" merge=mine\n")
}

func TestAnUnlikeMergeIsReviewedBeforeTheLocalLand(t *testing.T) {
	v := &cmdVerifier{cmd: "true"}
	f, root, _ := landFixture(t, v, false)
	const lines = "port=80\na\nb\nc\nd\nname=x\n"
	write(t, filepath.Join(root, "config.txt"), lines)
	gitRun(t, root, "commit", "-qam", "more lines")
	write(t, filepath.Join(f.fakeDir, "C-1.sh"), "printf 'port=80\\na\\nb\\nc\\nd\\nname=task\\n' > config.txt\n")
	v.before = func(call int) {
		if call == 1 {
			write(t, filepath.Join(root, "config.txt"), "port=81\na\nb\nc\nd\nname=x\n")
			gitRun(t, root, "commit", "-qam", "C-0: move the port (#1)")
			driven(t, root, "config.txt", "echo added >> %A")
		}
	}

	f.runOnce(t)

	reqs := v.requests()
	if len(reqs) != 2 || reqs[1].SkipReview {
		t.Fatalf("verify requests = %+v, want the re-verify with the review", reqs)
	}
}

func TestAnUnlikeMergeOfAConflictingPRIsReviewed(t *testing.T) {
	for _, tt := range []struct {
		name, reverify string
		queue          bool
	}{
		{"a conflicting PR", "when_base_moved", false},
		{"the head of the merge queue", "when_base_moved", true},
		{"the head of a queue that does not verify again", "never", true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			f, _, _ := conflictFixture(t, true)
			// git's forge says conflict; the driver keeps the branch's side.
			driven(t, f.s.Opts.Cwd, "shared.txt", "true")
			if tt.queue {
				f.vcs.status[conflictPR] = vcs.CISuccess
				f.poller.AutoMerge, f.poller.MergeQueue, f.poller.Reverify, f.poller.Queue = true, true, tt.reverify, &memQueue{}
			}
			v := &cmdVerifier{cmd: "true"}
			f.s.Verifier = v
			f.s.Opts.Cfg.Guard.Secrets = "block"
			f.poller.spawn = func(run func()) { run() }

			if _, err := f.poller.Poll(context.Background(), f.s); err != nil {
				t.Fatal(err)
			}

			reqs := v.requests()
			if len(reqs) != 1 || reqs[0].SkipReview || reqs[0].Withhold == nil {
				t.Fatalf("verify requests = %+v, want one with the review and its secret rule", reqs)
			}
		})
	}
}
