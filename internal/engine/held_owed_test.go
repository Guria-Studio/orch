package engine

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/state"
	"github.com/Guria-Studio/orch/internal/vcs"
)

// The hold on a task with an open PR, against the work a person asked for on
// that PR: line comments and an approved test change. CI is polled here.

func setCI(t *testing.T, f *crashFixture, status string) {
	t.Helper()
	if err := f.db.SetTaskCIStatus(context.Background(), "C-1", status); err != nil {
		t.Fatal(err)
	}
}

var ciStates = []string{CIStatusPending, CIStatusFailure, CIStatusSuccess}

func wantWentOn(t *testing.T, f *crashFixture, v *fakeVCS) {
	t.Helper()
	files, _ := remoteBranchFiles(t, f.remote, "orch/C-1")
	if !strings.Contains(files, "feature.txt") || !strings.Contains(files, "second.txt") {
		t.Fatalf("orch/C-1 on origin holds %q, want the earlier work and the new", files)
	}
	row, review := reviewOf(t, f)
	if review.Pending || row.PRURL != commentedPR || v.created != 1 {
		t.Errorf("status %s, pending = %v, pr = %q, PRs opened = %d", row.Status, review.Pending, row.PRURL, v.created)
	}
}

// Line comments are sent while the PR's CI is in each state, and again with a
// sweep that read the row before them writing that state after.
func TestCommentsAreDispatchedWhateverTheCI(t *testing.T) {
	for _, ci := range ciStates {
		for _, late := range []bool{false, true} {
			name := ci
			if late {
				name += " written after"
			}
			t.Run(name, func(t *testing.T) {
				f, v := commentedWhenCI(t, ci)
				if late {
					setCI(t, f, ci)
				}
				f.pollsCI = true
				write(t, filepath.Join(f.fakeDir, "C-1.sh"), "printf 'more\\n' > second.txt\n")

				runPR(t, f, v, config.Guard{})

				wantWentOn(t, f, v)
			})
		}
	}
}

// The orch that was on the comments died: with its retry still waiting, which
// is only in its memory, or with its agent's row left behind.
func TestCommentsSurviveADeadOrch(t *testing.T) {
	for name, die := range map[string]func(*testing.T, *crashFixture, *fakeVCS){
		"a retry waiting": func(t *testing.T, f *crashFixture, v *fakeVCS) {
			write(t, filepath.Join(f.fakeDir, "C-1.sh"), "exit 1\n")
			s, _ := f.newRun(t, "run-dies", nil)
			opensPRs(f, s, v)
			s.attempts = f.db
			f.s = s
			f.runOnce(t)
			if n := len(s.RetryQueue()); n != 1 {
				t.Fatalf("setup: %d retries wait", n)
			}
		},
		"an agent's row": func(t *testing.T, f *crashFixture, _ *fakeVCS) {
			f.newRun(t, "run-dies", nil)
			err := (StateRecorder{Backend: f.db}).HoldDispatch(context.Background(), state.Dispatch{RunID: "run-dies", TaskID: "C-1",
				Backend: "claude", Attempt: 1, PID: deadPID(t), StartedAt: state.FormatTS(f.s.now())})
			if err != nil {
				t.Fatal(err)
			}
		},
	} {
		for _, ci := range ciStates {
			t.Run(name+", "+ci, func(t *testing.T) {
				f, v := commentedWhenCI(t, ci)
				f.pollsCI = true
				die(t, f, v)
				if row, review := reviewOf(t, f); row.Status != model.StatusInProgress || row.PRURL == "" || !review.Pending {
					t.Fatalf("setup: status %s, pr %q, pending %v", row.Status, row.PRURL, review.Pending)
				}
				write(t, filepath.Join(f.fakeDir, "C-1.sh"), "printf 'more\\n' > second.txt\n")

				f.runID = "run-next"
				runPR(t, f, v, config.Guard{})

				wantWentOn(t, f, v)
			})
		}
	}
}

func (c *changedTest) wantPublished(t *testing.T, agents, created int) {
	t.Helper()
	row := c.row(t)
	if got := c.agents(t); got != agents {
		t.Errorf("%d agents ran after Accept", got-agents)
	}
	if c.published(expectFile) != "new\n" || c.published("app.txt") != "new\n" {
		t.Fatalf("status %s, ci %q; published test %q", row.Status, row.CIStatus, c.published(expectFile))
	}
	if c.v.created != created || row.PRURL != commentedPR {
		t.Errorf("PRs opened = %d, pr = %q", c.v.created-created, row.PRURL)
	}
}

func TestAnApprovedChangeIsPublishedWhateverTheCI(t *testing.T) {
	for _, ci := range ciStates {
		t.Run(ci, func(t *testing.T) {
			c := newChangedTest(t, true)
			agents, created := c.agents(t), c.v.created
			c.accept(t)
			// Accept cleared it: a sweep that read the row before writes it after.
			setCI(t, c.crashFixture, ci)
			c.pollsCI = true

			c.run(t)

			c.wantPublished(t, agents, created)
		})
	}
}

// With verify turned off after the approval nothing can check the approved
// work, and no agent starts from the base over its pull request. Turned on
// again, it is checked and published.
func TestAnApprovalWaitsWhileVerifyIsOff(t *testing.T) {
	c := newChangedTest(t, true)
	agents, created := c.agents(t), c.v.created
	c.accept(t)
	c.pollsCI = true
	c.runID = "run-off"
	c.s.Opts.Cfg.Verify.Enabled = false

	runPR(t, c.crashFixture, c.v, config.Guard{})

	if row := c.row(t); c.agents(t) != agents || row.Status != model.StatusTodo || row.PRURL != commentedPR {
		t.Fatalf("status %s, pr %q, %d agents ran", row.Status, row.PRURL, c.agents(t)-agents)
	}
	c.run(t)
	c.wantPublished(t, agents, created)
}

