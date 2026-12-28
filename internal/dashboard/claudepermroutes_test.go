package dashboard

import (
	"context"
	"encoding/json"
	"github.com/Guria-Studio/orch/internal/doctor"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/scaffold"
	"github.com/Guria-Studio/orch/internal/state"
)

const local = "127.0.0.1:50000"

func permGet(t *testing.T, s *Server, remote string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodGet, "/api/claude-permissions", nil)
	req.Host, req.RemoteAddr = "127.0.0.1:7420", remote
	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, req)
	return rec
}

// The proposal and each task's refusals, for the operator on this machine.
func TestClaudePermissionsRoute(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	s, b := newSteerServer(t, ProfileOperator, "")
	ctx := context.Background()
	for _, e := range []state.Event{
		{EventType: "dispatch", TaskID: "T-1", TS: "2026-01-01T00:00:00Z", Backend: "claude"},
		{EventType: "fail", TaskID: "T-1", TS: "2026-01-01T00:01:00Z", Backend: "claude",
			Extra: map[string]any{"permission_denials": []string{"Bash(ffmpeg -i a)", "Bash(ffmpeg -i b)", "Bash(sudo x)"}}},
	} {
		if err := b.AppendEvent(ctx, "r1", e); err != nil {
			t.Fatal(err)
		}
	}
	rec := permGet(t, s, local)
	if rec.Code != http.StatusOK {
		t.Fatalf("= %d %s", rec.Code, rec.Body)
	}
	var got claudePermissionsPayload
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if got.Version != 1 || len(got.Groups) == 0 || len(got.Tasks) != 1 {
		t.Fatalf("payload = %+v", got)
	}
	n := got.Tasks[0]
	if n.TaskID != "T-1" || !n.Grantable || len(n.Rules) != 1 || n.Rules[0].Asked != 2 || n.Rules[0].Action != "use ffmpeg" ||
		len(n.Unfixable) != 1 || len(n.Calls) != 3 {
		t.Errorf("notice = %+v", n)
	}
	if rec := permGet(t, s, "192.168.1.9:4000"); rec.Code != http.StatusForbidden {
		t.Errorf("off this machine = %d", rec.Code)
	}
	stake, _ := newSteerServer(t, ProfileStakeholder, "test-token-stakeholder")
	if rec := permGet(t, stake, local); rec.Code == http.StatusOK {
		t.Errorf("stakeholder = %d %s", rec.Code, rec.Body)
	}
}

