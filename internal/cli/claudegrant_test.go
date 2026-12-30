package cli

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/grants"
	"github.com/Guria-Studio/orch/internal/project"
	"github.com/Guria-Studio/orch/internal/state"
)

// outsideAnAgent is a test run that no orch task started, with no claude
// settings of this machine's.
func outsideAnAgent(t *testing.T) {
	t.Helper()
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	for _, name := range []string{"ORCH_TASK_ID", "ORCH_HOOK_EVENT", inRunEnv} {
		t.Setenv(name, "")
		if err := os.Unsetenv(name); err != nil {
			t.Fatal(err)
		}
	}
}

// approvedRules are the rules of dir an agent gets in the project's folder:
// those the person's record approves, and orch's own.
func approvedRules(t *testing.T, dir string) []string {
	t.Helper()
	record, err := grants.Path()
	if err != nil {
		t.Fatal(err)
	}
	st, err := grants.Check(record, dir, false)
	if err != nil {
		t.Fatal(err)
	}
	return slices.Concat(st.Approved, st.Own)
}

func bareProject(t *testing.T) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "proj")
	if out, err := runOrch(t, "", "init", dir, "--no-permissions"); err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	return dir
}

// --recommended adds the recommended groups and nothing else, without asking.
func TestClaudePermissionsRecommended(t *testing.T) {
	outsideAnAgent(t)
	dir := bareProject(t)
	out, err := runOrch(t, "", "claude-permissions", "--project-root", dir, "--recommended")
	if err != nil || strings.Contains(out, "[Y/n]") || strings.Contains(out, "[y/N]") {
		t.Fatalf("err=%v\n%s", err, out)
	}
	got := strings.Join(approvedRules(t, dir), " ")
	for _, want := range []string{"mcp__orch", "Bash(ls:*)"} {
		if !strings.Contains(got, want) {
			t.Errorf("not granted: %s in %q", want, got)
		}
	}
	for _, not := range []string{"WebFetch", "Bash(rm:*)"} {
		if strings.Contains(got, not) {
			t.Errorf("granted %s: %q", not, got)
		}
		if !strings.Contains(out, not) {
			t.Errorf("%s is not named as left out:\n%s", not, out)
		}
	}
}

