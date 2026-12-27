package main

import (
	"bytes"
	"os"
	"path/filepath"
	"reflect"
	"regexp"
	"strings"
	"testing"
)

// The Settings page's preferences live beside the folders in desktop.json:
// saved, read back, and refused when they would break a terminal.
func TestPrefs(t *testing.T) {
	path := filepath.Join(t.TempDir(), "desktop.json")
	p := &Projects{path: path, settings: Settings{Projects: []string{"~/code/*"}}}

	want := Prefs{DefaultAgent: "codex-acp", Shell: "/bin/sh", FontSize: 14, NotificationsOff: true}
	if err := p.SetPrefs(want); err != nil {
		t.Fatal(err)
	}
	read := want
	read.Language = "system" // none saved: Prefs reads it as the system's
	if got := p.Prefs(); !reflect.DeepEqual(got, read) {
		t.Errorf("Prefs = %+v, want %+v", got, read)
	}
	s, err := loadSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(s.Prefs, want) || len(s.Projects) != 1 || s.Projects[0] != "~/code/*" {
		t.Errorf("read back %+v; want the prefs and the folders kept", s)
	}

	// Phase 1's file (projects as one string) still reads, prefs and all.
	if err := os.WriteFile(path, []byte(`{"projects":"~/a/*","fontSize":13}`), 0o600); err != nil {
		t.Fatal(err)
	}
	if s, err := loadSettings(path); err != nil || s.FontSize != 13 || len(s.Projects) != 1 {
		t.Errorf("legacy file = %+v, %v", s, err)
	}

	for name, bad := range map[string]Prefs{
		"font too small":  {FontSize: 4},
		"font too large":  {FontSize: 99},
		"relative shell":  {Shell: "zsh"},
		"missing shell":   {Shell: "/no/such/shell"},
		"folder as shell": {Shell: t.TempDir()},
	} {
		if err := p.SetPrefs(bad); err == nil {
			t.Errorf("%s: SetPrefs(%+v) accepted", name, bad)
		}
	}
	if got := p.Prefs(); !reflect.DeepEqual(got, read) {
		t.Errorf("a refused SetPrefs changed the prefs to %+v", got)
	}

	if a := p.About(); a.Version != version || a.Settings != path {
		t.Errorf("About = %+v", a)
	}
}

// A terminal starts the shell the Settings page chose over $SHELL.
func TestTerminalShellPref(t *testing.T) {
	t.Setenv("SHELL", "/no/such/shell")
	p := &Projects{path: filepath.Join(t.TempDir(), "desktop.json")}
	terms := &Terminals{projects: p}
	if got := terms.shell(); got != "/no/such/shell" {
		t.Errorf("shell without a pref = %q, want $SHELL", got)
	}
	if err := p.SetPrefs(Prefs{Shell: "/bin/sh"}); err != nil {
		t.Fatal(err)
	}
	if got := terms.shell(); got != "/bin/sh" {
		t.Errorf("shell with a pref = %q, want /bin/sh", got)
	}
}

