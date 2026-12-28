package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/doctor"
	"github.com/Guria-Studio/orch/internal/grants"
)

// A rule that is orch's by name only, because the script it runs is not the
// one orch writes, and one the person took back, are not recommended: no path
// that answers for the person takes them.
func TestAutomaticPathsTakeOnlyRecommended(t *testing.T) {
	const finish, block = "Bash(scripts/task-finish.sh:*)", "Bash(scripts/task-block.sh:*)"
	for name, run := range map[string]func(t *testing.T, dir string) (string, error){
		"--yes": func(t *testing.T, dir string) (string, error) {
			return runOrch(t, "", "claude-permissions", "--project-root", dir, "--yes")
		},
		"--recommended": func(t *testing.T, dir string) (string, error) {
			return runOrch(t, "", "claude-permissions", "--project-root", dir, "--recommended")
		},
		"enter at every question": func(t *testing.T, dir string) (string, error) {
			return runOrch(t, strings.Repeat("\n", 60), "claude-permissions", "--project-root", dir)
		},
		"init, asked": func(t *testing.T, dir string) (string, error) {
			var out strings.Builder
			yes := func(string) (bool, error) { return true, nil }
			return "", grantPermissions(yes, false, &out, dir, []string{"claude"}, false)
		},
		"start --yes": func(t *testing.T, dir string) (string, error) {
			var out strings.Builder
			return "", grantPermissions(nil, true, &out, dir, []string{"claude"}, false)
		},
	} {
		t.Run(name, func(t *testing.T) {
			outsideAnAgent(t)
			git, err := exec.LookPath("git")
			if err != nil {
				t.Fatal(err)
			}
			fakeCLIs(t, "claude")
			// The person's record names the folder's origin, which git says.
			t.Setenv("PATH", os.Getenv("PATH")+string(os.PathListSeparator)+filepath.Dir(git))
			dir := bareProject(t)
			if err := os.WriteFile(filepath.Join(dir, "scripts", "task-finish.sh"), []byte("#!/bin/sh\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			record, err := grants.Path()
			if err != nil {
				t.Fatal(err)
			}
			if err := grants.Refuse(record, dir, []string{block}, "cli", time.Now()); err != nil {
				t.Fatal(err)
			}
			if out, err := run(t, dir); err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			got := approvedRules(t, dir)
			settings, _ := os.ReadFile(filepath.Join(dir, ".claude", "settings.json")) // #nosec G304 -- under t.TempDir()
			for _, rule := range []string{finish, block, "WebFetch"} {
				if slices.Contains(got, rule) || strings.Contains(string(settings), rule) {
					t.Errorf("%s was taken: approved %q, settings %s", rule, got, settings)
				}
			}
		})
	}
}

// "Approve them all" approves what is recommended and nothing the person has
// to decide.
func TestApproveAllLeavesWhatToDecide(t *testing.T) {
	outsideAnAgent(t)
	dir := bareProject(t)
	if err := os.MkdirAll(filepath.Join(dir, ".claude"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".claude", "settings.local.json"),
		[]byte(`{"permissions":{"allow":["Bash(cat:*)","WebFetch","Edit(src/**)"]}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := runOrch(t, "y\n"+strings.Repeat("\n", 60), "claude-permissions", "--project-root", dir)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if got := approvedRules(t, dir); !slices.Contains(got, "Bash(cat:*)") || slices.Contains(got, "WebFetch") || slices.Contains(got, "Edit(src/**)") {
		t.Errorf("approved = %q\n%s", got, out)
	}
}

// --yes and --recommended approve what is recommended of what the project
// already has, and nothing else of it.
func TestYesAndRecommendedApproveWhatIsAlreadyThere(t *testing.T) {
	for _, flag := range []string{"--yes", "--recommended"} {
		t.Run(flag, func(t *testing.T) {
			outsideAnAgent(t)
			dir := bareProject(t)
			if err := os.MkdirAll(filepath.Join(dir, ".claude"), 0o750); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(filepath.Join(dir, ".claude", "settings.local.json"),
				[]byte(`{"permissions":{"allow":["Bash(ls:*)","Bash(cat:*)","WebFetch","Bash(curl:*)"]}}`), 0o600); err != nil {
				t.Fatal(err)
			}
			out, err := runOrch(t, "", "claude-permissions", "--project-root", dir, flag)
			if err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			got := approvedRules(t, dir)
			if !slices.Contains(got, "Bash(ls:*)") || slices.Contains(got, "Bash(cat:*)") || slices.Contains(got, "WebFetch") || slices.Contains(got, "Bash(curl:*)") {
				t.Errorf("approved = %q\n%s", got, out)
			}
		})
	}
}

// A project with an acp route is told its agents do not use these permissions.
func TestClaudePermissionsSaysACPDoesNotUseThem(t *testing.T) {
	outsideAnAgent(t)
	dir := bareProject(t)
	cmd := []string{"claude-permissions", "--project-root", dir, "--dry-run"}
	out, err := runOrch(t, "", cmd...)
	if err != nil || strings.Contains(out, doctor.ACPPermissionsNote) {
		t.Fatalf("no acp route: %v\n%s", err, out)
	}
	tasks := `{"meta":{"default_cheap_model":"acp/demo"},"phases":[],"tasks":[]}`
	if err := os.WriteFile(filepath.Join(dir, "tasks.json"), []byte(tasks), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err = runOrch(t, "", cmd...); err != nil || !strings.Contains(out, doctor.ACPPermissionsNote) {
		t.Errorf("acp route: %v\n%s", err, out)
	}
}

// `orch run` says once that an acp route's tasks do not use the permissions.
func TestRunWarnsThatACPDoesNotUseThem(t *testing.T) {
	var out strings.Builder
	warnACPPermissions(&out, []string{"claude"})
	if out.Len() != 0 {
		t.Errorf("no acp route: %q", out.String())
	}
	warnACPPermissions(&out, []string{"acp", "claude"})
	if got := out.String(); strings.Count(got, doctor.ACPPermissionsNote) != 1 {
		t.Errorf("out = %q", got)
	}
}

// A project's own line for a program that reads what files hold, approved by no
// flag, is then denied to dispatches as any line nobody approved is.
func TestAContentReadingLineTheFlagsLeaveIsDenied(t *testing.T) {
	outsideAnAgent(t)
	dir := bareProject(t)
	if err := os.MkdirAll(filepath.Join(dir, ".claude"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, ".claude", "settings.local.json"),
		[]byte(`{"permissions":{"allow":["Bash(cat:*)"]}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if out, err := runOrch(t, "", "claude-permissions", "--project-root", dir, "--yes"); err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	record, err := grants.Path()
	if err != nil {
		t.Fatal(err)
	}
	st, err := grants.Check(record, dir, false)
	if err != nil || !slices.Contains(st.Deny, "Bash(cat:*)") {
		t.Errorf("deny = %q, %v", st.Deny, err)
	}
}
