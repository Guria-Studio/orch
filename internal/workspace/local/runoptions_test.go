package local

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/workspace"
)

// F31.2.T4: a run with options on this host.

func TestRunStartWithPassesTheOptions(t *testing.T) {
	for name, tc := range map[string]struct {
		opts workspace.RunOptions
		args string
	}{
		"none":       {workspace.RunOptions{}, ""},
		"small":      {workspace.RunOptions{Small: true}, " --small"},
		"stop after": {workspace.RunOptions{StopAfterS: 7200}, " --stop-after 7200s"},
		"both":       {workspace.RunOptions{Small: true, StopAfterS: 90}, " --small --stop-after 90s"},
	} {
		t.Run(name, func(t *testing.T) {
			f := newRunsFixture(t)
			o := NewWithStart(f.opts, nil).Orch()
			st, err := o.RunStartWith(context.Background(), f.root, tc.opts)
			if err != nil || !st.Running {
				t.Fatalf("RunStartWith = %+v, %v", st, err)
			}
			t.Cleanup(func() { _ = syscall.Kill(st.PID, syscall.SIGKILL) })
			f.release(t)
			log, err := os.ReadFile(st.Log)
			if err != nil {
				t.Fatal(err)
			}
			want := "helper args=run --project-root " + f.root + tc.args + "\n"
			if !strings.Contains(string(log), want) {
				t.Errorf("log lacks %q:\n%s", want, log)
			}
		})
	}
}

func TestRunStartWithStillAsksAboutCommands(t *testing.T) {
	f := newRunsFixture(t)
	cfg := filepath.Join(f.root, ".orchestrator", "config.yaml")
	if err := os.WriteFile(cfg, []byte("verify:\n  enabled: true\n  commands:\n    test: ./check.sh\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := NewWithStart(f.opts, nil).Orch().RunStartWith(context.Background(), f.root, workspace.RunOptions{Small: true})
	if code, _ := workspace.CodeOf(err); code != "run.untrusted_commands" {
		t.Errorf("err = %v, want run.untrusted_commands", err)
	}
}

func TestRunStartWithRefusesANegativeTime(t *testing.T) {
	f := newRunsFixture(t)
	st, err := NewWithStart(f.opts, nil).Orch().RunStartWith(context.Background(), f.root, workspace.RunOptions{StopAfterS: -1})
	if err == nil {
		t.Errorf("RunStartWith = %+v, want a refusal", st)
	}
}

// An orch from before the options refuses the flag and runs nothing.
func TestRunStartWithOnAnOlderOrch(t *testing.T) {
	f := newRunsFixture(t)
	old := filepath.Join(t.TempDir(), "orch")
	if err := os.WriteFile(old, []byte("#!/bin/sh\necho 'Error: unknown flag: --small' >&2\nexit 1\n"), 0o700); err != nil { // #nosec G306 -- a fake executable
		t.Fatal(err)
	}
	f.opts.OrchBin = old
	_, err := NewWithStart(f.opts, nil).Orch().RunStartWith(context.Background(), f.root, workspace.RunOptions{Small: true})
	if code, _ := workspace.CodeOf(err); code != "run.options_unsupported" {
		t.Errorf("err = %v, want run.options_unsupported", err)
	}
}
