package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// The tests never look at the real /opt/homebrew or /usr/local: only dirs
// under the fake HOME (an absolute one is a temp dir a test adds itself).
func init() {
	var rel []string
	for _, d := range installDirs {
		if !filepath.IsAbs(d) {
			rel = append(rel, d)
		}
	}
	installDirs = rel
}

func touch(t *testing.T, path, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o755); err != nil {
		t.Fatal(err)
	}
}

func byID(list []CLIUsage, id string) (CLIUsage, bool) {
	for _, u := range list {
		if u.ID == id {
			return u, true
		}
	}
	return CLIUsage{}, false
}

// A CLI counts as connected when its binary is on PATH or its config is under
// HOME; one that is neither is not listed unless the person switched it off.
func TestCLIUsageDetection(t *testing.T) {
	home, bin := t.TempDir(), t.TempDir()
	t.Setenv("PATH", bin)
	touch(t, filepath.Join(bin, "pi"), "#!/bin/sh\n")                  // binary only
	touch(t, filepath.Join(home, ".gemini", "oauth_creds.json"), "{}") // config only
	touch(t, filepath.Join(home, ".codex", "x"), "")                   // config
	touch(t, filepath.Join(bin, "codex"), "#!/bin/sh\n")               // and binary
	touch(t, filepath.Join(bin, "notexec"), "")
	if err := os.Chmod(filepath.Join(bin, "notexec"), 0o644); err != nil {
		t.Fatal(err)
	}

	got := cliUsage(home, func(string) string { return "" }, nil)
	for id, via := range map[string]string{"pi": "PATH", "gemini": "config", "codex": "PATH + config"} {
		u, ok := byID(got, id)
		if !ok || !u.Detected || u.Via != via {
			t.Errorf("%s = %+v (listed %v), want detected via %q", id, u, ok, via)
		}
	}
	for _, id := range []string{"claude", "opencode", "agy", "muse"} {
		if _, ok := byID(got, id); ok {
			t.Errorf("%s listed though neither on PATH nor configured", id)
		}
	}

	// Switched off: still listed (so Settings can turn it back on), without data.
	got = cliUsage(home, func(string) string { return "" }, map[string]bool{"codex": true, "claude": true})
	if u, _ := byID(got, "codex"); !u.Off || len(u.Windows) != 0 || !u.Detected {
		t.Errorf("codex off = %+v", u)
	}
	if u, ok := byID(got, "claude"); !ok || !u.Off || u.Detected {
		t.Errorf("claude off but undetected = %+v (listed %v)", u, ok)
	}
}

const rollout = `{"type":"event_msg","payload":{"type":"token_count","rate_limits":{"primary":{"used_percent":%P%,"window_minutes":300,"resets_at":1793752351},"secondary":{"used_percent":17.0,"window_minutes":10080,"resets_at":1793794956}}}}` + "\n"

func rolloutWith(p string) string { return strings.ReplaceAll(rollout, "%P%", p) }

// codex's rate limits come from its newest session rollout, the one real
// quota source on disk; a rollout without any is skipped for an older one.
func TestCodexUsageFromNewestRollout(t *testing.T) {
	home := t.TempDir()
	sessions := filepath.Join(home, ".codex", "sessions")
	old := filepath.Join(sessions, "2026", "11", "02", "rollout-2026-11-02T10-00-00-aaa.jsonl")
	mid := filepath.Join(sessions, "2026", "11", "03", "rollout-2026-11-03T10-00-00-bbb.jsonl")
	newest := filepath.Join(sessions, "2026", "11", "03", "rollout-2026-11-03T20-00-00-ccc.jsonl")
	touch(t, old, rolloutWith("2.0"))
	touch(t, mid, rolloutWith("40.0"))
	touch(t, newest, `{"type":"event_msg","payload":{"type":"token_count","rate_limits":null}}`+"\n")
	when := time.Date(2026, 11, 3, 21, 0, 0, 0, time.UTC)
	if err := os.Chtimes(mid, when, when); err != nil {
		t.Fatal(err)
	}

	ws, asOf, ok := codexUsage(home, func(string) string { return "" })
	if !ok || len(ws) != 2 {
		t.Fatalf("codexUsage = %+v, %v, %v", ws, asOf, ok)
	}
	if ws[0].Window != "five_hour" || ws[0].Utilization != 0.4 || ws[1].Window != "seven_day" || ws[1].Utilization != 0.17 || ws[0].ResetsAt != 1793752351 {
		t.Errorf("windows = %+v", ws)
	}
	if asOf != when.Format(time.RFC3339) {
		t.Errorf("asOf = %q, want the rollout's mtime %q", asOf, when.Format(time.RFC3339))
	}

	// CODEX_HOME wins over HOME.
	other := t.TempDir()
	if _, _, ok := codexUsage(home, func(k string) string {
		if k == "CODEX_HOME" {
			return other
		}
		return ""
	}); ok {
		t.Error("CODEX_HOME was ignored")
	}
	// No codex at all is no data, not an error.
	if _, _, ok := codexUsage(t.TempDir(), func(string) string { return "" }); ok {
		t.Error("an empty home reported data")
	}
}

