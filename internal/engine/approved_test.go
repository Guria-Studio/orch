package engine

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/project"
	"github.com/Guria-Studio/orch/internal/state"
	"github.com/Guria-Studio/orch/internal/verify"
)

const expectFile = "tests/e2e/expect.txt"

// changedTest is a task blocked because its repair edited an E2E test that
// had failed: the first attempt changes the app, the test then fails, and the
// second changes the test. withPR gives it an open PR from earlier work.
type changedTest struct {
	*crashFixture
	v     *fakeVCS
	cfg   config.Verify
	runs  string // a line per agent that ran
	broke string // makes a check fail while it exists
	n     int    // runs of orch
}

func newChangedTest(t *testing.T, withPR bool) *changedTest {
	t.Helper()
	var f *crashFixture
	var v *fakeVCS
	if withPR {
		f, v = commented(t)
	} else {
		f = newCrashFixture(t, nil)
		v = &fakeVCS{createdPR: commentedPR}
	}
	root := f.s.Opts.Cwd
	write(t, filepath.Join(root, "app.txt"), "old\n")
	if err := os.MkdirAll(filepath.Join(root, "tests", "e2e"), 0o700); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(root, expectFile), "old\n")
	gitRun(t, root, "add", "app.txt", expectFile)
	gitRun(t, root, "commit", "-q", "-m", "an app and its test")
	gitRun(t, root, "push", "-q", "origin", "main")
	if withPR {
		wt := filepath.Join(t.TempDir(), "by-hand")
		gitRun(t, root, "worktree", "add", "-q", wt, "orch/C-1")
		gitRun(t, wt, "merge", "-q", "--no-edit", "main")
		gitRun(t, root, "worktree", "remove", wt)
	}
	c := &changedTest{crashFixture: f, v: v, runs: filepath.Join(f.fakeDir, "runs"), broke: filepath.Join(f.fakeDir, "broke")}
	c.cfg = config.Verify{Enabled: true, TimeoutS: 60, MaxAttempts: 2,
		Commands: []string{"test ! -e '" + c.broke + "'"},
		E2ESmoke: []string{"cmp -s app.txt " + expectFile}, E2ETests: []string{"tests/e2e/**"}}
	mark := filepath.Join(f.fakeDir, "broke-the-app")
	// Two events of a kind within one second and one run are one row: each
	// attempt takes longer, and each run of orch has its own id.
	write(t, filepath.Join(f.fakeDir, "C-1.sh"), "sleep 1.1; echo x >> '"+c.runs+"'\n"+
		"if [ -e '"+mark+"' ]; then printf 'new\\n' > "+expectFile+"; else touch '"+mark+"'; printf 'new\\n' > app.txt; fi\n")
	c.run(t)
	row, failed := c.row(t), c.events(t, EventVerifyFailed)
	if row.Status != model.StatusBlocked || len(failed) == 0 || failed[len(failed)-1].Extra["needs_person"] == nil {
		t.Fatalf("setup: status = %s, events = %+v", row.Status, failed)
	}
	return c
}

func (c *changedTest) verifier() Verifier { return verify.Verifier{Base: "main", Cfg: c.cfg} }

func (c *changedTest) run(t *testing.T) {
	t.Helper()
	c.s.Opts.Cfg.Verify = c.cfg
	c.n++
	c.runID = fmt.Sprintf("run-%d", c.n+2)
	runPR(t, c.crashFixture, c.v, config.Guard{}, func(s *Scheduler) { s.Verifier = c.verifier() })
}

func (c *changedTest) row(t *testing.T) state.TaskRuntime {
	t.Helper()
	row, err := c.db.Task(context.Background(), "C-1")
	if err != nil {
		t.Fatal(err)
	}
	return row
}

func (c *changedTest) agents(t *testing.T) int {
	t.Helper()
	data, err := os.ReadFile(c.runs)
	if err != nil {
		t.Fatal(err)
	}
	return strings.Count(string(data), "\n")
}

func (c *changedTest) steer() project.Steer {
	s := project.Steer{Backend: c.db, Root: c.s.Opts.Cwd, StateDir: c.s.Opts.StateDir,
		BaseBranch: "main", Provider: c.v, Source: "cli"}
	s.VCS.Provider = "github"
	return s
}

func (c *changedTest) accept(t *testing.T) {
	t.Helper()
	if _, err := c.steer().Accept(context.Background(), "C-1"); err != nil {
		t.Fatalf("Accept: %v", err)
	}
}

// published is what orch/C-1 on origin holds of file, "" when it has none.
func (c *changedTest) published(file string) string {
	// #nosec G204 -- a fixed git subcommand on a temp repo this test made.
	out, err := exec.Command("git", "-C", c.remote, "show", "orch/C-1:"+file).Output()
	if err != nil {
		return ""
	}
	return string(out)
}

func (c *changedTest) salvaged(t *testing.T) string {
	t.Helper()
	return strings.TrimSpace(gitOut(t, c.s.Opts.Cwd, "branch", "--list", "*salvage*"))
}

