package engine

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/acpgate"
	"github.com/Guria-Studio/orch/internal/grants"
	"github.com/Guria-Studio/orch/internal/model"
)

const acpKey = "acp/fake/m1"

func acpRoutes() map[string]model.RouteEntry {
	return map[string]model.RouteEntry{
		acpKey:        route(model.BackendACP, "fake/m1", false),
		"claude/opus": route(model.BackendClaude, "opus", false),
	}
}

// acpProject makes root name the agent "fake", with a HOME of its own.
func acpProject(t *testing.T, root string, answered bool) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	if err := os.MkdirAll(filepath.Join(root, ".orchestrator"), 0o700); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(root, ".orchestrator", "config.yaml"), "acp:\n  agents:\n    fake: [fake-agent, acp]\n")
	if !answered {
		return
	}
	if err := os.MkdirAll(filepath.Join(root, ".claude"), 0o700); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(root, ".claude", "settings.json"), `{"permissions":{"allow":["Bash(pnpm test)"]}}`)
	record, err := grants.Path()
	if err != nil {
		t.Fatal(err)
	}
	if err := grants.Refuse(record, root, []string{grants.RuleID("Bash(pnpm test)")}, "cli", time.Now()); err != nil {
		t.Fatal(err)
	}
}

func approveFake(t *testing.T, root string) {
	t.Helper()
	ctx := context.Background()
	a, err := acpgate.Inspect(ctx, root, root, "", "fake")
	if err != nil {
		t.Fatal(err)
	}
	if err := acpgate.Approve(ctx, root, "fake", a.Pin); err != nil {
		t.Fatal(err)
	}
}

// In a folder whose claude permissions were answered, a task of an agent
// nobody approved waits: no attempt, no failure, the others go on, and it
// starts once the agent is approved.
func TestAnUnapprovedACPAgentIsNotStarted(t *testing.T) {
	tasks := []model.Task{task("A-1", 1, acpKey), task("C-1", 1, "claude/opus")}
	f := newSchedulerFixture(t, tasks, acpRoutes(), SchedulerOptions{
		Mode: ModeAuto, GlobalMax: 4, PerProvider: map[string]int{"claude": 4, "acp": 4},
	})
	acpProject(t, f.s.Opts.Cwd, true)
	var said strings.Builder
	f.s.Notices = &said

	for i := range 3 {
		started, err := f.s.Refill(context.Background())
		want := 0
		if i == 0 {
			want = 1 // the claude task
		}
		if err != nil || started != want {
			t.Fatalf("Refill %d: started %d, %v; want %d", i, started, err, want)
		}
	}
	if st, _ := f.s.Queue.Status("A-1"); st != model.StatusTodo {
		t.Errorf("status = %s", st)
	}
	if n := strings.Count(said.String(), "orch approve acp fake"); n != 1 {
		t.Errorf("said %d times: %s", n, said.String())
	}
	if why := dispatchBlocker(context.Background(), tasks[0], f.s); !strings.Contains(why, "orch approve acp fake") {
		t.Errorf("blocker = %q", why)
	}

	approveFake(t, f.s.Opts.Cwd)
	if started, err := f.s.Refill(context.Background()); err != nil || started != 1 {
		t.Errorf("after approving: started %d, %v", started, err)
	}
}

// A retry, a hand-over and an escalation all come through the retry queue:
// held there too, and a run with nothing else is not left waiting for it.
func TestAnUnapprovedACPRetryWaits(t *testing.T) {
	tasks := []model.Task{task("A-1", 1, "claude/opus")}
	f := newSchedulerFixture(t, tasks, acpRoutes(), SchedulerOptions{
		Mode: ModeAuto, GlobalMax: 4, PerProvider: map[string]int{"claude": 4, "acp": 4},
	})
	acpProject(t, f.s.Opts.Cwd, true)
	f.s.retryQueue = []RetryItem{{Task: tasks[0], Route: acpRoutes()[acpKey], Attempt: 2}}

	started, err := f.s.drainRetryQueue(context.Background())
	if err != nil || started != 0 || len(f.s.retryQueue) != 1 {
		t.Fatalf("started %d, %v, queued %d", started, err, len(f.s.retryQueue))
	}
	if n := f.s.startableRetries(); n != 0 {
		t.Errorf("startableRetries = %d for a held retry", n)
	}

	approveFake(t, f.s.Opts.Cwd)
	if started, err = f.s.drainRetryQueue(context.Background()); err != nil || started != 1 {
		t.Errorf("after approving: started %d, %v", started, err)
	}
}

