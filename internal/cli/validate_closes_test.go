package cli

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const closesRouter = `
claude/sonnet: {backend: claude, cli_model: sonnet, tier: standard}
claude/opus: {backend: claude, cli_model: claude-opus-5, tier: premium}
claude/haiku: {backend: claude, cli_model: haiku, tier: cheap, task_size: small}
codex/gpt: {backend: codex, cli_model: gpt-5, tier: standard}
pi/x: {backend: pi, cli_model: x, tier: cheap}
`

// closesProject writes a project whose tasks are "id model dep,dep" lines, all
// in phase 1, and returns the validate args for it.
func closesProject(t *testing.T, cfg string, lines ...string) []string {
	t.Helper()
	root := t.TempDir()
	var tasks []map[string]any
	for _, l := range lines {
		f := strings.Fields(l)
		deps := []string{}
		if len(f) > 2 {
			deps = strings.Split(f[2], ",")
		}
		tasks = append(tasks, map[string]any{"id": f[0], "phase": 1, "title": f[0], "model": f[1],
			"dependencies": deps, "estimateHours": 1})
	}
	raw, err := json.Marshal(map[string]any{"tasks": tasks})
	if err != nil {
		t.Fatal(err)
	}
	for name, body := range map[string]string{
		"tasks.json":                      string(raw),
		"scripts/task-start.sh":           "#!/bin/sh\n",
		".orchestrator/config.yaml":       cfg,
		".orchestrator/model_router.yaml": closesRouter,
	} {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return []string{"validate", "--json", "--project-root", root, "--project-id", "closes"}
}

const smokeOn = "verify:\n  e2e_smoke: [\"npx playwright test --grep @smoke\"]\n"

// e2eFindings is "kind task message" for every e2e.* finding, and the exit code.
func e2eFindings(t *testing.T, args []string) (problems, advice []string, exit int) {
	t.Helper()
	out, _ := runOrch(t, "", args...)
	// by_kind marshals but does not unmarshal, so not a validatePayload.
	var got struct {
		Errors   []map[string]any `json:"errors"`
		Advice   []map[string]any `json:"advice"`
		ExitCode int              `json:"exit_code"`
	}
	if err := json.Unmarshal([]byte(out), &got); err != nil {
		t.Fatalf("validate: %v\n%s", err, out)
	}
	line := func(m map[string]any) string {
		id, _ := m["task_id"].(string)
		return fmt.Sprintf("%s [%s] %s", m["kind"], id, m["message"])
	}
	for _, m := range got.Errors {
		problems = append(problems, line(m))
	}
	for _, m := range got.Advice {
		advice = append(advice, line(m))
	}
	return problems, advice, got.ExitCode
}

func TestValidateClosers(t *testing.T) {
	cases := []struct {
		name     string
		cfg      string
		tasks    []string
		problems []string
		advice   []string
		exit     int
	}{
		{
			name:  "every package and the phase closed, on sonnet and codex",
			cfg:   smokeOn,
			tasks: []string{"F1.1.T1 pi/x", "F1.1.T2 codex/gpt F1.1.T1", "F1.2.T1 claude/sonnet F1.1.T2"},
		},
		{
			name:  "a package and the phase with no closing task",
			cfg:   smokeOn,
			tasks: []string{"F1.1.T1 pi/x", "F1.1.T2 pi/x"},
			problems: []string{
				"e2e.closer_missing [] phase 1 has no closing task, so every task of phase 1 runs the full E2E suite (verify.e2e)",
				"e2e.closer_missing [] package F1.1 has no closing task, so every task of phase 1 runs the full E2E suite (verify.e2e)",
			},
			exit: 1,
		},
		{
			name:  "a pi closer",
			cfg:   smokeOn,
			tasks: []string{"F1.1.T1 pi/x"},
			problems: []string{
				"e2e.closer_route [F1.1.T1] closes package F1.1 and phase 1, and a closing task takes a claude or codex route: pi/x uses pi",
			},
			exit: 2,
		},
		{
			name:  "a small closer",
			cfg:   smokeOn,
			tasks: []string{"F1.1.T1 claude/haiku", "F1.2.T1 claude/sonnet F1.1.T1"},
			problems: []string{
				"e2e.closer_route [F1.1.T1] closes package F1.1, and a closing task takes no small route: claude/haiku has task_size: small",
			},
			exit: 2,
		},
		{
			name:  "an opus closer is advice",
			cfg:   smokeOn,
			tasks: []string{"F1.1.T1 claude/opus"},
			advice: []string{
				"e2e.closer_model [F1.1.T1] closes package F1.1 and phase 1 on claude-opus-5; Claude Sonnet is the usual model for a closing task",
			},
		},
		{
			name:  "ids of another form",
			cfg:   smokeOn,
			tasks: []string{"F0.T1 pi/x", "gh-7 claude/haiku"},
		},
		{
			name:  "without e2e_smoke",
			cfg:   "verify:\n  e2e: [\"npx playwright test\"]\n  ocr_provider: mine\n",
			tasks: []string{"F1.1.T1 pi/x", "F1.1.T2 claude/haiku"},
		},
		{
			name:  "a blank e2e_smoke is not set",
			cfg:   "verify:\n  e2e_smoke: [\"\"]\n",
			tasks: []string{"F1.1.T1 pi/x", "F1.1.T2 pi/x"},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			problems, advice, exit := e2eFindings(t, closesProject(t, c.cfg, c.tasks...))
			if !slices.Equal(problems, c.problems) {
				t.Errorf("problems:\n got %q\nwant %q", problems, c.problems)
			}
			if !slices.Equal(advice, c.advice) {
				t.Errorf("advice:\n got %q\nwant %q", advice, c.advice)
			}
			if exit != c.exit {
				t.Errorf("exit %d, want %d", exit, c.exit)
			}
		})
	}
}

