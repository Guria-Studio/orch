package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/doctor"
	"github.com/Guria-Studio/orch/internal/scaffold"
)

// fakeCLIs puts executables with these names alone on PATH.
func fakeCLIs(t *testing.T, names ...string) {
	t.Helper()
	dir := t.TempDir()
	for _, n := range names {
		if err := os.WriteFile(filepath.Join(dir, n), []byte("#!/bin/sh\n"), 0o700); err != nil { // #nosec G306 -- a fake executable
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir)
}

// tempAgySettings points agySettingsPath at a file of the test's own.
func tempAgySettings(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "settings.json")
	saved := agySettingsPath
	agySettingsPath = func() string { return path }
	t.Cleanup(func() { agySettingsPath = saved })
	return path
}

// #400: batch init grants orch's rules to the CLIs the project routes to,
// and prints where. agy is on PATH too, but every tier went to claude: agy's
// settings are not touched.
func TestInitBatchGrantsThePermissionsOfTheRoutedCLIs(t *testing.T) {
	agy := tempAgySettings(t)
	fakeCLIs(t, "claude", "agy")
	dir := filepath.Join(t.TempDir(), "proj")
	out, err := runOrch(t, "", "init", dir)
	if err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	if m := doctor.UnwrittenOrchRules(dir); len(m) != 0 {
		t.Errorf("claude still lacks %v:\n%s", m, out)
	}
	if !strings.Contains(out, filepath.Join(dir, ".claude", "settings.json")) || strings.Contains(out, "Add them?") {
		t.Errorf("want the path written and no question:\n%s", out)
	}
	if fileExists(agy) {
		t.Errorf("agy is not routed, yet its settings were written:\n%s", out)
	}
}

// agy keeps its rules in the user's home: written by default too, with the
// exact path and rules printed.
func TestInitBatchGrantsAgyWhenRouted(t *testing.T) {
	agy := tempAgySettings(t)
	fakeCLIs(t, "agy")
	dir := filepath.Join(t.TempDir(), "proj")
	out, err := runOrch(t, "", "init", dir)
	if err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	if m := doctor.MissingAgyRules(agy, doctor.AgyToolRules); len(m) != 0 {
		t.Errorf("agy still lacks %v:\n%s", m, out)
	}
	if !strings.Contains(out, agy) || !strings.Contains(out, "command(scripts/task-finish.sh)") {
		t.Errorf("want the path and the rules printed:\n%s", out)
	}
}

// --no-permissions writes nothing and names the command that adds them.
func TestInitNoPermissions(t *testing.T) {
	agy := tempAgySettings(t)
	fakeCLIs(t, "agy")
	dir := filepath.Join(t.TempDir(), "proj")
	out, err := runOrch(t, "", "init", dir, "--no-permissions")
	if err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	if fileExists(agy) || fileExists(filepath.Join(dir, ".claude", "settings.json")) {
		t.Errorf("--no-permissions wrote settings:\n%s", out)
	}
	if !strings.Contains(out, doctor.AgyPermissionsCommand) {
		t.Errorf("want the command named:\n%s", out)
	}
}

// #400's run-time guard: before the first dispatch, `orch run` names a used
// CLI whose rules are missing, and the command that adds them.
func TestWarnMissingPermissions(t *testing.T) {
	tempAgySettings(t)
	fakeCLIs(t, "claude")
	var out strings.Builder
	warnMissingPermissions(&out, t.TempDir(), []string{"claude"})
	if !strings.Contains(out.String(), doctor.ClaudePermissionsCommand) {
		t.Errorf("out = %q, want the command named", out.String())
	}
}

// #618: `orch run` names the toolchain rules a claude agent lacks, and says
// nothing once they are allowed or no task routes to claude.
func TestWarnMissingToolchain(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	// Approving reads the repository's origin with git.
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("no git")
	}
	fakeCLIs(t, "claude")
	t.Setenv("PATH", os.Getenv("PATH")+string(os.PathListSeparator)+filepath.Dir(git))
	root := t.TempDir()
	cfg := config.Config{Verify: config.Verify{Commands: []string{"pnpm build"}}}

	var out strings.Builder
	warnMissingToolchain(&out, root, cfg, []string{"codex"})
	if out.Len() != 0 {
		t.Errorf("no claude route: out = %q, want nothing", out.String())
	}
	warnMissingToolchain(&out, root, cfg, []string{"claude"})
	if !strings.Contains(out.String(), "Bash(pnpm build)") || !strings.Contains(out.String(), doctor.ClaudePermissionsCommand) {
		t.Errorf("out = %q, want the rule and the command named", out.String())
	}
	if _, err := scaffold.GrantClaudeRules(root, []string{"Bash(pnpm:*)"}, "cli"); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if warnMissingToolchain(&out, root, cfg, []string{"claude"}); out.Len() != 0 {
		t.Errorf("rule allowed: out = %q, want nothing", out.String())
	}
	if err := os.WriteFile(filepath.Join(root, ".claude", "settings.json"),
		[]byte(`{"permissions":{"allow":["Bash(*)"],"deny":["Bash(pnpm:*)"]}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if warnMissingToolchain(&out, root, cfg, []string{"claude"}); !strings.Contains(out.String(), "refused `pnpm build` (deny Bash(pnpm:*))") {
		t.Errorf("rule denied: out = %q, want the command and the deny rule", out.String())
	}
}

// #624: `orch run` says before the first dispatch that a task's work would
// merge unreviewed, and nothing when every task has a reviewer.
func TestWarnReviewer(t *testing.T) {
	cfg := config.Config{Verify: config.Verify{Enabled: true, Review: true, Reviewer: "codex"}}

	fakeCLIs(t, "claude")
	var out strings.Builder
	warnReviewer(&out, cfg, []string{"claude"})
	if !strings.Contains(out.String(), "verify.reviewer is codex") || !strings.HasPrefix(out.String(), "note: ") {
		t.Errorf("out = %q, want a note naming the missing reviewer", out.String())
	}

	fakeCLIs(t, "claude", "codex")
	out.Reset()
	if warnReviewer(&out, cfg, []string{"claude"}); out.Len() != 0 {
		t.Errorf("out = %q, want nothing when codex reviews", out.String())
	}
}

// #1062: the note does not say `orch claude-permissions` adds a rule it never
// writes.
func TestWarnMissingToolchainManual(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	fakeCLIs(t, "claude")
	var out strings.Builder
	cfg := config.Config{Verify: config.Verify{Commands: []string{"pnpm build", "npx playwright test", "bash x.sh"}}}
	warnMissingToolchain(&out, t.TempDir(), cfg, []string{"claude"})
	want := "note: claude agents cannot run the project's checks: Bash(pnpm build) not allowed; `orch claude-permissions` adds them.\n" +
		"note: claude agents are not allowed to run `npx playwright test`, `bash x.sh`, and orch adds no rule for it (add it to .claude/settings.json and approve it, or change the check).\n"
	if out.String() != want {
		t.Errorf("out = %q, want %q", out.String(), want)
	}
}