// The route grants nothing: it records and requeues only what a person has
// already granted.
func TestRetryAllowedRoute(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	s, b := newSteerServer(t, ProfileOperator, "")
	ctx := context.Background()
	if err := b.Transition(ctx, "T-1", model.StatusBlocked, state.Note{Author: "claude", Body: "refused"}); err != nil {
		t.Fatal(err)
	}
	if err := b.AppendEvent(ctx, "r1", state.Event{EventType: "fail", TaskID: "T-1", TS: "2026-01-01T00:01:00Z",
		Extra: map[string]any{"permission_denials": []string{"Bash(ffmpeg x)"}}}); err != nil {
		t.Fatal(err)
	}
	const path, body = "/api/task/T-1/retry-allowed", `{"rules":["Bash(ffmpeg:*)"],"client":"desktop"}`
	if rec := steerPost(t, s, path, body, local, ""); rec.Code != http.StatusConflict {
		t.Fatalf("before the grant = %d %s", rec.Code, rec.Body)
	}
	if rt, _ := b.Task(ctx, "T-1"); rt.Status != model.StatusBlocked {
		t.Fatalf("status = %s", rt.Status)
	}
	if _, err := scaffold.GrantClaudeRules(s.paths.Root, []string{"Bash(ffmpeg:*)"}, "desktop"); err != nil {
		t.Fatal(err)
	}
	rec := steerPost(t, s, path, body, local, "")
	var res struct {
		Next string `json:"next"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &res)
	if rec.Code != http.StatusOK || res.Next != "run_needed" {
		t.Fatalf("= %d %s", rec.Code, rec.Body)
	}
	if rt, _ := b.Task(ctx, "T-1"); rt.Status != model.StatusTodo {
		t.Errorf("status = %s", rt.Status)
	}
	if rec := steerPost(t, s, path, body, "192.168.1.9:4000", ""); rec.Code != http.StatusForbidden {
		t.Errorf("off this machine = %d", rec.Code)
	}
}

// Trying again takes the rules that cover what that task was refused, not any
// rule that happens to be allowed.
func TestRetryAllowedNeedsTheTasksRules(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	s, b := newSteerServer(t, ProfileOperator, "")
	ctx := context.Background()
	if err := b.Transition(ctx, "T-1", model.StatusBlocked, state.Note{Author: "claude", Body: "refused"}); err != nil {
		t.Fatal(err)
	}
	if err := b.AppendEvent(ctx, "r1", state.Event{EventType: "fail", TaskID: "T-1", TS: "2026-01-01T00:01:00Z",
		Extra: map[string]any{"permission_denials": []string{"Bash(ffmpeg x && curl y)"}}}); err != nil {
		t.Fatal(err)
	}
	if _, err := scaffold.GrantClaudeRules(s.paths.Root, []string{"Bash(cat:*)", "Bash(ffmpeg:*)", "Bash(curl:*)"}, "desktop"); err != nil {
		t.Fatal(err)
	}
	const path = "/api/task/T-1/retry-allowed"
	for _, rules := range []string{`["Bash(cat:*)"]`, `["Bash(ffmpeg:*)"]`} {
		rec := steerPost(t, s, path, `{"rules":`+rules+`,"client":"desktop"}`, local, "")
		if rt, _ := b.Task(ctx, "T-1"); rec.Code != http.StatusConflict || rt.Status != model.StatusBlocked {
			t.Fatalf("%s: = %d %s, status %s", rules, rec.Code, rec.Body, rt.Status)
		}
	}
	rec := steerPost(t, s, path, `{"rules":["Bash(ffmpeg:*)","Bash(curl:*)"],"client":"desktop"}`, local, "")
	if rt, _ := b.Task(ctx, "T-1"); rec.Code != http.StatusOK || rt.Status != model.StatusTodo {
		t.Errorf("= %d %s, status %s", rec.Code, rec.Body, rt.Status)
	}
}

// What was taken back and no deny holds is listed, and the field is a list
// when there is none.
func TestClaudePermissionsListWhatCannotBeDenied(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	s, b := newSteerServer(t, ProfileOperator, "")
	if err := b.AppendEvent(context.Background(), "r1", state.Event{EventType: "fail", TaskID: "T-1", TS: "2026-01-01T00:01:00Z",
		Backend: "claude", Extra: map[string]any{"permission_denials": []string{"Bash(ffmpeg x)"}}}); err != nil {
		t.Fatal(err)
	}
	if body := permGet(t, s, local).Body.String(); !strings.Contains(body, `"undenied":[]`) {
		t.Errorf("body = %s", body)
	}
	if _, err := scaffold.RemoveClaudeRules(s.paths.Root, []string{"Read", "Bash(curl:*)"}, "desktop"); err != nil {
		t.Fatal(err)
	}
	var got struct {
		Undenied []map[string]string `json:"undenied"`
	}
	if err := json.Unmarshal(permGet(t, s, local).Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if len(got.Undenied) != 1 || got.Undenied[0]["id"] != "Read" || got.Undenied[0]["rule"] != "Read" || got.Undenied[0]["note"] != doctor.NoteUndenied {
		t.Errorf("undenied = %v", got.Undenied)
	}
}

// A task's notice is judged by what every attempt was refused, and says it.
func TestClaudePermissionsRouteMarksSecretCommands(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	s, b := newSteerServer(t, ProfileOperator, "")
	for _, e := range []state.Event{
		{EventType: "fail", TaskID: "T-2", TS: "2026-01-01T00:00:00Z", Backend: "claude",
			Extra: map[string]any{"permission_denials": []string{"Bash(cat .env)"}}},
		{EventType: "fail", TaskID: "T-1", TS: "2026-01-01T00:01:00Z", Backend: "claude",
			Extra: map[string]any{"permission_denials": []string{"Bash(cat go.mod)"}}},
	} {
		if err := b.AppendEvent(context.Background(), "r1", e); err != nil {
			t.Fatal(err)
		}
	}
	var got claudePermissionsPayload
	if err := json.Unmarshal(permGet(t, s, local).Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, n := range got.Tasks {
		found = found || n.TaskID == "T-1"
		if n.TaskID == "T-1" && (len(n.Rules) != 1 || n.Rules[0].Secrets != doctor.SecretsNamed || n.Rules[0].Risk != doctor.RiskRisky) {
			t.Errorf("T-1 rules = %+v", n.Rules)
		}
	}
	if !found {
		t.Fatalf("no notice for T-1: %+v", got.Tasks)
	}
}
