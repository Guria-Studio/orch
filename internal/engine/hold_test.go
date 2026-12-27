package engine

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/grants"
	"github.com/Guria-Studio/orch/internal/model"
)

func holdRoutes() map[string]model.RouteEntry {
	return map[string]model.RouteEntry{
		"claude/opus": route(model.BackendClaude, "opus", false),
		"codex/gpt":   route(model.BackendCodex, "gpt", false),
	}
}

func holdFixture(t *testing.T, tasks []model.Task) (*schedulerFixture, *strings.Builder) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	f := newSchedulerFixture(t, tasks, holdRoutes(), SchedulerOptions{
		Mode: ModeAuto, GlobalMax: 4, PerProvider: map[string]int{"claude": 4, "codex": 4},
	})
	said := &strings.Builder{}
	f.s.Notices = said
	return f, said
}

var unparseable = map[string]string{
	"settings.json":       `{"x":` + strings.Repeat(`{"y":`, 10001) + `1` + strings.Repeat(`}`, 10002),
	"settings.local.json": `{"env":{"A":1e400}}`,
}

// Where the permissions were answered, a settings file orch cannot read holds
// the tasks on claude: no attempt, the others go on, and it starts once fixed.
func TestASettingsFileOrchCannotReadHoldsClaude(t *testing.T) {
	for name, body := range unparseable {
		tasks := []model.Task{task("A-1", 1, "claude/opus"), task("C-1", 1, "codex/gpt")}
		f, said := holdFixture(t, tasks)
		root := f.s.Opts.Cwd
		putSettings(t, root, map[string]string{"settings.json": `{"permissions":{"allow":["Bash(cat:*)"]}}`})
		approveAll(t, root, false)
		putSettings(t, root, map[string]string{name: body})
		for i := range 2 {
			want := 1 - i
			if started, err := f.s.Refill(context.Background()); err != nil || started != want {
				t.Fatalf("%s: Refill %d: started %d, %v", name, i, started, err)
			}
		}
		if st, _ := f.s.Queue.Status("A-1"); st != model.StatusTodo {
			t.Errorf("%s: status = %s", name, st)
		}
		if got := said.String(); strings.Count(got, "A-1 waits") != 1 || !strings.Contains(got, filepath.Join(".claude", name)) {
			t.Errorf("%s: said %q", name, got)
		}
		if why := dispatchBlocker(context.Background(), tasks[0], f.s); !strings.Contains(why, name) {
			t.Errorf("%s: blocker = %q", name, why)
		}
		if err := os.WriteFile(filepath.Join(root, ".claude", name), []byte("\xef\xbb\xbf{}"), 0o600); err != nil {
			t.Fatal(err)
		}
		if started, err := f.s.Refill(context.Background()); err != nil || started != 1 {
			t.Errorf("%s: after fixing: started %d, %v", name, started, err)
		}
	}
}

// A folder never answered runs as before, and is warned once per file.
func TestASettingsFileOrchCannotReadOnlyWarnsWhereNothingWasAnswered(t *testing.T) {
	f, said := holdFixture(t, []model.Task{task("A-1", 1, "claude/opus"), task("A-2", 1, "claude/opus")})
	putSettings(t, f.s.Opts.Cwd, map[string]string{"settings.local.json": unparseable["settings.local.json"]})
	if started, err := f.s.Refill(context.Background()); err != nil || started != 2 {
		t.Fatalf("started %d, %v", started, err)
	}
	if got := said.String(); strings.Count(got, "warning: ") != 1 || !strings.Contains(got, "settings.local.json") {
		t.Errorf("said %q", got)
	}
}

// The worktree's copy counts too: the task waits with no attempt spent, on its
// first dispatch and on a retry.
func TestAWorktreesUnreadableSettingsHoldItsTask(t *testing.T) {
	for _, retry := range []bool{false, true} {
		tasks := []model.Task{task("A-1", 1, "claude/opus")}
		f, said := holdFixture(t, tasks)
		putSettings(t, f.s.Opts.Cwd, map[string]string{"settings.json": `{"permissions":{"allow":["Bash(cat:*)"]}}`})
		approveAll(t, f.s.Opts.Cwd, true)
		wt := &recordingWorktree{dir: t.TempDir()}
		own := filepath.Join(wt.dir, "A-1")
		putSettings(t, own, map[string]string{"settings.json": unparseable["settings.local.json"]})
		f.s.Worktree, f.s.Opts.WorktreeMode = wt, true

		step := func() (int, error) { return f.s.Refill(context.Background()) }
		if retry {
			f.s.retryQueue = []RetryItem{{Task: tasks[0], Route: holdRoutes()["claude/opus"], Attempt: 2}}
			f.s.retryWorktree["A-1"] = own
			step = func() (int, error) { return f.s.drainRetryQueue(context.Background()) }
		}
		for range 2 {
			if started, err := step(); err != nil || started != 0 {
				t.Fatalf("retry=%v: started %d, %v", retry, started, err)
			}
		}
		if st, _ := f.s.Queue.Status("A-1"); st != model.StatusTodo || f.s.dispatched != 0 {
			t.Errorf("retry=%v: status = %s, dispatched = %d", retry, st, f.s.dispatched)
		}
		if got := said.String(); strings.Count(got, "A-1 waits") != 1 {
			t.Errorf("retry=%v: said %q", retry, got)
		}
		if n := f.s.startableRetries(); n != 0 {
			t.Errorf("retry=%v: startableRetries = %d", retry, n)
		}
	}
}

// Before the first answer too, the run names what nothing can be done about.
func TestTheRunNamesWhatCannotBeApproved(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	root := committedRoot(t, `{"permissions":{"allow":["Bash(cat\u200b:*)","Bash(*)"]}}`)
	events := &eventBackend{fakeBackend: newFakeBackend()}
	s := &Scheduler{Backend: events, Opts: SchedulerOptions{Cwd: root}}
	s.claudeSettings(context.Background(), "T1", root, model.BackendClaude)
	s.claudeSettings(context.Background(), "T2", root, model.BackendClaude)
	if len(events.events) != 1 || !strings.HasSuffix(events.events[0], " 2") {
		t.Errorf("events = %v", events.events)
	}
}

// What was taken back and cannot be denied, and a worktree's own rule of the
// same kind, are in the run.
func TestTheRunNamesWhatClaudeStillHas(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	root := committedRoot(t, `{"permissions":{"allow":["Bash(git status:*)","Read"]}}`)
	approveAll(t, root, true)
	refuse(t, root, "Read")
	wt := t.TempDir()
	putSettings(t, wt, map[string]string{"settings.json": `{"permissions":{"allow":["Bash(git:*)"]}}`})
	_, pending, err := dispatchSettings(root, wt)
	if err != nil {
		t.Fatal(err)
	}
	var got []string
	for _, p := range pending {
		got = append(got, p.Rule)
	}
	for _, rule := range []string{"Read", "Bash(git:*)"} {
		if !slices.Contains(got, rule) {
			t.Errorf("%q is not named: %q", rule, got)
		}
	}
}

func refuse(t *testing.T, root string, rules ...string) {
	t.Helper()
	path, err := grants.Path()
	if err != nil {
		t.Fatal(err)
	}
	if err := grants.Refuse(path, root, rules, "cli", time.Now()); err != nil {
		t.Fatal(err)
	}
}