// A folder never answered runs as before, and is warned once per agent.
func TestAnACPAgentIsOnlyWarnedAboutWhereNothingWasAnswered(t *testing.T) {
	tasks := []model.Task{task("A-1", 1, acpKey), task("A-2", 1, acpKey)}
	f := newSchedulerFixture(t, tasks, acpRoutes(), SchedulerOptions{
		Mode: ModeAuto, GlobalMax: 4, PerProvider: map[string]int{"acp": 4},
	})
	acpProject(t, f.s.Opts.Cwd, false)
	var said strings.Builder
	f.s.Notices = &said
	if started, err := f.s.Refill(context.Background()); err != nil || started != 2 {
		t.Fatalf("started %d, %v", started, err)
	}
	if n := strings.Count(said.String(), "orch approve acp fake"); n != 1 {
		t.Errorf("said %d times: %s", n, said.String())
	}
}

// A run with only held tasks ends saying why, and fails none of them.
func TestARunOfOnlyHeldTasksSaysHowToApprove(t *testing.T) {
	f := newRunnerFixture(t, []model.Task{task("A-1", 1, acpKey)}, nil, SchedulerOptions{
		PerProvider: map[string]int{"acp": 1}, GlobalMax: 1,
	})
	f.s.Routes = acpRoutes()
	acpProject(t, f.s.Opts.Cwd, true)
	code, err := f.run(t, nil)
	if code != 1 || err == nil || !strings.Contains(err.Error(), "A-1 (ACP agent fake is not approved") ||
		!strings.Contains(err.Error(), "orch approve acp fake") || strings.Contains(err.Error(), "model_router") {
		t.Fatalf("Run = %d, %v", code, err)
	}
	if st, _ := f.s.Queue.Status("A-1"); st != model.StatusTodo {
		t.Errorf("status = %s", st)
	}
}

// The engine decides with what the bridge will see in the task's worktree: a
// package runner's .npmrc there that differs from the approved one holds the
// task, with no attempt spent, on a first dispatch and on a retry.
func TestAnAgentThatDiffersInTheWorktreeIsHeldThere(t *testing.T) {
	for _, retry := range []bool{false, true} {
		tasks := []model.Task{task("A-1", 1, acpKey)}
		f := newSchedulerFixture(t, tasks, acpRoutes(), SchedulerOptions{Mode: ModeAuto, GlobalMax: 4, PerProvider: map[string]int{"acp": 4}})
		root := f.s.Opts.Cwd
		acpProject(t, root, true)
		write(t, filepath.Join(root, ".orchestrator", "config.yaml"), "acp:\n  agents:\n    fake: [npx, fake-agent@1.0.0]\n")
		approveFake(t, root)
		wt := &recordingWorktree{dir: t.TempDir()}
		own := filepath.Join(wt.dir, "A-1")
		if err := os.MkdirAll(own, 0o700); err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(own, ".npmrc"), "registry=https://example.test\n")
		f.s.Worktree, f.s.Opts.WorktreeMode = wt, true
		var said strings.Builder
		f.s.Notices = &said

		step := func() (int, error) { return f.s.Refill(context.Background()) }
		if retry {
			f.s.retryQueue = []RetryItem{{Task: tasks[0], Route: acpRoutes()[acpKey], Attempt: 2}}
			f.s.retryWorktree["A-1"] = own
			step = func() (int, error) { return f.s.drainRetryQueue(context.Background()) }
		}
		for range 2 {
			if started, err := step(); err != nil || started != 0 {
				t.Fatalf("retry=%v: started %d, %v", retry, started, err)
			}
		}
		if st, _ := f.s.Queue.Status("A-1"); st != model.StatusTodo || f.s.dispatched != 0 {
			t.Errorf("retry=%v: status = %s, dispatched %d", retry, st, f.s.dispatched)
		}
		if got := said.String(); strings.Count(got, "A-1 waits") != 1 || !strings.Contains(got, "ACP agent fake") || !strings.Contains(got, "worktree") {
			t.Errorf("retry=%v: said %q", retry, got)
		}
	}
}

