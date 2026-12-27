// Package grants is the person's record of the claude allow rules they
// approved, one per project folder and origin: ~/.orch/claude-grants.json.
//
// The record only filters. A claude dispatch passes an allow rule when the
// project's own settings have it and the record approves it; a rule that is
// new to the record is left out and shown to the person, who approves or
// removes it. What a folder allows the first time orch sees it is the starting
// point.
//
// The record is written by `orch claude-permissions`, by the desktop app's
// window (on a server, by the app's component there), and once per folder by
// the first run (the starting point). No MCP tool and no HTTP route of the
// dashboard writes it. On a machine without a sandbox an agent runs as the
// person, so the record is no boundary against what that agent itself can
// write.
package grants

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Guria-Studio/orch/internal/approvals"
)

// Name is the record's file name in the person's ~/.orch.
const Name = "claude-grants.json"

// Path is ~/.orch/claude-grants.json.
func Path() (string, error) {
	dir, err := approvals.Dir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, Name), nil
}

// Entry is one rule, when the person decided, and through which door: cli,
// desktop, or first-run.
type Entry struct {
	Rule string `json:"rule"`
	At   string `json:"at"`
	Via  string `json:"via"`
}

type record struct {
	Approved []Entry `json:"approved"`
	Refused  []Entry `json:"refused,omitempty"`
}

// file is the record on disk: by project folder, then by origin.
type file struct {
	Version  int                           `json:"version"`
	Projects map[string]map[string]*record `json:"projects"`
}

// Runners are programs whose job is to run another command.
var Runners = words("sudo su doas env xargs nohup timeout nice time watch sh bash zsh dash fish ksh parallel npx pnpx bunx " +
	"find arch setsid caffeinate script stdbuf exec eval command builtin noglob")

func words(s string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.Fields(s) {
		out[w] = true
	}
	return out
}

// Unbounded reports whether an allow rule names no particular program: any
// command (`Bash`, `Bash(*)`), or a program that runs other commands with
// nothing but options after it, or orch itself. Such a rule is never passed to
// a dispatch.
func Unbounded(rule string) bool {
	rule = strings.TrimSpace(rule)
	if rule == "" || rule == "*" || rule == "Bash" {
		return true
	}
	inner, ok := strings.CutPrefix(rule, "Bash(")
	if !ok {
		return false
	}
	inner = strings.TrimSuffix(inner, ")")
	if p, cut := strings.CutSuffix(inner, ":*"); cut {
		inner = p
	} else {
		inner, _ = strings.CutSuffix(inner, " *")
	}
	f := strings.Fields(inner)
	if len(f) == 0 || strings.Contains(f[0], "*") || path.Base(f[0]) == "orch" {
		return true
	}
	return Runners[path.Base(f[0])] && !slices.ContainsFunc(f[1:], func(a string) bool { return !strings.HasPrefix(a, "-") })
}

var settingsNames = []string{"settings.json", "settings.local.json"}

// ProjectRules are the allow rules of the project's own claude settings, as
// they are in its folder and as HEAD has them, each once.
func ProjectRules(root string) []string {
	var out []string
	add := func(raw []byte) {
		var doc struct {
			Permissions struct{ Allow []string }
		}
		if json.Unmarshal(raw, &doc) != nil {
			return
		}
		for _, r := range doc.Permissions.Allow {
			if !slices.Contains(out, r) {
				out = append(out, r)
			}
		}
	}
	for _, name := range settingsNames {
		raw, err := os.ReadFile(filepath.Join(root, ".claude", name)) // #nosec G304 -- the project's own settings file
		if err == nil {
			add(raw)
		}
	}
	for _, name := range settingsNames {
		raw, err := exec.Command("git", "-C", root, "show", "HEAD:./.claude/"+name).Output() // #nosec G204 -- fixed git argv and file names
		if err == nil {
			add(raw)
		}
	}
	return out
}

// Pending is an allow rule that is not passed to any dispatch and waits for
// the person. Source is "project" (the settings have it) or "record" (an entry
// of the record that is not accepted); Approvable is false for a rule that
// bounds nothing.
type Pending struct {
	Rule       string `json:"rule"`
	Source     string `json:"source"`
	Approvable bool   `json:"approvable"`
}

// State is the project's allow rules, split by what the record says.
type State struct {
	Approved []string
	Pending  []Pending
}

type folderID struct{ key, origin string }

func projectOf(recordPath, root string) (folderID, error) {
	key, err := approvals.ProjectKey(root)
	if err != nil {
		return folderID{}, err
	}
	if err := approvals.Outside(recordPath, key); err != nil {
		return folderID{}, err
	}
	origin, err := approvals.Origin(context.Background(), key)
	if err != nil {
		return folderID{}, err
	}
	return folderID{key, origin}, nil
}

