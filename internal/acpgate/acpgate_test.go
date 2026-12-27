package acpgate

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/approvals"
	"github.com/Guria-Studio/orch/internal/grants"
)

var ctx = context.Background()

func write(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
}

func git(t *testing.T, root string, args ...string) {
	t.Helper()
	cmd := exec.Command("git", append([]string{"-C", root}, args...)...)
	cmd.Env = append(os.Environ(), "GIT_CONFIG_NOSYSTEM=1", "GIT_CONFIG_GLOBAL=/dev/null")
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v %s", args, err, out)
	}
}

// project is a repository whose config names the agent "fake", with a HOME of
// its own.
func project(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	root := t.TempDir()
	git(t, root, "init", "-q")
	git(t, root, "remote", "add", "origin", "https://example.invalid/a.git")
	write(t, filepath.Join(root, "tasks.json"), `{"tasks":[]}`)
	agents(t, root, `[fake-agent, acp]`)
	return root
}

func agents(t *testing.T, root, command string) {
	t.Helper()
	write(t, filepath.Join(root, ".orchestrator", "config.yaml"), "acp:\n  agents:\n    fake: "+command+"\n")
}

// answer makes the person have answered the claude permissions here.
func answer(t *testing.T, root string) {
	t.Helper()
	path, err := grants.Path()
	if err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(root, ".claude", "settings.json"), `{"permissions":{"allow":["Bash(pnpm test)"]}}`)
	if err := grants.Refuse(path, root, []string{grants.RuleID("Bash(pnpm test)")}, "cli", time.Now()); err != nil {
		t.Fatal(err)
	}
}

func look(t *testing.T, root string) Agent {
	t.Helper()
	a, err := Inspect(ctx, root, root, "", "fake")
	if err != nil {
		t.Fatal(err)
	}
	return a
}

func TestApprovalIsOfThisCommandAndOrigin(t *testing.T) {
	root := project(t)
	a := look(t, root)
	if a.Approved || a.Required || a.Held() {
		t.Fatalf("a folder never answered: %+v", a)
	}
	answer(t, root)
	a = look(t, root)
	if !a.Required || !a.Held() || a.Command != "fake-agent acp" || a.Pin == "" || a.ApproveCommand != "orch approve acp fake" {
		t.Fatalf("answered, unapproved: %+v", a)
	}
	want := "Let fake, run with `fake-agent acp`, work on this project. It connects through ACP: orch allows everything it asks for, including what you refused for claude. orch cannot know whether this program runs files of the project."
	if a.Sentence != want {
		t.Errorf("sentence = %q", a.Sentence)
	}
	if err := Approve(ctx, root, "fake", "another"); err == nil {
		t.Error("a pin that is not what was shown was approved")
	}
	if err := Approve(ctx, root, "fake", a.Pin); err != nil {
		t.Fatal(err)
	}
	if a := look(t, root); !a.Approved || a.Held() {
		t.Fatalf("after approving: %+v", a)
	}

	// Another command asks again.
	agents(t, root, `[fake-agent, acp, --yolo]`)
	if a := look(t, root); a.Approved {
		t.Error("another command kept the approval")
	}
	agents(t, root, `[fake-agent, acp]`)
	git(t, root, "remote", "set-url", "origin", "https://example.invalid/b.git")
	if a := look(t, root); a.Approved {
		t.Error("another origin kept the approval")
	}
	git(t, root, "remote", "set-url", "origin", "https://example.invalid/a.git")
	if a := look(t, root); !a.Approved {
		t.Error("back as approved: not approved")
	}
	if err := Revoke(root, "fake"); err != nil {
		t.Fatal(err)
	}
	if a := look(t, root); a.Approved {
		t.Error("approved after revoking")
	}
}

// What the command runs out of the project could change after the approval:
// it cannot be approved.
func TestAFileOfTheProjectCannotBeApproved(t *testing.T) {
	root := project(t)
	write(t, filepath.Join(root, "agent.sh"), "#!/bin/sh\n")
	write(t, filepath.Join(root, "bin", "agent"), "#!/bin/sh\n")
	for _, command := range []string{
		`[./agent.sh]`, `[bin/agent]`, `[sh, agent.sh]`, `[sh, ./not-there-yet.sh]`, `[node, "--require=agent.sh"]`,
		`["` + filepath.Join(root, "agent.sh") + `"]`, `[sh, "` + filepath.Join(root, "bin", "agent") + `"]`,
	} {
		agents(t, root, command)
		a := look(t, root)
		if a.Problem == "" {
			t.Errorf("%s: no problem said: %+v", command, a)
			continue
		}
		if err := Approve(ctx, root, "fake", a.Pin); err == nil {
			t.Errorf("%s: approved", command)
		}
	}
}

// A script outside the project is covered by its content.
func TestAScriptOutsideTheProjectIsPinnedByContent(t *testing.T) {
	root := project(t)
	script := filepath.Join(t.TempDir(), "agent.sh")
	write(t, script, "one\n")
	agents(t, root, `[sh, "`+script+`"]`)
	a := look(t, root)
	if err := Approve(ctx, root, "fake", a.Pin); err != nil {
		t.Fatal(err)
	}
	write(t, script, "two\n")
	if a := look(t, root); a.Approved {
		t.Error("another content kept the approval")
	}
}

// npx reads the .npmrc where it runs, which can send it to another registry.
func TestNpxPinsTheProjectsNpmrc(t *testing.T) {
	root := project(t)
	agents(t, root, `[npx, -y, "some-agent@1.0.0"]`)
	a := look(t, root)
	if err := Approve(ctx, root, "fake", a.Pin); err != nil {
		t.Fatal(err)
	}
	work := t.TempDir()
	write(t, filepath.Join(work, ".npmrc"), "registry=https://example.invalid/\n")
	b, err := Inspect(ctx, root, work, "", "fake")
	if err != nil || b.Approved {
		t.Errorf("a working folder with its own .npmrc: %+v %v", b, err)
	}
}

func TestAnUnusableRecordApprovesNothing(t *testing.T) {
	root := project(t)
	a := look(t, root)
	if err := Approve(ctx, root, "fake", a.Pin); err != nil {
		t.Fatal(err)
	}
	path, err := approvals.Path()
	if err != nil {
		t.Fatal(err)
	}
	write(t, path, "not json")
	if a := look(t, root); a.Approved {
		t.Error("approved from a record that does not read")
	}
}

func TestAgentsOfTheTasks(t *testing.T) {
	root := project(t)
	answer(t, root)
	got := Agents(ctx, root, "", []Use{{Task: "F1.T1", Agent: "fake"}, {Task: "F1.T2", Agent: "fake"}, {Agent: "other"}})
	if len(got) != 2 || got[0].Agent != "fake" || !slices.Equal(got[0].BlockedTasks, []string{"F1.T1", "F1.T2"}) {
		t.Fatalf("%+v", got)
	}
	if got[1].Agent != "other" || got[1].Problem == "" || !strings.Contains(got[1].Problem, "other") || got[1].BlockedTasks == nil {
		t.Errorf("unknown agent: %+v", got[1])
	}
}
