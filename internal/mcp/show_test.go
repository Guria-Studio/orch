package mcp

import (
	"context"
	"encoding/json"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/google/jsonschema-go/jsonschema"
	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/project"
	"github.com/Guria-Studio/orch/internal/show"
	"github.com/Guria-Studio/orch/internal/state"
)

// fakeChat is the chat session's end of a real bridge: what reaches it is
// what orch_show sent.
type fakeChat struct {
	b *show.Bridge
	c *show.Client
}

func newFakeChat(t *testing.T) *fakeChat {
	t.Helper()
	b, err := show.Listen("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = b.Close() })
	c, err := show.Dial(b.Socket(), b.Token())
	if err != nil {
		t.Fatal(err)
	}
	return &fakeChat{b: b, c: c}
}

// next is the next request the bridge got; it fails after 10 s.
func (f *fakeChat) next(t *testing.T) *show.Request {
	t.Helper()
	select {
	case r := <-f.b.Requests():
		return r
	case <-time.After(10 * time.Second):
		t.Fatal("nothing reached the bridge")
		return nil
	}
}

// none checks nothing reached the bridge.
func (f *fakeChat) none(t *testing.T) {
	t.Helper()
	select {
	case r := <-f.b.Requests():
		t.Errorf("%+v reached the bridge", r.Shown)
	default:
	}
}

// answering replies to every request with outcome until the test ends.
func (f *fakeChat) answering(t *testing.T, outcome, choice string) chan show.Shown {
	got := make(chan show.Shown, 16)
	done := make(chan struct{})
	t.Cleanup(func() { close(done) })
	go func() {
		for {
			select {
			case r := <-f.b.Requests():
				r.Shown.ID = "1"
				got <- r.Shown
				_ = r.Reply(outcome, choice)
			case <-done:
				return
			}
		}
	}()
	return got
}

func newShowSession(t *testing.T, chat *fakeChat) (*mcpsdk.ClientSession, string) {
	t.Helper()
	root, backend := newTestProject(t)
	opts := Options{
		Project:     project.New(config.Paths{}, config.Config{}, backend),
		TasksJSON:   filepath.Join(root, "tasks.json"),
		ProjectID:   "proj",
		ProjectRoot: root,
		Version:     "v-test",
	}
	if chat != nil {
		opts.Show = chat.c
	}
	return connect(t, opts), root
}

func toolNames(t *testing.T, cs *mcpsdk.ClientSession) ([]string, map[string]*mcpsdk.Tool) {
	t.Helper()
	res, err := cs.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	byName := map[string]*mcpsdk.Tool{}
	for _, tool := range res.Tools {
		names = append(names, tool.Name)
		byName[tool.Name] = tool
	}
	slices.Sort(names)
	return names, byName
}

// orch_show exists only when the chat handed the bridge (arch 004, D2).
func TestOrchShowIsListedOnlyWithABridge(t *testing.T) {
	without, _ := newShowSession(t, nil)
	plain, _ := toolNames(t, without)
	if slices.Contains(plain, "orch_show") {
		t.Fatalf("orch_show listed without a bridge: %v", plain)
	}
	with, _ := newShowSession(t, newFakeChat(t))
	names, tools := toolNames(t, with)
	if !slices.Contains(names, "orch_show") {
		t.Fatalf("orch_show not listed with a bridge: %v", names)
	}
	if got := slices.DeleteFunc(slices.Clone(names), func(n string) bool { return n == "orch_show" }); !slices.Equal(got, plain) {
		t.Errorf("other tools = %v, want %v", got, plain)
	}
	tool := tools["orch_show"]
	if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
		t.Errorf("annotations = %+v, want read-only", tool.Annotations)
	}
	schema, _ := json.Marshal(tool.InputSchema)
	var root map[string]any
	_ = json.Unmarshal(schema, &root)
	for _, k := range []string{"oneOf", "anyOf", "allOf"} {
		if _, ok := root[k]; ok {
			t.Errorf("the advertised schema has %s at its root: %s", k, schema)
		}
	}
}