// load is the record file; no file is an empty one.
func load(p string) (file, error) {
	f := file{Version: 1, Projects: map[string]map[string]*record{}}
	raw, err := approvals.ReadPrivate(p, 0o077)
	if errors.Is(err, fs.ErrNotExist) {
		return f, nil
	}
	if err != nil {
		return file{}, err
	}
	if err := json.Unmarshal(raw, &f); err != nil {
		return file{}, fmt.Errorf("%s cannot be read: %w", approvals.Printable(p), err)
	}
	if f.Version != 1 {
		return file{}, fmt.Errorf("%s has version %d, which this orch does not read", approvals.Printable(p), f.Version)
	}
	if f.Projects == nil {
		f.Projects = map[string]map[string]*record{}
	}
	return f, nil
}

// folder is the records of the folder, under its key or another spelling of
// it (a volume that ignores letter case).
func (f file) folder(key string) (string, map[string]*record) {
	if m, ok := f.Projects[key]; ok {
		return key, m
	}
	here, err := os.Stat(key)
	if err != nil {
		return key, nil
	}
	for k, m := range f.Projects {
		if info, err := os.Stat(k); err == nil && os.SameFile(info, here) {
			return k, m
		}
	}
	return key, nil
}

// Check reads the record and writes nothing. A folder the record has never
// seen has its bounded rules approved, as the first run will record them; a
// folder seen with another origin has none.
func Check(recordPath, root string) (State, error) {
	p, err := projectOf(recordPath, root)
	if err != nil {
		return State{}, err
	}
	f, err := load(recordPath)
	if err != nil {
		return State{}, err
	}
	_, origins := f.folder(p.key)
	r := origins[p.origin]
	if r == nil {
		r = &record{}
	}
	has := func(list []Entry, rule string) bool {
		return slices.ContainsFunc(list, func(e Entry) bool { return e.Rule == rule })
	}
	var s State
	rules := ProjectRules(root)
	for _, rule := range rules {
		switch {
		case has(r.Refused, rule):
		case !Unbounded(rule) && (origins == nil || has(r.Approved, rule)):
			s.Approved = append(s.Approved, rule)
		default:
			s.Pending = append(s.Pending, Pending{Rule: rule, Source: "project", Approvable: !Unbounded(rule)})
		}
	}
	for _, e := range r.Approved {
		if Unbounded(e.Rule) && !slices.Contains(rules, e.Rule) {
			s.Pending = append(s.Pending, Pending{Rule: e.Rule, Source: "record"})
		}
	}
	return s, nil
}

// Adopt records the starting point of a folder the record has never seen: the
// bounded rules its settings have now. A folder it has seen is left as it is.
func Adopt(recordPath, root string, now time.Time) error {
	p, err := projectOf(recordPath, root)
	if err != nil {
		return err
	}
	f, err := load(recordPath)
	if err != nil {
		return err
	}
	if _, origins := f.folder(p.key); origins != nil {
		return nil
	}
	return update(recordPath, root, p, now, func(*record) {})
}

// Approve records that the person allows rules. Only a person's command or
// screen may call it.
func Approve(recordPath, root string, rules []string, via string, now time.Time) error {
	for _, r := range rules {
		if Unbounded(r) {
			return fmt.Errorf("%q names no particular program, so it is not approved", r)
		}
	}
	p, err := projectOf(recordPath, root)
	if err != nil {
		return err
	}
	return update(recordPath, root, p, now, func(r *record) {
		for _, rule := range rules {
			r.Refused = drop(r.Refused, rule)
			r.Approved = append(drop(r.Approved, rule), Entry{rule, stamp(now), via})
		}
	})
}

// Refuse records that the person does not want rules: they are not passed and
// not asked about again.
func Refuse(recordPath, root string, rules []string, via string, now time.Time) error {
	p, err := projectOf(recordPath, root)
	if err != nil {
		return err
	}
	return update(recordPath, root, p, now, func(r *record) {
		for _, rule := range rules {
			r.Approved = drop(r.Approved, rule)
			r.Refused = append(drop(r.Refused, rule), Entry{rule, stamp(now), via})
		}
	})
}

func stamp(t time.Time) string { return t.UTC().Format(time.RFC3339) }

func drop(list []Entry, rule string) []Entry {
	return slices.DeleteFunc(list, func(e Entry) bool { return e.Rule == rule })
}

// update changes the project's record under the file's lock, starting it from
// the folder's rules when the folder is new. A file that cannot be trusted or
// read is left as it is.
func update(recordPath, root string, p folderID, now time.Time, change func(*record)) error {
	return approvals.Replace(recordPath, func() ([]byte, error) {
		f, err := load(recordPath)
		if err != nil {
			return nil, err
		}
		key, origins := f.folder(p.key)
		first := origins == nil
		if first {
			origins = map[string]*record{}
			f.Projects[key] = origins
		}
		r := origins[p.origin]
		if r == nil {
			r = &record{Approved: []Entry{}}
			origins[p.origin] = r
		}
		if first {
			for _, rule := range ProjectRules(root) {
				if !Unbounded(rule) {
					r.Approved = append(r.Approved, Entry{rule, stamp(now), "first-run"})
				}
			}
		}
		change(r)
		return json.MarshalIndent(f, "", "  ")
	})
}
