package cli

import (
	"context"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/approvals"
	"github.com/Guria-Studio/orch/internal/engine"
	"github.com/Guria-Studio/orch/internal/hooks"
)

// hookedProject is a project of one task routed to model, a HOME of its own,
// and a script that appends what a hook reads to got.
func hookedProject(t *testing.T, model, config string) (root, home, script, got string) {
	t.Helper()
	home, root = t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	got = filepath.Join(t.TempDir(), "got")
	script = filepath.Join(t.TempDir(), "hook.sh")
	for path, body := range map[string]string{
		script:                            "#!/bin/sh\ncat >> '" + got + "'\n",
		filepath.Join(root, "tasks.json"): `{"tasks":[{"id":"T-1","phase":1,"title":"t","model":"` + model + `","status":"todo","dependencies":[],"estimateHours":1,"files":[],"specRef":""}]}`,
		filepath.Join(root, "fake", "claude", "_default.out"):     `{"type":"result","subtype":"success","is_error":false,"total_cost_usd":0,"usage":{"input_tokens":1,"output_tokens":1}}`,
		filepath.Join(root, ".orchestrator", "config.yaml"):       "concurrency:\n  global_max: 1\n" + config,
		filepath.Join(root, ".orchestrator", "model_router.yaml"): "claude/haiku:\n  backend: claude\n  cli_model: claude-haiku-4-5\n  tier: cheap\n",
		filepath.Join(root, "scripts", "task-start.sh"):           "#!/bin/sh\nexit 0\n",
		filepath.Join(root, "scripts", "task-finish.sh"):          "#!/bin/sh\nexit 0\n",
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		// #nosec G306 -- the fixture's scripts must be executable.
		if err := os.WriteFile(path, []byte(body), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv(engine.FakeProviderEnv, filepath.Join(root, "fake"))
	return root, home, script, got
}

// approvedHook writes a hooks file with one hook for run_ended, approved.
func approvedHook(t *testing.T, root, home, script string) {
	t.Helper()
	hooksFile(t, home, "hooks:\n  - events: [run_ended]\n    command: [\""+script+"\"]\n")
	list, warnings := hooks.Load(filepath.Join(home, ".orch", "hooks.yaml"))
	if len(list) != 1 {
		t.Fatalf("hooks = %v, %q", list, warnings)
	}
	hash, err := list[0].Hash()
	if err != nil {
		t.Fatal(err)
	}
	if err := approvals.ApproveHooks(filepath.Join(home, ".orch", "approvals.json"), root, []string{hash}, time.Now()); err != nil {
		t.Fatal(err)
	}
}

// runHooked runs the project as `orch run` does and returns what it wrote to
// stderr.
func runHooked(t *testing.T, root string) (string, error) {
	t.Helper()
	file, err := os.Create(filepath.Join(t.TempDir(), "stderr"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	stderr := os.Stderr
	os.Stderr = file
	defer func() { os.Stderr = stderr }()
	runErr := runProject(context.Background(), strings.NewReader(""), io.Discard,
		&projectFlags{root: root}, runOptions{mode: string(engine.ModeAuto)})
	out, err := os.ReadFile(file.Name())
	if err != nil {
		t.Fatal(err)
	}
	return string(out), runErr
}

func TestRunEndedFiresForAFinishedAndAFailedRun(t *testing.T) {
	for status, model := range map[string]string{"completed": "claude/haiku", "failed": "no/route"} {
		t.Run(status, func(t *testing.T) {
			root, home, script, got := hookedProject(t, model, "")
			approvedHook(t, root, home, script)
			out, err := runHooked(t, root)
			if (err == nil) != (status == "completed") {
				t.Fatalf("err = %v\n%s", err, out)
			}
			if !strings.Contains(out, "hooks: 1 approved, 0 waiting") {
				t.Errorf("stderr lacks the count:\n%s", out)
			}
			// Read at once: the run waited for the hook.
			data, err := os.ReadFile(got)
			if err != nil {
				t.Fatalf("the hook did not run: %v\n%s", err, out)
			}
			var p hooks.Payload
			if err := json.Unmarshal(data, &p); err != nil {
				t.Fatalf("%v: %s", err, data)
			}
			if p.Event != "run_ended" || p.Status != status || p.RunID == "" || p.Project == "" {
				t.Errorf("payload = %+v", p)
			}
		})
	}
}

func TestAHookThatWaitsForItsApprovalIsNamedAndNotRun(t *testing.T) {
	root, home, script, got := hookedProject(t, "claude/haiku", "")
	hooksFile(t, home, "hooks:\n  - events: [run_ended]\n    command: [\""+script+"\"]\n  - events: [nope]\n    command: [/bin/true]\n")
	out, err := runHooked(t, root)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, want := range []string{"hooks: 0 approved, 1 waiting", "orch approve hooks", "unknown event " + strconv.Quote("nope")} {
		if !strings.Contains(out, want) {
			t.Errorf("stderr lacks %q:\n%s", want, out)
		}
	}
	if _, err := os.Stat(got); !os.IsNotExist(err) {
		t.Errorf("a hook nobody approved ran (%v)", err)
	}
}

func TestNoHooksFileNoWrapper(t *testing.T) {
	root, home, script, _ := hookedProject(t, "claude/haiku", "")
	if h := loadRunHooks(io.Discard, root); h != nil {
		t.Errorf("no file gave %v", h)
	}
	out, err := runHooked(t, root)
	if err != nil || strings.Contains(out, "hooks:") {
		t.Errorf("%v\n%s", err, out)
	}
	approvedHook(t, root, home, script)
	if loadRunHooks(io.Discard, root) == nil {
		t.Error("an approved hook gave nothing")
	}
}

// Hooks are the person's: a project cannot bring one.
func TestAHooksKeyInTheProjectRunsNothing(t *testing.T) {
	root, _, script, got := hookedProject(t, "claude/haiku", "")
	config := filepath.Join(root, ".orchestrator", "config.yaml")
	body := "concurrency:\n  global_max: 1\nhooks:\n  - events: [run_ended]\n    command: [\"" + script + "\"]\n"
	if err := os.WriteFile(config, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".orchestrator", "hooks.yaml"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	out, _ := runHooked(t, root)
	if _, err := os.Stat(got); !os.IsNotExist(err) {
		t.Errorf("the project's hook ran (%v)\n%s", err, out)
	}
}
