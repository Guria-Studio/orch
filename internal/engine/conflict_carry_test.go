package engine

// A conflict dispatch that ends any way but resolved, and what a hand-over
// says of work set aside (F29).

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/model"
)

const resolves = "grep -q '^<<<<<<<' config.txt && echo port=83 > config.txt"

func (f *reapFixture) wantResolvedOnMain(t *testing.T, root string) {
	t.Helper()
	if got := gitText(t, root, "show", "main:config.txt"); got != "port=83\n" {
		t.Errorf("main = %q, status %s, want the resolution", got, f.status(t))
	}
}

func TestAServerDownOnAConflictDispatchRunsItAgain(t *testing.T) {
	for name, small := range map[string]bool{"small route": true, "normal route": false} {
		t.Run(name, func(t *testing.T) {
			f, root := conflictDispatch(t)
			r := route(model.BackendClaude, "opus", false)
			if small {
				r.TaskSize = strp(model.TaskSizeSmall)
			}
			r.Server = strp(pausedServer)
			f.s.Routes["claude/opus"] = r
			f.s.retryQueue[0].Route = r
			up := true
			f.s.probe = func(context.Context, string) error {
				if up {
					return nil
				}
				return errors.New("connection refused")
			}
			f.s.spawnProbe = func(fn func()) { fn() }
			t.Cleanup(f.s.stopProbes)
			f.answers(t, upstream(t, "connection refused"), "true")
			f.later(t) // asks the server
			f.runOnce(t)
			if got := f.status(t); got != model.StatusTodo || f.s.conflictRetry["C-1"] == nil {
				t.Fatalf("status = %s, conflict %v, want it waiting to run again", got, f.s.conflictRetry["C-1"])
			}
			up = true
			f.answers(t, okResponse(), resolves)
			f.later(t)
			f.runOnce(t)
			f.wantResolvedOnMain(t, root)
		})
	}
}

func TestAStoppedConflictDispatchRunsItAgain(t *testing.T) {
	f, root := conflictDispatch(t)
	f.answers(t, okResponse(), "sleep 30")
	before := f.s.now
	f.s.now = func() time.Time { return before().Add(time.Hour) }
	if _, err := f.s.Refill(context.Background()); err != nil {
		t.Fatal(err)
	}
	f.s.StopTask(context.Background(), "C-1", false)
	if _, err := f.s.DrainWait(context.Background(), 30*time.Second); err != nil {
		t.Fatal(err)
	}
	if got := f.status(t); got != model.StatusTodo {
		t.Fatalf("status = %s, want todo", got)
	}
	f.answers(t, okResponse(), resolves)
	f.later(t)
	f.wantResolvedOnMain(t, root)
}

// The agent committed the unresolved merge itself: nothing is unmerged.
func TestMarkersTheAgentCommittedDoNotLand(t *testing.T) {
	f, root := conflictDispatch(t)
	f.answers(t, failResponse("500 internal server error"),
		"git add -A; git -c user.email=t@t.test -c user.name=t commit -qm mine")
	f.later(t)
	f.answers(t, okResponse(), "echo done > other.txt")
	f.later(t)
	if got := gitText(t, root, "show", "main:config.txt"); strings.Contains(got, "<<<<<<<") {
		t.Errorf("main holds the markers:\n%s", got)
	}
	if got := f.status(t); got != model.StatusBlocked {
		t.Errorf("status = %s, want blocked", got)
	}
	if got := strings.Join(f.backend.notes, "\n"); !strings.Contains(got, "orch task salvage --id C-1 --accept orch/C-1") {
		t.Errorf("the reason names no way out: %s", got)
	}
}

const markerBlock = "printf '<<<<<<< ours\\na\\n=======\\nb\\n>>>>>>> theirs\\n'"

// Markers the base already holds, and ones a task writes as a fixture under
// names of its own, are content.
func TestMarkersWrittenOnPurposeLand(t *testing.T) {
	f, root, _ := landFixture(t, &scriptedVerifier{answers: []string{""}}, false)
	write(t, filepath.Join(root, "docs.md"), "<<<<<<< HEAD\n=======\n>>>>>>> main\n")
	gitRun(t, root, "add", "-A")
	gitRun(t, root, "commit", "-q", "-m", "docs")
	f.answers(t, okResponse(), "echo more >> docs.md; "+markerBlock+" > fixture.txt")
	f.runOnce(t)
	if !onMain(t, root, "fixture.txt") || f.status(t) != model.StatusDone {
		t.Errorf("status = %s, want it landed", f.status(t))
	}
}

