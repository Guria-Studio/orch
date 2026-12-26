package engine

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/prompt"
)

// The prompt follows the person's links, and what it may not carry is said in
// the run's output.
func TestPromptSaysWhatItLeftOut(t *testing.T) {
	outside, dir := t.TempDir(), t.TempDir()
	for name, body := range map[string]string{
		filepath.Join(outside, "f1.md"):      "## Load {#load}\nthe text\n",
		filepath.Join(dir, ".env"):           "## Load {#load}\nprivate\n",
		filepath.Join(dir, "specs", ".keep"): "",
	} {
		if err := os.MkdirAll(filepath.Dir(name), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for name, target := range map[string]string{"notes": outside, "specs/env.md": "../.env"} {
		if err := os.Symlink(target, filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	var said bytes.Buffer
	s := &Scheduler{Notices: &said, Opts: SchedulerOptions{Cwd: dir, Cfg: config.Config{SpecRoot: "specs"}}}
	size := model.TaskSizeSmall
	small := model.RouteEntry{TaskSize: &size}
	section := func(ref string) string {
		return s.smallTaskSection(context.Background(), model.Task{ID: "T-1", SpecRef: ref}, small, prompt.SpecUnchecked, dir)
	}

	if got := section("../notes/f1.md#load"); got != "" {
		t.Errorf("a ref that leaves the project: %q", got)
	}
	s.Opts.Cfg.SpecRoot = "notes"
	if got := section("f1.md#load"); !strings.Contains(got, "the text") || said.Len() != 0 {
		t.Errorf("the person's link: %q, said %q", got, said.String())
	}
	s.Opts.Cfg.SpecRoot = "specs"
	if got := section("env.md#load"); got != "" {
		t.Errorf("a secret file: %q", got)
	}
	if want := "warning: T-1: specs/env.md is not read: a secret file; the prompt goes without it\n"; said.String() != want {
		t.Errorf("said %q, want %q", said.String(), want)
	}
}
