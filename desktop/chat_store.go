package main

import (
	"bytes"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/Guria-Studio/orch/internal/workspace/local"
)

// SavedConversation is a conversation as it is kept between launches: one
// JSON file each, <id>.json in conversations/ beside desktop.json.
type SavedConversation struct {
	ID string `json:"id"`
	// Folder is the project it runs in and Agent the agent id it was started
	// with: what a later launch needs to continue it. AgentName is how the
	// agent named itself, for the thread's heading.
	Folder    string `json:"folder"`
	Agent     string `json:"agent"`
	AgentName string `json:"agentName,omitempty"`
	// SessionID is the agent's ACP session id, what session/load takes.
	SessionID string `json:"sessionId"`
	// Server and Session name a conversation that runs on a server: its
	// saved id (8 hex) and the server's own session id, which the page
	// attaches to again. Both are empty for a local one, and absent from a
	// file written before F8; Folder is then the qualified root.
	Server  string `json:"server,omitempty"`
	Session string `json:"session,omitempty"`
	Title     string `json:"title"`
	CreatedAt string `json:"createdAt"` // RFC 3339, UTC
	UpdatedAt string `json:"updatedAt"`
	// Items is the transcript as the window draws it. The Go side keeps it
	// and never reads it; the window leaves image data out of it.
	Items json.RawMessage `json:"items"`
}

// conversationsDir is where the conversations are kept.
func conversationsDir() string {
	return filepath.Join(filepath.Dir(settingsPath()), "conversations")
}

// newConversationID is a conversation's id: its key while it runs and its
// file's name, so it must not repeat from one launch to the next.
func newConversationID() string {
	b := make([]byte, 8)
	_, _ = rand.Read(b) // never fails (crypto/rand, Go 1.24)
	return hex.EncodeToString(b)
}

// savedPath is id's file. The id comes from the window and names a file, so
// only what newConversationID makes is taken.
func (c *ChatService) savedPath(id string) (string, error) {
	if server, plain, remote := splitID(id); remote {
		if !safeSession(plain) {
			return "", fmt.Errorf("no conversation %q", id)
		}
		return filepath.Join(c.dir, server+"-"+plain+".json"), nil
	}
	if b, err := hex.DecodeString(id); err != nil || len(b) != 8 || id != strings.ToLower(id) {
		return "", fmt.Errorf("no conversation %q", id)
	}
	return filepath.Join(c.dir, id+".json"), nil
}

// safeSession: a server's session id as a file name part, whatever it looks
// like: letters, digits, "_" and "-", up to 64.
func safeSession(s string) bool {
	if s == "" || len(s) > 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'z') && (c < 'A' || c > 'Z') && c != '_' && c != '-' {
			return false
		}
	}
	return true
}

// idOfFile is the conversation id a file name stands for: the file's name for
// a local one, <server>:<session> for <server>-<session>.
func idOfFile(name string) string {
	if len(name) > 9 && name[8] == '-' && isServerID(name[:8]) {
		return name[:8] + ":" + name[9:]
	}
	return name
}

func readSaved(path string) (SavedConversation, error) {
	var sv SavedConversation
	b, err := os.ReadFile(path) // #nosec G304 -- the app's own file, its name checked by savedPath
	if err != nil {
		return sv, err
	}
	if err := json.Unmarshal(b, &sv); err != nil {
		return sv, fmt.Errorf("reading %s: %w", path, err)
	}
	return sv, nil
}