// Each group is asked on its own; Enter takes only a recommended one.
func TestClaudePermissionsAsksPerGroup(t *testing.T) {
	outsideAnAgent(t)
	dir := bareProject(t)
	out, err := runOrch(t, strings.Repeat("\n", 10), "claude-permissions", "--project-root", dir)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	got := strings.Join(approvedRules(t, dir), " ")
	if !strings.Contains(got, "Bash(ls:*)") || strings.Contains(got, "Bash(rm:*)") || strings.Contains(got, "WebFetch") {
		t.Errorf("granted %q\n%s", got, out)
	}
	for _, want := range []string{"Delete files", "Read web pages", "Warning:"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
}

// --yes keeps adding what it added before, and no more.
func TestClaudePermissionsYesDoesNotWiden(t *testing.T) {
	outsideAnAgent(t)
	dir := bareProject(t)
	out, err := runOrch(t, "", "claude-permissions", "--project-root", dir, "--yes")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if got := strings.Join(approvedRules(t, dir), " "); !strings.Contains(got, "mcp__orch") || strings.Contains(got, "Bash(cat:*)") {
		t.Errorf("granted %q", got)
	}
}

// What past attempts were refused joins the proposal.
func TestClaudePermissionsShowsPastDenials(t *testing.T) {
	outsideAnAgent(t)
	dir := bareProject(t)
	paths, err := config.ResolvePaths(dir, "", "")
	if err != nil {
		t.Fatal(err)
	}
	p, err := project.Open(context.Background(), paths)
	if err != nil {
		t.Fatal(err)
	}
	err = p.Backend.AppendEvent(context.Background(), "r1", state.Event{EventType: "fail", TaskID: "T-1", Backend: "claude",
		TS: "2026-01-01T00:00:00Z", Extra: map[string]any{"permission_denials": []string{"Bash(ffmpeg -i a)"}}})
	if cerr := p.Close(); err != nil || cerr != nil {
		t.Fatal(err, cerr)
	}
	out, err := runOrch(t, "", "claude-permissions", "--project-root", dir, "--dry-run")
	if err != nil || !strings.Contains(out, "Bash(ffmpeg:*)") || !strings.Contains(out, "asked 1 time") {
		t.Fatalf("err=%v\n%s", err, out)
	}
}

// Only a person grants: inside what orch started, the command writes nothing.
func TestClaudePermissionsRefusesAnAgent(t *testing.T) {
	for _, mark := range []string{"ORCH_TASK_ID", "ORCH_HOOK_EVENT", inRunEnv} {
		t.Run(mark, func(t *testing.T) {
			outsideAnAgent(t)
			dir := bareProject(t)
			t.Setenv(mark, "x")
			for _, flag := range []string{"--yes", "--recommended"} {
				out, err := runOrch(t, "y\n", "claude-permissions", "--project-root", dir, flag)
				if err == nil || !strings.Contains(err.Error(), "only a person") {
					t.Errorf("%s: err = %v\n%s", flag, err, out)
				}
			}
			if _, err := os.Stat(filepath.Join(dir, ".claude", "settings.json")); !os.IsNotExist(err) {
				t.Errorf("settings written: %v", err)
			}
			if out, err := runOrch(t, "", "claude-permissions", "--project-root", dir, "--dry-run"); err != nil {
				t.Errorf("--dry-run: %v\n%s", err, out)
			}
		})
	}
}

// A rule from a refused command that names a file which may hold secrets is
// added by no flag and by no Enter, missing or already in the project's file.
func TestClaudePermissionsLeavesRulesFromSecretCommands(t *testing.T) {
	for _, written := range []bool{false, true} {
		for _, flag := range []string{"--recommended", "--yes", ""} {
			outsideAnAgent(t)
			dir := bareProject(t)
			if written {
				if err := os.MkdirAll(filepath.Join(dir, ".claude"), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(dir, ".claude", "settings.json"), []byte(`{"permissions":{"allow":["Bash(cat:*)"]}}`), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			paths, err := config.ResolvePaths(dir, "", "")
			if err != nil {
				t.Fatal(err)
			}
			p, err := project.Open(context.Background(), paths)
			if err != nil {
				t.Fatal(err)
			}
			err = p.Backend.AppendEvent(context.Background(), "r1", state.Event{EventType: "fail", TaskID: "T-1", Backend: "claude",
				TS: "2026-01-01T00:00:00Z", Extra: map[string]any{"permission_denials": []string{"Bash(cat .env)"}}})
			if cerr := p.Close(); err != nil || cerr != nil {
				t.Fatal(err, cerr)
			}
			args := []string{"claude-permissions", "--project-root", dir}
			if flag != "" {
				args = append(args, flag)
			}
			out, err := runOrch(t, strings.Repeat("\n", 20), args...)
			if err != nil {
				t.Fatalf("%s: %v\n%s", flag, err, out)
			}
			if got := strings.Join(approvedRules(t, dir), " "); strings.Contains(got, "Bash(cat:*)") {
				t.Errorf("%q written=%v: granted %q\n%s", flag, written, got, out)
			}
			if !strings.Contains(out, "refused: Bash(cat .env)") {
				t.Errorf("%q written=%v: the command is not shown\n%s", flag, written, out)
			}
		}
	}
}

// A rule for a program that reads what files hold is added by no flag and by
// no Enter, and the terminal says why.
func TestClaudePermissionsLeavesContentReadingRules(t *testing.T) {
	for _, flag := range []string{"--recommended", "--yes", ""} {
		outsideAnAgent(t)
		dir := bareProject(t)
		paths, err := config.ResolvePaths(dir, "", "")
		if err != nil {
			t.Fatal(err)
		}
		p, err := project.Open(context.Background(), paths)
		if err != nil {
			t.Fatal(err)
		}
		err = p.Backend.AppendEvent(context.Background(), "r1", state.Event{EventType: "fail", TaskID: "T-1", Backend: "claude",
			TS: "2026-01-01T00:00:00Z", Extra: map[string]any{"permission_denials": []string{"Bash(cat notes.txt)"}}})
		if cerr := p.Close(); err != nil || cerr != nil {
			t.Fatal(err, cerr)
		}
		args := []string{"claude-permissions", "--project-root", dir}
		if flag != "" {
			args = append(args, flag)
		}
		out, err := runOrch(t, strings.Repeat("\n", 20), args...)
		if err != nil {
			t.Fatalf("%q: %v\n%s", flag, err, out)
		}
		if got := strings.Join(approvedRules(t, dir), " "); strings.Contains(got, "Bash(cat:*)") {
			t.Errorf("%q: granted %q\n%s", flag, got, out)
		}
		if !strings.Contains(out, "it also lets the agents read files outside this project") {
			t.Errorf("%q: the reason is not said\n%s", flag, out)
		}
	}
}
