package acp

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// Each content block kind goes on the wire in the shape the ACP schema gives
// it (https://agentclientprotocol.com/protocol/content): only that kind's
// fields, a text block's text even when empty.
func TestContentBlockJSON(t *testing.T) {
	for _, c := range []struct {
		name  string
		block ContentBlock
		want  string
	}{
		{"text", TextBlock("hi"), `{"type":"text","text":"hi"}`},
		{"empty text", TextBlock(""), `{"type":"text","text":""}`},
		{"resource_link", ResourceLinkBlock("file:///p/a%20b.go", "a b.go", ""), `{"type":"resource_link","uri":"file:///p/a%20b.go","name":"a b.go"}`},
		{"resource_link with mime", ResourceLinkBlock("file:///p/x.md", "x.md", "text/markdown"), `{"type":"resource_link","uri":"file:///p/x.md","name":"x.md","mimeType":"text/markdown"}`},
		{"image", ImageBlock("image/png", "iVBORw0KGgo="), `{"type":"image","mimeType":"image/png","data":"iVBORw0KGgo="}`},
		// A stray field of another kind never leaks onto the wire.
		{"text ignores others", ContentBlock{Type: "text", Text: "t", URI: "file:///x", Data: "zz"}, `{"type":"text","text":"t"}`},
	} {
		b, err := json.Marshal(c.block)
		if err != nil {
			t.Fatalf("%s: %v", c.name, err)
		}
		if string(b) != c.want {
			t.Errorf("%s:\n got %s\nwant %s", c.name, b, c.want)
		}
	}
	if _, err := json.Marshal(ContentBlock{Type: "audio"}); err == nil {
		t.Error("an unknown block kind marshalled")
	}
}

// promptCapabilities sits in agentCapabilities; an agent that sends none
// offers only the baseline (text and resource links).
func TestPromptCapabilities(t *testing.T) {
	var full InitializeResult
	if err := json.Unmarshal([]byte(`{"protocolVersion":1,"agentCapabilities":{"loadSession":true,"promptCapabilities":{"image":true,"audio":false,"embeddedContext":true}}}`), &full); err != nil {
		t.Fatal(err)
	}
	p := full.AgentCapabilities.PromptCapabilities
	if !p.Image || p.Audio || !p.EmbeddedContext || !full.AgentCapabilities.LoadSession {
		t.Errorf("capabilities = %+v", full.AgentCapabilities)
	}
	var none InitializeResult
	if err := json.Unmarshal([]byte(`{"protocolVersion":1}`), &none); err != nil {
		t.Fatal(err)
	}
	if none.AgentCapabilities.PromptCapabilities != (PromptCapabilities{}) {
		t.Errorf("no capabilities sent = %+v", none.AgentCapabilities.PromptCapabilities)
	}
}

// An available_commands_update carries the session's slash commands; any
// other update carries none. The first line of a real opencode capture is
// one (names and descriptions, no input hints).
func TestCommandsUpdate(t *testing.T) {
	raw := `{"sessionId":"s1","update":{"sessionUpdate":"available_commands_update","availableCommands":[` +
		`{"name":"web","description":"Search the web","input":{"hint":"query to search for"}},` +
		`{"name":"compact","description":"Compact the session"}]}}`
	cmds, ok := CommandsUpdate(json.RawMessage(raw))
	if !ok || len(cmds) != 2 {
		t.Fatalf("commands = %+v, %v", cmds, ok)
	}
	if cmds[0].Name != "web" || cmds[0].Description != "Search the web" || cmds[0].Input == nil || cmds[0].Input.Hint != "query to search for" {
		t.Errorf("web = %+v", cmds[0])
	}
	if cmds[1].Input != nil {
		t.Errorf("compact has an input: %+v", cmds[1].Input)
	}

	empty, ok := CommandsUpdate(json.RawMessage(`{"sessionId":"s1","update":{"sessionUpdate":"available_commands_update","availableCommands":[]}}`))
	if !ok || empty == nil || len(empty) != 0 {
		t.Errorf("an empty list = %#v, %v; want an empty, non-nil list", empty, ok)
	}
	if c, ok := CommandsUpdate(json.RawMessage(`{"sessionId":"s1","update":{"sessionUpdate":"agent_message_chunk","content":{"type":"text","text":"x"}}}`)); ok || c != nil {
		t.Errorf("a message chunk gave commands %+v, %v", c, ok)
	}
	if _, ok := CommandsUpdate(json.RawMessage(`not json`)); ok {
		t.Error("garbage gave commands")
	}

	b, err := os.ReadFile(filepath.Join("..", "providers", "testdata", "acp", "opencode-2.4.3-ok.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	var line struct {
		Update json.RawMessage `json:"update"`
	}
	if err := json.Unmarshal([]byte(strings.SplitN(string(b), "\n", 2)[0]), &line); err != nil {
		t.Fatal(err)
	}
	real, ok := CommandsUpdate(line.Update)
	if !ok || len(real) == 0 || real[0].Name != "init" || real[0].Description == "" {
		t.Errorf("opencode's commands = %+v, %v", real, ok)
	}
}
