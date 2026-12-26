package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/workspace/local"
)

// storeService is a ChatService that keeps its conversations in dir and
// whose events go to the returned channel.
func storeService(t *testing.T, dir, root string) (*ChatService, events) {
	t.Helper()
	c := newChatService()
	admitChat(t, c, root)
	c.dir = dir
	ev := make(events, 64)
	c.emit = func(name string, data any) {
		if name == "chat" {
			ev <- data.(ChatEvent)
		}
	}
	t.Cleanup(func() { _ = c.ServiceShutdown() })
	return c, ev
}

// finishTurn sends text and answers the turn's permission card, to its end;
// it returns the turn's first update.
func finishTurn(t *testing.T, c *ChatService, ev events, id, text string) string {
	t.Helper()
	if err := c.Send(id, text); err != nil {
		t.Fatal(err)
	}
	u := ev.next(t, "update")
	p := ev.next(t, "permission")
	if err := c.Answer(id, p.Event.Permission.ID, "yes"); err != nil {
		t.Fatal(err)
	}
	ev.next(t, "turn_end")
	return string(u.Event.Update)
}

// A conversation survives the app: saved while it runs, listed by the next
// launch without an agent, continued with session/load under the same id
// (the replayed history is no event), and gone once the person closes it.
func TestConversationsSurviveARestart(t *testing.T) {
	fakeOnPath(t)
	t.Setenv("DESKTOP_FAKE_LOAD", "1")
	root := filepath.Join(t.TempDir(), "p")
	copyProject(t, root)
	dir := filepath.Join(t.TempDir(), "conversations")

	c, ev := storeService(t, dir, root)
	if got, err := c.Saved(); err != nil || len(got) != 0 {
		t.Fatalf("Saved before any = %+v, %v", got, err)
	}
	o, err := c.Open(root, "fake/b")
	if err != nil {
		t.Fatal(err)
	}
	finishTurn(t, c, ev, o.ID, "hi")
	items := `[{"kind":"user","text":"hi"},{"kind":"agent","text":"echo: hi"}]`
	if err := c.Save(o.ID, "hi", json.RawMessage(items)); err != nil {
		t.Fatal(err)
	}
	for _, bad := range []string{"../../x", "", "ABCDEF0123456789", "0123456789abcdef"} {
		if err := c.Save(bad, "t", json.RawMessage("[]")); err == nil {
			t.Errorf("Save(%q) of no conversation was taken", bad)
		}
	}
	if err := c.Save(o.ID, "hi", json.RawMessage(`{"not":"a list"}`)); err == nil {
		t.Error("Save took items that are no list")
	}
	_ = c.ServiceShutdown() // the app quits: the conversation stays

	c, ev = storeService(t, dir, root)
	saved, err := c.Saved()
	if err != nil || len(saved) != 1 {
		t.Fatalf("Saved after a restart = %+v, %v", saved, err)
	}
	sv := saved[0]
	if sv.ID != o.ID || sv.Folder != root || sv.Agent != "fake" || sv.AgentName != "fake 1.0" || sv.SessionID != "s1" || sv.Title != "hi" || sv.CreatedAt == "" || string(sv.Items) != items {
		t.Errorf("saved = %+v", sv)
	}
	if len(c.sessions) != 0 {
		t.Error("listing the saved conversations started an agent")
	}

	starts := filepath.Join(t.TempDir(), "starts")
	t.Setenv("DESKTOP_FAKE_STARTS", starts)
	r, err := c.Resume(o.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !r.Resumed || r.ID != o.ID || r.Agent != "fake" {
		t.Errorf("resumed = %+v", r)
	}
	// A page that was reloaded resumes what is still running.
	if again, err := c.Resume(o.ID); err != nil || !again.Resumed || again.ID != o.ID {
		t.Errorf("Resume twice = %+v, %v", again, err)
	}
	if n := agentStarts(t, starts); n != 1 {
		t.Errorf("%d agents started, want 1", n)
	}
	if u := finishTurn(t, c, ev, o.ID, "again"); !strings.Contains(u, "echo: again") {
		t.Errorf("first update after the resume = %s", u)
	}
	if err := c.Save(o.ID, "hi", json.RawMessage(`[]`)); err != nil {
		t.Fatal(err)
	}
	if again, _ := c.Saved(); len(again) != 1 || again[0].CreatedAt != sv.CreatedAt || string(again[0].Items) != "[]" {
		t.Errorf("saved again = %+v", again)
	}

	if err := c.Close(o.ID); err != nil {
		t.Fatal(err)
	}
	if left, _ := c.Saved(); len(left) != 0 {
		t.Errorf("a closed conversation is still saved: %+v", left)
	}
	if err := c.Save(o.ID, "hi", json.RawMessage(`[]`)); err == nil {
		t.Error("Save brought a closed conversation back")
	}
	if _, err := c.Resume(o.ID); err == nil {
		t.Error("Resume of a closed conversation")
	}
}

// writeSaved puts a saved conversation of the fake agent in dir.
func writeSaved(t *testing.T, dir, id, root, session string) {
	t.Helper()
	b, err := json.Marshal(SavedConversation{ID: id, Folder: root, Agent: "fake", SessionID: session, Title: "old", CreatedAt: "2026-01-02T03:04:05Z", Items: json.RawMessage("[]")})
	if err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, id+".json"), b, 0o600); err != nil {
		t.Fatal(err)
	}
}

