//go:build linux

package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/acp"
	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/sandbox"
)

// The real sandbox: the bridge of an approved agent starts it with the pin the
// engine checked, though it cannot read the person's records.
func TestACPRunInTheSandbox(t *testing.T) {
	if err := sandbox.Available(); err != nil {
		t.Skipf("Landlock is not available here: %v", err)
	}
	root, mark := acpFixture(t, true)
	pin := approveFakeACP(t, root)
	orch, err := exec.LookPath("orch")
	if err != nil {
		t.Fatal(err)
	}
	// The test binary run as orch makes a temporary folder as it starts, and
	// /tmp holds the person's home here, so no rule opens it.
	tmp := t.TempDir()
	// git would read a configuration the policy does not open.
	t.Setenv("XDG_CONFIG_HOME", "")
	options := sandbox.Options{
		Backend: model.BackendACP, Workdir: root, Writable: []string{filepath.Dir(mark), tmp},
		Readable: []string{filepath.Dir(orch)}, Home: os.Getenv("HOME"), PathEnv: os.Getenv("PATH"),
	}
	policy := sandbox.For(options)
	run := func(extra ...string) (bool, string) {
		_ = os.Remove(mark)
		argv := sandbox.Wrap(orch, policy, append([]string{orch, "acp", "run", "--agent", "fake", "--project-root", root}, extra...))
		cmd := exec.Command(argv[0], argv[1:]...) // #nosec G204 -- the test binary as orch
		cmd.Dir, cmd.Stdin = root, strings.NewReader("do nothing")
		cmd.Env = append(os.Environ(), "TMPDIR="+tmp)
		out, _ := cmd.CombinedOutput()
		_, err := os.Stat(mark)
		return err == nil, string(out)
	}
	if started, out := run(); started || !strings.Contains(out, "its approvals cannot be read here") {
		t.Errorf("without the pin: started %v\n%s", started, out)
	}
	// The fake agent speaks no ACP: the bridge's result line says it ran.
	if started, out := run("--approved-pin", pin); !started || !strings.Contains(out, `"orch_acp_result"`) {
		t.Errorf("with the pin the engine checked: started %v\n%s", started, out)
	}

	// A package runner starts in the folder the engine makes and hands over,
	// the only one of ~/.orch/acp-run the policy opens.
	bin := filepath.Dir(mark)
	runner := "#!/bin/sh\n{ pwd; cat package.json; : > probe && echo writable; } > '" + mark + "'\n"
	if err := os.WriteFile(filepath.Join(bin, "npx"), []byte(runner), 0o700); err != nil { // #nosec G306 -- a test's own script
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	if err := os.WriteFile(filepath.Join(root, ".orchestrator", "config.yaml"),
		[]byte("acp:\n  agents:\n    fake: [npx, -y, \"demo@1.0.0\"]\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	folder, err := acp.NewRunnerDir()
	if err != nil {
		t.Fatal(err)
	}
	defer folder.Close()
	options.Writable = append(options.Writable, folder.Path)
	policy = sandbox.For(options)
	started, out := run("--approved-pin", approveFakeACP(t, root), "--runner-dir", folder.Path)
	got, _ := os.ReadFile(mark)
	lines := strings.Split(string(got), "\n")
	if !started || len(lines) < 3 || lines[0] != folder.Path || lines[1] != "{}" || lines[2] != "writable" {
		t.Fatalf("started %v in %q\n%s", started, got, out)
	}
}
