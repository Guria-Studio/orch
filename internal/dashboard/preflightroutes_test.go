package dashboard

import (
	"net/http"
	"os"
	"path/filepath"
	"testing"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/preflight"
	"github.com/Guria-Studio/orch/internal/state"
)

func TestPreflightAnswersWhatWouldStopARun(t *testing.T) {
	// No CLI on PATH: the task's is missing.
	t.Setenv("PATH", t.TempDir())
	root := writeProject(t, "spec_root: specs\n",
		`{"tasks":[{"id":"T-1","phase":1,"title":"a","estimateHours":1,"specRef":"","dependencies":[],"model":"claude/sonnet","status":"todo"}]}`)
	paths := config.Paths{Root: root, ID: "demo", ConfigYAML: filepath.Join(root, "config.yaml")}
	if err := os.MkdirAll(filepath.Dir(paths.RouterYAML()), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(paths.RouterYAML(), []byte("claude/sonnet:\n  backend: claude\n  cli_model: sonnet\n  tier: standard\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := New(cfg(ProfileOperator, ""), Options{Static: spaHandler(t), State: &fakeState{}, Paths: paths})
	if err != nil {
		t.Fatal(err)
	}

	var got []preflight.Problem
	decode(t, get(t, s, "/api/preflight"), &got)
	if len(got) != 1 || got[0].Code != preflight.CodeProgramMissing || got[0].Route != "claude/sonnet" {
		t.Errorf("problems = %+v", got)
	}

	// Its provider turned off, the run would not use it.
	s, err = New(cfg(ProfileOperator, ""), Options{Static: spaHandler(t), Paths: paths,
		State: &fakeState{providers: []state.ProviderState{{Backend: "claude", Disabled: true}}}})
	if err != nil {
		t.Fatal(err)
	}
	decode(t, get(t, s, "/api/preflight"), &got)
	if len(got) != 0 {
		t.Errorf("turned off: problems = %+v", got)
	}
}

func TestPreflightIsTheOperators(t *testing.T) {
	s := newGatedServer(t, &fakeState{})
	if resp := get(t, s, "/api/preflight?token=test-token-stakeholder"); resp.StatusCode != http.StatusForbidden {
		t.Errorf("stakeholder token: status = %d, want 403", resp.StatusCode)
	}
}