// A session the agent cannot load, and an agent that loads none (the fake
// exits if it is sent session/load then), start a new session under the
// same conversation; the next save keeps the new session's id. A saved file
// that does not read hides that conversation only. A saved conversation can
// be closed without ever starting its agent.
func TestResumeStartsAfreshWhenItCannotLoad(t *testing.T) {
	fakeOnPath(t)
	root := filepath.Join(t.TempDir(), "p")
	copyProject(t, root)
	dir := t.TempDir()
	const lost, plain, idle = "00000000000000aa", "00000000000000bb", "00000000000000cc"
	writeSaved(t, dir, lost, root, "gone")
	writeSaved(t, dir, plain, root, "s1")
	writeSaved(t, dir, idle, root, "s1")
	if err := os.WriteFile(filepath.Join(dir, "00000000000000dd.json"), []byte("{broken"), 0o600); err != nil {
		t.Fatal(err)
	}
	c, _ := storeService(t, dir, root)
	if saved, err := c.Saved(); err != nil || len(saved) != 3 {
		t.Fatalf("Saved = %+v, %v", saved, err)
	}

	r, err := c.Resume(plain) // no loadSession
	if err != nil || r.Resumed || r.ID != plain {
		t.Fatalf("resume without loadSession = %+v, %v", r, err)
	}

	t.Setenv("DESKTOP_FAKE_LOAD", "1")
	r, err = c.Resume(lost)
	if err != nil || r.Resumed || r.ID != lost {
		t.Fatalf("resume of a session the agent lost = %+v, %v", r, err)
	}
	if err := c.Save(lost, "old", json.RawMessage("[]")); err != nil {
		t.Fatal(err)
	}
	sv, err := readSaved(filepath.Join(dir, lost+".json"))
	if err != nil || sv.SessionID != "s1" || sv.CreatedAt != "2026-01-02T03:04:05Z" {
		t.Errorf("saved after the fresh session = %+v, %v", sv, err)
	}

	if err := c.Close(idle); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(dir, idle+".json")); !os.IsNotExist(err) {
		t.Errorf("a saved conversation closed without its agent is still there: %v", err)
	}
}