// The window's language lives in desktop.json too: an old file has none and
// follows the system, SetLanguage owns the value, and SetPrefs (which the
// Settings page calls with whatever it last read) never changes it.
func TestLanguagePref(t *testing.T) {
	path := filepath.Join(t.TempDir(), "desktop.json")
	if err := os.WriteFile(path, []byte(`{"projects":["~/a"],"fontSize":13}`), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := loadSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	p := &Projects{path: path, settings: s}
	if got := p.Prefs().Language; got != "system" {
		t.Errorf("old file's language = %q, want system", got)
	}

	if err := p.SetLanguage("pt"); err != nil {
		t.Fatal(err)
	}
	if s, err := loadSettings(path); err != nil || s.Language != "pt" || s.FontSize != 13 {
		t.Errorf("read back %+v, %v; want language pt and the rest kept", s.Prefs, err)
	}
	for _, bad := range []string{"fr", "PT", "", "es-AR"} {
		if err := p.SetLanguage(bad); err == nil {
			t.Errorf("SetLanguage(%q) accepted", bad)
		}
	}
	if got := p.Prefs().Language; got != "pt" {
		t.Errorf("a refused SetLanguage changed the language to %q", got)
	}

	for _, other := range []string{"", "es", "system"} {
		if err := p.SetPrefs(Prefs{FontSize: 14, Language: other}); err != nil {
			t.Fatal(err)
		}
		if got := p.Prefs().Language; got != "pt" {
			t.Errorf("SetPrefs with language %q changed it to %q", other, got)
		}
	}

	if err := p.SetLanguage("system"); err != nil {
		t.Fatal(err)
	}
	if s, _ := loadSettings(path); s.Language != "" {
		t.Errorf("system saved as %q, want the key left out", s.Language)
	}
	if got := p.Prefs().Language; got != "system" {
		t.Errorf("language = %q, want system", got)
	}

	// A hand-edited value orch does not speak reads as the system's.
	if err := os.WriteFile(path, []byte(`{"language":"klingon"}`), 0o600); err != nil {
		t.Fatal(err)
	}
	s, _ = loadSettings(path)
	if got := (&Projects{path: path, settings: s}).Prefs().Language; got != "system" {
		t.Errorf("hand-edited language = %q, want system", got)
	}
}

// The notices speak the page's language, which it tells at start; until then
// the saved one, and English when that follows the system's, which only the
// page can resolve. Nothing of it is saved.
func TestNoticeLanguage(t *testing.T) {
	path := filepath.Join(t.TempDir(), "desktop.json")
	p := &Projects{path: path}
	want := func(when, lang string) {
		t.Helper()
		if got := p.noticeLanguage(); got != lang {
			t.Errorf("%s: notices in %q, want %q", when, got, lang)
		}
	}
	want("nothing saved", "en")
	if err := p.SetLanguage("es"); err != nil {
		t.Fatal(err)
	}
	want("es saved", "es")
	if err := p.SetLanguage("system"); err != nil {
		t.Fatal(err)
	}
	want("system saved", "en")

	saved, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	p.SetNoticeLanguage("pt")
	want("the page says pt", "pt")
	for _, unknown := range []string{"", "system", "fr", "PT", "es-AR"} {
		p.SetNoticeLanguage(unknown)
		want("the page says "+unknown, "pt")
	}
	if now, err := os.ReadFile(path); err != nil || !bytes.Equal(now, saved) {
		t.Errorf("SetNoticeLanguage changed desktop.json to %s, %v", now, err)
	}
	if err := p.SetLanguage("es"); err != nil {
		t.Fatal(err)
	}
	want("es saved, the page still in pt", "pt")
	p.SetNoticeLanguage("es")
	want("the page says es", "es")

	edited := &Projects{path: path, settings: Settings{Prefs: Prefs{Language: "klingon"}}}
	if got := edited.noticeLanguage(); got != "en" {
		t.Errorf("a hand-edited language gives notices in %q, want en", got)
	}
}

// desktop.json's remote fields (clientId, servers, remoteFolders,
// remoteTabs) are absent from an older file: it loads with them empty, and
// a save through the new accessors keeps its projects and preferences as
// they were. The new fields round-trip, and the client id is made once. A
// key the app no longer reads (vaultURL, from the removed notes reader) does
// not stop the file from loading.
func TestSettingsRemoteFields(t *testing.T) {
	path := filepath.Join(t.TempDir(), "desktop.json")
	old := `{"projects":["~/a","~/code/*"],"fontSize":13,"vaultURL":"https://vault.example"}`
	if err := os.WriteFile(path, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := loadSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	if s.ClientID != "" || s.Servers != nil || s.RemoteFolders != nil || s.RemoteTabs != nil {
		t.Errorf("an old file has remote fields %+v", s.Remote)
	}
	p := &Projects{path: path, settings: s}

	// Saving an unchanged old file through Prefs leaves no remote key in it.
	if err := p.SetLanguage("es"); err != nil {
		t.Fatal(err)
	}
	b, err := os.ReadFile(path) // #nosec G304 -- the test's own temp file
	if err != nil {
		t.Fatal(err)
	}
	for _, key := range []string{"clientId", "servers", "remoteFolders", "remoteTabs"} {
		if strings.Contains(string(b), `"`+key+`"`) {
			t.Errorf("an old file saved with %s: %s", key, b)
		}
	}

	saved, existed, err := p.addServer("devbox", "Dev")
	if err != nil || existed {
		t.Fatal(saved, existed, err)
	}
	id, err := p.clientID()
	if err != nil || !regexp.MustCompile(`^[0-9a-f]{16}$`).MatchString(id) {
		t.Fatalf("clientID = %q, %v; want 16 hex", id, err)
	}
	if again, err := p.clientID(); err != nil || again != id {
		t.Errorf("clientID again = %q, %v; want %q", again, err, id)
	}

	read, err := loadSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(read.Projects, []string{"~/a", "~/code/*"}) || read.FontSize != 13 || read.Language != "es" {
		t.Errorf("read back %+v; want the old projects and preferences kept", read)
	}
	if read.ClientID != id || len(read.Servers) != 1 || read.Servers[0] != saved {
		t.Errorf("read back remote %+v; want client id %s and %+v", read.Remote, id, saved)
	}

	// Every remote field round-trips; removing a server drops its folders
	// and tabs, and only its own.
	other, _, err := p.addServer("me@box:2222", "Box")
	if err != nil {
		t.Fatal(err)
	}
	p.mu.Lock()
	p.settings.RemoteFolders = []RemoteFolder{{Server: saved.ID, Path: "/srv/app"}, {Server: other.ID, Path: "/home/me"}}
	p.settings.RemoteTabs = []RemoteTab{{Server: saved.ID, Kind: "terminal", Session: "0a1b2c3d4e5f", Title: "zsh"}, {Server: other.ID, Kind: "chat", Session: "c1", Title: "claude"}}
	all := p.settings
	p.mu.Unlock()
	if err := saveSettings(path, all); err != nil {
		t.Fatal(err)
	}
	read, err = loadSettings(path)
	if err != nil || !reflect.DeepEqual(read.Remote, all.Remote) {
		t.Fatalf("remote fields read back %+v, %v; want %+v", read.Remote, err, all.Remote)
	}
	if removed, err := p.removeServer(saved.ID); err != nil || !removed {
		t.Fatal(removed, err)
	}
	read, err = loadSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(read.Servers) != 1 || read.Servers[0] != other ||
		!reflect.DeepEqual(read.RemoteFolders, []RemoteFolder{{Server: other.ID, Path: "/home/me"}}) ||
		!reflect.DeepEqual(read.RemoteTabs, []RemoteTab{{Server: other.ID, Kind: "chat", Session: "c1", Title: "claude"}}) ||
		read.ClientID != id || !reflect.DeepEqual(read.Projects, []string{"~/a", "~/code/*"}) {
		t.Errorf("after removing %s: %+v", saved.ID, read)
	}
	if got := p.remoteTabs(); !reflect.DeepEqual(got, read.RemoteTabs) {
		t.Errorf("remoteTabs = %+v, want %+v", got, read.RemoteTabs)
	}
}

// Updates download by themselves unless the person says no: a settings file
// without the key has it so, and SetPrefs keeps the choice.
func TestPrefsUpdateDownload(t *testing.T) {
	path := filepath.Join(t.TempDir(), "desktop.json")
	if err := os.WriteFile(path, []byte(`{"prefs":{}}`), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := loadSettings(path)
	if err != nil || s.Prefs.UpdateDownloadOff {
		t.Fatalf("without the key: %+v, %v", s.Prefs, err)
	}
	p := &Projects{path: path}
	if err := p.SetPrefs(Prefs{UpdateDownloadOff: true}); err != nil {
		t.Fatal(err)
	}
	s, err = loadSettings(path)
	if err != nil || !s.Prefs.UpdateDownloadOff || !p.Prefs().UpdateDownloadOff {
		t.Errorf("saved prefs = %+v, %v", s.Prefs, err)
	}
}
