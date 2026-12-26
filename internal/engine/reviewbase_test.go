package engine

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/worktree"
)

// An agent shares the repository with orch, so it can move any ref. The review
// and the guard compare against the commit orch read itself.

const agentGit = `g(){ git -c user.name=a -c user.email=a@b "$@"; }; `

// pushFixture is a task in a clone with an origin, pushing on.
func pushFixture(t *testing.T) (*reapFixture, *scriptedVerifier, string) {
	t.Helper()
	v := &scriptedVerifier{answers: []string{""}}
	f, root, _ := landFixture(t, v, false)
	origin := filepath.Join(t.TempDir(), "origin.git")
	gitRun(t, root, "init", "-q", "--bare", origin)
	gitRun(t, root, "remote", "add", "origin", origin)
	gitRun(t, root, "push", "-q", "origin", "main")
	f.s.Worktree = NewWorktreeManager(worktree.NewManager(root, true))
	f.s.Opts.LocalMerge = false
	f.s.Opts.Cfg.Guard.Secrets = "block"
	return f, v, root
}

func seenBase(t *testing.T, v *scriptedVerifier) string {
	t.Helper()
	if len(v.reqs) == 0 {
		t.Fatal("nothing was verified")
	}
	return v.reqs[len(v.reqs)-1].BaseCommit
}

func TestTheReviewBaseIsNotTheLocalRefTheAgentMoved(t *testing.T) {
	v := &scriptedVerifier{answers: []string{""}}
	f, root, _ := landFixture(t, v, false)
	want := strings.TrimSpace(gitText(t, root, "rev-parse", "main"))
	f.answers(t, okResponse(), agentGit+"echo mine > mine.txt && g add -A && g commit -qm mine && git update-ref refs/heads/main HEAD")
	f.runOnce(t)
	if got := seenBase(t, v); got != want {
		t.Errorf("base = %q, want %q", got, want)
	}
}

func TestTheReviewBaseIsNotTheTrackingRefTheAgentMoved(t *testing.T) {
	f, v, root := pushFixture(t)
	want := strings.TrimSpace(gitText(t, root, "rev-parse", "main"))
	f.answers(t, okResponse(), agentGit+"echo mine > mine.txt && g add -A && g commit -qm mine && git update-ref refs/remotes/origin/main HEAD && git update-ref refs/heads/main HEAD")
	f.runOnce(t)
	if got := seenBase(t, v); got != want {
		t.Errorf("base = %q, want %q", got, want)
	}
}

// An invented key, assembled so no scanner takes it for one.
var inventedKey = "AKIA" + "INVENTEDKEY00000"

func TestARefTheAgentMadeHidesNoSecretFromTheGuard(t *testing.T) {
	f, _, _ := pushFixture(t)
	f.answers(t, okResponse(), agentGit+"echo "+inventedKey+" > k.txt && g add -A && g commit -qm add && git update-ref refs/remotes/origin/zz HEAD && g rm -q k.txt && g commit -qm remove && echo ok > done.txt")
	f.runOnce(t)
	if got := f.status(t); got != model.StatusBlocked {
		t.Fatalf("status = %s: %v", got, f.backend.notes)
	}
}

// What the remote already has is not this task's to answer for, however the
// agent brought it in.
func TestASecretTheRemoteHasIsNotFlagged(t *testing.T) {
	f, _, root := pushFixture(t)
	other := filepath.Join(t.TempDir(), "other")
	origin := strings.TrimSpace(gitText(t, root, "remote", "get-url", "origin"))
	theirs := agentGit + "git clone -q -b main '" + origin + "' '" + other + "' && cd '" + other + "' && echo " + inventedKey +
		" > k.txt && g add -A && g commit -qm add && g rm -q k.txt && g commit -qm remove && git push -q origin HEAD:main && cd - >/dev/null && "
	f.answers(t, okResponse(), theirs+agentGit+"echo ok > done.txt && g add -A && g commit -qm mine && git fetch -q origin main && g merge -q --no-edit origin/main")
	f.runOnce(t)
	if got := f.status(t); got == model.StatusBlocked {
		t.Fatalf("blocked: %v", f.backend.notes)
	}
	if strings.Contains(strings.Join(f.backend.notes, " "), "guard") {
		t.Errorf("notes = %v", f.backend.notes)
	}
}

// A run that takes work over reads its base from the dispatch event; one an
// older orch dispatched has none.
func TestTheDispatchEventKeepsTheCommits(t *testing.T) {
	f := newCrashFixture(t, nil)
	f.nextRun(t, nil)
	rec := NewStateRecorder(f.db)
	base, start, err := rec.DispatchedCommits(context.Background(), "C-1")
	if err != nil || !commitID.MatchString(base) || !commitID.MatchString(start) {
		t.Errorf("commits = %q %q, %v", base, start, err)
	}
	if base, _, err := rec.DispatchedCommits(context.Background(), "none"); err != nil || base != "" {
		t.Errorf("no event: %q, %v", base, err)
	}
}