// Only the tail of a big rollout is read, and a half line at its cut is skipped.
func TestCodexUsageReadsOnlyTheTail(t *testing.T) {
	home := t.TempDir()
	p := filepath.Join(home, ".codex", "sessions", "2026", "11", "03", "rollout-2026-11-03T20-00-00-ddd.jsonl")
	filler := make([]byte, codexTail*2)
	for i := range filler {
		filler[i] = 'x'
	}
	touch(t, p, rolloutWith("1.0")+string(filler)+"\n"+rolloutWith("55.0"))
	ws, _, ok := codexUsage(home, func(string) string { return "" })
	if !ok || ws[0].Utilization != 0.55 {
		t.Errorf("tail read = %+v, %v", ws, ok)
	}
}

// A CLI that exposes no limits says so, with a reason, and never a number.
func TestCLIUsageNoQuotaIsSaidPlainly(t *testing.T) {
	home := t.TempDir()
	touch(t, filepath.Join(home, ".pi", "agent", "models-store.json"), "{}")
	touch(t, filepath.Join(home, ".codex", "x"), "")
	t.Setenv("PATH", t.TempDir())
	got := cliUsage(home, func(string) string { return "" }, nil)
	pi, _ := byID(got, "pi")
	if len(pi.Windows) != 0 || pi.Note == "" {
		t.Errorf("pi = %+v, want no windows and a note", pi)
	}
	codex, _ := byID(got, "codex")
	if len(codex.Windows) != 0 || codex.Note == "" {
		t.Errorf("codex without a rollout = %+v, want a note", codex)
	}
	// The page says each note in its own language by code (coded.go).
	if pi.NoteCode != "usage.no_limits" || codex.NoteCode != "usage.codex_no_session" {
		t.Errorf("note codes = pi %q, codex %q", pi.NoteCode, codex.NoteCode)
	}
	for _, c := range knownCLIs {
		if c.note == "" || c.noteCode == "" {
			t.Errorf("%s: note %q, code %q; every CLI needs both", c.id, c.note, c.noteCode)
		}
	}
}

// Each CLI's ring is on unless named in usageOff; an old file loads enabled.
func TestPrefsUsageOff(t *testing.T) {
	path := filepath.Join(t.TempDir(), "desktop.json")
	p := &Projects{path: path}
	if err := os.WriteFile(path, []byte(`{"projects":["~/a"],"fontSize":13}`), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := loadSettings(path)
	if err != nil || len(s.UsageOff) != 0 {
		t.Fatalf("old file = %+v, %v", s, err)
	}
	p.settings = s

	if err := p.SetPrefs(Prefs{UsageOff: []string{" pi ", "codex", "pi", ""}}); err != nil {
		t.Fatal(err)
	}
	if got := p.Prefs().UsageOff; len(got) != 2 || got[0] != "codex" || got[1] != "pi" {
		t.Errorf("UsageOff = %v, want [codex pi] sorted and deduped", got)
	}
	if s, _ := loadSettings(path); len(s.UsageOff) != 2 {
		t.Errorf("read back %v", s.UsageOff)
	}
	if err := p.SetPrefs(Prefs{UsageOff: []string{"nope"}}); err == nil {
		t.Error("an unknown CLI was accepted")
	}
	if got := p.Prefs().UsageOff; len(got) != 2 {
		t.Errorf("a refused SetPrefs changed UsageOff to %v", got)
	}
}

// An app opened from the Finder has launchd's bare PATH; a CLI installed under
// a well-known dir (~/.local/bin, Homebrew, ...) is still found, without ever
// being run.
func TestCLIUsageFindsBinariesInWellKnownDirs(t *testing.T) {
	home, bare := t.TempDir(), t.TempDir()
	t.Setenv("PATH", bare)
	touch(t, filepath.Join(home, ".local", "bin", "agy"), "#!/bin/sh\n")
	touch(t, filepath.Join(home, ".bun", "bin", "pi"), "#!/bin/sh\n")
	touch(t, filepath.Join(home, ".local", "bin", "muse"), "not executable")
	if err := os.Chmod(filepath.Join(home, ".local", "bin", "muse"), 0o644); err != nil {
		t.Fatal(err)
	}

	got := cliUsage(home, func(string) string { return "" }, nil)
	for _, id := range []string{"agy", "pi"} {
		if u, ok := byID(got, id); !ok || !u.Detected || u.Via != "install dir" {
			t.Errorf("%s = %+v (listed %v), want detected via install dir", id, u, ok)
		}
	}
	if _, ok := byID(got, "muse"); ok {
		t.Error("a file that is not executable counts as a binary")
	}
}