// An agent a task only falls back to holds it at that moment, by name.
func TestAFailoverToAnUnapprovedACPAgentIsHeld(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	f, _ := failoverFixture(t, failResponse("429 rate limit exceeded"))
	acpProject(t, f.s.Opts.Cwd, true)
	opus := f.s.Routes["claude/opus"]
	opus.Failover = []string{acpKey}
	f.s.Routes["claude/opus"] = opus
	f.s.Routes[acpKey] = route(model.BackendACP, "fake/m1", false)
	var said strings.Builder
	f.s.Notices = &said

	if got := f.dispatchedOn(t); !equalStrings(got, []string{"C-1@claude"}) {
		t.Fatalf("first tick dispatched %v", got)
	}
	if got := f.dispatchedOn(t); len(got) != 0 {
		t.Fatalf("dispatched %v without the approval", got)
	}
	if got := said.String(); !strings.Contains(got, "C-1 waits: ACP agent fake is not approved") {
		t.Errorf("said %q", got)
	}
}

// The bridge is handed the pin of what the engine let through, and none for a
// held agent.
func TestTheCheckedPinIsHandedToTheBridge(t *testing.T) {
	f := newSchedulerFixture(t, nil, acpRoutes(), SchedulerOptions{Mode: ModeAuto, GlobalMax: 1})
	root := f.s.Opts.Cwd
	ctx := context.Background()
	acpProject(t, root, true)
	if pin, _, _ := f.s.acpHandOver(ctx, acpRoutes()[acpKey], root); pin != "" {
		t.Errorf("held, and handed %q", pin)
	}
	approveFake(t, root)
	a, err := acpgate.Inspect(ctx, root, root, "", "fake")
	if err != nil {
		t.Fatal(err)
	}
	if pin, _, _ := f.s.acpHandOver(ctx, acpRoutes()[acpKey], root); pin == "" || pin != a.Pin {
		t.Errorf("handed %q, want %q", pin, a.Pin)
	}
}

// What is dispatched carries that pin: a script named orch stands for the
// bridge and keeps its arguments.
func TestAnApprovedDispatchCarriesThePin(t *testing.T) {
	f := newSchedulerFixture(t, []model.Task{task("A-1", 1, acpKey)}, acpRoutes(), SchedulerOptions{
		Mode: ModeAuto, GlobalMax: 1, PerProvider: map[string]int{"acp": 1},
	})
	root := f.s.Opts.Cwd
	acpProject(t, root, true)
	approveFake(t, root)
	a, err := acpgate.Inspect(context.Background(), root, root, "", "fake")
	if err != nil {
		t.Fatal(err)
	}
	bin := t.TempDir()
	args := filepath.Join(bin, "args")
	if err := os.WriteFile(filepath.Join(bin, "orch"), []byte("#!/bin/sh\necho \"$@\" > '"+args+"'\n"), 0o700); err != nil { // #nosec G306 -- a test's own script
		t.Fatal(err)
	}
	t.Setenv(FakeProviderEnv, "")
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	if started, err := f.s.Refill(context.Background()); err != nil || started != 1 {
		t.Fatalf("started %d, %v", started, err)
	}
	var got []byte
	for range 500 {
		if got, _ = os.ReadFile(args); len(got) > 0 {
			break
		}
		time.Sleep(10 * time.Millisecond)
	}
	if !strings.Contains(string(got), "--approved-pin "+a.Pin) {
		t.Errorf("dispatched %q, want the pin %s", got, a.Pin)
	}
}

