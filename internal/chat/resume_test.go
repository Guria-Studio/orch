package chat

import (
	"context"
	"os"
	"strings"
	"testing"
)

// resume opens a session that continues id.
func resume(t *testing.T, id string, env ...string) (*Session, recorder) {
	t.Helper()
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	rec := make(recorder, 64)
	s, err := Open(context.Background(), Options{
		Argv: []string{exe}, Dir: t.TempDir(), Env: append(append(os.Environ(), "CHAT_FAKE_AGENT=1"), env...),
		Client: "orch-test", Version: "0", Emit: rec.emit, Resume: id,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = s.Close() })
	return s, rec
}

// turn sends text and returns every update of the turn, to its end.
func turn(t *testing.T, s *Session, rec recorder, text string) string {
	t.Helper()
	if err := s.Send(text); err != nil {
		t.Fatal(err)
	}
	var updates []string
	for {
		e := <-rec
		switch e.Kind {
		case KindUpdate:
			updates = append(updates, string(e.Update))
		case KindPermission:
			if err := s.Answer(e.Permission.ID, "yes"); err != nil {
				t.Fatal(err)
			}
		case KindTurnEnd:
			return strings.Join(updates, "\n")
		}
	}
}

// session/load continues the session by its id. The history the agent
// replays is no event (the window shows its saved transcript already), but
// the state it carries is kept; the next turn's updates are events again.
func TestResumeLoadsTheSession(t *testing.T) {
	s, rec := resume(t, "known")
	if !s.Resumed() || s.ID() != "known" {
		t.Fatalf("resumed = %v, id = %q", s.Resumed(), s.ID())
	}
	if st := s.State(); st.Usage == nil || st.Usage.Used != 700 {
		t.Errorf("usage after the replay = %+v", st.Usage)
	}
	got := turn(t, s, rec, "hi")
	if strings.Contains(got, "earlier") {
		t.Errorf("the replay reached the window:\n%s", got)
	}
	if !strings.Contains(got, "echo: hi") {
		t.Errorf("the turn's updates = %s", got)
	}
}

// A session the agent cannot load becomes a new one, with nothing of the
// failed replay left in it or shown.
func TestResumeFallsBackToANewSession(t *testing.T) {
	s, rec := resume(t, "gone")
	if s.Resumed() || s.ID() != "s1" {
		t.Fatalf("resumed = %v, id = %q", s.Resumed(), s.ID())
	}
	if st := s.State(); st.Usage != nil || len(st.Options) != 1 {
		t.Errorf("state after a failed load = %+v", st)
	}
	if got := turn(t, s, rec, "hi"); strings.Contains(got, "earlier") || !strings.Contains(got, "echo: hi") {
		t.Errorf("the turn's updates = %s", got)
	}
}

// An agent that did not say loadSession is never sent session/load (the
// fake exits on one): it gets a new session.
func TestResumeWithoutLoadSession(t *testing.T) {
	s, _ := resume(t, "known", "CHAT_FAKE_NO_LOAD=1")
	if s.Resumed() || s.ID() != "s1" {
		t.Fatalf("resumed = %v, id = %q", s.Resumed(), s.ID())
	}
}
