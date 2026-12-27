// Package grants is the person's record of the claude allow rules they
// approved, one per project folder and origin: ~/.orch/claude-grants.json.
//
// An Item is an allow rule of the project's claude settings, or a setting of
// them that widens what an agent may do. A claude dispatch passes an item when
// the project has it, with that exact value, and the record approves it.
// Everything else waits for the person. A rule the person was shown and did
// not approve, or refused, is also denied, when that shuts nothing approved.
//
// The record is written by `orch claude-permissions` and by the desktop app's
// window (on a server, by the app's component there). A run only drops the
// entries whose line left the settings. No MCP tool and no HTTP route of the
// dashboard writes it. On a machine without a sandbox an agent runs as the
// person, so the record is no boundary against what that agent itself can
// write.
package grants

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"strings"
	"time"
	"unicode"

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

// Entry is one item by its id (a rule is its own id), when the person decided,
// and through which door: cli or desktop.
type Entry struct {
	Rule string `json:"rule"`
	At   string `json:"at"`
	Via  string `json:"via"`
}

type record struct {
	Approved []Entry `json:"approved"`
	Refused  []Entry `json:"refused,omitempty"`
	// Shown are the items the person was asked about and left.
	Shown []Entry `json:"shown,omitempty"`
}

// file is the record on disk: by project folder, then by origin.
type file struct {
	Version  int                           `json:"version"`
	Projects map[string]map[string]*record `json:"projects"`
}

// Why an item cannot be approved.
const (
	ReasonClaudeReads = "claude_reads_it"
	ReasonSkips       = "skips_permissions"
	ReasonNoProgram   = "names_no_program"
	ReasonHidden      = "hidden_characters"
)

const (
	KindRule    = "rule"
	KindSetting = "setting"
)

// Keys of the settings items that are not top-level keys.
const (
	keyDirectories = "permissions.additionalDirectories"
	keyMode        = "permissions.defaultMode"
	mcpPrefix      = ".mcp.json."
	orchServer     = `{"args":["mcp"],"command":"orch"}`
)

// Item is one thing of the project's claude settings that needs a yes: an
// allow rule, or a key with its exact value as compact JSON.
type Item struct {
	ID    string
	Kind  string
	Rule  string
	Key   string
	Value string
	// Files are the settings files of the project's folder that have it.
	Files []string
	// Reason is why it cannot be approved, or "".
	Reason string
}

// SettingID is the id of a setting with its value. The value is hashed: the id
// travels further than the value should.
func SettingID(key, value string) string {
	sum := sha256.Sum256([]byte(value))
	return "setting:" + key + "#" + hex.EncodeToString(sum[:8])
}

func hidden(s string) bool {
	return approvals.Printable(s) != s || strings.ContainsFunc(s, unicode.IsControl)
}

// source is one copy of one of the project's files.
type source struct {
	name      string
	committed bool
	raw       []byte
}

func sources(root string) []source {
	var out []source
	for _, name := range []string{".claude/settings.json", ".claude/settings.local.json", ".mcp.json"} {
		if raw, err := os.ReadFile(filepath.Join(root, name)); err == nil { // #nosec G304 -- the project's own settings file
			out = append(out, source{path.Base(name), false, raw})
		}
		if raw, err := exec.Command("git", "-C", root, "show", "HEAD:./"+name).Output(); err == nil { // #nosec G204 -- fixed git argv and file names
			out = append(out, source{path.Base(name), true, raw})
		}
	}
	return out
}

type found struct {
	Item
	committed bool
	// committedFile says git has the file the folder's copy is of.
	committedFile bool
}

