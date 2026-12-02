package main

import (
	"os"
	"path/filepath"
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
	if got := p.Prefs(); got != want {
		t.Errorf("Prefs = %+v, want %+v", got, want)
	}
	s, err := loadSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	if s.Prefs != want || len(s.Projects) != 1 || s.Projects[0] != "~/code/*" {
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
	if got := p.Prefs(); got != want {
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
