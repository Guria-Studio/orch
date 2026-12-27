package cli

import (
	"bytes"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/Guria-Studio/orch/internal/doctor"
)

// lockedBuffer is one buffer for a command's output and errors, which the ACP
// bridge and the copy of its agent's stderr write at the same time.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

func runOrch(t *testing.T, stdin string, args ...string) (string, error) {
	t.Helper()
	root, _ := newRootCmd("test")
	var out lockedBuffer
	root.SetOut(&out)
	root.SetErr(&out)
	root.SetIn(strings.NewReader(stdin))
	root.SetArgs(args)
	err := root.Execute()
	return out.String(), err
}

// #361: the rules are shown before anything is written, and written only on
// a yes.
func TestClaudePermissionsAsksBeforeWriting(t *testing.T) {
	outsideAnAgent(t)
	dir := filepath.Join(t.TempDir(), "proj")
	// init would grant them itself (#400).
	if out, err := runOrch(t, "", "init", dir, "--no-permissions"); err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	settings := filepath.Join(dir, ".claude", "settings.json")
	cmd := []string{"claude-permissions", "--project-root", dir}

	out, err := runOrch(t, "", append(cmd, "--dry-run")...)
	if err != nil || !strings.Contains(out, "mcp__orch") || fileExists(settings) {
		t.Fatalf("--dry-run: err=%v wrote=%v\n%s", err, fileExists(settings), out)
	}
	if out, err = runOrch(t, "n\n", cmd...); err != nil || fileExists(settings) || !strings.Contains(out, "Nothing written") {
		t.Fatalf("answered no: err=%v wrote=%v\n%s", err, fileExists(settings), out)
	}
	if out, err = runOrch(t, "\n", cmd...); err != nil || !fileExists(settings) {
		t.Fatalf("answered yes (default): err=%v\n%s", err, out)
	}
	if m := doctor.UnwrittenOrchRules(dir); len(m) != 0 {
		t.Errorf("still missing %v", m)
	}
	if out, _ = runOrch(t, "", cmd...); !strings.Contains(out, "already allow") {
		t.Errorf("second run:\n%s", out)
	}
}

func TestClaudePermissionsYesDoesNotAsk(t *testing.T) {
	outsideAnAgent(t)
	dir := filepath.Join(t.TempDir(), "proj")
	if out, err := runOrch(t, "", "init", dir, "--no-permissions"); err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	if out, err := runOrch(t, "", "claude-permissions", "--project-root", dir, "--yes"); err != nil || strings.Contains(out, "[Y/n]") {
		t.Fatalf("--yes: err=%v\n%s", err, out)
	}
	if m := doctor.UnwrittenOrchRules(dir); len(m) != 0 {
		t.Errorf("still missing %v", m)
	}
}

// The wizard offers the rules once the project is written, Enter accepts;
// batch init writes them without asking (#400).
func TestInitWizardOffersClaudePermissions(t *testing.T) {
	outsideAnAgent(t)
	fakeCLIs(t, "claude")
	// The wizard scaffolds into the current directory (#376).
	dir := filepath.Join(t.TempDir(), "wiz")
	if err := os.Mkdir(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	t.Chdir(dir)
	// Project id, template; the gate and the final offer take their default.
	answers := "wiz\nblank\n" + strings.Repeat("\n", 30)
	out, err := runOrch(t, answers, "init")
	if err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	if !strings.Contains(out, "Add them? [Y/n]") {
		t.Fatalf("the wizard did not offer the claude rules:\n%s", out)
	}
	if strings.Contains(out, "orch claude-permissions --project-root") {
		t.Errorf("the wizard both lists the command and asks:\n%s", out)
	}
	if m := doctor.UnwrittenOrchRules(dir); len(m) != 0 {
		t.Errorf("still missing %v after accepting:\n%s", m, out)
	}

	batch := filepath.Join(t.TempDir(), "batch")
	out, _ = runOrch(t, "", "init", batch)
	if strings.Contains(out, "Add them?") || len(doctor.UnwrittenOrchRules(batch)) != 0 {
		t.Errorf("batch init should write the rules without asking:\n%s", out)
	}
}

func fileExists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// #618: the programs the project's checks run are offered with orch's own
// rules, and written on the same yes.
func TestClaudePermissionsOffersTheToolchain(t *testing.T) {
	outsideAnAgent(t)
	dir := filepath.Join(t.TempDir(), "proj")
	if out, err := runOrch(t, "", "init", dir, "--no-permissions"); err != nil {
		t.Fatalf("init: %v\n%s", err, out)
	}
	if err := os.WriteFile(filepath.Join(dir, "go.mod"), []byte("module example.com/x\n\ngo 1.22\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "x_test.go"), []byte("package x\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	// orch runs the checks itself: their commands are recommended, as written.
	cfg := filepath.Join(dir, ".orchestrator", "config.yaml")
	b, err := os.ReadFile(cfg) // #nosec G304 -- under t.TempDir()
	if err != nil {
		t.Fatal(err)
	}
	on := strings.Replace(string(b), "dispatch:", "verify:\n  enabled: true\ndispatch:\n  worktree_mode: true", 1)
	if on == string(b) {
		on += "\nverify:\n  enabled: true\ndispatch:\n  worktree_mode: true\n"
	}
	if err := os.WriteFile(cfg, []byte(on), 0o600); err != nil {
		t.Fatal(err)
	}
	cmd := []string{"claude-permissions", "--project-root", dir}
	out, err := runOrch(t, "", append(cmd, "--dry-run")...)
	if err != nil || !strings.Contains(out, "Bash(go test ./...)") || !strings.Contains(out, "mcp__orch") {
		t.Fatalf("--dry-run: err=%v\n%s", err, out)
	}
	if out, err = runOrch(t, "", append(cmd, "--yes")...); err != nil {
		t.Fatalf("--yes: %v\n%s", err, out)
	}
	if out, _ = runOrch(t, "", cmd...); !strings.Contains(out, "already allow") {
		t.Errorf("second run:\n%s", out)
	}
}