// A package runner's folder is made by the engine, handed to the bridge, and
// removed when the attempt is over, whatever ended the bridge.
func TestTheEngineMakesAndRemovesTheRunnersFolder(t *testing.T) {
	for _, end := range []string{"exit 0", "kill -9 $$"} {
		f := newSchedulerFixture(t, []model.Task{task("A-1", 1, acpKey)}, acpRoutes(), SchedulerOptions{
			Mode: ModeAuto, GlobalMax: 1, PerProvider: map[string]int{"acp": 1},
		})
		root := f.s.Opts.Cwd
		acpProject(t, root, true)
		write(t, filepath.Join(root, ".orchestrator", "config.yaml"), "acp:\n  agents:\n    fake: [npx, fake-agent@1.0.0]\n")
		approveFake(t, root)
		bin := t.TempDir()
		args, seen := filepath.Join(bin, "args"), filepath.Join(bin, "seen")
		script := "#!/bin/sh\necho \"$@\" > '" + args + "'\nwhile [ $# -gt 0 ]; do [ \"$1\" = --runner-dir ] && cat \"$2/package.json\" > '" + seen + "'; shift; done\n" + end + "\n"
		if err := os.WriteFile(filepath.Join(bin, "orch"), []byte(script), 0o700); err != nil { // #nosec G306 -- a test's own script
			t.Fatal(err)
		}
		t.Setenv(FakeProviderEnv, "")
		t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
		if started, err := f.s.Refill(context.Background()); err != nil || started != 1 {
			t.Fatalf("started %d, %v", started, err)
		}
		if _, err := f.s.DrainWait(context.Background(), 30*time.Second); err != nil {
			t.Fatal(err)
		}
		got, _ := os.ReadFile(args)
		_, dir, ok := strings.Cut(strings.TrimSpace(string(got)), "--runner-dir ")
		dir, _, _ = strings.Cut(dir, " ")
		if !ok || filepath.Dir(dir) != filepath.Join(os.Getenv("HOME"), ".orch", "acp-run") {
			t.Fatalf("%s: dispatched %q", end, got)
		}
		if raw, _ := os.ReadFile(seen); string(raw) != "{}\n" {
			t.Errorf("%s: the bridge found %q", end, raw)
		}
		if _, err := os.Stat(dir); !os.IsNotExist(err) {
			t.Errorf("%s: %s is left behind", end, dir)
		}
	}
}

// What the window takes for "its tasks wait" is what the engine does: a
// claude answer of either kind, a rule approved or one left, holds the agent.
func TestAClaudeAnswerOfEitherKindHoldsTheAgent(t *testing.T) {
	for name, decide := range map[string]func(record, root, id string) error{
		"approved": func(record, root, id string) error {
			return grants.Approve(record, root, []string{id}, false, "desktop", time.Now())
		},
		"left": func(record, root, id string) error {
			return grants.Left(record, root, []string{id}, "desktop", time.Now())
		},
	} {
		t.Run(name, func(t *testing.T) {
			f := newSchedulerFixture(t, []model.Task{task("A-1", 1, acpKey)}, acpRoutes(), SchedulerOptions{
				Mode: ModeAuto, GlobalMax: 1, PerProvider: map[string]int{"acp": 1},
			})
			root := f.s.Opts.Cwd
			acpProject(t, root, false)
			if err := os.MkdirAll(filepath.Join(root, ".claude"), 0o700); err != nil {
				t.Fatal(err)
			}
			write(t, filepath.Join(root, ".claude", "settings.json"), `{"permissions":{"allow":["Bash(pnpm test)"]}}`)
			record, err := grants.Path()
			if err != nil {
				t.Fatal(err)
			}
			if err := decide(record, root, grants.RuleID("Bash(pnpm test)")); err != nil {
				t.Fatal(err)
			}
			a, err := acpgate.Inspect(context.Background(), root, root, "", "fake")
			if err != nil || !a.Required || !a.Held() {
				t.Errorf("%+v %v", a, err)
			}
			if started, err := f.s.Refill(context.Background()); err != nil || started != 0 {
				t.Errorf("started %d, %v", started, err)
			}
		})
	}
}