// The sample project sets none of the new keys and validates as before them:
// its five spec warnings and nothing else. Its ids are not F<n>.<pkg>.T<n>, so
// turning E2E by moment on adds nothing either.
func TestValidateSampleProjectSaysNothingNew(t *testing.T) {
	root := filepath.Join(t.TempDir(), "proj")
	if err := os.CopyFS(root, os.DirFS(filepath.Join("..", "..", "testdata", "parity-project"))); err != nil {
		t.Fatal(err)
	}
	args := []string{"validate", "--json", "--project-root", root, "--project-id", "parity-project"}
	check := func() {
		t.Helper()
		problems, advice, exit := e2eFindings(t, args)
		if len(problems) != 5 || len(advice) != 0 || exit != 1 {
			t.Fatalf("exit %d, problems %q, advice %q", exit, problems, advice)
		}
		for _, p := range problems {
			if !strings.HasPrefix(p, "spec.missing ") {
				t.Errorf("a finding that is not the sample's own: %s", p)
			}
		}
	}
	check()
	path := filepath.Join(root, ".orchestrator", "config.yaml")
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(raw), "\nverify:") {
		t.Fatal("the sample now has a verify block: merge e2e_smoke into it")
	}
	if err := os.WriteFile(path, append(raw, []byte("\n"+smokeOn)...), 0o600); err != nil {
		t.Fatal(err)
	}
	check()
}

// Turning e2e_smoke on half way through says nothing about finished packages,
// by the status in tasks.json or, as the run leaves it, in the database.
func TestValidateClosersSkipsFinishedWork(t *testing.T) {
	args := closesProject(t, smokeOn, "F1.1.T1 pi/x", "F1.1.T2 pi/x", "F1.2.T1 claude/sonnet")
	if problems, _, _ := e2eFindings(t, args); len(problems) != 2 {
		t.Fatalf("before: %q, want the phase and package F1.1", problems)
	}
	project := args[2:]
	for _, id := range []string{"F1.1.T1", "F1.1.T2"} {
		for _, status := range []string{"in-progress", "done"} {
			if out, err := runOrch(t, "", append([]string{"task-status", id, status}, project...)...); err != nil {
				t.Fatalf("task-status %s %s: %v\n%s", id, status, err, out)
			}
		}
	}
	if problems, advice, exit := e2eFindings(t, args); len(problems)+len(advice) != 0 || exit != 0 {
		t.Errorf("finished: exit %d, problems %q, advice %q", exit, problems, advice)
	}
}