// TestAnApprovedTestChangeIsVerifiedAndPublished: no agent runs, the approved
// contents are pushed, to the PR that was open when there is one, and nothing
// is set aside.
func TestAnApprovedTestChangeIsVerifiedAndPublished(t *testing.T) {
	for name, withPR := range map[string]bool{"a new PR": false, "an open PR": true} {
		t.Run(name, func(t *testing.T) {
			c := newChangedTest(t, withPR)
			agents, created, attempts := c.agents(t), c.v.created, len(c.attempts(t))
			c.accept(t)

			c.run(t)

			row := c.row(t)
			if got := c.agents(t); got != agents {
				t.Errorf("%d agents ran after Accept", got-agents)
			}
			if c.published(expectFile) != "new\n" || c.published("app.txt") != "new\n" {
				t.Fatalf("status %s; published test %q", row.Status, c.published(expectFile))
			}
			wantNew := 1
			if withPR {
				wantNew = 0
			}
			if c.v.created-created != wantNew || row.PRURL != commentedPR {
				t.Errorf("PRs opened = %d, pr = %q", c.v.created-created, row.PRURL)
			}
			if s := c.salvaged(t); s != "" {
				t.Errorf("salvage branches: %s", s)
			}
			if len(c.v.merged) != 0 {
				t.Errorf("merged %v", c.v.merged)
			}
			if got := len(c.attempts(t)); got != attempts {
				t.Errorf("%d attempts, want the %d that ran", got, attempts)
			}
		})
	}
}

// A branch that moved since the person looked blocks again, publishes nothing,
// and can be accepted as it now is.
func TestAnApprovalIsVoidOnceTheBranchMoves(t *testing.T) {
	c := newChangedTest(t, false)
	agents := c.agents(t)
	c.accept(t)
	wt := filepath.Join(t.TempDir(), "by-hand")
	gitRun(t, c.s.Opts.Cwd, "worktree", "add", "-q", wt, "orch/C-1")
	write(t, filepath.Join(wt, expectFile), "other\n")
	gitRun(t, wt, "commit", "-q", "-am", "another content")
	gitRun(t, c.s.Opts.Cwd, "worktree", "remove", wt)

	c.run(t)

	if row := c.row(t); row.Status != model.StatusBlocked || c.published(expectFile) != "" || c.agents(t) != agents {
		t.Fatalf("status %s, published %q, %d agents ran", row.Status, c.published(expectFile), c.agents(t)-agents)
	}
	// What is there now passes no check: the person sees it and sends it back
	// or accepts it, and it is verified again.
	c.accept(t)
	c.run(t)
	if c.published(expectFile) != "" {
		t.Errorf("published %q, whose check fails", c.published(expectFile))
	}
}

// After a failed check, and after a send-back, an agent runs again, the
// approval is not used again, and the same edit left in place blocks.
func TestAnApprovalIsUsedOnce(t *testing.T) {
	for name, after := range map[string]func(t *testing.T, c *changedTest){
		"a failed check": func(t *testing.T, c *changedTest) {
			write(t, c.broke, "x")
		},
		"a send-back": func(t *testing.T, c *changedTest) {
			if _, err := c.steer().SendBack(context.Background(), "C-1", "keep the old test"); err != nil {
				t.Fatal(err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			c := newChangedTest(t, false)
			agents := c.agents(t)
			c.accept(t)
			after(t, c)

			c.run(t)

			if c.agents(t) == agents {
				t.Error("no agent ran")
			}
			if row := c.row(t); row.Status != model.StatusBlocked || c.published(expectFile) != "" {
				t.Errorf("status %s, published %q", row.Status, c.published(expectFile))
			}
		})
	}
}

// Orch dying during the check leaves the approval: the next run checks the
// same work, with no agent.
func TestAnApprovedCheckSurvivesACrash(t *testing.T) {
	c := newChangedTest(t, false)
	agents := c.agents(t)
	c.accept(t)
	held := newBlockingVerifier()
	c.s.Opts.Cfg.Verify = c.cfg
	s, _ := c.newRun(t, "run-dies", held)
	s.attempts = c.db // what the runner sets
	opensPRs(c.crashFixture, s, c.v)
	if _, err := s.Refill(context.Background()); err != nil {
		t.Fatal(err)
	}
	held.waitStarted(t)
	t.Cleanup(func() {
		close(held.release)
		<-s.done
	})
	if rows, err := c.db.InFlightDispatches(context.Background()); err != nil || len(rows) != 1 {
		t.Fatalf("in-flight rows = %+v, %v; want the check held", rows, err)
	}
	// The dead orch's row names a process that is gone.
	gone := deadPID(t)
	rows, _ := c.db.InFlightDispatches(context.Background())
	rows[0].PID, rows[0].ProcStart = gone, ""
	if err := c.db.RecordDispatch(context.Background(), rows[0]); err != nil {
		t.Fatal(err)
	}
	c.run(t)

	if c.agents(t) != agents || c.published(expectFile) != "new\n" {
		t.Errorf("status %s, %d agents ran, published %q", c.row(t).Status, c.agents(t)-agents, c.published(expectFile))
	}
}
