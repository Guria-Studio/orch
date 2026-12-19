package main

import (
	"os"
	"path/filepath"
	"slices"
	"testing"
)

func TestCleanStatusBarOff(t *testing.T) {
	got := cleanStatusBarOff([]string{" branch", "branch", "", "quota", "later-item"})
	if want := []string{"branch", "quota"}; !slices.Equal(got, want) {
		t.Errorf("cleanStatusBarOff = %v, want %v", got, want)
	}
	if got := cleanStatusBarOff(nil); len(got) != 0 {
		t.Errorf("cleanStatusBarOff(nil) = %v, want empty", got)
	}
}

func TestSetPrefsStatusBarOff(t *testing.T) {
	path := filepath.Join(t.TempDir(), "desktop.json")
	p := &Projects{path: path}
	if err := p.SetPrefs(Prefs{StatusBarOff: []string{"branch"}}); err != nil {
		t.Fatal(err)
	}
	s, err := loadSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	p.settings = s
	if got := p.Prefs().StatusBarOff; !slices.Equal(got, []string{"branch"}) {
		t.Errorf("after a reload StatusBarOff = %v, want [branch]", got)
	}
}

func TestSetPrefsDropsUnknownStatusBarIDs(t *testing.T) {
	path := filepath.Join(t.TempDir(), "desktop.json")
	if err := os.WriteFile(path, []byte(`{"statusBarOff":["later-item"]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := loadSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	p := &Projects{path: path, settings: s}
	if err := p.SetPrefs(Prefs{FontSize: 13, StatusBarOff: p.Prefs().StatusBarOff}); err != nil {
		t.Fatal(err)
	}
	if got := p.Prefs().StatusBarOff; len(got) != 0 {
		t.Errorf("StatusBarOff = %v, want no unknown id kept", got)
	}
	if s, _ := loadSettings(path); len(s.StatusBarOff) != 0 || s.FontSize != 13 {
		t.Errorf("saved %+v", s.Prefs)
	}
}
