package acp

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"
	"testing"
	"time"
)

// An option's choices come flat (claude-agent-acp) or grouped (codex-acp's
// modes: {group, name, options}); Choices flattens both, keeping the group.
func TestConfigOptionChoices(t *testing.T) {
	var opts []ConfigOption
	raw := `[
	 {"id":"model","name":"Model","description":"Which model","category":"model","type":"select","currentValue":"opus",
	  "options":[{"value":"opus","name":"Opus","description":"Most capable"},{"value":"sonnet","name":"Sonnet"}]},
	 {"id":"mode","name":"Approval","category":"mode","type":"select","currentValue":"auto",
	  "options":[{"group":"safe","name":"Safe","options":[{"value":"read-only","name":"Read only"},{"value":"auto","name":"Auto"}]},
	             {"group":"danger","name":"Danger zone","options":[{"value":"full-access","name":"Full access","description":"No sandbox"}]}]},
	 {"id":"empty","name":"Nothing","category":"other","type":"select","currentValue":null}
	]`
	if err := json.Unmarshal([]byte(raw), &opts); err != nil {
		t.Fatal(err)
	}
	if opts[0].Description != "Which model" {
		t.Errorf("description = %q", opts[0].Description)
	}
	if got, want := opts[0].Choices(), []Choice{{Value: "opus", Name: "Opus", Description: "Most capable"}, {Value: "sonnet", Name: "Sonnet"}}; !reflect.DeepEqual(got, want) {
		t.Errorf("flat choices = %+v, want %+v", got, want)
	}
	want := []Choice{
		{Value: "read-only", Name: "Read only", Group: "Safe"},
		{Value: "auto", Name: "Auto", Group: "Safe"},
		{Value: "full-access", Name: "Full access", Description: "No sandbox", Group: "Danger zone"},
	}
	if got := opts[1].Choices(); !reflect.DeepEqual(got, want) {
		t.Errorf("grouped choices = %+v, want %+v", got, want)
	}
	if got := opts[2].Choices(); len(got) != 0 {
		t.Errorf("no options = %+v", got)
	}
	// The raw options go back to the window as they came.
	b, _ := json.Marshal(opts[1])
	if !strings.Contains(string(b), `"group":"danger"`) {
		t.Errorf("re-encoded option lost its groups: %s", b)
	}
}

// session/new's modes, next to its config options.
func TestNewSessionReadsModes(t *testing.T) {
	var s Session
	raw := `{"sessionId":"s","configOptions":[],"modes":{"currentModeId":"default","availableModes":[{"id":"default","name":"Default"},{"id":"plan","name":"Plan","description":"Plan only"}]},"_meta":{"_claude/model":"claude-opus-5-5"}}`
	if err := json.Unmarshal([]byte(raw), &s); err != nil {
		t.Fatal(err)
	}
	if s.Modes == nil || s.Modes.CurrentModeID != "default" || len(s.Modes.AvailableModes) != 2 || s.Modes.AvailableModes[1].Description != "Plan only" {
		t.Errorf("modes = %+v", s.Modes)
	}
	if got := MetaModel(s.Meta); got != "claude-opus-5-5" {
		t.Errorf("meta model = %q", got)
	}
}

// The session/updates that change the session's state, read from their raw
// params; any other update changes nothing.
func TestReadStateUpdate(t *testing.T) {
	for _, tc := range []struct {
		name, raw string
		want      StateUpdate
		ok        bool
	}{
		{"options", `{"sessionId":"s","update":{"sessionUpdate":"config_option_update","configOptions":[{"id":"effort","name":"Effort","category":"thought_level","type":"select","currentValue":"high","options":[{"value":"high","name":"High"}]}]}}`,
			StateUpdate{Kind: "config_option_update", ConfigOptions: []ConfigOption{{ID: "effort", Name: "Effort", Category: "thought_level", Type: "select", CurrentValue: "high"}}}, true},
		{"no options left", `{"sessionId":"s","update":{"sessionUpdate":"config_option_update","configOptions":[]}}`,
			StateUpdate{Kind: "config_option_update", ConfigOptions: []ConfigOption{}}, true},
		{"mode", `{"sessionId":"s","update":{"sessionUpdate":"current_mode_update","currentModeId":"plan"}}`,
			StateUpdate{Kind: "current_mode_update", CurrentModeID: "plan"}, true},
		{"usage", `{"sessionId":"s","update":{"sessionUpdate":"usage_update","used":1200,"size":200000,"cost":{"amount":0.5,"currency":"USD"},"_meta":{"_claude/model":"opus"}}}`,
			StateUpdate{Kind: "usage_update", Usage: &Usage{Used: 1200, Size: 200000, Cost: &Cost{Amount: 0.5, Currency: "USD"}}, Model: "opus"}, true},
		{"usage without cost", `{"sessionId":"s","update":{"sessionUpdate":"usage_update","used":5,"size":10}}`,
			StateUpdate{Kind: "usage_update", Usage: &Usage{Used: 5, Size: 10}}, true},
		{"text", `{"sessionId":"s","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"hi"}}}`, StateUpdate{}, false},
		{"text naming the model", `{"sessionId":"s","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"hi"},"_meta":{"_claude/model":"sonnet"}}}`,
			StateUpdate{Kind: "agent_message_chunk", Model: "sonnet"}, true},
		{"junk", `nope`, StateUpdate{}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got, ok := ReadStateUpdate(json.RawMessage(tc.raw))
			for i := range got.ConfigOptions {
				// the choices are Choices' business; compare the rest
				if c := got.ConfigOptions[i].Choices(); len(c) != 1 || c[0].Value != "high" {
					t.Errorf("choices = %+v", c)
				}
				got.ConfigOptions[i].Options = nil
			}
			if ok != tc.ok || !reflect.DeepEqual(got, tc.want) {
				t.Errorf("ReadStateUpdate = %+v, %v; want %+v, %v", got, ok, tc.want, tc.ok)
			}
		})
	}
}

// set_config_option's response is the session's whole new option list (the
// effort levels depend on the model); SetOption returns it. session/set_mode
// switches a mode the session advertised.
func TestSetOptionReturnsTheNewOptionsAndSetMode(t *testing.T) {
	c, _ := startFake(t)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	if _, err := c.Initialize(ctx, "orch", "test"); err != nil {
		t.Fatal(err)
	}
	s, err := c.NewSession(ctx, t.TempDir(), nil)
	if err != nil {
		t.Fatal(err)
	}
	opts, err := c.SetOption(ctx, s, "model", "model-b")
	if err != nil {
		t.Fatal(err)
	}
	if len(opts) != 2 || opts[0].CurrentValue != "model-b" || opts[1].Category != "thought_level" {
		t.Fatalf("options after set = %+v", opts)
	}
	if err := c.SetMode(ctx, s.ID, "plan"); err != nil {
		t.Errorf("SetMode: %v", err)
	}
	if err := c.SetMode(ctx, s.ID, "nope"); err == nil {
		t.Error("SetMode with a mode the agent refuses should fail")
	}
}
