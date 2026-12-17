package chat

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/acp"
	"github.com/Guria-Studio/orch/internal/show"
)

// fakeShow plays `orch mcp`'s side of the bridge inside the fake agent, from
// the variables session/new gave the server named orch. Prompts:
//
//	show env       → "env: <name>=<yes|no> …": which servers got the variables
//	show tasks     → a plain component; "shown: <outcome>"
//	show options   → a waiting Options; "shown: <outcome> <choice>"
//	show abandon   → a waiting Options the agent gives up on when the
//	                 client next sets an option (which it then answers)
//
// It reports whether text was one of these.
func fakeShow(text string, servers []acp.MCPServer, update func(map[string]any), in *bufio.Scanner) bool {
	if !strings.HasPrefix(text, "show ") {
		return false
	}
	say := func(s string) {
		update(map[string]any{"sessionUpdate": "agent_message_chunk", "content": map[string]string{"type": "text", "text": s}})
	}
	vars := map[string]string{}
	var names []string
	for _, srv := range servers {
		got := "no"
		for _, e := range srv.Env {
			if strings.HasPrefix(e.Name, "ORCH_SHOW_") {
				got = "yes"
				if srv.Name == "orch" {
					vars[e.Name] = e.Value
				}
			}
		}
		names = append(names, srv.Name+"="+got)
	}
	if text == "show env" {
		say("env: " + strings.Join(names, " "))
		return true
	}
	c, err := show.Dial(vars["ORCH_SHOW_SOCKET"], vars["ORCH_SHOW_TOKEN"])
	if err != nil {
		say("shown: no bridge: " + err.Error())
		return true
	}
	s := show.Shown{Component: show.Tasks, V: show.Version, At: "2026-12-17T10:00:00Z", Source: show.SourceOrch, Data: json.RawMessage(`{"filter":{},"total":0,"rows":[]}`)}
	if text != "show tasks" {
		s = show.Shown{Component: show.Options, V: show.Version, At: s.At, Source: show.SourceAgent, Wait: true,
			Data: json.RawMessage(`{"question":"Which?","choices":[{"id":"1","label":"A"},{"id":"2","label":"B"}]}`)}
	}
	ctx, abandon := context.WithCancel(context.Background())
	defer abandon()
	type res struct {
		r   show.Result
		err error
	}
	done := make(chan res, 1)
	go func() {
		r, err := c.Show(ctx, s)
		done <- res{r, err}
	}()
	if text == "show abandon" {
		for in.Scan() {
			var m struct {
				ID     *json.RawMessage `json:"id"`
				Method string           `json:"method"`
			}
			if json.Unmarshal(in.Bytes(), &m) == nil && m.Method == "session/set_config_option" {
				abandon()
				_ = json.NewEncoder(os.Stdout).Encode(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": map[string]any{}})
				break
			}
		}
	}
	r := <-done
	if r.err != nil {
		say("shown: error " + r.err.Error())
		return true
	}
	say(strings.TrimSpace(fmt.Sprintf("shown: %s %s", r.r.Outcome, r.r.Choice)))
	return true
}

func openShow(t *testing.T, mcp ...acp.MCPServer) (*Session, recorder) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	if mcp == nil {
		mcp = []acp.MCPServer{{Name: "orch", Command: "orch", Args: []string{"mcp"}, Env: []acp.EnvVar{{Name: "ORCH_PROJECT_ROOT", Value: "/p"}}}}
	}
	rec := make(recorder, 64)
	s, err := Open(context.Background(), Options{
		Argv: []string{exe}, Dir: t.TempDir(), Env: append(os.Environ(), "CHAT_FAKE_AGENT=1"),
		MCP: mcp, Show: true, Client: "orch-test", Version: "0", Emit: rec.emit,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s, rec
}

// said is the next agent message that starts with prefix.
func (r recorder) said(t *testing.T, prefix string) string {
	t.Helper()
	deadline := time.After(10 * time.Second)
	for {
		select {
		case e := <-r:
			if e.Kind != KindUpdate {
				continue
			}
			var u struct {
				Update struct {
					Content struct {
						Text string `json:"text"`
					} `json:"content"`
				} `json:"update"`
			}
			if json.Unmarshal(e.Update, &u) == nil && strings.HasPrefix(u.Update.Content.Text, prefix) {
				return u.Update.Content.Text
			}
		case <-deadline:
			t.Fatalf("the agent never said %q", prefix)
		}
	}
}

// The variables go to the server named orch, and to no other.
func TestShowVariablesOnlyOnTheOrchServer(t *testing.T) {
	s, rec := openShow(t,
		acp.MCPServer{Name: "other", Command: "x"},
		acp.MCPServer{Name: "orch", Command: "orch", Args: []string{"mcp"}},
	)
	if err := s.Send("show env"); err != nil {
		t.Fatal(err)
	}
	if got := rec.said(t, "env:"); got != "env: other=no orch=yes" {
		t.Errorf("said %q", got)
	}
}

// Without Show nothing is handed over.
func TestNoShowNoVariables(t *testing.T) {
	exe, _ := os.Executable()
	rec := make(recorder, 64)
	s, err := Open(context.Background(), Options{
		Argv: []string{exe}, Dir: t.TempDir(), Env: append(os.Environ(), "CHAT_FAKE_AGENT=1"),
		MCP: []acp.MCPServer{{Name: "orch", Command: "orch"}}, Emit: rec.emit,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	if err := s.Send("show env"); err != nil {
		t.Fatal(err)
	}
	if got := rec.said(t, "env:"); got != "env: orch=no" {
		t.Errorf("said %q", got)
	}
}

func TestAPlainShowEmitsOneEvent(t *testing.T) {
	s, rec := openShow(t)
	if err := s.Send("show tasks"); err != nil {
		t.Fatal(err)
	}
	e := rec.next(t, KindShow)
	if e.Show == nil || e.Show.ID == "" || e.Show.Component != show.Tasks || e.Show.Wait {
		t.Fatalf("show = %+v", e.Show)
	}
	if got := rec.said(t, "shown:"); got != "shown: shown" {
		t.Errorf("the agent got %q", got)
	}
	rec.next(t, KindTurnEnd)
	select {
	case e := <-rec:
		if e.Kind == KindShow || e.Kind == KindShowDone {
			t.Errorf("a second event: %+v", e)
		}
	default:
	}
}

// waiting starts a waiting Options and returns its show event.
func waiting(t *testing.T, s *Session, rec recorder, prompt string) Event {
	t.Helper()
	if err := s.Send(prompt); err != nil {
		t.Fatal(err)
	}
	e := rec.next(t, KindShow)
	if e.Show == nil || !e.Show.Wait || e.Show.ID == "" {
		t.Fatalf("show = %+v", e.Show)
	}
	return e
}

func TestAnsweringAWaitingShow(t *testing.T) {
	for _, c := range []struct{ answer, outcome, said string }{
		{"2", show.OutcomeChosen, "shown: chosen 2"},
		{show.Dismiss, show.OutcomeDismissed, "shown: dismissed"},
	} {
		t.Run(c.outcome, func(t *testing.T) {
			s, rec := openShow(t)
			e := waiting(t, s, rec, "show options")
			if err := s.Answer(e.Show.ID, "9"); err == nil {
				t.Error("Answer took a choice the show does not offer")
			}
			if err := s.Answer(e.Show.ID, c.answer); err != nil {
				t.Fatal(err)
			}
			d := rec.next(t, KindShowDone)
			wantChoice := c.answer
			if c.answer == show.Dismiss {
				wantChoice = ""
			}
			if d.Show == nil || d.Show.ID != e.Show.ID || d.Outcome != c.outcome || d.Choice != wantChoice {
				t.Errorf("show_done = %+v (show %+v)", d, d.Show)
			}
			if got := rec.said(t, "shown:"); got != c.said {
				t.Errorf("the agent got %q, want %q", got, c.said)
			}
			if err := s.Answer(e.Show.ID, c.answer); err == nil {
				t.Error("a second Answer was taken")
			}
		})
	}
}

func TestCancelReleasesAWaitingShow(t *testing.T) {
	s, rec := openShow(t)
	waiting(t, s, rec, "show options")
	if err := s.Cancel(); err != nil {
		t.Fatal(err)
	}
	if d := rec.next(t, KindShowDone); d.Outcome != show.OutcomeCancelled {
		t.Errorf("show_done = %+v", d)
	}
	if got := rec.said(t, "shown:"); got != "shown: cancelled" {
		t.Errorf("the agent got %q", got)
	}
}

func TestCloseReleasesAWaitingShow(t *testing.T) {
	s, rec := openShow(t)
	waiting(t, s, rec, "show options")
	if err := s.Close(); err != nil {
		t.Fatal(err)
	}
	if d := rec.next(t, KindShowDone); d.Outcome != show.OutcomeCancelled {
		t.Errorf("show_done = %+v", d)
	}
}

func TestAWaitingShowTimesOut(t *testing.T) {
	fire := make(chan func(), 1)
	defer func(f func(time.Duration, func()) func() bool) { showTimer = f }(showTimer)
	showTimer = func(d time.Duration, f func()) func() bool {
		if d != show.WaitTimeout {
			t.Errorf("timer of %s, want %s", d, show.WaitTimeout)
		}
		fire <- f
		return func() bool { return true }
	}
	s, rec := openShow(t)
	waiting(t, s, rec, "show options")
	(<-fire)()
	if d := rec.next(t, KindShowDone); d.Outcome != show.OutcomeTimedOut {
		t.Errorf("show_done = %+v", d)
	}
	if got := rec.said(t, "shown:"); got != "shown: timed_out" {
		t.Errorf("the agent got %q", got)
	}
}

// The agent giving up on the call (its MCP server closing the connection)
// ends the wait as cancelled.
func TestAnAbandonedShowIsCancelled(t *testing.T) {
	s, rec := openShow(t)
	waiting(t, s, rec, "show abandon")
	if err := s.SetOption(context.Background(), "model", "b"); err != nil {
		t.Fatal(err)
	}
	if d := rec.next(t, KindShowDone); d.Outcome != show.OutcomeCancelled {
		t.Errorf("show_done = %+v", d)
	}
}
