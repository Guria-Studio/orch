package engine

import (
	"context"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/project"
	"github.com/Guria-Studio/orch/internal/state"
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
	got, err := rec.DispatchedCommits(context.Background(), "C-1")
	if err != nil || len(got.Base) != 40 || len(got.Start) != 40 || got.Reset {
		t.Errorf("commits = %+v, %v", got, err)
	}
	if got, err := rec.DispatchedCommits(context.Background(), "none"); err != nil || got.Base != "" {
		t.Errorf("no event: %+v, %v", got, err)
	}
}

// What someone else put on the branch while a run goes on is not charged to a
// task dispatched after it.
func TestATaskStartsFromTheBranchAsItIs(t *testing.T) {
	v := &scriptedVerifier{answers: []string{""}}
	f := newReapFixture(t,
		[]model.Task{task("C-1", 1, "claude/opus"), task("C-2", 2, "claude/opus")},
		map[string]fakeResponse{"C-1": okResponse(), "C-2": okResponse()},
		SchedulerOptions{WorktreeMode: true, BaseBranch: "main", GlobalMax: 1})
	root := f.s.Opts.Cwd
	gitRun(t, root, "init", "-q", "-b", "main")
	write(t, filepath.Join(root, "config.txt"), "port=80\n")
	gitRun(t, root, "add", "-A")
	gitRun(t, root, "commit", "-q", "-m", "initial")
	f.s.Worktree = NewWorktreeManager(worktree.NewManager(root, false))
	f.s.Verifier = v
	f.s.Opts.Cfg.Guard.Protected = "block"
	f.s.Opts.Cfg.Guard.ProtectedPaths = []string{"secure/**"}
	// Someone commits a protected file while C-1 works.
	write(t, filepath.Join(f.fakeDir, "C-1.sh"), agentGit+"echo one > one.txt && mkdir '"+root+"/secure' && cd '"+root+
		"' && echo p > secure/p && g add secure && g commit -qm person")
	write(t, filepath.Join(f.fakeDir, "C-2.sh"), "echo two > two.txt")
	f.runOnce(t)
	f.runOnce(t)
	if got, _ := f.s.Queue.Status("C-2"); got != model.StatusDone {
		t.Fatalf("C-2 = %s: %v", got, f.backend.notes)
	}
	if got, want := seenBase(t, v), strings.TrimSpace(gitText(t, root, "rev-parse", "main")); got != want {
		t.Errorf("C-2's base = %q, want %q", got, want)
	}
}

