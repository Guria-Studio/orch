package main

import (
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/Guria-Studio/orch/internal/providers"
)

// The usage panel in the sidebar: one card per AI CLI that is connected.
//
// What is really on disk, per CLI (checked, not assumed):
//   - codex writes its plan's rate limits into every session rollout
//     (~/.codex/sessions/.../rollout-*.jsonl, token_count.rate_limits): read here.
//   - claude and muse report theirs only on stdout during a run; orch keeps
//     them in the project's events (/api/quota), which the frontend merges in.
//     Claude can also be read live, opt-in (usage_claude.go).
//   - opencode, gemini, agy and pi expose no limits locally: they are listed
//     as connected with a note, and never a number.
//
// Everything is read-only, and only derived percentages and labels leave this
// file: no token, no credential file content, not even a file name beyond the
// "found" check.

// cliSpec is one CLI orch can dispatch to.
type cliSpec struct {
	id, name, bin string
	// markers are files or folders under HOME that say it is set up.
	markers []string
	// note is what its card says when there is no quota data; noteCode says
	// it for the page to translate (coded.go).
	note, noteCode string
}

const (
	noteDuringRun = "Reports its limits only while it runs; they show here once orch has dispatched to it."
	noteNoLimits  = "Connected. It exposes no usage limits on this machine."
	codeDuringRun = "usage.during_run"
	codeNoLimits  = "usage.no_limits"
)

var knownCLIs = []cliSpec{
	{"claude", "Claude", "claude", []string{".claude"}, noteDuringRun, codeDuringRun},
	{"codex", "Codex", "codex", []string{".codex"}, "No recent Codex session with rate limits yet.", "usage.codex_no_session"},
	{"agy", "Antigravity", "agy", []string{".gemini/antigravity-cli"}, noteNoLimits, codeNoLimits},
	{"opencode", "OpenCode", "opencode", []string{".local/share/opencode/auth.json", ".config/opencode"}, noteNoLimits, codeNoLimits},
	{"gemini", "Gemini", "gemini", []string{".gemini/oauth_creds.json", ".gemini/settings.json"}, noteNoLimits, codeNoLimits},
	{"muse", "Muse", "muse", []string{".config/muse/auth.json"}, noteDuringRun, codeDuringRun},
	{"pi", "Pi", "pi", []string{".pi/agent"}, noteNoLimits, codeNoLimits},
}

// UsageWindow is one quota window: how full it is and when it resets.
type UsageWindow struct {
	Window string `json:"window"`
	// Utilization is the used fraction, 0 to 1.
	Utilization float64 `json:"utilization"`
	// ResetsAt is Unix seconds; 0 when the CLI did not say.
	ResetsAt int64 `json:"resets_at"`
}

// CLIUsage is one card of the usage panel.
type CLIUsage struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	// Detected: its binary is on PATH and/or its config is under HOME. Via
	// says which ("PATH", "install dir", "config" or a "+" of two).
	Detected bool   `json:"detected"`
	Via      string `json:"via"`
	// Off: the person switched its ring off in Settings; no data is read.
	Off     bool          `json:"off"`
	Windows []UsageWindow `json:"windows"`
	// AsOf is when the windows were written (RFC 3339); Source says where.
	AsOf   string `json:"asOf"`
	Source string `json:"source"`
	// Note explains an empty Windows; NoteCode says it for the page to
	// translate (coded.go).
	Note     string `json:"note"`
	NoteCode string `json:"noteCode,omitempty"`
	// Live is the opt-in live read of Claude's numbers (usage_claude.go): ""
	// for a CLI without one, "off" when the switch in Settings is off, else
	// "ok" or "unavailable".
	Live string `json:"live"`
}

// CLIUsage is bound: the connected CLIs (and any switched off) with the quota
// each really reports. A CLI that fails to read does not affect the others.
func (p *Projects) CLIUsage() []CLIUsage {
	home, err := os.UserHomeDir()
	if err != nil {
		return []CLIUsage{}
	}
	off := map[string]bool{}
	for _, id := range p.Prefs().UsageOff {
		off[id] = true
	}
	var live *claudeLive
	if p.Prefs().ClaudeLiveUsage {
		live = claudeLiveShared
	}
	return cliUsageWith(home, os.Getenv, off, live)
}

func cliUsage(home string, getenv func(string) string, off map[string]bool) []CLIUsage {
	return cliUsageWith(home, getenv, off, nil)
}

// cliUsageWith is cliUsage with the live Claude reader; nil is the switch off.
func cliUsageWith(home string, getenv func(string) string, off map[string]bool, live *claudeLive) []CLIUsage {
	out := []CLIUsage{}
	for _, c := range knownCLIs {
		via := detectVia(home, c)
		if via == "" && !off[c.id] {
			continue
		}
		u := CLIUsage{ID: c.id, Name: c.name, Detected: via != "", Via: via, Off: off[c.id], Windows: []UsageWindow{}}
		if !u.Off {
			u.Note, u.NoteCode = c.note, c.noteCode
			if c.id == "codex" && u.Detected {
				if ws, asOf, ok := codexUsage(home, getenv); ok {
					u.Windows, u.AsOf, u.Source, u.Note, u.NoteCode = ws, asOf, "Codex session log", "", ""
				}
			}
			if c.id == "claude" && u.Detected {
				if live == nil {
					u.Live = "off"
				} else {
					ws, asOf, status := live.read(home, getenv)
					u.Live = status
					if len(ws) > 0 {
						u.Windows, u.AsOf, u.Source, u.Note, u.NoteCode = ws, asOf, "Claude usage (live)", "", ""
					}
				}
			}
		}
		out = append(out, u)
	}
	return out
}