// Save is bound: keeps the conversation's title and transcript, with what
// the Go side knows of it (its folder, agent and ACP session). The window
// calls it as the conversation goes on: when a message is sent and when a
// turn ends. A conversation that is neither running nor saved is refused, so
// a late Save cannot bring back one that was closed.
func (c *ChatService) Save(id, title string, items json.RawMessage) error {
	path, err := c.savedPath(id)
	if err != nil {
		return err
	}
	if !json.Valid(items) || !bytes.HasPrefix(bytes.TrimSpace(items), []byte("[")) {
		return errors.New("a conversation's items are a JSON list")
	}
	c.saving.Lock()
	defer c.saving.Unlock()
	sv, err := readSaved(path)
	known := err == nil
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		log.Printf("orch-desktop: %v; writing it anew", err)
	}
	c.mu.Lock()
	live := c.sessions[id]
	info, isRemote := c.remote[id]
	c.mu.Unlock()
	server, session, remote := splitID(id)
	switch {
	case remote:
		// A conversation on a server: it is known by its tab (or its file).
		if _, tab := c.tabOf(server, session); !known && !tab && !isRemote {
			return fmt.Errorf("no conversation %q; open one first", id)
		}
		sv.Server, sv.Session = server, session
		if isRemote {
			sv.Folder, sv.Agent, sv.AgentName = info.dir, info.agent, info.opened.Agent
		}
	case live != nil:
		// The session may be a new one since the last save (a resume that
		// fell back to session/new).
		name, ver := live.Agent()
		sv.Folder, sv.Agent = live.dir, live.agent
		// Empty once the agent ended on its own: the session saved before is
		// still the one the next Resume loads.
		if session := live.ID(); session != "" {
			sv.SessionID = session
		}
		sv.AgentName = strings.TrimSpace(name + " " + ver)
	case !known:
		return fmt.Errorf("no conversation %q; open one first", id)
	}
	now := time.Now().UTC().Format(time.RFC3339)
	if sv.CreatedAt == "" {
		sv.CreatedAt = now
	}
	sv.ID, sv.Title, sv.Items, sv.UpdatedAt = id, title, items, now
	b, err := json.Marshal(sv)
	if err != nil {
		return err
	}
	if err := os.MkdirAll(c.dir, 0o750); err != nil {
		return err
	}
	// Written whole beside the file and renamed over it: a crash mid-write
	// leaves the last good transcript.
	tmp := path + ".tmp"
	if err := os.WriteFile(tmp, append(b, '\n'), 0o600); err != nil {
		return err
	}
	return os.Rename(tmp, path)
}

// Saved is bound: the kept conversations, oldest first. It starts no agent.
// A file that does not read is skipped and logged, never fatal: the others
// still show.
func (c *ChatService) Saved() ([]SavedConversation, error) {
	out := []SavedConversation{}
	entries, err := os.ReadDir(c.dir)
	if errors.Is(err, fs.ErrNotExist) {
		return out, nil
	}
	if err != nil {
		return nil, err
	}
	for _, e := range entries {
		name, ok := strings.CutSuffix(e.Name(), ".json")
		if !ok {
			continue
		}
		id := idOfFile(name)
		path, err := c.savedPath(id)
		if err != nil {
			continue // not one of ours
		}
		sv, err := readSaved(path)
		if err != nil {
			log.Printf("orch-desktop: %v; the conversation is not shown", err)
			continue
		}
		sv.ID = id
		if len(sv.Items) == 0 {
			sv.Items = json.RawMessage("[]")
		}
		out = append(out, sv)
	}
	sort.SliceStable(out, func(i, j int) bool { return out[i].CreatedAt < out[j].CreatedAt })
	return out, nil
}

// Resume is bound: starts the agent of the saved conversation id again, in
// its folder, under the same id. Opened.Resumed says whether the agent
// continues its earlier session (session/load) or starts a new one without
// the earlier context: it cannot load sessions, or could not load this one.
// One that is still running (the page was loaded again) answers as it is, and
// nothing starts.
func (c *ChatService) Resume(id string) (Opened, error) {
	path, err := c.savedPath(id)
	if err != nil {
		return Opened{}, err
	}
	defer c.resumeLock(id)()
	dead, _ := c.session(id)
	if dead != nil {
		o, err := dead.chats.Opened(dead.id)
		if !errors.Is(err, local.ErrNoChat) {
			o.ID = id
			return o, err
		}
	}
	sv, err := readSaved(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return Opened{}, fmt.Errorf("no saved conversation %q", id)
		}
		return Opened{}, err
	}
	if sv.Server != "" {
		// On a server the agent starts anew in its folder (the qualified
		// root): the session that ran there is Attach's, not session/load's.
		o, err := c.open(sv.Folder, sv.Agent, "", "")
		if err != nil {
			return Opened{}, err
		}
		return o, nil
	}
	if dead != nil {
		// Its agent ended on its own: it starts again, as a saved one does.
		dead.replaced.Store(true)
		c.mu.Lock()
		delete(c.sessions, id)
		c.mu.Unlock()
	}
	return c.open(sv.Folder, sv.Agent, id, sv.SessionID)
}

// forget removes id's file, if it has one.
func (c *ChatService) forget(id string) {
	path, err := c.savedPath(id)
	if err != nil {
		return
	}
	c.saving.Lock()
	defer c.saving.Unlock()
	if err := os.Remove(path); err != nil && !errors.Is(err, fs.ErrNotExist) {
		log.Printf("orch-desktop: removing the saved conversation: %v", err)
	}
}