// A run that finds a worktree an earlier one left mid-merge does not commit it.
func TestALeftoverMergeIsNotCommittedByTheNextRun(t *testing.T) {
	f, root := conflictDispatch(t)
	wt := f.s.retryWorktree["C-1"]
	delete(f.s.retryWorktree, "C-1")
	delete(f.s.conflictRetry, "C-1")
	f.later(t)
	if got := f.status(t); got != model.StatusBlocked {
		t.Errorf("status = %s, want blocked", got)
	}
	if gitText(t, wt, "ls-files", "-u") == "" {
		t.Error("the merge is gone or committed")
	}
	if got := gitText(t, root, "log", "--all", "-p"); strings.Contains(got, "+<<<<<<<") {
		t.Errorf("the markers were committed:\n%s", got)
	}
}

func TestATokenInTheErrorReachesNoEvent(t *testing.T) {
	f := handoverFixture(t, failResponse("could not use "+guardFakeToken))
	f.runOnce(t)
	f.later(t)
	f.backend.mu.Lock()
	defer f.backend.mu.Unlock()
	for _, e := range f.backend.events {
		for k, v := range e.extra {
			if s, ok := v.(string); ok && strings.Contains(s, guardFakeToken) {
				t.Errorf("event %s.%s quotes the token", e.eventType, k)
			}
		}
	}
	for _, note := range f.backend.notes {
		if strings.Contains(note, guardFakeToken) {
			t.Error("a note quotes the token")
		}
	}
}

type unreadable struct{ WorktreeManager }

func (unreadable) Diff(context.Context, string) (string, error) { return "", errors.New("no diff") }

func TestWorkThatCannotBeReadIsSetAside(t *testing.T) {
	f := handoverFixture(t, okResponse())
	f.s.Opts.Cfg.Guard = config.Guard{Secrets: "block"}
	f.s.Worktree = unreadable{}
	if !f.s.workToSetAside(context.Background(), "C-1", t.TempDir()) {
		t.Error("carried on unread")
	}
}

func TestTheNoteOfSetAsideWorkHasNoLog(t *testing.T) {
	f := handoverFixture(t, okResponse())
	log := filepath.Join(t.TempDir(), "log")
	write(t, log, "the log says QUOTED\n")
	entry := &InFlight{Task: f.s.Queue.AllTasks()[0], Route: f.s.Routes["claude/opus"], Attempt: 1}
	var out Outcome
	out.LogPath = log
	out.Result.ErrorMessage = "failed with QUOTED"
	if note := f.s.failureNote(entry, out); !strings.Contains(note, "QUOTED") {
		t.Fatalf("note = %q, the test reads no log", note)
	}
	f.s.setAside["C-1"] = true
	if note := f.s.failureNote(entry, out); strings.Contains(note, "QUOTED") {
		t.Errorf("note = %q", note)
	}
}

// Handed over on a failed verify with its work set aside, the target is not
// given the verify's text, which may quote what was set aside.
func TestSetAsideWorkLeavesNoFeedback(t *testing.T) {
	f, _ := verifyFixture(t, &scriptedVerifier{answers: []string{"first", "QUOTED"}}, 1)
	smallRoutes(f)
	f.s.Opts.Cfg.Guard = config.Guard{Secrets: "block"}
	write(t, filepath.Join(f.fakeDir, "C-1.sh"), "echo 'const t = \""+guardFakeToken+"\"' > secret.ts")
	f.runOnce(t)
	f.later(t)
	f.wantHandover(t, causeVerify)
	f.answers(t, okResponse(), "true")
	f.later(t)
	prompt, err := os.ReadFile(filepath.Join(f.s.Opts.StateDir, "prompts", f.s.Opts.RunID, "C-1.txt"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(prompt), "QUOTED") || strings.Contains(string(prompt), CIFeedbackFile) {
		t.Errorf("prompt:\n%s", prompt)
	}
	if !strings.Contains(string(prompt), "set aside") {
		t.Error("the target is not told its work was set aside")
	}
}
