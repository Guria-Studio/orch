package remote

import (
	"context"
	"encoding/json"
	"slices"
	"sync"
	"testing"

	"github.com/Guria-Studio/orch/internal/acp"
	"github.com/Guria-Studio/orch/internal/chat"
	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// F8.2: the Agents methods past open/send/close/attach go to the server as
// their wire methods (they answered remote.protocol {part: agents} before),
// with their params, and bring its answer back.
func TestAgentsCallTheServerWithTheirParams(t *testing.T) {
	var mu sync.Mutex
	got := map[string]string{} // method → its params as sent
	answer := func(method string, result any) wire.Handler {
		return func(_ context.Context, params json.RawMessage) (any, error) {
			mu.Lock()
			got[method] = string(params)
			mu.Unlock()
			return result, nil
		}
	}
	state := chat.State{Options: []acp.ConfigOption{}, Modes: &acp.Modes{CurrentModeID: "code"}, Model: "large"}
	f := newFake(t, map[string]wire.Handler{
		wire.MethodAgentsIDs:      answer(wire.MethodAgentsIDs, []string{"fake", "claude"}),
		wire.MethodAgentsList:     answer(wire.MethodAgentsList, []workspace.AgentInfo{{ID: "claude", Name: "Claude", CLI: "claude"}}),
		wire.MethodChatSendBlocks: answer(wire.MethodChatSendBlocks, nil),
		wire.MethodChatSetOption:  answer(wire.MethodChatSetOption, nil),
		wire.MethodChatSetMode:    answer(wire.MethodChatSetMode, nil),
		wire.MethodChatCancel:     answer(wire.MethodChatCancel, nil),
		wire.MethodChatState:      answer(wire.MethodChatState, state),
	})
	a := f.c.Agents()

	ids, err := a.IDs(ctxT(t), "/srv/p")
	if err != nil || !slices.Equal(ids, []string{"fake", "claude"}) {
		t.Errorf("IDs = %q, %v", ids, err)
	}
	list, err := a.List(ctxT(t), "/srv/p")
	if err != nil || len(list) != 1 || list[0].ID != "claude" || list[0].CLI != "claude" {
		t.Errorf("List = %+v, %v", list, err)
	}
	if err := a.SendBlocks(ctxT(t), "s1", []workspace.PromptBlock{{Kind: "text", Text: "hi"}, {Kind: "resource_link", Path: "a.go"}}); err != nil {
		t.Errorf("SendBlocks: %v", err)
	}
	if err := a.SetOption(ctxT(t), "s1", "model", "large"); err != nil {
		t.Errorf("SetOption: %v", err)
	}
	if err := a.SetMode(ctxT(t), "s1", "code"); err != nil {
		t.Errorf("SetMode: %v", err)
	}
	if err := a.Cancel(ctxT(t), "s1"); err != nil {
		t.Errorf("Cancel: %v", err)
	}
	st, err := a.State(ctxT(t), "s1")
	if err != nil || st.Modes == nil || st.Modes.CurrentModeID != "code" || st.Model != "large" {
		t.Errorf("State = %+v, %v", st, err)
	}

	mu.Lock()
	defer mu.Unlock()
	for method, want := range map[string]string{
		wire.MethodAgentsIDs:      `{"dir":"/srv/p"}`,
		wire.MethodAgentsList:     `{"dir":"/srv/p"}`,
		wire.MethodChatSendBlocks: `{"id":"s1","blocks":[{"kind":"text","text":"hi"},{"kind":"resource_link","path":"a.go"}]}`,
		wire.MethodChatSetOption:  `{"id":"s1","category":"model","value":"large"}`,
		wire.MethodChatSetMode:    `{"id":"s1","mode":"code"}`,
		wire.MethodChatCancel:     `{"id":"s1"}`,
		wire.MethodChatState:      `{"id":"s1"}`,
	} {
		if got[method] != want {
			t.Errorf("%s params = %s, want %s", method, got[method], want)
		}
	}
}

// A Link's Agents answer remote.offline for them while it is not connected,
// as for the rest of a conversation.
func TestLinkAgentsAreOfflineWhileReconnecting(t *testing.T) {
	h := newLinkHarness(t, fixed(0.5))
	h.tr.cut()
	h.until(t, "reconnecting", StateReconnecting, 1)
	a := h.link.Agents()
	for name, err := range map[string]error{
		"IDs":        func() error { _, err := a.IDs(ctxT(t), "/srv/p"); return err }(),
		"List":       func() error { _, err := a.List(ctxT(t), "/srv/p"); return err }(),
		"SendBlocks": a.SendBlocks(ctxT(t), "s1", []workspace.PromptBlock{{Kind: "text", Text: "hi"}}),
		"SetOption":  a.SetOption(ctxT(t), "s1", "model", "large"),
		"SetMode":    a.SetMode(ctxT(t), "s1", "code"),
		"Cancel":     a.Cancel(ctxT(t), "s1"),
		"State":      func() error { _, err := a.State(ctxT(t), "s1"); return err }(),
	} {
		if !isCode(err, "remote.offline") {
			t.Errorf("%s while reconnecting = %v, want remote.offline", name, err)
		}
	}
}
