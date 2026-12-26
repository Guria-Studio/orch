package cli

import (
	"context"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/engine"
)

// smallProject is hookedProject with a small route beside the normal one:
// S-1 on it, N-1 on the normal one, and D-1, small, after N-1.
func smallProject(t *testing.T) string {
	t.Helper()
	root, _, _, _ := hookedProject(t, "claude/haiku", "")
	task := func(id, model, deps string) string {
		return `{"id":"` + id + `","phase":1,"title":"t","model":"` + model + `","status":"todo","dependencies":[` +
			deps + `],"estimateHours":1,"files":[],"specRef":""}`
	}
	for name, body := range map[string]string{
		"tasks.json": `{"tasks":[` + task("S-1", "small/a", "") + "," + task("N-1", "claude/haiku", "") + "," +
			task("D-1", "small/a", `"N-1"`) + `]}`,
		filepath.Join(".orchestrator", "model_router.yaml"): "claude/haiku:\n  backend: claude\n  cli_model: claude-haiku-4-5\n  tier: cheap\n" +
			"small/a:\n  backend: claude\n  cli_model: claude-haiku-4-5\n  tier: cheap\n  task_size: small\n",
	} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func TestEstimateSmall(t *testing.T) {
	root := smallProject(t)
	for flag, want := range map[string]string{
		"--small=false": `"tasks":["N-1","S-1","D-1"]`,
		"--small":       `"tasks":["S-1"]`,
	} {
		out, err := runOrch(t, "", "estimate", "--json", flag, "--project-root", root)
		if err != nil {
			t.Fatalf("%s: %v\n%s", flag, err, out)
		}
		if !strings.Contains(out, want) {
			t.Errorf("%s: estimate lacks %s:\n%s", flag, want, out)
		}
	}
}

// `orch run --small` says how many it will start, starts those and ends.
func TestRunSmall(t *testing.T) {
	root := smallProject(t)
	file, err := os.Create(filepath.Join(t.TempDir(), "stderr"))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = file.Close() }()
	stderr := os.Stderr
	os.Stderr = file
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	runErr := runProject(ctx, strings.NewReader(""), io.Discard, &projectFlags{root: root},
		runOptions{mode: string(engine.ModeAuto), small: true, stopAfter: time.Hour})
	os.Stderr = stderr
	out, err := os.ReadFile(file.Name())
	if err != nil || runErr != nil {
		t.Fatalf("%v %v\n%s", err, runErr, out)
	}
	if !strings.Contains(string(out), "estimate: ≈ 1 task ") {
		t.Errorf("stderr lacks the estimate of one task:\n%s", out)
	}
	list, err := runOrch(t, "", "estimate", "--json", "--project-root", root)
	if err != nil {
		t.Fatal(err)
	}
	// S-1 is done; the two the run left are still to do.
	if !strings.Contains(list, `"tasks":["N-1","D-1"]`) {
		t.Errorf("after the run:\n%s", list)
	}
	// The run says it was limited, for what reads what is left of it.
	events, err := runOrch(t, "", "events", "--json", "--project-root", root)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(events, "run_started") || !strings.Contains(events, "only_small") {
		t.Errorf("events lack the run's limits:\n%s", events)
	}
}

func TestRunOptionFlags(t *testing.T) {
	cmd := newRunCmd(&projectFlags{root: t.TempDir()})
	var names []string
	for _, n := range []string{"small", "stop-after"} {
		if cmd.Flags().Lookup(n) != nil {
			names = append(names, n)
		}
	}
	if !slices.Equal(names, []string{"small", "stop-after"}) {
		t.Errorf("flags = %v", names)
	}
	err := runProject(context.Background(), strings.NewReader(""), io.Discard, &projectFlags{root: t.TempDir()},
		runOptions{mode: string(engine.ModeAuto), stopAfter: -time.Hour})
	if err == nil || !strings.Contains(err.Error(), "--stop-after") {
		t.Errorf("a negative --stop-after: %v", err)
	}
}
