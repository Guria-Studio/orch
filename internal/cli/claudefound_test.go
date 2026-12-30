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

// foundProject has its own lines for two programs that read what files hold,
// approved by nobody here, and refused is what a past attempt was refused.
func foundProject(t *testing.T, refused ...string) string {
	t.Helper()
	outsideAnAgent(t)
	dir := bareProject(t)
	if err := os.MkdirAll(filepath.Join(dir, ".claude"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".claude", "settings.local.json"),
		[]byte(`{"permissions":{"allow":["Bash(cat:*)","Bash(git diff:*)"]}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if len(refused) == 0 {
		return dir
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
		TS: "2026-01-01T00:00:00Z", Extra: map[string]any{"permission_denials": refused}})
	if cerr := p.Close(); err != nil || cerr != nil {
		t.Fatal(err, cerr)
	}
	return dir
}

func deniedRules(t *testing.T, dir string) []string {
	t.Helper()
	record, err := grants.Path()
	if err != nil {
		t.Fatal(err)
	}
	st, err := grants.Check(record, dir, false)
	if err != nil {
		t.Fatal(err)
	}
	return st.Deny
}

// The flags keep a project's own lines for reading programs, and say what they
// let the agents do.
func TestTheFlagsKeepAProjectsOwnReadingLines(t *testing.T) {
	for _, flag := range []string{"--yes", "--recommended"} {
		dir := foundProject(t)
		out, err := runOrch(t, "", "claude-permissions", "--project-root", dir, flag)
		if err != nil {
			t.Fatalf("%s: %v\n%s", flag, err, out)
		}
		for _, rule := range []string{"Bash(cat:*)", "Bash(git diff:*)"} {
			if got := deniedRules(t, dir); slices.Contains(got, rule) || !slices.Contains(approvedRules(t, dir), rule) {
				t.Errorf("%s: %s not kept, deny %q\n%s", flag, rule, got, out)
			}
		}
		if !strings.Contains(out, "it also lets the agents read files outside this project") {
			t.Errorf("%s: the note is not printed\n%s", flag, out)
		}
	}
}

// Enter on the lines a project already has: it answers no, as it does for any
// line, so they are left and denied.
func TestEnterOnAProjectsOwnLinesLeavesThem(t *testing.T) {
	dir := foundProject(t)
	out, err := runOrch(t, strings.Repeat("\n", 40), "claude-permissions", "--project-root", dir)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if got := deniedRules(t, dir); !slices.Contains(got, "Bash(cat:*)") || !slices.Contains(got, "Bash(git diff:*)") {
		t.Errorf("deny = %q\n%s", got, out)
	}
	if !strings.Contains(out, "Approve the 2 recommended ones? [y/N]") {
		t.Errorf("not offered as recommended\n%s", out)
	}
}

// Behind them a command that names a secrets file: left to the person.
func TestTheFlagsLeaveAReadingLineThatReachedSecrets(t *testing.T) {
	dir := foundProject(t, "Bash(cat .env)")
	out, err := runOrch(t, "", "claude-permissions", "--project-root", dir, "--yes")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if slices.Contains(approvedRules(t, dir), "Bash(cat:*)") || !slices.Contains(approvedRules(t, dir), "Bash(git diff:*)") {
		t.Errorf("approved = %q\n%s", approvedRules(t, dir), out)
	}
}
