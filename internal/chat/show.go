package chat

import (
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"time"

	"github.com/Guria-Studio/orch/internal/acp"
	"github.com/Guria-Studio/orch/internal/show"
)

// The show bridge (docs/arch/004-generative-ui.md, C4). With Options.Show
// the session listens on a socket of its own and hands its path and token
// to the MCP server named orch, whose orch_show tool sends each component
// it resolves there. A component becomes a show event; an Options that
// waits for the person becomes a pending entry in the table permission
// requests use, released by Answer, Cancel, Close, its WaitTimeout or the
// MCP side hanging up, each release a show_done event and the outcome
// written back on the bridge.

// showTimer starts a waiting show's timer: f after d, unless the returned
// stop is called first. Tests replace it.
var showTimer = func(d time.Duration, f func()) (stop func() bool) { return time.AfterFunc(d, f).Stop }

// openBridge starts the bridge and returns servers with its variables on
// the entry named orch. Without such an entry there is nobody to hand it
// to, and no bridge is opened.
func (s *Session) openBridge(servers []acp.MCPServer) ([]acp.MCPServer, error) {
	i := slices.IndexFunc(servers, func(m acp.MCPServer) bool { return m.Name == "orch" })
	if i < 0 {
		return servers, nil
	}
	b, err := show.Listen("")
	if err != nil {
		return nil, fmt.Errorf("chat: %w", err)
	}
	s.bridge = b
	out := slices.Clone(servers)
	env := slices.DeleteFunc(slices.Clone(out[i].Env), func(e acp.EnvVar) bool {
		return e.Name == show.EnvSocket || e.Name == show.EnvToken
	})
	out[i].Env = append(env, acp.EnvVar{Name: show.EnvSocket, Value: b.Socket()}, acp.EnvVar{Name: show.EnvToken, Value: b.Token()})
	go s.serveShows(b)
	return out, nil
}

func (s *Session) closeBridge() {
	if s.bridge != nil {
		_ = s.bridge.Close()
	}
}

// serveShows takes the bridge's requests until the session ends.
func (s *Session) serveShows(b *show.Bridge) {
	for {
		select {
		case <-s.ctx.Done():
			return
		case r := <-b.Requests():
			s.onShow(r)
		}
	}
}

// onShow turns a request into a show event: answered at once, or, for one
// that waits, once the person (or something else) releases it.
func (s *Session) onShow(r *show.Request) {
	s.mu.Lock()
	if s.closed || (r.Shown.Wait && s.cancelled) {
		s.mu.Unlock()
		_ = r.Reply(show.OutcomeCancelled, "")
		return
	}
	s.nextID++
	r.Shown.ID = strconv.Itoa(s.nextID)
	shown := r.Shown
	if !shown.Wait {
		s.mu.Unlock()
		s.emit(Event{Kind: KindShow, Show: &shown})
		_ = r.Reply(show.OutcomeShown, "")
		return
	}
	p := &pending{shown: &shown, answer: make(chan answer, 1)}
	s.pending[shown.ID] = p
	s.shows.Add(1)
	s.mu.Unlock()
	s.emit(Event{Kind: KindShow, Show: &shown})
	stop := showTimer(show.WaitTimeout, func() { s.release(shown.ID, answer{outcome: show.OutcomeTimedOut}) })
	go func() {
		defer s.shows.Done()
		var a answer
		select {
		case a = <-p.answer:
		case <-r.Closed():
			// The agent gave up on the call (D5).
			s.release(shown.ID, answer{outcome: show.OutcomeCancelled})
			a = <-p.answer
		}
		stop()
		_ = r.Reply(a.outcome, a.choice)
	}()
}

// answerShow releases a waiting show with the person's choice: one of its
// choice ids, or show.Dismiss for "None of these".
func (s *Session) answerShow(p *pending, choice string) error {
	if choice == show.Dismiss {
		s.release(p.shown.ID, answer{outcome: show.OutcomeDismissed})
		return nil
	}
	var data show.OptionsData
	_ = json.Unmarshal(p.shown.Data, &data) // checked by orch mcp; a bad one offers nothing
	if !slices.ContainsFunc(data.Choices, func(c show.Choice) bool { return c.ID == choice }) {
		return fmt.Errorf("chat: show %q offers no choice %q", p.shown.ID, choice)
	}
	s.release(p.shown.ID, answer{choice: choice, outcome: show.OutcomeChosen})
	return nil
}
