package doctor

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/judge"
)

func TestCheckJudge(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv(judge.TestDirEnv, filepath.Join(home, ".orch"))
	root := t.TempDir()
	ctx := context.Background()
	requests := 0
	server := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { requests++ }))
	defer server.Close()
	cfg := config.Config{}
	cfg.Verify.Enabled = true
	cfg.Dispatch.WorktreeMode = true
	cfg.Verify.Judge.Destination = "openrouter"

	said := ""
	want := func(status Status, words ...string) {
		t.Helper()
		c := CheckJudge(ctx, root, cfg)
		said += c.Detail + c.Remediation
		if c.Name != "verify.judge" || c.Status != status {
			t.Errorf("%+v, want %s", c, status)
		}
		for _, w := range words {
			if !strings.Contains(c.Detail+" "+c.Remediation, w) {
				t.Errorf("%+v does not say %q", c, w)
			}
		}
	}
	use := func(destination, model, address string) {
		t.Helper()
		if err := judge.Use(ctx, root, destination, model, address); err != nil {
			t.Fatal(err)
		}
	}

	want(StatusSkip) // the project's suggestion turns nothing on
	use("openrouter", "perplexity/pplx-decider-v1.3:free", "")
	want(StatusWarn, "openrouter", "pplx-decider", "not approved", "orch approve judge", "no key", "50 a day")
	store, _ := judge.Path()
	if err := judge.SetKey(store, "openrouter", "FAKE-judge-key-0000"); err != nil {
		t.Fatal(err)
	}
	use("openrouter", "typesafe/jev-1.16", "")
	now, err := judge.Resolve(ctx, root, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := judge.Approve(now); err != nil {
		t.Fatal(err)
	}
	want(StatusOK, "openrouter", "typesafe/jev-1.16", "limits: 4 requests an attempt, 20s, 11000 tokens each")
	cfg.Verify.Judge.MaxRequests = 16
	want(StatusOK, "limits: 4 requests an attempt")
	cfg.Verify.Judge.MaxRequests = 2
	want(StatusOK, "limits: 2 requests an attempt")
	cfg.Verify.Enabled = false
	want(StatusWarn, "verify.enabled")
	cfg.Verify.Enabled = true
	cfg.Dispatch.WorktreeMode = false
	want(StatusWarn, "dispatch.worktree_mode is off", "never asked", "dispatch.worktree_mode: true", "orch run --worktree-mode", "its own git worktree")
	cfg.Verify.Enabled = false
	want(StatusWarn, "verify.enabled is off", "dispatch.worktree_mode is off", "verify.enabled: true", "dispatch.worktree_mode: true")
	cfg.Verify.Enabled, cfg.Dispatch.WorktreeMode = true, true
	use("own", "clef", "")
	want(StatusWarn, "no address", "--address")
	use("own", "clef", server.URL)
	want(StatusWarn, "not approved")
	if err := judge.SetOn(ctx, root, false, "", ""); err != nil {
		t.Fatal(err)
	}
	want(StatusSkip)

	if requests != 0 || strings.Contains(said, "FAKE-judge-key") {
		t.Errorf("%d requests; %s", requests, said)
	}
}
