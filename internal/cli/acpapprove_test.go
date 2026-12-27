package cli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/acpgate"
	"github.com/Guria-Studio/orch/internal/approvals"
	"github.com/Guria-Studio/orch/internal/grants"
)

// acpFixture is a project whose agent "fake" leaves a mark when it is started
// and says nothing, with the claude permissions answered when answered.
func acpFixture(t *testing.T, answered bool) (root, mark string) {
	t.Helper()
	dir := t.TempDir()
	mark = filepath.Join(dir, "started")
	script := filepath.Join(dir, "agent.sh")
	if err := os.WriteFile(script, []byte(": > '"+mark+"'\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	root, _ = approveProject(t, "acp:\n  agents:\n    fake: [sh, \""+script+"\"]\n")
	if !answered {
		return root, mark
	}
	if err := os.MkdirAll(filepath.Join(root, ".claude"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".claude", "settings.json"), []byte(`{"permissions":{"allow":["Bash(pnpm test)"]}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	record, err := grants.Path()
	if err != nil {
		t.Fatal(err)
	}
	if err := grants.Refuse(record, root, []string{grants.RuleID("Bash(pnpm test)")}, "cli", time.Now()); err != nil {
		t.Fatal(err)
	}
	return root, mark
}

func TestApproveACP(t *testing.T) {
	root, _ := acpFixture(t, true)
	approved := func() bool {
		t.Helper()
		a, err := acpgate.Inspect(context.Background(), root, root, "", "fake")
		if err != nil {
			t.Fatal(err)
		}
		return a.Approved
	}
	args := []string{"acp", "fake", "--project-root", root}

	atTerminal(t, false)
	if out, err := runApprove(t, "yes\n", args...); err == nil || approved() {
		t.Fatalf("with no terminal: %v %s", err, out)
	}
	atTerminal(t, true)
	t.Setenv("ORCH_TASK_ID", "F1.T1")
	if out, err := runApprove(t, "yes\n", args...); err == nil || approved() {
		t.Fatalf("inside a task: %v %s", err, out)
	}
	if err := os.Unsetenv("ORCH_TASK_ID"); err != nil {
		t.Fatal(err)
	}
	out, err := runApprove(t, "y\n", args...)
	if err == nil || approved() || !strings.Contains(out, "orch allows everything it asks for, including what you refused for claude.") ||
		!strings.Contains(out, "Let fake, run with `sh ") {
		t.Fatalf("y is not yes: %v %s", err, out)
	}
	if out, err = runApprove(t, "yes\n", args...); err != nil || !approved() {
		t.Fatalf("yes: %v %s", err, out)
	}
	if out, err = runApprove(t, "", args...); err != nil || !strings.Contains(out, "Already approved.") {
		t.Fatalf("again: %v %s", err, out)
	}
	if out, err = runApprove(t, "", append(args, "--revoke")...); err != nil || approved() {
		t.Fatalf("revoke: %v %s", err, out)
	}
	if out, err = runApprove(t, "", append(args, "--yes")...); err == nil || approved() {
		t.Fatalf("--yes: %v %s", err, out)
	}
}

// The bridge is what every unattended start of an agent goes through: it
// starts nothing nobody approved where the permissions were answered.
func TestACPRunStartsOnlyWhatWasApproved(t *testing.T) {
	root, mark := acpFixture(t, true)
	run := func() (string, error) {
		return runOrch(t, "do nothing", "acp", "run", "--agent", "fake", "--project-root", root)
	}
	started := func() bool { _, err := os.Stat(mark); return err == nil }

	out, err := run()
	if err == nil || started() || !strings.Contains(err.Error()+out, "orch approve acp fake") {
		t.Fatalf("unapproved: started %v, %v %s", started(), err, out)
	}
	a, err := acpgate.Inspect(context.Background(), root, root, "", "fake")
	if err != nil {
		t.Fatal(err)
	}
	if err := acpgate.Approve(context.Background(), root, "fake", a.Pin); err != nil {
		t.Fatal(err)
	}
	_, _ = run() // the fake agent speaks no ACP
	if !started() {
		t.Error("approved, and not started")
	}
}

func TestACPRunWhereNothingWasAnswered(t *testing.T) {
	root, mark := acpFixture(t, false)
	_, _ = runOrch(t, "do nothing", "acp", "run", "--agent", "fake", "--project-root", root)
	if _, err := os.Stat(mark); err != nil {
		t.Error("an agent did not start in a folder never answered")
	}
}

func TestClaudePermissionsNamesACPAgents(t *testing.T) {
	root, _ := acpFixture(t, true)
	if err := os.MkdirAll(filepath.Join(root, "scripts"), 0o755); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{
		filepath.Join("scripts", "task-start.sh"): "#!/bin/sh\n",
		"tasks.json": `{"meta":{"project":"p"},"tasks":[{"id":"A-1","phase":0,"title":"t","model":"acp/fake","status":"todo","dependencies":[],"estimateHours":1}]}`,
		filepath.Join(".orchestrator", "model_router.yaml"): "acp/fake:\n  backend: acp\n  cli_model: fake\n  tier: standard\n",
	} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	out, err := runOrch(t, "", "claude-permissions", "--dry-run", "--project-root", root)
	if !strings.Contains(out, "ACP agents: fake (`sh ") || !strings.Contains(out, "orch approve acp fake") ||
		!strings.Contains(out, "waiting: A-1") {
		t.Errorf("claude-permissions says: %v %s", err, out)
	}
}

// approveFakeACP approves the fixture's agent and returns the pin of it.
func approveFakeACP(t *testing.T, root string) string {
	t.Helper()
	a, err := acpgate.Inspect(context.Background(), root, root, "", "fake")
	if err != nil {
		t.Fatal(err)
	}
	if err := acpgate.Approve(context.Background(), root, "fake", a.Pin); err != nil {
		t.Fatal(err)
	}
	return a.Pin
}

// A sandboxed bridge cannot read the records: it starts the command of the
// pin the engine checked, and no other.
func TestACPRunGoesByTheHandedPinWhereRecordsCannotBeRead(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root reads every file")
	}
	root, mark := acpFixture(t, true)
	pin := approveFakeACP(t, root)
	for _, path := range []func() (string, error){grants.Path, approvals.Path} {
		p, err := path()
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(p, 0); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(p, 0o600) })
	}
	run := func(extra ...string) (bool, string) {
		_ = os.Remove(mark)
		args := append([]string{"acp", "run", "--agent", "fake", "--project-root", root}, extra...)
		out, err := runOrch(t, "do nothing", args...)
		if err != nil {
			out += err.Error()
		}
		_, err = os.Stat(mark)
		return err == nil, out
	}
	for _, extra := range [][]string{nil, {"--approved-pin", "other"}} {
		if started, out := run(extra...); started || !strings.Contains(out, "its approvals cannot be read here") {
			t.Errorf("%q: started %v\n%s", extra, started, out)
		}
	}
	if started, out := run("--approved-pin", pin); !started {
		t.Errorf("the pin the engine checked did not start the agent\n%s", out)
	}
}

func TestApproveACPLeave(t *testing.T) {
	root, mark := acpFixture(t, false)
	atTerminal(t, true)
	if out, err := runApprove(t, "", "acp", "fake", "--leave", "--project-root", root); err != nil {
		t.Fatalf("%v %s", err, out)
	}
	_, _ = runOrch(t, "do nothing", "acp", "run", "--agent", "fake", "--project-root", root)
	if _, err := os.Stat(mark); err == nil {
		t.Error("a left agent started")
	}
}

func TestApproveACPLeaveWhatCannotBeApproved(t *testing.T) {
	for _, agent := range []string{"fake", "a b"} {
		root, _ := approveProject(t, "acp:\n  agents:\n    \""+agent+"\": [node, \".\"]\n")
		atTerminal(t, true)
		out, err := runApprove(t, "", "acp", agent, "--leave", "--project-root", root)
		a, _ := acpgate.Inspect(context.Background(), root, root, "", agent)
		if err != nil || !a.Left {
			t.Errorf("%s: %v %s left %v", agent, err, out, a.Left)
		}
	}
}
