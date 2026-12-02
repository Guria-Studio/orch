package main

import (
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// storeService is a ChatService that keeps its conversations in dir and
// whose events go to the returned channel.
func storeService(t *testing.T, dir string) (*ChatService, events) {
	t.Helper()
	c := newChatService()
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

	c, ev := storeService(t, dir)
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

	c, ev = storeService(t, dir)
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

	r, err := c.Resume(o.ID)
	if err != nil {
		t.Fatal(err)
	}
	if !r.Resumed || r.ID != o.ID || r.Agent != "fake" {
		t.Errorf("resumed = %+v", r)
	}
	if _, err := c.Resume(o.ID); err == nil || !strings.Contains(err.Error(), "already open") {
		t.Errorf("Resume twice: %v", err)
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
	c, _ := storeService(t, dir)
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
