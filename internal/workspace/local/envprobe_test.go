package local

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func fakeShell(t *testing.T, body string) string {
	t.Helper()
	p := filepath.Join(t.TempDir(), "fake-shell")
	if err := os.WriteFile(p, []byte("#!/bin/sh\n"+body), 0o700); err != nil { // #nosec G306 -- a test shell that must run
		t.Fatal(err)
	}
	return p
}

// A login shell whose profile sets PATH=/x:/y gives a PATH that starts with
// current, then /x:/y, then what was inherited.
func TestProbeEnvPutsCurrentFirstThenTheLoginPath(t *testing.T) {
	home := t.TempDir()
	sh := fakeShell(t, "printf 'Welcome!\\n"+PathMarker+"/x:/y'\n")
	env := ProbeEnv(ProbeOptions{Home: home, Shell: sh, Environ: []string{"PATH=/usr/bin", "HOME=" + home}})
	cur := filepath.Join(home, ".orch", "bin", "current")
	if got, want := envValue(env, "PATH"), cur+":/x:/y:/usr/bin"; got != want {
		t.Errorf("PATH = %q, want %q", got, want)
	}
	if got := envValue(env, "ORCH_BIN"); got != filepath.Join(cur, "orch") {
		t.Errorf("ORCH_BIN = %q", got)
	}
	if envValue(env, "HOME") != home {
		t.Error("the rest of the environment was dropped")
	}
}

// A shell that hangs past the injected deadline, or fails, falls back to the
// inherited PATH (current still first).
func TestProbeEnvFallsBackWhenTheShellHangsOrFails(t *testing.T) {
	home := t.TempDir()
	cur := CurrentDir(home)
	hang := fakeShell(t, "exec sleep 30\n")
	start := time.Now()
	env := ProbeEnv(ProbeOptions{Home: home, Shell: hang, Environ: []string{"PATH=/usr/bin"}, Timeout: 50 * time.Millisecond})
	if time.Since(start) > 10*time.Second {
		t.Errorf("the probe outlived its deadline: %v", time.Since(start))
	}
	if got, want := envValue(env, "PATH"), cur+":/usr/bin"; got != want {
		t.Errorf("PATH after a hang = %q, want %q", got, want)
	}
	env = ProbeEnv(ProbeOptions{Home: home, Shell: filepath.Join(t.TempDir(), "missing"), Environ: []string{"PATH=/usr/bin"}})
	if got, want := envValue(env, "PATH"), cur+":/usr/bin"; got != want {
		t.Errorf("PATH after a missing shell = %q, want %q", got, want)
	}
}

// An inherited ORCH_BIN and a current entry already on PATH do not pile up.
func TestProbeEnvDeduplicates(t *testing.T) {
	home := t.TempDir()
	cur := CurrentDir(home)
	env := ProbeEnv(ProbeOptions{Home: home, Shell: filepath.Join(t.TempDir(), "missing"),
		Environ: []string{"ORCH_BIN=/old/orch", "PATH=/usr/bin:" + cur}})
	if n := strings.Count(strings.Join(env, "\n"), "ORCH_BIN="); n != 1 {
		t.Errorf("ORCH_BIN appears %d times", n)
	}
	if got, want := envValue(env, "PATH"), cur+":/usr/bin"; got != want {
		t.Errorf("PATH = %q, want %q", got, want)
	}
}