// An agent that moves main and fails is still compared, on its next attempt and
// in another run, with what main was before it ever ran.
func TestALaterAttemptKeepsTheFirstBase(t *testing.T) {
	v := &scriptedVerifier{answers: []string{""}}
	f, root, _ := landFixture(t, v, false)
	db, _, err := state.Open(context.Background(), filepath.Join(f.s.Opts.StateDir, "orch.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	real := state.NewSQLite(db, "testproj", root)
	if err := real.Bootstrap(context.Background(), []model.Task{task("C-1", 1, "claude/opus")}); err != nil {
		t.Fatal(err)
	}
	if err := real.StartRun(context.Background(), f.s.Opts.RunID, "auto"); err != nil {
		t.Fatal(err)
	}
	f.s.Backend = NewStateRecorder(real)
	want := strings.TrimSpace(gitText(t, root, "rev-parse", "main"))
	f.answers(t, fakeResponse{out: okResponse().out, exitCode: "1"},
		agentGit+"echo mine > mine.txt && g add -A && g commit -qm mine && git update-ref refs/heads/main HEAD")
	f.runOnce(t)
	f.s.Worktree = NewWorktreeManager(worktree.NewManager(root, false)) // the next run's
	f.answers(t, okResponse(), "echo more > more.txt")
	f.s.now = func() time.Time { return time.Now().Add(time.Hour) } // backoff expired
	f.runOnce(t)
	if got := seenBase(t, v); got != want {
		t.Errorf("base = %q, want %q", got, want)
	}
}

// What the merge base has is the person's, so a link reviewers and prompts may
// follow is judged against the recorded commit, not a ref the agent moved.
func TestThePromptIsReadAgainstTheRecordedBase(t *testing.T) {
	v := &scriptedVerifier{answers: []string{""}}
	f, root, _ := landFixture(t, v, false)
	want := strings.TrimSpace(gitText(t, root, "rev-parse", "main"))
	wt, _, err := f.s.Worktree.Create(context.Background(), "C-1", "main", nil)
	if err != nil {
		t.Fatal(err)
	}
	gitRun(t, wt, "-c", "user.name=a", "-c", "user.email=a@b", "commit", "-q", "--allow-empty", "-m", "mine")
	gitRun(t, wt, "update-ref", "refs/heads/main", "HEAD")
	if got := f.s.promptCheckout(context.Background(), "C-1", wt).Base; got != want {
		t.Errorf("Base = %q, want %q", got, want)
	}
}

// The lands orch made before a restart still move a recorded base: they are
// read from the event log.
func TestLandsOfAnEarlierRunMoveTheBase(t *testing.T) {
	v := &scriptedVerifier{answers: []string{""}}
	f, root, _ := landFixture(t, v, false)
	db, _, err := state.Open(context.Background(), filepath.Join(f.s.Opts.StateDir, "orch.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	b := state.NewSQLite(db, "testproj", root)
	if err := b.Bootstrap(context.Background(), []model.Task{task("C-1", 1, "claude/opus")}); err != nil {
		t.Fatal(err)
	}
	f.s.Backend = NewStateRecorder(b)
	first := strings.TrimSpace(gitText(t, root, "rev-parse", "main"))
	wt, _, err := f.s.Worktree.Create(context.Background(), "C-1", "main", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := project.RecordEvent(context.Background(), b, "C-1", EventDispatch, map[string]any{"base_commit": first}); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(wt, "b.txt"), "b\n")
	gitRun(t, wt, "add", "-A")
	gitRun(t, wt, "-c", "user.name=a", "-c", "user.email=a@b", "commit", "-qm", "b")
	// An earlier run landed another task.
	write(t, filepath.Join(root, "a.txt"), "a\n")
	gitRun(t, root, "add", "a.txt")
	gitRun(t, root, "commit", "-qm", "A")
	landed := strings.TrimSpace(gitText(t, root, "rev-parse", "main"))
	if err := project.RecordEvent(context.Background(), b, "A", EventMergedLocally, map[string]any{"base": "main", "commit": landed}); err != nil {
		t.Fatal(err)
	}

	f.s.Worktree = NewWorktreeManager(worktree.NewManager(root, false)) // the next run's
	if _, err := f.s.Worktree.MergeBase(context.Background(), "C-1", "main"); err != nil {
		t.Fatal(err)
	}
	if got := f.s.reviewBase(context.Background(), "C-1"); got != landed {
		t.Errorf("base = %q, want the land %q", got, landed)
	}
}

// With push on the base is asked again: a sibling's merged PR that the task
// has taken in is not its change, and one it has not taken in moves nothing.
func TestTheRemoteBaseIsAskedAgain(t *testing.T) {
	f, _, root := pushFixture(t)
	ctx := context.Background()
	first := strings.TrimSpace(gitText(t, root, "rev-parse", "main"))
	wt, _, err := f.s.Worktree.Create(ctx, "C-1", "main", nil)
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(root, "sibling.txt"), "s\n")
	gitRun(t, root, "add", "sibling.txt")
	gitRun(t, root, "commit", "-qm", "sibling")
	gitRun(t, root, "push", "-q", "origin", "main")
	merged := strings.TrimSpace(gitText(t, root, "rev-parse", "main"))
	if got := f.s.reviewBase(ctx, "C-1"); got != first {
		t.Errorf("before taking it in: base = %q, want %q", got, first)
	}
	gitRun(t, wt, "merge", "-q", "--ff-only", merged)
	if got := f.s.reviewBase(ctx, "C-1"); got != merged {
		t.Errorf("after taking it in: base = %q, want %q", got, merged)
	}

	// The task takes a second sibling in, and a third is merged before it is
	// verified: the base is what it shares with origin's answer.
	sibling := func(name string) string {
		write(t, filepath.Join(root, name), "s\n")
		gitRun(t, root, "add", name)
		gitRun(t, root, "commit", "-qm", name)
		gitRun(t, root, "push", "-q", "origin", "main")
		return strings.TrimSpace(gitText(t, root, "rev-parse", "main"))
	}
	taken := sibling("second.txt")
	gitRun(t, wt, "merge", "-q", "--ff-only", taken)
	sibling("third.txt")
	if got := f.s.reviewBase(ctx, "C-1"); got != taken {
		t.Errorf("with origin ahead of the task: base = %q, want %q", got, taken)
	}
	// It never goes back, whatever the task's branch is moved to.
	gitRun(t, wt, "reset", "-q", "--hard", first)
	if got := f.s.reviewBase(ctx, "C-1"); got != taken {
		t.Errorf("after the branch moved back: base = %q, want %q", got, taken)
	}
}

// An agent that points origin at the local repository, keeping pushes going
// where they did, answers for the remote no more than before.
func TestAnOriginTheAgentRedirectedIsNotAsked(t *testing.T) {
	f, v, root := pushFixture(t)
	want := strings.TrimSpace(gitText(t, root, "rev-parse", "main"))
	real := strings.TrimSpace(gitText(t, root, "remote", "get-url", "origin"))
	f.answers(t, okResponse(), agentGit+"echo mine > mine.txt && g add -A && g commit -qm mine && g update-ref refs/heads/main HEAD"+
		" && g config remote.origin.pushurl '"+real+"' && g config remote.origin.url '"+root+"'")
	f.runOnce(t)
	if got := seenBase(t, v); got != want {
		t.Errorf("base = %q, want %q", got, want)
	}
}

// Run 1's agent leaves origin pointing at this repository: in run 2 a new task,
// with nothing recorded, does not take it for the remote.
func TestAnOriginLeftByAnEarlierRunIsNotAsked(t *testing.T) {
	f, v, root := pushFixture(t)
	want := strings.TrimSpace(gitText(t, root, "rev-parse", "main"))
	gitRun(t, root, "remote", "set-url", "origin", root)
	f.s.Worktree = NewWorktreeManager(worktree.NewManager(root, true)) // the next run's
	f.answers(t, okResponse(), agentGit+"echo mine > mine.txt && g add -A && g commit -qm mine && g update-ref refs/heads/main HEAD")
	f.runOnce(t)
	if got := seenBase(t, v); got != want {
		t.Errorf("base = %q, want %q", got, want)
	}
}

// What an earlier dispatch of any task asked is remembered for them all.
func TestARemoteOriginOfAnEarlierDispatchIsRemembered(t *testing.T) {
	f, _, root := pushFixture(t)
	ctx := context.Background()
	db, _, err := state.Open(ctx, filepath.Join(f.s.Opts.StateDir, "orch.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	b := state.NewSQLite(db, "testproj", root)
	f.s.Backend = NewStateRecorder(b)
	if err := project.RecordEvent(ctx, b, "OTHER", EventDispatch, map[string]any{"origin_id": "x", "origin_local": false}); err != nil {
		t.Fatal(err)
	}
	k := f.s.Worktree.(baseKeeper)
	f.s.learnHistory(ctx, k)
	if got := f.s.Worktree.(baseKeeper).Published("C-1"); got != nil {
		t.Errorf("a local origin was asked: %v", got)
	}
}

// The dependencies orch merged are recorded at dispatch, and the verify of a
// later run is told of them (#1068).
func TestADependenciesCommitReachesTheVerifyOfALaterRun(t *testing.T) {
	v := &scriptedVerifier{answers: []string{""}}
	f, root, _ := landFixture(t, v, false)
	ctx := context.Background()
	db, _, err := state.Open(ctx, filepath.Join(f.s.Opts.StateDir, "orch.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	b := state.NewSQLite(db, "testproj", root)
	if err := b.Bootstrap(ctx, []model.Task{task("C-1", 1, "claude/opus")}); err != nil {
		t.Fatal(err)
	}
	base := strings.TrimSpace(gitText(t, root, "rev-parse", "main"))
	rec := NewStateRecorder(b)
	f.s.Backend = rec
	deps := strings.Repeat("a", 40)
	if err := project.RecordEvent(ctx, b, "C-1", EventDispatch, map[string]any{"base_commit": base, "deps_commit": deps}); err != nil {
		t.Fatal(err)
	}
	if got, err := rec.DispatchedCommits(ctx, "C-1"); err != nil || got.Deps != deps {
		t.Errorf("recorded = %+v, %v", got, err)
	}
	f.s.reviewBase(ctx, "C-1")
	if got := f.s.depsCommit("C-1"); got != deps {
		t.Errorf("depsCommit = %q, want %q", got, deps)
	}
}

// A dispatch that merged a dependency's branch records where that left the
// task's, and its verify is told (#1068).
func TestTheVerifyIsToldOfTheMergedDependencies(t *testing.T) {
	v := &scriptedVerifier{answers: []string{""}}
	dependent := task("C-2", 2, "claude/opus")
	dependent.Dependencies = []string{"C-1"}
	f := newReapFixture(t,
		[]model.Task{task("C-1", 1, "claude/opus"), dependent},
		map[string]fakeResponse{"C-1": okResponse(), "C-2": okResponse()},
		SchedulerOptions{WorktreeMode: true, BaseBranch: "main", GlobalMax: 1})
	root := f.s.Opts.Cwd
	gitRun(t, root, "init", "-q", "-b", "main")
	gitRun(t, root, "commit", "-q", "--allow-empty", "-m", "initial")
	f.s.Worktree = NewWorktreeManager(worktree.NewManager(root, false))
	f.s.Verifier = v
	ctx := context.Background()
	db, _, err := state.Open(ctx, filepath.Join(f.s.Opts.StateDir, "orch.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	b := state.NewSQLite(db, "testproj", root)
	if err := b.Bootstrap(ctx, []model.Task{task("C-1", 1, "claude/opus"), dependent}); err != nil {
		t.Fatal(err)
	}
	if err := b.StartRun(ctx, f.s.Opts.RunID, "auto"); err != nil {
		t.Fatal(err)
	}
	rec := NewStateRecorder(b)
	f.s.Backend = rec
	write(t, filepath.Join(f.fakeDir, "C-1.sh"), "echo one > one.txt")
	write(t, filepath.Join(f.fakeDir, "C-2.sh"), "echo two > two.txt")
	f.runOnce(t)
	if len(v.reqs) != 1 || v.reqs[0].DepsCommit != "" {
		t.Fatalf("C-1's verify = %+v, want no dependency", v.reqs)
	}
	f.runOnce(t)
	if len(v.reqs) != 2 {
		t.Fatalf("C-2 was not verified: %+v", v.reqs)
	}
	// The merge orch made: its second parent is the dependency's branch.
	got := v.reqs[1].DepsCommit
	if got == "" {
		t.Fatal("C-2's verify was told of no dependency")
	}
	if theirs, want := gitText(t, root, "rev-parse", got+"^2"), gitText(t, root, "rev-parse", "orch/C-1"); theirs != want {
		t.Errorf("DepsCommit %s merged %s, want %s", got, theirs, want)
	}
	// A run that takes the work over reads it from the dispatch event.
	if recorded, err := rec.DispatchedCommits(ctx, "C-2"); err != nil || recorded.Deps != got {
		t.Errorf("recorded = %+v, %v; want %s", recorded, err, got)
	}
}
