package cli

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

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