// The next run finds the dead one's row, or only the task left in progress:
// the run that cleared the row stopped before it checked anything.
func TestAnApprovedCheckOnAPRSurvivesADeadOrch(t *testing.T) {
	for _, ci := range append(ciStates, "row cleared") {
		t.Run(ci, func(t *testing.T) {
			c := newChangedTest(t, true)
			agents, created := c.agents(t), c.v.created
			cleared := ci == "row cleared"
			if !cleared {
				setCI(t, c.crashFixture, ci)
			}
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
			rows, err := c.db.InFlightDispatches(context.Background())
			if err != nil || len(rows) != 1 {
				t.Fatalf("in-flight rows = %+v, %v; want the check held", rows, err)
			}
			// The dead orch's row names a process that is gone.
			rows[0].PID, rows[0].ProcStart = deadPID(t), ""
			if cleared {
				err = c.db.ClearDispatch(context.Background(), rows[0].RunID, "C-1")
			} else {
				err = c.db.RecordDispatch(context.Background(), rows[0])
			}
			if err != nil {
				t.Fatal(err)
			}
			c.pollsCI = true

			c.run(t)

			c.wantPublished(t, agents, created)
		})
	}
}

// With nothing a person asked for, a red PR's task is not started again from
// the base over it.
func TestAPlainRedPRStaysHeld(t *testing.T) {
	f := newCrashFixture(t, nil)
	v := &fakeVCS{createdPR: commentedPR, status: map[string]vcs.CIState{commentedPR: vcs.CISuccess}}
	runPR(t, f, v, config.Guard{})
	setCI(t, f, CIStatusFailure)
	if err := (StateRecorder{Backend: f.db}).Transition(context.Background(), "C-1", model.StatusTodo, "back"); err != nil {
		t.Fatal(err)
	}
	f.pollsCI = true
	write(t, filepath.Join(f.fakeDir, "C-1.sh"), "printf 'more\\n' > second.txt\n")

	s, r := f.newRun(t, "run-next", nil)
	opensPRs(f, s, v)
	r.CI = &CIPoller{Provider: v, Backend: f.db}
	if _, err := r.Run(context.Background()); err != nil {
		t.Fatal(err)
	}

	if files, _ := remoteBranchFiles(t, f.remote, "orch/C-1"); strings.Contains(files, "second.txt") {
		t.Errorf("a red PR's task was started again: %q", files)
	}
	if row, _ := reviewOf(t, f); row.Status != model.StatusTodo || row.PRURL != commentedPR {
		t.Errorf("status %s, pr %q", row.Status, row.PRURL)
	}
}

// rebaseLeftOpen commits twice and stops a rebase on the first of them.
const rebaseLeftOpen = `g(){ git -c user.name=a -c user.email=a@b "$@"; }; echo 1 > one; g add -A; g commit -qm one; echo 2 > two; g add -A; g commit -qm two
GIT_SEQUENCE_EDITOR="perl -pi -e 's/^pick/edit/ if \$. == 1'" g rebase -q -i HEAD~2; `

func wantStillOwed(t *testing.T, f *crashFixture) {
	t.Helper()
	if row, review := reviewOf(t, f); row.PRURL != commentedPR || !review.Pending || !review.Continue {
		t.Errorf("status %s, pr %q, pending %v, continue %v", row.Status, row.PRURL, review.Pending, review.Continue)
	}
}

// An attempt on the comments that ends with a rebase open leaves them owed:
// the next one goes on over the branch.
func TestCommentsSurviveARebaseLeftOpen(t *testing.T) {
	needPerl(t)
	f, v := commented(t)
	f.pollsCI = true
	mark := filepath.Join(f.fakeDir, "left-open")
	write(t, filepath.Join(f.fakeDir, "C-1.sh"), "if [ -e '"+mark+"' ]; then printf 'more\\n' > second.txt; else touch '"+
		mark+"'; "+rebaseLeftOpen+"fi\n")

	runPR(t, f, v, config.Guard{})

	// second.txt is the second attempt's.
	wantWentOn(t, f, v)
}

// A cut attempt on the comments leaves them and the PR, and so does the run
// that ends, or dies, before the hand-over starts.
func TestCommentsSurviveACut(t *testing.T) {
	for name, script := range map[string]string{"at work": "echo x > left.txt; ", "in a rebase": rebaseLeftOpen} {
		t.Run(name, func(t *testing.T) {
			needPerl(t)
			f, v := commented(t)
			smallRoutes(f.reapFixture)
			write(t, filepath.Join(f.fakeDir, "C-1.sh"), script+sleeper)
			s, _ := f.newRun(t, "run-cut", nil)
			opensPRs(f, s, v)
			s.attempts = f.db
			f.s = s
			cutting(f.reapFixture)
			f.start(t)
			silence(f.reapFixture)
			f.drain(t)
			if n := len(s.RetryQueue()); n != 1 {
				t.Fatalf("setup: %d attempts wait after the cut", n)
			}
			wantStillOwed(t, f)

			write(t, filepath.Join(f.fakeDir, "C-1.sh"), "printf 'more\\n' > second.txt\n")
			f.runID, f.pollsCI = "run-next", true
			runPR(t, f, v, config.Guard{})

			wantWentOn(t, f, v)
		})
	}
}