// A conversation that runs on a server is saved with its server and session
// and reads back the same; a file written before F8 has neither and loads
// unchanged, as a local conversation.
func TestSavedConversationKeepsServerAndSession(t *testing.T) {
	dir := t.TempDir()
	want := SavedConversation{
		ID: "0badc0de:s-7", Folder: "remote://0badc0de/srv/app", Agent: "claude-acp", AgentName: "claude 1.0",
		Server: "0badc0de", Session: "s-7", Title: "t", CreatedAt: "2026-01-02T03:04:05Z", UpdatedAt: "2026-01-02T03:04:05Z",
		Items: json.RawMessage(`[{"kind":"user","text":"hi"}]`),
	}
	c := &ChatService{dir: dir}
	path, err := c.savedPath(want.ID)
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(want)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := c.Saved()
	if err != nil || len(got) != 1 {
		t.Fatalf("Saved = %+v, %v", got, err)
	}
	if got[0].ID != want.ID || got[0].Server != want.Server || got[0].Session != want.Session || got[0].Folder != want.Folder {
		t.Errorf("saved = %+v, want %+v", got[0], want)
	}
	if !strings.Contains(string(b), `"server":"0badc0de"`) || !strings.Contains(string(b), `"session":"s-7"`) {
		t.Errorf("file = %s", b)
	}
	for _, bad := range []string{"0badc0de:", "0badc0de:../x", "0badc0de:a/b"} {
		if _, err := c.savedPath(bad); err == nil {
			t.Errorf("savedPath(%q) was taken", bad)
		}
	}

	// A file from before F8: no server, no session, and neither is written
	// back for it.
	old := `{"id":"00000000000000aa","folder":"/p","agent":"fake","sessionId":"s1","title":"old","createdAt":"2026-01-01T00:00:00Z","updatedAt":"2026-01-01T00:00:00Z","items":[]}`
	if err := os.WriteFile(filepath.Join(dir, "00000000000000aa.json"), []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	got, err = c.Saved()
	if err != nil || len(got) != 2 {
		t.Fatalf("Saved with an old file = %+v, %v", got, err)
	}
	var sv SavedConversation
	for _, g := range got {
		if g.ID == "00000000000000aa" {
			sv = g
		}
	}
	if sv.Server != "" || sv.Session != "" || sv.SessionID != "s1" || sv.Title != "old" {
		t.Errorf("old file = %+v", sv)
	}
	out, _ := json.Marshal(sv)
	if strings.Contains(string(out), `"server"`) || strings.Contains(string(out), `"session":`) {
		t.Errorf("an old conversation gained %s", out)
	}
}

// agentStarts is how many fake agents wrote to DESKTOP_FAKE_STARTS' file.
func agentStarts(t *testing.T, path string) int {
	t.Helper()
	b, err := os.ReadFile(path) // #nosec G304 -- the test's own file
	if err != nil {
		t.Fatal(err)
	}
	return strings.Count(string(b), "\n")
}

// Two Resume calls of one conversation at once (a page reloaded while the
// first was still starting the agent) start one agent, and both get it.
func TestResumeAtOnceStartsOneAgent(t *testing.T) {
	fakeOnPath(t)
	root := filepath.Join(t.TempDir(), "p")
	copyProject(t, root)
	dir := t.TempDir()
	const id = "00000000000000aa"
	writeSaved(t, dir, id, root, "s1")
	starts := filepath.Join(t.TempDir(), "starts")
	t.Setenv("DESKTOP_FAKE_STARTS", starts)
	c, ev := storeService(t, dir, root)
	errs := make(chan error, 2)
	for range 2 {
		go func() {
			o, err := c.Resume(id)
			if err == nil && o.ID != id {
				err = fmt.Errorf("resumed as %q", o.ID)
			}
			errs <- err
		}()
	}
	for range 2 {
		if err := <-errs; err != nil {
			t.Error(err)
		}
	}
	if n := agentStarts(t, starts); n != 1 {
		t.Errorf("%d agents started, want 1", n)
	}
	finishTurn(t, c, ev, id, "hi")
}

// A conversation whose agent ended on its own is no longer live, and resumes
// with a new agent under the same id.
func TestResumeAfterTheAgentExited(t *testing.T) {
	fakeOnPath(t)
	root := filepath.Join(t.TempDir(), "p")
	copyProject(t, root)
	c, ev := storeService(t, t.TempDir(), root)
	o, err := c.Open(root, "fake")
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Save(o.ID, "t", json.RawMessage("[]")); err != nil {
		t.Fatal(err)
	}
	if err := c.Send(o.ID, "die"); err != nil {
		t.Fatal(err)
	}
	ev.next(t, "ended")
	if got, err := c.Live(); err != nil || len(got) != 0 {
		t.Errorf("Live after the agent exited = %+v, %v", got, err)
	}
	r, err := c.Resume(o.ID)
	if err != nil || r.Resumed || r.ID != o.ID {
		t.Fatalf("Resume after the agent exited = %+v, %v", r, err)
	}
	finishTurn(t, c, ev, o.ID, "again")
}

// An agent that ended on its own may still be delivering its last events
// when the conversation is resumed: its "ended" does not reach the new one.
func TestResumeDropsTheDeadAgentsLastEvents(t *testing.T) {
	fakeOnPath(t)
	root := filepath.Join(t.TempDir(), "p")
	copyProject(t, root)
	c, _ := storeService(t, t.TempDir(), root)
	held, release := make(chan struct{}), make(chan struct{})
	var ended atomic.Int32
	var once sync.Once
	c.emit = func(_ string, data any) {
		switch data.(ChatEvent).Event.Kind {
		case "turn_end":
			once.Do(func() { close(held); <-release })
		case "ended":
			ended.Add(1)
		}
	}
	o, err := c.Open(root, "fake")
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Save(o.ID, "t", json.RawMessage("[]")); err != nil {
		t.Fatal(err)
	}
	s, err := c.session(o.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.Send(o.ID, "die"); err != nil {
		t.Fatal(err)
	}
	<-held // "ended" is behind this turn_end
	for deadline := time.After(10 * time.Second); ; {
		if _, err := c.local.Busy(s.id); errors.Is(err, local.ErrNoChat) {
			break
		}
		select {
		case <-deadline:
			t.Fatal("the agent did not end")
		default:
			runtime.Gosched()
		}
	}
	if _, err := c.Resume(o.ID); err != nil {
		t.Fatal(err)
	}
	close(release)
	_ = c.ServiceShutdown() // waits for the dead agent's events
	if n := ended.Load(); n != 0 {
		t.Errorf("%d ended events reached the resumed conversation", n)
	}
}

// Deleting a conversation while its agent starts leaves nothing running: the
// agent is closed once it started.
func TestCloseWhileResumeStarts(t *testing.T) {
	fakeOnPath(t)
	root := filepath.Join(t.TempDir(), "p")
	copyProject(t, root)
	dir := t.TempDir()
	const id = "00000000000000aa"
	writeSaved(t, dir, id, root, "s1")
	gate := filepath.Join(t.TempDir(), "gate")
	for _, end := range []string{".here", ".go"} {
		if err := syscall.Mkfifo(gate+end, 0o600); err != nil {
			t.Fatal(err)
		}
	}
	t.Setenv("DESKTOP_FAKE_GATE", gate)
	c, _ := storeService(t, dir, root)
	resumed, closed := make(chan error, 1), make(chan error, 1)
	go func() {
		_, err := c.Resume(id)
		resumed <- err
	}()
	if _, err := os.ReadFile(gate + ".here"); err != nil { // #nosec G304 -- the test's FIFO
		t.Fatal(err)
	}
	go func() { closed <- c.Close(id) }()
	// The person's delete has reached the disk; only then does the agent
	// finish starting.
	for deadline := time.After(10 * time.Second); ; {
		if _, err := os.Stat(filepath.Join(dir, id+".json")); errors.Is(err, fs.ErrNotExist) {
			break
		}
		select {
		case <-deadline:
			t.Fatal("the saved conversation was not removed")
		default:
			runtime.Gosched()
		}
	}
	if err := os.WriteFile(gate+".go", nil, 0o600); err != nil {
		t.Fatal(err)
	}
	for name, ch := range map[string]chan error{"Resume": resumed, "Close": closed} {
		select {
		case err := <-ch:
			if err != nil {
				t.Errorf("%s: %v", name, err)
			}
		case <-time.After(20 * time.Second):
			t.Fatalf("%s did not return", name)
		}
	}
	if live, err := c.Live(); err != nil || len(live) != 0 {
		t.Errorf("Live after deleting = %+v, %v", live, err)
	}
	if saved, err := c.Saved(); err != nil || len(saved) != 0 {
		t.Errorf("Saved after deleting = %+v, %v", saved, err)
	}
	if err := c.Send(id, "hi"); err == nil || !strings.Contains(err.Error(), "no conversation") {
		t.Errorf("Send after deleting: %v", err)
	}
}

// The save after an agent ended on its own keeps its session, which the next
// Resume loads; when the agent refuses it, the save after that keeps the new
// session.
func TestSaveAfterTheAgentExitedKeepsItsSession(t *testing.T) {
	for _, tc := range []struct {
		name    string
		refuse  bool
		session string
	}{
		{"loaded again", false, "s1"},
		{"refused, a new one", true, "s2"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			fakeOnPath(t)
			t.Setenv("DESKTOP_FAKE_LOAD", "1")
			root := filepath.Join(t.TempDir(), "p")
			copyProject(t, root)
			dir := t.TempDir()
			c, ev := storeService(t, dir, root)
			o, err := c.Open(root, "fake")
			if err != nil {
				t.Fatal(err)
			}
			save := func(want string) {
				t.Helper()
				if err := c.Save(o.ID, "t", json.RawMessage("[]")); err != nil {
					t.Fatal(err)
				}
				sv, err := readSaved(filepath.Join(dir, o.ID+".json"))
				if err != nil || sv.SessionID != want {
					t.Errorf("saved session = %q, %v, want %q", sv.SessionID, err, want)
				}
			}
			save("s1")
			if err := c.Send(o.ID, "die"); err != nil {
				t.Fatal(err)
			}
			ev.next(t, "ended")
			save("s1")
			if tc.refuse {
				t.Setenv("DESKTOP_FAKE_REFUSE_LOAD", "1")
				t.Setenv("DESKTOP_FAKE_NEW_SESSION", "s2")
			}
			r, err := c.Resume(o.ID)
			if err != nil || r.Resumed == tc.refuse {
				t.Fatalf("Resume = %+v, %v", r, err)
			}
			save(tc.session)
		})
	}
}
