package dashboard

import (
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/judge"
	"github.com/Guria-Studio/orch/internal/state"
)

func TestJudgeRoute(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv(judge.TestDirEnv, filepath.Join(home, ".orch"))
	store, err := judge.Path()
	if err != nil {
		t.Fatal(err)
	}
	const key = "FAKE-judge-key-do-not-leak"
	if err := judge.SetKey(store, "openrouter", key); err != nil {
		t.Fatal(err)
	}
	st := &fakeState{events: []state.Event{{EventType: "verify_passed", TaskID: "T-1", Extra: map[string]any{"judge": map[string]any{
		"provider": "openrouter", "model": "typesafe/jev-1.16",
		"answers": []any{map[string]any{"id": "weakened", "kind": "tests", "answer": "yes"}},
	}}}}}
	gated := newGatedServer(t, st)
	if resp := get(t, gated, "/api/judge?token=test-token-stakeholder"); resp.StatusCode != http.StatusForbidden {
		t.Errorf("stakeholder: %d, want 403", resp.StatusCode)
	}

	root := writeProject(t, "spec_root: specs\n", testTasksJSON)
	s := newTestServer(t, cfg(ProfileOperator, ""), root)
	s.state = st
	if err := judge.Use(t.Context(), root, "openrouter", "", ""); err != nil {
		t.Fatal(err)
	}
	resp := get(t, s, "/api/judge")
	body, _ := io.ReadAll(resp.Body)
	got := string(body)
	for _, want := range []string{
		`"configured":{"destination":"openrouter","model":"typesafe/jev-1.16"`, `"on":true`, `"approved":false`, `"key_set":true`,
		`"agreement":{"compared":0`, `"min":20`, `"tasks":{"T-1":{"concern":true`, `"reasons":[`,
	} {
		if !strings.Contains(got, want) {
			t.Errorf("%d %s lacks %s", resp.StatusCode, got, want)
		}
	}
	if strings.Contains(got, key) {
		t.Error("the key is served")
	}
}