// detectVia says how a CLI was found: "" when it was not.
func detectVia(home string, c cliSpec) string {
	var found []string
	if _, kind := findCLI(home, c.bin); kind != "" {
		found = append(found, kind)
	}
	for _, m := range c.markers {
		if _, err := os.Stat(filepath.Join(home, filepath.FromSlash(m))); err == nil {
			found = append(found, "config")
			break
		}
	}
	return strings.Join(found, " + ")
}

// installDirs are where the CLIs usually land, relative to HOME or absolute:
// the fallback when PATH (a Finder-launched app's is launchd's bare one, and
// the login-shell lookup in useLoginShellPath can time out) does not have them.
var installDirs = []string{
	".local/bin", ".bun/bin", ".cargo/bin", ".npm-global/bin", ".volta/bin", ".deno/bin", "go/bin", ".opencode/bin",
	"/opt/homebrew/bin", "/usr/local/bin",
}

// findCLI is where a CLI's binary is: its path on PATH (kind "PATH"), else in
// one of installDirs (kind "install dir"); "", "" when neither. The usage
// panel and the agent picker share it. It only looks: the CLI is never run.
func findCLI(home, bin string) (path, kind string) {
	if p, err := exec.LookPath(bin); err == nil {
		return p, "PATH"
	}
	if p := inInstallDirs(home, bin); p != "" {
		return p, "install dir"
	}
	return "", ""
}

// inInstallDirs is the path of an executable file named bin in installDirs,
// or "". It only stats.
func inInstallDirs(home, bin string) string {
	for _, d := range installDirs {
		if !filepath.IsAbs(d) {
			d = filepath.Join(home, filepath.FromSlash(d))
		}
		p := filepath.Join(d, bin)
		if info, err := os.Stat(p); err == nil && info.Mode().IsRegular() && info.Mode().Perm()&0o111 != 0 {
			return p
		}
	}
	return ""
}

// codexTail is how much of a rollout's end is read: the newest token_count is
// near it, and a rollout can be many megabytes.
const codexTail = 1 << 20

// codexScan bounds how many rollouts, newest first, are tried for one that
// carries rate limits.
const codexScan = 6

// codexUsage reads the plan's windows from codex's newest session rollouts.
// ok is false when there are none, or none with limits.
func codexUsage(home string, getenv func(string) string) (ws []UsageWindow, asOf string, ok bool) {
	dir := providers.CodexSessionsDir(getenv)
	if dir == "" {
		dir = filepath.Join(home, ".codex", "sessions")
	}
	for _, path := range newestRollouts(dir, codexScan) {
		b, mod, err := readTail(path, codexTail)
		if err != nil {
			continue // unreadable: try the next, never fail the card
		}
		q := providers.ParseCodexRollout(b).Quota
		if len(q) == 0 {
			continue
		}
		for _, w := range q {
			ws = append(ws, UsageWindow{Window: w.Window, Utilization: w.Utilization, ResetsAt: w.ResetsAt})
		}
		return ws, mod.UTC().Format(time.RFC3339), true
	}
	return nil, "", false
}

// newestRollouts lists up to n rollout files under dir (YYYY/MM/DD/rollout-*),
// newest first; the names sort by time.
func newestRollouts(dir string, n int) []string {
	var out []string
	var walk func(d string, depth int)
	walk = func(d string, depth int) {
		if len(out) >= n {
			return
		}
		entries, err := os.ReadDir(d)
		if err != nil {
			return
		}
		names := make([]string, 0, len(entries))
		for _, e := range entries {
			if depth < 3 && e.IsDir() || depth == 3 && !e.IsDir() && strings.HasPrefix(e.Name(), "rollout-") && strings.HasSuffix(e.Name(), ".jsonl") {
				names = append(names, e.Name())
			}
		}
		sort.Sort(sort.Reverse(sort.StringSlice(names)))
		for _, name := range names {
			if len(out) >= n {
				return
			}
			if depth == 3 {
				out = append(out, filepath.Join(d, name))
			} else {
				walk(filepath.Join(d, name), depth+1)
			}
		}
	}
	walk(dir, 0)
	return out
}

// readTail returns the last max bytes of a file and its modification time.
func readTail(path string, max int64) ([]byte, time.Time, error) {
	f, err := os.Open(path) // #nosec G304 -- a rollout found under the CLI's own sessions dir
	if err != nil {
		return nil, time.Time{}, err
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return nil, time.Time{}, err
	}
	if info.Size() > max {
		if _, err := f.Seek(info.Size()-max, io.SeekStart); err != nil {
			return nil, time.Time{}, err
		}
	}
	b, err := io.ReadAll(io.LimitReader(f, max))
	return b, info.ModTime(), err
}

// cleanUsageOff validates the Settings page's list of CLIs whose ring is off:
// known ids only, trimmed, deduped, sorted.
func cleanUsageOff(ids []string) ([]string, error) {
	known := map[string]bool{}
	for _, c := range knownCLIs {
		known[c.id] = true
	}
	seen := map[string]bool{}
	var out []string
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id == "" || seen[id] {
			continue
		}
		if !known[id] {
			return nil, &unknownCLIError{id}
		}
		seen[id] = true
		out = append(out, id)
	}
	sort.Strings(out)
	return out, nil
}

type unknownCLIError struct{ id string }

func (e *unknownCLIError) Error() string { return "usage: unknown CLI " + e.id }
