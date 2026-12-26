package project_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/project"
	"github.com/Guria-Studio/orch/internal/state"
	"github.com/Guria-Studio/orch/internal/vcs"
)

const changedSpec = "tests/login.spec.ts"

// needsPerson is a task blocked over a changed E2E test: orch/T-1 holds the
// change, and the last verdict names the file and one it deleted.
func needsPerson(t *testing.T) (project.Steer, *fakeMerger, string) {
	t.Helper()
	ctx := context.Background()
	root := t.TempDir()
	gitOut(t, root, "init", "-q", "-b", "main")
	gitOut(t, root, "commit", "-q", "--allow-empty", "-m", "initial")
	gitOut(t, root, "switch", "-q", "-c", "orch/T-1")
	if err := os.MkdirAll(filepath.Join(root, "tests"), 0o700); err != nil {
		t.Fatal(err)
	}
	writeIn(t, root, changedSpec, "test('logs in')\n")
	gitOut(t, root, "add", "-A")
	gitOut(t, root, "commit", "-q", "-m", "change the test")
	head := strings.TrimSpace(gitOut(t, root, "rev-parse", "HEAD"))
	gitOut(t, root, "switch", "-q", "main")

	steer := commentSteer(t, model.StatusBlocked)
	steer.Root, steer.BaseBranch = root, "main"
	forge := &fakeMerger{head: head}
	steer.VCS.Provider, steer.Provider = "github", forge
	if err := steer.Backend.AppendEvent(ctx, "run-1", state.Event{
		RunID: "run-1", EventType: "verify_failed", TaskID: "T-1", TS: state.FormatTS(time.Now()),
		Extra: map[string]any{"attempt": 2, "needs_person": []string{changedSpec, "tests/gone.spec.ts"}},
	}); err != nil {
		t.Fatal(err)
	}
	return steer, forge, head
}

// TestAcceptOfAChangedTestMergesNothing: Accept on a task that waits for a
// person over a test records what they saw and queues it, whatever the forge,
// and a second Accept merges nothing either.
func TestAcceptOfAChangedTestMergesNothing(t *testing.T) {
	for name, arrange := range map[string]func(*testing.T, *project.Steer){
		"with a PR": func(t *testing.T, s *project.Steer) {
			if err := s.Backend.SetTaskPR(context.Background(), "T-1", commentsPR); err != nil {
				t.Fatal(err)
			}
		},
		"no PR on a forge": func(*testing.T, *project.Steer) {},
		"local":            func(_ *testing.T, s *project.Steer) { s.VCS.Provider, s.Provider = "local", nil },
	} {
		t.Run(name, func(t *testing.T) {
			ctx := context.Background()
			steer, forge, head := needsPerson(t)
			arrange(t, &steer)
			main := gitOut(t, steer.Root, "rev-parse", "main")
			pr := taskRow(t, steer.Backend).PRURL

			msg, err := steer.Accept(ctx, "T-1")
			if err != nil {
				t.Fatalf("Accept: %v", err)
			}
			if _, err := steer.Accept(ctx, "T-1"); err != nil {
				t.Fatalf("second Accept: %v", err)
			}

			row := taskRow(t, steer.Backend)
			if len(forge.merged) != 0 || gitOut(t, steer.Root, "rev-parse", "main") != main {
				t.Fatalf("merged: PRs %v; %s", forge.merged, msg)
			}
			if row.Status != model.StatusTodo || row.PRURL != pr || row.CIStatus != "" {
				t.Errorf("status = %s, pr = %q, ci = %q; want queued with its PR, not polled", row.Status, row.PRURL, row.CIStatus)
			}
			if !strings.Contains(msg, "Nothing was merged") {
				t.Errorf("message = %q", msg)
			}
			var approved []state.Event
			events, err := steer.Backend.Events(ctx, "T-1", 0)
			if err != nil {
				t.Fatal(err)
			}
			for _, e := range events {
				if e.EventType == "e2e_approved" {
					approved = append(approved, e)
				}
			}
			if len(approved) != 1 {
				t.Fatalf("e2e_approved events = %+v, want one", approved)
			}
			files, _ := approved[0].Extra["files"].(map[string]any)
			blob := strings.TrimSpace(gitOut(t, steer.Root, "rev-parse", head+":"+changedSpec))
			if approved[0].Extra["head_sha"] != head || files[changedSpec] != blob || files["tests/gone.spec.ts"] != "" || len(files) != 2 {
				t.Errorf("approved = %+v, want head %s and blob %s", approved[0].Extra, head, blob)
			}
		})
	}
}

// A block for another reason is accepted as before.
func TestAcceptAfterAPassedVerifyMerges(t *testing.T) {
	ctx := context.Background()
	steer, forge, _ := needsPerson(t)
	if err := steer.Backend.SetTaskPR(ctx, "T-1", commentsPR); err != nil {
		t.Fatal(err)
	}
	if err := steer.Backend.AppendEvent(ctx, "run-1", state.Event{
		RunID: "run-1", EventType: "verify_passed", TaskID: "T-1", TS: state.FormatTS(time.Now().Add(time.Second)),
	}); err != nil {
		t.Fatal(err)
	}
	steer.Provider = forge
	if _, err := steer.Accept(ctx, "T-1"); err != nil {
		t.Fatal(err)
	}
	if len(forge.merged) != 1 || forge.state == vcs.PRClosed {
		t.Errorf("merged %v", forge.merged)
	}
}
