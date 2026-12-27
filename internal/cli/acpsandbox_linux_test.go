//go:build linux

package cli

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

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
	policy := sandbox.For(sandbox.Options{
		Backend: model.BackendACP, Workdir: root, Writable: []string{filepath.Dir(mark)},
		Readable: []string{filepath.Dir(orch)}, Home: os.Getenv("HOME"), PathEnv: os.Getenv("PATH"),
	})
	run := func(extra ...string) (bool, string) {
		_ = os.Remove(mark)
		argv := sandbox.Wrap(orch, policy, append([]string{orch, "acp", "run", "--agent", "fake", "--project-root", root}, extra...))
		cmd := exec.Command(argv[0], argv[1:]...) // #nosec G204 -- the test binary as orch
		cmd.Dir, cmd.Stdin = root, strings.NewReader("do nothing")
		out, _ := cmd.CombinedOutput()
		_, err := os.Stat(mark)
		return err == nil, string(out)
	}
	if started, out := run(); started || !strings.Contains(out, "is not approved") {
		t.Errorf("without the pin: started %v\n%s", started, out)
	}
	if started, out := run("--approved-pin", pin); !started {
		t.Errorf("with the pin the engine checked, not started\n%s", out)
	}
}