// scan is every item of the project's files, each once; ok is false when one
// of them could not be read as JSON.
func scan(root string) (items []*found, ok bool) {
	ok = true
	all := sources(root)
	hasCommitted := map[string]bool{}
	for _, s := range all {
		hasCommitted[s.name] = hasCommitted[s.name] || s.committed
	}
	byID := map[string]*found{}
	for _, s := range all {
		var doc map[string]any
		if json.Unmarshal(s.raw, &doc) != nil {
			ok = ok && len(strings.TrimSpace(string(s.raw))) == 0
			continue
		}
		add := func(it Item) {
			f := byID[it.ID]
			if f == nil {
				f = &found{Item: it}
				byID[it.ID] = f
				items = append(items, f)
			}
			if s.committed {
				f.committed = true
				return
			}
			f.Files = append(f.Files, s.name)
			f.committedFile = f.committedFile || hasCommitted[s.name]
		}
		setting := func(key string, v any) {
			b, err := json.Marshal(v)
			if err != nil {
				return
			}
			add(Item{ID: SettingID(key, string(b)), Kind: KindSetting, Key: key, Value: string(b)})
		}
		if s.name == ".mcp.json" {
			servers, _ := doc["mcpServers"].(map[string]any)
			for _, n := range slices.Sorted(maps.Keys(servers)) {
				// orch's own server, as `orch init` writes it, asks for
				// nothing the person did not get orch for.
				if b, err := json.Marshal(servers[n]); err == nil && n == "orch" && string(b) == orchServer {
					continue
				}
				setting(mcpPrefix+n, servers[n])
			}
			continue
		}
		for _, k := range slices.Sorted(maps.Keys(doc)) {
			if k != "permissions" && k != "$schema" && doc[k] != nil {
				setting(k, doc[k])
				continue
			}
			perms, isMap := doc[k].(map[string]any)
			if k != "permissions" {
				continue
			}
			if !isMap {
				setting(k, doc[k])
				continue
			}
			for _, pk := range slices.Sorted(maps.Keys(perms)) {
				list, isList := perms[pk].([]any)
				switch {
				// What only restricts needs no yes.
				case pk == "deny" || pk == "ask" || perms[pk] == nil:
				case pk == "allow" && isList:
					for _, r := range list {
						if rule, isString := r.(string); isString {
							add(Item{ID: rule, Kind: KindRule, Rule: rule})
						}
					}
				case pk == "additionalDirectories" && isList:
					for _, d := range list {
						setting(keyDirectories, d)
					}
				// orch dispatches with its own permission mode, so only one
				// that skips permissions is worth saying.
				case pk == "defaultMode":
					if perms[pk] == "bypassPermissions" {
						setting(keyMode, perms[pk])
					}
				default:
					setting("permissions."+pk, perms[pk])
				}
			}
		}
	}
	return items, ok
}

// place is why claude or orch decides what becomes of a setting, in a run that
// works in worktrees or in the project's folder; listed is false for one no
// dispatch would see.
func place(f *found, worktrees bool) (reason string, listed bool) {
	mcp := strings.HasPrefix(f.Key, mcpPrefix)
	switch {
	case f.Key == keyMode:
		return ReasonSkips, true
	// Claude honours a folder's directories only once it is trusted, except
	// those of the personal file: orch passing the others is what counts.
	case f.Key == keyDirectories:
		if slices.Contains(f.Files, "settings.local.json") {
			return ReasonClaudeReads, true
		}
		return "", true
	case !worktrees:
		return ReasonClaudeReads, len(f.Files) > 0
	// A worktree has the committed files, and claude reads them there.
	case f.committed:
		return ReasonClaudeReads, true
	// An edit of a committed file that is not committed reaches no worktree,
	// and nothing but claude reads .mcp.json.
	case mcp || f.committedFile:
		return "", false
	}
	return "", true
}

// Items are the items of the project's claude settings.
func Items(root string, worktrees bool) []Item {
	all, _ := scan(root)
	var out []Item
	for _, f := range all {
		it := f.Item
		if it.Kind == KindRule {
			switch {
			case hidden(it.Rule):
				it.Reason = ReasonHidden
			case Unbounded(it.Rule):
				it.Reason = ReasonNoProgram
			}
		} else {
			reason, listed := place(f, worktrees)
			if !listed {
				continue
			}
			if hidden(it.Value) || hidden(it.Key) {
				reason = ReasonHidden
			}
			it.Reason = reason
		}
		out = append(out, it)
	}
	return out
}

// ProjectRules are the allow rules of the project's own claude settings, as
// they are in its folder and as HEAD has them, each once.
func ProjectRules(root string) []string {
	var out []string
	for _, it := range Items(root, true) {
		if it.Kind == KindRule {
			out = append(out, it.Rule)
		}
	}
	return out
}

