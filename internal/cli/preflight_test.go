package cli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/preflight"
	"github.com/Guria-Studio/orch/internal/router"
)

// `orch run` says each problem with what to do, and goes on.
func TestPreflightLines(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".orchestrator"), 0o750); err != nil {
		t.Fatal(err)
	}
	rtr := router.Router{"claude/sonnet": {Backend: model.BackendClaude, CLIModel: "sonnet"}}
	var out strings.Builder
	writePreflight(&out, preflight.Check(context.Background(), preflight.Source{
		Root: root, Routes: rtr, Config: config.Defaults(),
		Tasks: []model.Task{{ID: "T-1", Model: "claude/sonnet", Status: model.StatusTodo}},
	}))
	want := "warning: claude/sonnet: claude is not installed (not on PATH) — install it, or give its tasks another route\n"
	if out.String() != want {
		t.Errorf("lines = %q, want %q", out.String(), want)
	}
}

// #1062: `orch run`'s toolchain note says these already.
func TestPreflightLinesLeaveClaudeCommandsOut(t *testing.T) {
	var out strings.Builder
	writePreflight(&out, []preflight.Problem{{Code: preflight.CodeClaudeCommandsMissing, Detail: "d", Commands: []string{"pnpm test"}}})
	if out.String() != "" {
		t.Errorf("lines = %q, want none", out.String())
	}
}

type writerFunc func([]byte) (int, error)

func (f writerFunc) Write(b []byte) (int, error) { return f(b) }

// A wait a person would take for a hang is said once; a quick check says
// nothing.
func TestPreflightSaysItIsWaiting(t *testing.T) {
	slow := make(chan time.Time, 1)
	slow <- time.Time{}
	var out strings.Builder
	said := make(chan struct{})
	w := writerFunc(func(b []byte) (int, error) {
		out.Write(b)
		close(said)
		return len(b), nil
	})
	got := awaitPreflight(w, slow, func() []preflight.Problem {
		<-said // the check is still running when the line is written
		return []preflight.Problem{{Code: preflight.CodeBaseDirty}}
	})
	if want := "checking what this run needs (asking its CLIs for their models)...\n"; out.String() != want || len(got) != 1 {
		t.Errorf("slow: %q, %d problems", out.String(), len(got))
	}

	out.Reset()
	awaitPreflight(&out, nil, func() []preflight.Problem { return nil })
	if out.Len() != 0 {
		t.Errorf("quick: %q", out.String())
	}
}
