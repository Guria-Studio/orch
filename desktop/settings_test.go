package main

import (
	"os"
	"path/filepath"
	"reflect"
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
