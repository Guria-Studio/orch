package snapshot

import (
	"encoding/json"
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/providers"
	"github.com/Guria-Studio/orch/internal/state"
)

// failureClasses is every providers.Failure constant, read from that
// package's source: a list copied here would not grow with the next class.
func failureClasses(t *testing.T) []providers.Failure {
	t.Helper()
	files, err := filepath.Glob("../../providers/*.go")
	if err != nil {
		t.Fatal(err)
	}
	var out []providers.Failure
	for _, path := range files {
		if strings.HasSuffix(path, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			spec, ok := n.(*ast.ValueSpec)
			if !ok {
				return true
			}
			if typ, ok := spec.Type.(*ast.Ident); !ok || typ.Name != "Failure" {
				return true
			}
			for _, v := range spec.Values {
				lit, ok := v.(*ast.BasicLit)
				if !ok {
					t.Fatalf("%s: a Failure constant that is not a string literal", path)
				}
				s, err := strconv.Unquote(lit.Value)
				if err != nil {
					t.Fatal(err)
				}
				out = append(out, providers.Failure(s))
			}
			return true
		})
	}
	if len(out) == 0 {
		t.Fatal("no providers.Failure constant found")
	}
	return out
}

func TestEveryFailureClassHasAPhrase(t *testing.T) {
	for _, class := range failureClasses(t) {
		for _, lang := range Languages {
			if reasonPhrases[lang][class] == "" {
				t.Errorf("%s: no phrase for failure class %q", lang, class)
			}
		}
	}
}

func TestBlockerNamesAStoppedServerAndAStuckAgent(t *testing.T) {
	blocked := []model.Task{{ID: "T", Title: "Payments", Status: model.StatusBlocked}}
	cases := []struct {
		lang  string
		class providers.Failure
		want  string
	}{
		{"en", providers.FailureServerDown, "The AI model was not available."},
		{"es", providers.FailureServerDown, "El modelo de IA no estaba disponible."},
		{"pt", providers.FailureServerDown, "O modelo de IA não estava disponível."},
		{"en", providers.FailureStuck, "The agent stopped making progress and was stopped."},
		{"es", providers.FailureStuck, "El agente dejó de avanzar y se lo detuvo."},
		{"pt", providers.FailureStuck, "O agente parou de avançar e foi interrompido."},
	}
	for _, c := range cases {
		got := buildBlockers(blocked, []state.Event{{TaskID: "T", EventType: "fail", TS: "2026-09-06T00:00:00Z",
			Extra: map[string]any{"failure_class": string(c.class)}}}, c.lang)
		if len(got) != 1 || got[0].Reason != c.want {
			t.Errorf("%s %s: blockers = %+v, want reason %q", c.lang, c.class, got, c.want)
		}
	}
}

// The published page is read by a client: whatever F29's events carry, it
// names no server, route or model.
func TestSnapshotNamesNoServerRouteOrModel(t *testing.T) {
	const server, route, cliModel = "http://10.9.8.7:8080", "pi/qwen-local", "llamacpp/qwen3-coder"
	reason := "GET " + server + "/v1/models refused (" + route + ", " + cliModel + ")"
	ev := func(task, typ string, extra map[string]any) state.Event {
		return state.Event{TaskID: task, EventType: typ, TS: "2026-09-06T00:00:00Z", Extra: extra}
	}
	paused := map[string]any{"server": server, "routes": []any{route}, "reason": "down"}
	handover := map[string]any{"from_route": route, "to_route": "claude/sonnet", "route": "claude/sonnet",
		"from_cli_model": cliModel, "cause": reason, "doing": reason, "reason": reason, "server": server}
	for _, lang := range Languages {
		in := fixtureInput(time.Date(2026, 9, 14, 12, 0, 0, 0, time.UTC))
		in.Language = lang
		in.Tasks = []model.Task{
			{ID: "D", Title: "Payments", Model: route, Status: model.StatusBlocked},
			{ID: "C", Title: "Search", Model: route, Status: model.StatusBlocked},
			{ID: "W", Title: "Login", Model: route, Status: model.StatusInProgress},
			{ID: "P", Title: "Cart", Model: route, Status: model.StatusInProgress},
		}
		in.Events = []state.Event{
			ev("D", "route_paused", paused),
			ev("D", "fail", map[string]any{"failure_class": "server_down", "reason": reason}),
			ev("D", "route_resumed", paused),
			ev("C", "escalate", handover),
			ev("C", "fail", map[string]any{"failure_class": server, "reason": reason}),
			ev("C", "handover_capped", handover),
			ev("W", "agent_waiting", map[string]any{"activity": server, "evidence": reason}),
			ev("P", "route_paused", paused),
		}
		raw, err := json.Marshal(Build(in))
		if err != nil {
			t.Fatal(err)
		}
		for _, secret := range []string{"10.9.8.7", "qwen", "llamacpp", "claude/sonnet"} {
			if strings.Contains(string(raw), secret) {
				t.Errorf("%s: the snapshot names %q:\n%s", lang, secret, raw)
			}
		}
	}
}
