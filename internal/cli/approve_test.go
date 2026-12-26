package cli

import (
	"bytes"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/creack/pty"

	"github.com/Guria-Studio/orch/internal/approvals"
	"github.com/Guria-Studio/orch/internal/hooks"
)

// approveProject is a project that asks for OCR, a temporary HOME, and no
// ORCH_TASK_ID even when the tests are run by an agent.
func approveProject(t *testing.T, verify string) (root, home string) {
	t.Helper()
	home, root = t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	for _, name := range []string{"ORCH_TASK_ID", "ORCH_PROJECT_ROOT", "ORCH_PROJECT_ID"} {
		t.Setenv(name, "")
		if err := os.Unsetenv(name); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.MkdirAll(filepath.Join(root, ".orchestrator"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, ".orchestrator", "config.yaml"), []byte(verify), 0o600); err != nil {
		t.Fatal(err)
	}
	return root, home
}

const asksOCR = "verify:\n  reviewer: ocr\n  review_model: vendor/model-1\n"

// atTerminal makes the command believe (or not) that a person is typing.
func atTerminal(t *testing.T, is bool) {
	t.Helper()
	old := approveAtTerminal
	approveAtTerminal = func(io.Reader, io.Writer) bool { return is }
	t.Cleanup(func() { approveAtTerminal = old })
}

func runApprove(t *testing.T, stdin string, args ...string) (string, error) {
	t.Helper()
	root, _ := newRootCmd("test")
	var out bytes.Buffer
	root.SetArgs(append([]string{"approve"}, args...))
	root.SetIn(strings.NewReader(stdin))
	root.SetOut(&out)
	root.SetErr(&out)
	err := root.Execute()
	return out.String(), err
}

func nothingWritten(t *testing.T, home string) {
	t.Helper()
	if _, err := os.Lstat(filepath.Join(home, ".orch", "approvals.json")); !os.IsNotExist(err) {
		t.Errorf("approvals.json was written (%v)", err)
	}
}

func hooksFile(t *testing.T, home, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(home, ".orch"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(home, ".orch", "hooks.yaml"), []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestApproveRefuses(t *testing.T) {
	for _, sub := range []string{"ocr", "hooks"} {
		for _, tc := range []struct {
			name     string
			terminal bool
			task     *string
			why      string
		}{
			{"no terminal", false, nil, "terminal"},
			{"inside a task", true, ptr("F1.T1"), "ORCH_TASK_ID"},
			{"ORCH_TASK_ID set and empty", true, ptr(""), "ORCH_TASK_ID"},
		} {
			t.Run(sub+"/"+tc.name, func(t *testing.T) {
				root, home := approveProject(t, asksOCR)
				hooksFile(t, home, "hooks:\n  - events: [run_ended]\n    command: [/bin/true]\n")
				atTerminal(t, tc.terminal)
				if tc.task != nil {
					t.Setenv("ORCH_TASK_ID", *tc.task)
				}
				_, err := runApprove(t, "yes\n", sub, "--project-root", root)
				if err == nil || !strings.Contains(err.Error(), tc.why) {
					t.Errorf("err = %v, want one saying %q", err, tc.why)
				}
				nothingWritten(t, home)
			})
		}
	}
}

func ptr(s string) *string { return &s }

// No flag skips the checks.
func TestApproveHasNoFlagOfItsOwn(t *testing.T) {
	root, _ := newRootCmd("test")
	for _, path := range [][]string{{"approve"}, {"approve", "ocr"}, {"approve", "hooks"}} {
		cmd, _, err := root.Find(path)
		if err != nil {
			t.Fatal(err)
		}
		if cmd.LocalNonPersistentFlags().HasAvailableFlags() {
			t.Errorf("%v has flags of its own:\n%s", path, cmd.LocalFlags().FlagUsages())
		}
	}
}

func TestOnlyARealTerminalIsATerminal(t *testing.T) {
	null, err := os.OpenFile(os.DevNull, os.O_RDWR, 0)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = null.Close() }()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = r.Close(), w.Close() }()
	ptmx, tty, err := pty.Open()
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _, _ = ptmx.Close(), tty.Close() }()
	for _, tc := range []struct {
		name string
		in   io.Reader
		out  io.Writer
		want bool
	}{
		{"a buffer", strings.NewReader("yes"), &bytes.Buffer{}, false},
		{"/dev/null", null, null, false},
		{"a pipe in", r, tty, false},
		{"a pipe out", tty, w, false},
		{"a terminal", tty, tty, true},
	} {
		if got := approveAtTerminal(tc.in, tc.out); got != tc.want {
			t.Errorf("%s: %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestApproveOCR(t *testing.T) {
	root, home := approveProject(t, asksOCR)
	for _, args := range [][]string{{"init", "-q"}, {"remote", "add", "origin", "https://u:hunter2@example.invalid/o/r.git"}} {
		if out, err := exec.Command("git", append([]string{"-C", root}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	atTerminal(t, true)
	key, err := approvals.ProjectKey(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, answer := range []string{"", "\n", "y\n", "YES\n", "yes please\n", "no\n"} {
		out, err := runApprove(t, answer, "ocr", "--project-root", root)
		if err == nil {
			t.Errorf("answer %q: no error\n%s", answer, out)
		}
		nothingWritten(t, home)
	}
	out, err := runApprove(t, "yes\n", "ocr", "--project-root", root)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, want := range []string{
		key,
		"https://example.invalid/o/r.git",
		"Open Code Review will send this project's code to OpenRouter (model vendor/model-1).",
	} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%s", want, out)
		}
	}
	data, err := os.ReadFile(filepath.Join(home, ".orch", "approvals.json"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "hunter2") || strings.Contains(string(data), "hunter2") {
		t.Errorf("the origin's password was printed or stored:\n%s\n%s", out, data)
	}
	f, err := approvals.Load(filepath.Join(home, ".orch", "approvals.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !f.OCRApproved(key, "https://example.invalid/o/r.git", "openrouter", "vendor/model-1") {
		t.Errorf("not approved: %s", data)
	}
	// Asked again: nothing to type.
	if out, err = runApprove(t, "", "ocr", "--project-root", root); err != nil || !strings.Contains(out, "Already approved") {
		t.Errorf("second run: %v\n%s", err, out)
	}
}

func TestApproveOCRRefusesWhatItCannotShow(t *testing.T) {
	for name, config := range map[string]string{
		"no model":               "verify:\n  reviewer: ocr\n",
		"an escape in the model": "verify:\n  review_model: \"m\\e[1A\\e[2K\"\n",
		"a sentence as provider": "verify:\n  review_model: m\n  ocr_provider: \"nobody. Nothing is sent\"\n",
	} {
		root, home := approveProject(t, config)
		atTerminal(t, true)
		out, err := runApprove(t, "yes\n", "ocr", "--project-root", root)
		if err == nil {
			t.Errorf("%s: approved\n%s", name, out)
			continue
		}
		if strings.ContainsRune(out+err.Error(), 0x1b) {
			t.Errorf("%s: an escape reached the terminal: %q", name, out+err.Error())
		}
		nothingWritten(t, home)
	}
}

func TestApproveHooks(t *testing.T) {
	root, home := approveProject(t, "")
	script := filepath.Join(t.TempDir(), "x\x1b[2K.sh")
	if err := os.WriteFile(script, []byte("echo 1"), 0o700); err != nil {
		t.Fatal(err)
	}
	hooksFile(t, home, "hooks:\n  - events: [run_ended]\n    command: [/bin/sh, \""+strings.ReplaceAll(script, "\x1b", `\e`)+"\"]\n")
	atTerminal(t, true)
	out, err := runApprove(t, "no\n", "hooks", "--project-root", root)
	if err == nil {
		t.Fatalf("answered no, no error\n%s", out)
	}
	nothingWritten(t, home)
	out, err = runApprove(t, "yes\n", "hooks", "--project-root", root)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, want := range []string{"run_ended", `"/bin/sh"`, `x\x1b[2K.sh`, "new or changed"} {
		if !strings.Contains(out, want) {
			t.Errorf("output lacks %q:\n%q", want, out)
		}
	}
	if strings.ContainsRune(out, 0x1b) {
		t.Errorf("an escape reached the terminal: %q", out)
	}
	path := filepath.Join(home, ".orch", "approvals.json")
	approved := func() bool {
		list, warnings := hooks.Load(filepath.Join(home, ".orch", "hooks.yaml"))
		if len(list) != 1 {
			t.Fatalf("hooks = %v, %q", list, warnings)
		}
		h, err := list[0].Hash()
		if err != nil {
			t.Fatal(err)
		}
		return approvals.NewReader(path, root, nil).Hook(h)
	}
	if !approved() {
		t.Error("the hook is not approved after yes")
	}
	if out, err = runApprove(t, "", "hooks"); err != nil || strings.Contains(out, "new or changed") {
		t.Errorf("second run: %v\n%s", err, out)
	}
	if err := os.WriteFile(script, []byte("echo 2"), 0o700); err != nil {
		t.Fatal(err)
	}
	if approved() {
		t.Error("still approved after the script changed")
	}
}

// A program that was removed is said to be gone, and is not asked about.
func TestApproveHooksSaysAProgramIsNotThere(t *testing.T) {
	root, home := approveProject(t, "")
	gone := filepath.Join(t.TempDir(), "gone.sh")
	hooksFile(t, home, "hooks:\n  - events: [run_ended]\n    command: [\""+gone+"\"]\n")
	atTerminal(t, true)
	out, err := runApprove(t, "yes\n", "hooks", "--project-root", root)
	if err != nil || !strings.Contains(out, "program not there") || strings.Contains(out, "new or changed") {
		t.Errorf("%v\n%s", err, out)
	}
	nothingWritten(t, home)
}

func TestApproveHooksWithNothingToApprove(t *testing.T) {
	_, home := approveProject(t, "")
	atTerminal(t, true)
	out, err := runApprove(t, "", "hooks")
	if err != nil || !strings.Contains(out, "No hooks") {
		t.Errorf("no file: %v\n%s", err, out)
	}
	hooksFile(t, home, "hooks: [")
	if out, err = runApprove(t, "", "hooks"); err == nil || !strings.Contains(out, "does not parse") {
		t.Errorf("broken file: %v\n%s", err, out)
	}
	nothingWritten(t, home)
}

// From a subfolder of a project that holds HOME, it says so before asking.
func TestApproveHooksFromASubfolderSaysTheTruth(t *testing.T) {
	_, _ = approveProject(t, "")
	project := t.TempDir()
	sub := filepath.Join(project, "web")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(project, "tasks.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", project)
	hooksFile(t, project, "hooks:\n  - events: [run_ended]\n    command: [/bin/true]\n")
	atTerminal(t, true)
	out, err := runApprove(t, "yes\n", "hooks", "--project-root", sub)
	if err == nil || !strings.Contains(err.Error(), "inside the project at") || strings.Contains(out, "Type yes") {
		t.Errorf("err = %v\n%s", err, out)
	}
	nothingWritten(t, project)
}