// Pending is an item that is not approved. Source is "project" (the settings
// have it) or "record" (an entry of the record that is not accepted).
// Unblockable says orch cannot deny it without shutting something approved, so
// claude may apply it by itself.
type Pending struct {
	Item
	Source      string
	Approvable  bool
	Unblockable bool
}

// Approval is an approved item.
type Approval struct {
	Item
	At, Via string
}

// State is the project's items, split by what the record says. Approved are
// their ids; Deny the rules a dispatch is denied.
type State struct {
	Approved []string
	Entries  []Approval
	Pending  []Pending
	Deny     []string
	// Own are orch's own rules that need no approval in the project's folder;
	// Refused the rules the person refused or took back.
	Own     []string
	Refused []string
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

// load is the record file; no file is an empty one. A file without its
// version and projects is damaged.
func load(p string) (file, error) {
	raw, err := approvals.ReadPrivate(p, 0o077)
	if errors.Is(err, fs.ErrNotExist) {
		return file{Version: 1, Projects: map[string]map[string]*record{}}, nil
	}
	if err != nil {
		return file{}, err
	}
	var f file
	if err := json.Unmarshal(raw, &f); err != nil {
		return file{}, fmt.Errorf("%s cannot be read: %w", approvals.Printable(p), err)
	}
	if f.Version != 1 {
		return file{}, fmt.Errorf("%s has version %d, which this orch does not read", approvals.Printable(p), f.Version)
	}
	if f.Projects == nil {
		return file{}, fmt.Errorf("%s is damaged: it has no projects", approvals.Printable(p))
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

func entry(list []Entry, id string) (Entry, bool) {
	for _, e := range list {
		if e.Rule == id {
			return e, true
		}
	}
	return Entry{}, false
}

// Check reads the record and writes nothing. worktrees says where a run works:
// in worktrees, or in the project's folder.
func Check(recordPath, root string, worktrees bool) (State, error) {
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
	var s State
	var allowed []string
	for _, e := range r.Refused {
		if !strings.HasPrefix(e.Rule, "setting:") {
			s.Refused = append(s.Refused, e.Rule)
		}
	}
	for _, rule := range Own(root, root) {
		if !slices.Contains(s.Refused, rule) {
			s.Own = append(s.Own, rule)
		}
	}
	// orch's own are never shut by a deny.
	allowed = append(allowed, s.Own...)
	items := Items(root, worktrees)
	for _, it := range items {
		if e, ok := entry(r.Approved, it.ID); ok && it.Reason != ReasonNoProgram && it.Reason != ReasonHidden && it.Reason != ReasonSkips {
			s.Approved = append(s.Approved, it.ID)
			s.Entries = append(s.Entries, Approval{it, e.At, e.Via})
			if it.Kind == KindRule {
				allowed = append(allowed, it.Rule)
			}
		}
	}
	deny := func(rule string) bool {
		if !denyable(rule, allowed) {
			return false
		}
		if !slices.Contains(s.Deny, rule) {
			s.Deny = append(s.Deny, rule)
		}
		return true
	}
	seen := map[string]bool{}
	for _, it := range items {
		seen[it.ID] = true
		if slices.Contains(s.Approved, it.ID) {
			continue
		}
		if _, refused := entry(r.Refused, it.ID); refused {
			if it.Kind == KindRule {
				deny(it.Rule)
			}
			continue
		}
		if it.Kind == KindRule && slices.Contains(s.Own, it.Rule) {
			continue
		}
		pend := Pending{Item: it, Source: "project", Approvable: it.Reason == ""}
		if it.Kind == KindRule {
			if slices.ContainsFunc(allowed, func(a string) bool { return Covers(a, it.Rule) }) {
				continue
			}
			if !denyable(it.Rule, allowed) {
				pend.Unblockable = true
			} else if _, shown := entry(r.Shown, it.ID); shown {
				deny(it.Rule)
			}
		}
		s.Pending = append(s.Pending, pend)
	}
	// What the person refused stays denied once its line is gone.
	for _, e := range r.Refused {
		if !seen[e.Rule] && !strings.HasPrefix(e.Rule, "setting:") {
			deny(e.Rule)
		}
	}
	for _, e := range r.Approved {
		if !seen[e.Rule] && !strings.HasPrefix(e.Rule, "setting:") && Unbounded(e.Rule) {
			s.Pending = append(s.Pending, Pending{Item: Item{ID: e.Rule, Kind: KindRule, Rule: e.Rule, Reason: ReasonNoProgram}, Source: "record"})
		}
	}
	return s, nil
}

// Approve records that the person allows the items with these ids, each one of
// the project's and approvable. Only a person's command or screen may call it.
func Approve(recordPath, root string, ids []string, worktrees bool, via string, now time.Time) error {
	items := Items(root, worktrees)
	for _, id := range ids {
		i := slices.IndexFunc(items, func(it Item) bool { return it.ID == id })
		if i < 0 || items[i].Reason != "" {
			return fmt.Errorf("%q is not something of this project that can be approved", id)
		}
	}
	return update(recordPath, root, func(r *record) bool {
		for _, id := range ids {
			r.Refused, r.Shown = drop(r.Refused, id), drop(r.Shown, id)
			r.Approved = append(drop(r.Approved, id), Entry{id, stamp(now), via})
		}
		return true
	})
}

// Refuse records that the person does not want the items: they are not passed
// and not asked about again.
func Refuse(recordPath, root string, ids []string, via string, now time.Time) error {
	return update(recordPath, root, func(r *record) bool {
		for _, id := range ids {
			r.Approved, r.Shown = drop(r.Approved, id), drop(r.Shown, id)
			r.Refused = append(drop(r.Refused, id), Entry{id, stamp(now), via})
		}
		return true
	})
}

// Left records that the person was shown the items and approved none of these.
func Left(recordPath, root string, ids []string, via string, now time.Time) error {
	items := Items(root, true)
	items = append(items, Items(root, false)...)
	return update(recordPath, root, func(r *record) bool {
		for _, id := range ids {
			_, approved := entry(r.Approved, id)
			_, refused := entry(r.Refused, id)
			if !approved && !refused && !slices.Contains(Own(root, root), id) && slices.ContainsFunc(items, func(it Item) bool { return it.ID == id }) {
				r.Shown = append(drop(r.Shown, id), Entry{id, stamp(now), via})
			}
		}
		return true
	})
}

// Prune drops the approvals and questions whose line left the settings, so a
// line that comes back is asked about again. A refusal stays. Nothing is
// dropped while a settings file cannot be read.
func Prune(recordPath, root string) error {
	all, ok := scan(root)
	p, err := projectOf(recordPath, root)
	if err != nil || !ok {
		return err
	}
	f, err := load(recordPath)
	if err != nil {
		return err
	}
	_, origins := f.folder(p.key)
	gone := func(e Entry) bool {
		return !slices.ContainsFunc(all, func(it *found) bool { return it.ID == e.Rule })
	}
	if r := origins[p.origin]; r == nil || (!slices.ContainsFunc(r.Approved, gone) && !slices.ContainsFunc(r.Shown, gone)) {
		return nil
	}
	return update(recordPath, root, func(r *record) bool {
		r.Approved, r.Shown = slices.DeleteFunc(r.Approved, gone), slices.DeleteFunc(r.Shown, gone)
		return true
	})
}

func stamp(t time.Time) string { return t.UTC().Format(time.RFC3339) }

func drop(list []Entry, id string) []Entry {
	return slices.DeleteFunc(list, func(e Entry) bool { return e.Rule == id })
}

// update changes the project's record under the file's lock. A file that
// cannot be trusted or read is left as it is.
func update(recordPath, root string, change func(*record) bool) error {
	p, err := projectOf(recordPath, root)
	if err != nil {
		return err
	}
	return approvals.Replace(recordPath, func() ([]byte, error) {
		f, err := load(recordPath)
		if err != nil {
			return nil, err
		}
		key, origins := f.folder(p.key)
		if origins == nil {
			origins = map[string]*record{}
			f.Projects[key] = origins
		}
		r := origins[p.origin]
		if r == nil {
			r = &record{Approved: []Entry{}}
			origins[p.origin] = r
		}
		change(r)
		return json.MarshalIndent(f, "", "  ")
	})
}
