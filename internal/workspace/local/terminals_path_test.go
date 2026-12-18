package local

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"testing"

	"github.com/creack/pty"

	"github.com/Guria-Studio/orch/internal/workspace"
)

// TestOpenFindsABareCLIOnTheProbedPATH (#816): on a server the host's PATH
// is the probed login one in Options.Env, not the daemon's own. A CLI that
// lives only in a folder of that PATH is found there and runs by full path.
func TestOpenFindsABareCLIOnTheProbedPATH(t *testing.T) {
	home := t.TempDir()
	bin := t.TempDir() // on the probed PATH only, never on this process's
	cli := filepath.Join(bin, "orch-816-cli")
	if err := os.WriteFile(cli, []byte("#!/bin/sh\necho from-the-probed-path\n"), 0o700); err != nil { // #nosec G306 -- a test script must be executable
		t.Fatal(err)
	}
	if _, err := exec.LookPath("orch-816-cli"); err == nil {
		t.Fatal("the test CLI is on this process's PATH; the test proves nothing")
	}
	var started *exec.Cmd
	start := func(cmd *exec.Cmd, ws *pty.Winsize) (*os.File, error) {
		started = cmd
		return pty.StartWithSize(cmd, ws)
	}
	terms := NewWithStart(Options{
		Home: home,
		Env:  []string{"PATH=" + bin + ":/usr/bin:/bin", "HOME=" + home, "SHELL=/bin/sh"},
	}, start).Terminals()

	id, err := terms.Open(context.Background(), "", []string{"orch-816-cli"}, workspace.Size{Cols: 80, Rows: 24})
	if err != nil {
		t.Fatalf("Open(orch-816-cli) = %v; want it found on the probed PATH", err)
	}
	s := attach(t, terms, id)
	if exit := <-s.exit; exit.Code != 0 {
		t.Errorf("exit = %+v; want code 0", exit)
	}
	s.waitFor(t, "from-the-probed-path")
	if started == nil || started.Path != cli || len(started.Args) != 1 || started.Args[0] != cli {
		t.Errorf("started %+v; want Path and Args[0] %s", started, cli)
	}
}

// TestOpenRefusesACLIMissingFromTheProbedPATH: a bare name that is on no
// folder of the probed PATH is agent.not_installed, with the PATH searched,
// and nothing starts.
func TestOpenRefusesACLIMissingFromTheProbedPATH(t *testing.T) {
	home := t.TempDir()
	path := t.TempDir() + ":/usr/bin:/bin"
	startedAny := false
	start := func(cmd *exec.Cmd, ws *pty.Winsize) (*os.File, error) {
		startedAny = true
		return pty.StartWithSize(cmd, ws)
	}
	terms := NewWithStart(Options{
		Home: home,
		Env:  []string{"PATH=" + path, "HOME=" + home, "SHELL=/bin/sh"},
	}, start).Terminals()

	_, err := terms.Open(context.Background(), "", []string{"orch-816-missing"}, workspace.Size{Cols: 80, Rows: 24})
	code, params := workspace.CodeOf(err)
	if code != "agent.not_installed" || params["agent"] != "orch-816-missing" || params["path"] != path {
		t.Errorf("Open(orch-816-missing) = %v (%q %v); want agent.not_installed {agent, path=%s}", err, code, params, path)
	}
	if startedAny {
		t.Error("a CLI that was not found started something")
	}
}
