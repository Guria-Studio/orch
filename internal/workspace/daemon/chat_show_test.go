package daemon

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/acp"
	"github.com/Guria-Studio/orch/internal/chat"
	"github.com/Guria-Studio/orch/internal/show"
	"github.com/Guria-Studio/orch/internal/workspace/local"
	"github.com/Guria-Studio/orch/internal/workspace/remote"
)

// F9.4.T1: a waiting Options on a server is kept by the daemon's chat log
// as a permission request is, replayed on every attach until answered, and
// answered through chat.answer (arch 004, C5, D4).

// attachShow plays `orch mcp`'s side of the bridge in attachAgent, from the
// variables session/new gave the server named orch: "show" sends a plain
// Tasks component, "ask" a waiting Options; either then says "shown:
// <outcome> <choice>". It reports whether text was one of these.
func attachShow(text string, servers []acp.MCPServer, say func(string)) bool {
	if text != "show" && text != "ask" {
		return false
	}
	vars := map[string]string{}
	for _, srv := range servers {
		if srv.Name == "orch" {
			for _, e := range srv.Env {
				vars[e.Name] = e.Value
			}
		}
	}
	c, err := show.Dial(vars[show.EnvSocket], vars[show.EnvToken])
	if err != nil {
		say("shown: no bridge: " + err.Error())
		return true
	}
	s := show.Shown{Component: show.Tasks, V: show.Version, At: "2026-12-17T10:00:00Z", Source: show.SourceOrch, Data: json.RawMessage(`{"filter":{},"total":0,"rows":[]}`)}
	if text == "ask" {
		s = show.Shown{Component: show.Options, V: show.Version, At: s.At, Source: show.SourceAgent, Wait: true,
			Data: json.RawMessage(`{"question":"Which?","choices":[{"id":"1","label":"A"},{"id":"2","label":"B"}]}`)}
	}
	r, err := c.Show(context.Background(), s)
	if err != nil {
		say("shown: error " + err.Error())
		return true
	}
	say(strings.TrimSpace("shown: " + r.Outcome + " " + r.Choice))
	return true
}

// showFixture is attachFixture with an installed orch, so the conversation
// hands the agent an `orch` MCP server and, with it, the bridge.
func showFixture(t *testing.T) (fixture, *remote.Client, string) {
	t.Helper()
	f, c, dir := attachFixture(t, nowClock{})
	bin := local.CurrentDir(os.Getenv("HOME"))
	if err := os.MkdirAll(bin, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "orch"), []byte("#!/bin/sh\nexit 0\n"), 0o700); err != nil { // #nosec G306 -- a test stub
		t.Fatal(err)
	}
	return f, c, dir
}

func showsOf(cl *chatLog) []show.Shown {
	_, _, s := cl.snapshot()
	return s
}

func TestAWaitingShowIsReplayedUntilAnswered(t *testing.T) {
	f, c, dir := showFixture(t)
	agents := c.Agents()
	opened, err := agents.Open(trusted(t), dir, "fake", "")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = agents.Close(ctxT(t), opened.ID) })
	id := opened.ID

	// Attached: the show arrives live.
	rec := newChatRec()
	detach, err := agents.Attach(ctxT(t), id, 0, rec.sink)
	if err != nil {
		t.Fatalf("Attach: %v", err)
	}
	if err := agents.Send(ctxT(t), id, "ask"); err != nil {
		t.Fatalf("Send: %v", err)
	}
	var asked string
	for asked == "" {
		ch := rec.next(t, "the show")
		if ch.Event.Kind == chat.KindShow && ch.Event.Show != nil && ch.Event.Show.Wait {
			asked = ch.Event.Show.ID
		}
	}
	waitLog(t, f, id, "the waiting show in the log", func(cl *chatLog) bool { return len(showsOf(cl)) == 1 })
	cl := logOf(t, f, id)
	acked := cl.log.Last()
	waitLog(t, f, id, "the client's ack", func(cl *chatLog) bool { return cl.log.Acked() >= acked })
	detach()

	// Reattach from the start and from the last ack: delivered again,
	// unanswered, after the state.
	for _, from := range []int64{0, acked + 1} {
		rec := newChatRec()
		detach, err := agents.Attach(ctxT(t), id, from, rec.sink)
		if err != nil {
			t.Fatalf("Attach from %d: %v", from, err)
		}
		for {
			ch := rec.next(t, "the replayed show")
			if ch.Seq == 0 && ch.Event.Kind == chat.KindShow {
				if ch.Event.Show == nil || ch.Event.Show.ID != asked || !ch.Event.Show.Wait {
					t.Fatalf("from %d: replayed %+v", from, ch.Event.Show)
				}
				break
			}
		}
		detach()
	}

	// chat.answer with its id reaches the agent.
	rec = newChatRec()
	detach, err = agents.Attach(ctxT(t), id, acked+1, rec.sink)
	if err != nil {
		t.Fatal(err)
	}
	if err := agents.Answer(ctxT(t), id, asked, "1"); err != nil {
		t.Fatalf("Answer: %v", err)
	}
	var said string
	for said == "" {
		ch := rec.next(t, "the agent's answer")
		if strings.HasPrefix(updateText(ch), "shown:") {
			said = updateText(ch)
		}
		if ch.Event.Kind == chat.KindShowDone && ch.Event.Outcome != show.OutcomeChosen {
			t.Errorf("show_done = %+v", ch.Event)
		}
	}
	if said != "shown: chosen 1" {
		t.Errorf("the agent got %q", said)
	}
	rec.untilTurnEnd(t)
	detach()
	if s := showsOf(cl); len(s) != 0 {
		t.Fatalf("shows after the answer = %+v", s)
	}

	// Answered: a new attach does not offer it again.
	rec = newChatRec()
	detach, err = agents.Attach(ctxT(t), id, cl.log.Last()+1, rec.sink)
	if err != nil {
		t.Fatal(err)
	}
	defer detach()
	if st := rec.next(t, "the state"); st.Event.Kind != chat.KindState {
		t.Fatalf("first = %+v, want the state", st)
	}
	if err := agents.Send(ctxT(t), id, "hello"); err != nil {
		t.Fatal(err)
	}
	for _, ch := range rec.untilTurnEnd(t) {
		if ch.Event.Kind == chat.KindShow {
			t.Errorf("the answered show came back: %+v", ch)
		}
	}
}

func TestAPlainShowIsNeverPending(t *testing.T) {
	f, c, dir := showFixture(t)
	agents := c.Agents()
	opened, err := agents.Open(trusted(t), dir, "fake", "")
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	t.Cleanup(func() { _ = agents.Close(ctxT(t), opened.ID) })
	rec := newChatRec()
	detach, err := agents.Attach(ctxT(t), opened.ID, 0, rec.sink)
	if err != nil {
		t.Fatal(err)
	}
	defer detach()
	if err := agents.Send(ctxT(t), opened.ID, "show"); err != nil {
		t.Fatal(err)
	}
	saw := false
	for _, ch := range rec.untilTurnEnd(t) {
		saw = saw || ch.Event.Kind == chat.KindShow
		if strings.HasPrefix(updateText(ch), "shown:") && updateText(ch) != "shown: shown" {
			t.Errorf("the agent got %q", updateText(ch))
		}
	}
	if !saw {
		t.Error("no show event")
	}
	if s := showsOf(logOf(t, f, opened.ID)); len(s) != 0 {
		t.Errorf("a plain show is pending: %+v", s)
	}
}
