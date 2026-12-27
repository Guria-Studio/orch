// Package grants is the record of the claude permission rules a person granted
// a project through orch: what was allowed, when, and through which door. The
// engine adds them to every claude dispatch, so a rule reaches the next
// attempt whether or not the project's settings file is committed.
//
// Only a person's action writes it: `orch claude-permissions` and the desktop
// app's window. It is a leaf: stdlib only.
package grants

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"time"
)

// Rel is the ledger's path under the project root. It sits beside the
// projects' state directories, not inside one, so it is outside what a
// sandboxed agent may write, and `orch init` gitignores it with them.
const Rel = ".orchestrator/state/claude-grants.json"

// Grant is one rule a person allowed.
type Grant struct {
	Rule string `json:"rule"`
	At   string `json:"at"`
	// Via is the door it came through: cli or desktop.
	Via string `json:"via"`
}

type ledger struct {
	Version int     `json:"version"`
	Grants  []Grant `json:"grants"`
}

// Parse reads a ledger's text; empty text is an empty ledger.
func Parse(raw []byte) ([]Grant, error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, nil
	}
	var l ledger
	if err := json.Unmarshal(raw, &l); err != nil {
		return nil, fmt.Errorf("%s is not a grants file: %w", Rel, err)
	}
	if l.Version != 1 {
		return nil, fmt.Errorf("%s has version %d, which this orch does not read", Rel, l.Version)
	}
	return l.Grants, nil
}

// Merge is raw with the rules it does not hold yet appended, and those rules.
// Nothing to add is a nil out: the caller writes nothing.
func Merge(raw []byte, rules []string, via string, now time.Time) (out []byte, added []string, err error) {
	have, err := Parse(raw)
	if err != nil {
		return nil, nil, err
	}
	seen := map[string]bool{}
	for _, g := range have {
		seen[g.Rule] = true
	}
	for _, r := range rules {
		if seen[r] {
			continue
		}
		seen[r] = true
		added = append(added, r)
		have = append(have, Grant{Rule: r, At: now.UTC().Format(time.RFC3339), Via: via})
	}
	if len(added) == 0 {
		return nil, nil, nil
	}
	out, err = json.MarshalIndent(ledger{Version: 1, Grants: have}, "", "  ")
	if err != nil {
		return nil, nil, err
	}
	return append(out, '\n'), added, nil
}

// Load is the ledger of the project at root. No file is no grants. A ledger
// that is a link, or that git tracks, is not one orch wrote on this machine.
func Load(root string) ([]Grant, error) {
	p := filepath.Join(root, filepath.FromSlash(Rel))
	for dir := p; dir != filepath.Clean(root) && dir != filepath.Dir(dir); dir = filepath.Dir(dir) {
		info, err := os.Lstat(dir)
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		if err != nil {
			return nil, err
		}
		if info.Mode()&fs.ModeSymlink != 0 {
			return nil, fmt.Errorf("%s is a symbolic link", dir)
		}
	}
	// #nosec G204 -- fixed git argv; root is the project's own folder
	if exec.Command("git", "-C", root, "ls-files", "--error-unmatch", "--", Rel).Run() == nil {
		return nil, fmt.Errorf("%s is tracked by git", Rel)
	}
	raw, err := os.ReadFile(p) // #nosec G304 -- the project's own ledger
	if err != nil {
		return nil, err
	}
	return Parse(raw)
}

// Read is Load's rules; a ledger that cannot be trusted or read gives none.
func Read(root string) []string {
	gs, err := Load(root)
	if err != nil {
		return nil
	}
	out := make([]string, 0, len(gs))
	for _, g := range gs {
		out = append(out, g.Rule)
	}
	return out
}