// The advertised schema takes all four components (F10): the SDK checks it
// before the handler runs, so a component missing from it never resolves.
func TestOrchShowSchemaTakesTheFourComponents(t *testing.T) {
	cs, _ := newShowSession(t, newFakeChat(t))
	_, tools := toolNames(t, cs)
	raw, err := json.Marshal(tools["orch_show"].InputSchema)
	if err != nil {
		t.Fatal(err)
	}
	var s jsonschema.Schema
	if err := json.Unmarshal(raw, &s); err != nil {
		t.Fatal(err)
	}
	rs, err := s.Resolve(nil)
	if err != nil {
		t.Fatal(err)
	}
	for _, in := range []string{
		`{"component":"tasks"}`,
		`{"component":"options","question":"Q","choices":["A","B"]}`,
		`{"component":"estimate","only":"F2.*","max_tasks":3}`,
		`{"component":"spend","days":7}`,
	} {
		var v any
		_ = json.Unmarshal([]byte(in), &v)
		if err := rs.Validate(v); err != nil {
			t.Errorf("the advertised schema refused %s: %v", in, err)
		}
	}
}

func callShow(t *testing.T, cs *mcpsdk.ClientSession, args any) *mcpsdk.CallToolResult {
	t.Helper()
	res, err := cs.CallTool(context.Background(), &mcpsdk.CallToolParams{Name: "orch_show", Arguments: args})
	if err != nil {
		t.Fatalf("orch_show: %v", err)
	}
	return res
}

func resultText(res *mcpsdk.CallToolResult) string {
	var out string
	for _, c := range res.Content {
		if tc, ok := c.(*mcpsdk.TextContent); ok {
			out += tc.Text
		}
	}
	return out
}

func TestAnInvalidShowNeverReachesTheBridge(t *testing.T) {
	chat := newFakeChat(t)
	cs, _ := newShowSession(t, chat)
	for _, args := range []map[string]any{
		{"component": "gantt"},
		{"component": "tasks", "rows": []any{}},
		{"component": "tasks", "question": "Q"}, // passes the flat schema; the strict check refuses it
		{"component": "options", "question": "Q", "choices": []string{"A"}},
	} {
		if res := callShow(t, cs, args); !res.IsError {
			t.Errorf("%v: not an error: %s", args, resultText(res))
		}
	}
	chat.none(t)
}

func TestATasksShowReachesTheBridgeFromOrch(t *testing.T) {
	chat := newFakeChat(t)
	got := chat.answering(t, show.OutcomeShown, "")
	cs, _ := newShowSession(t, chat)
	res := callShow(t, cs, map[string]any{"component": "tasks"})
	if res.IsError {
		t.Fatalf("error: %s", resultText(res))
	}
	s := <-got
	if s.Component != show.Tasks || s.Source != show.SourceOrch || s.V != show.Version || s.Wait {
		t.Errorf("shown = %+v", s)
	}
	if s.At != state.FormatTS(mustTS(t, s.At)) {
		t.Errorf("at = %q, want a state.FormatTS time", s.At)
	}
}

func mustTS(t *testing.T, s string) time.Time {
	t.Helper()
	ts, ok := state.ParseTS(s)
	if !ok {
		t.Fatalf("%q is not a timestamp", s)
	}
	return ts
}

// The permissions component carries only which task to look at: what it shows
// the window reads from orch itself, so the agent supplies no rule.
func TestOrchShowPermissionsSendsNoRules(t *testing.T) {
	chat := newFakeChat(t)
	got := chat.answering(t, show.OutcomeShown, "")
	cs, _ := newShowSession(t, chat)

	res := callShow(t, cs, map[string]any{"component": "permissions", "task": "T-1"})
	if res.IsError {
		t.Fatalf("result is an error: %s", resultText(res))
	}
	shown := <-got
	if shown.Component != "permissions" || shown.Source != show.SourceOrch || shown.Wait || string(shown.Data) != `{"task":"T-1"}` {
		t.Errorf("shown = %+v data %s", shown, shown.Data)
	}
	if text := resultText(res); !strings.Contains(text, "only the operator can allow") {
		t.Errorf("text = %q", text)
	}

	bad := callShow(t, cs, map[string]any{"component": "permissions", "rules": []string{"Bash(rm:*)"}})
	if !bad.IsError {
		t.Errorf("a rule from the agent was taken: %s", resultText(bad))
	}
}
