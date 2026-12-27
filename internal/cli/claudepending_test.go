package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/grants"
)

// A rule in the settings that nobody here approved is shown first and asked
// about: approve, remove, or leave it unused; flags only list it.
func TestClaudePermissionsAsksAboutUnapprovedRules(t *testing.T) {
	outsideAnAgent(t)
	dir := filepath.Join(t.TempDir(), "proj")
	if out, err := runOrch(t, "", "init", dir, "--no-permissions"); err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	cmd := []string{"claude-permissions", "--project-root", dir}
	if out, err := runOrch(t, "", append(cmd, "--yes")...); err != nil {
		t.Fatalf("--yes: %v\n%s", err, out)
	}
	settings := filepath.Join(dir, ".claude", "settings.json")
	add := func(rules ...string) {
		t.Helper()
		b, err := os.ReadFile(settings) // #nosec G304 -- under t.TempDir()
		if err != nil {
			t.Fatal(err)
		}
		next := strings.Replace(string(b), `"allow": [`, `"allow": ["`+strings.Join(rules, `", "`)+`",`, 1)
		if err := os.WriteFile(settings, []byte(next), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	record, err := grants.Path()
	if err != nil {
		t.Fatal(err)
	}
	pending := func() []string {
		t.Helper()
		st, err := grants.Check(record, dir)
		if err != nil {
			t.Fatal(err)
		}
		var out []string
		for _, p := range st.Pending {
			out = append(out, p.Rule)
		}
		return out
	}

	add("Bash(cat:*)", "Bash(rm:*)", "Bash(*)")
	for _, flag := range []string{"--dry-run", "--yes", "--recommended"} {
		out, err := runOrch(t, "", append(cmd, flag)...)
		if err != nil || !strings.Contains(out, "nobody here approved") || !strings.Contains(out, "Bash(rm:*)") {
			t.Fatalf("%s: %v\n%s", flag, err, out)
		}
		if got := pending(); len(got) != 3 {
			t.Fatalf("%s decided a rule: %q", flag, got)
		}
	}

	// Enter leaves them; then cat is approved, rm removed and * removed.
	if out, err := runOrch(t, "", cmd...); err != nil || len(pending()) != 3 {
		t.Fatalf("answered nothing: %v, pending %q\n%s", err, pending(), out)
	}
	if err := exec.Command("git", "-C", dir, "init", "-q").Run(); err != nil { // #nosec G204 -- the test's folder
		t.Fatal(err)
	}
	if err := exec.Command("git", "-C", dir, "add", ".claude/settings.json").Run(); err != nil { // #nosec G204 -- the test's folder
		t.Fatal(err)
	}
	out, err := runOrch(t, "y\nn\ny\ny\n"+strings.Repeat("n\n", 20), cmd...)
	if err != nil {
		t.Fatalf("answers: %v\n%s", err, out)
	}
	if !strings.Contains(out, "tracked by git") {
		t.Errorf("no word of the tracked file:\n%s", out)
	}
	if got := pending(); len(got) != 0 {
		t.Errorf("still pending %q:\n%s", got, out)
	}
	st, err := grants.Check(record, dir)
	if err != nil || !slices.Contains(st.Approved, "Bash(cat:*)") || slices.Contains(st.Approved, "Bash(rm:*)") {
		t.Errorf("approved = %q, %v", st.Approved, err)
	}
	b, _ := os.ReadFile(settings) // #nosec G304 -- under t.TempDir()
	if strings.Contains(string(b), "Bash(rm:*)") || strings.Contains(string(b), "Bash(*)") {
		t.Errorf("not removed: %s", b)
	}
}
