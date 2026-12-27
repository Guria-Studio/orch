package scaffold

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"syscall"

	"github.com/Guria-Studio/orch/internal/doctor"
)

// AllowOrchTools adds the rules of doctor.OrchToolRules that are missing to
// the project's .claude/settings.json, creating it when there is none, and
// returns what it added. It only adds: a rule the operator wrote, an allow or
// a deny, is never removed or reordered, and the file's other keys keep their
// order. A file that is not a JSON object is an error, not a rewrite.
//
// settings.json rather than settings.local.json: it is the one a worktree
// checks out, and the engine passes its permissions to every claude dispatch
// (#361).
func AllowOrchTools(root string) ([]string, error) {
	return addAllowRules(filepath.Join(root, ".claude", "settings.json"), root, doctor.UnwrittenOrchRules(root))
}

// AllowClaudeRules adds rules the caller found missing to the project's
// .claude/settings.json the same way, such as doctor.MissingToolchainRules
// (#618).
func AllowClaudeRules(root string, rules []string) ([]string, error) {
	return addAllowRules(filepath.Join(root, ".claude", "settings.json"), root, rules)
}

// AllowAgyTools adds the rules that are missing to agy's settings file at
// path, the same way (#383).
func AllowAgyTools(path string, rules []string) ([]string, error) {
	return addAllowRules(path, "", doctor.MissingAgyRules(path, rules))
}

// addAllowRules appends missing to permissions.allow in the JSON settings
// file at path, creating it when there is none. root, when set, is the folder
// the file has to stay inside.
func addAllowRules(path, root string, missing []string) ([]string, error) {
	if len(missing) == 0 {
		return nil, nil
	}
	var added []string
	err := editFile(path, root, true, func(raw []byte) ([]byte, error) {
		out, got, err := MergeAllowRules(raw, missing)
		if errors.Is(err, ErrNotAnObject) {
			return nil, fmt.Errorf("%s %w; add %v to permissions.allow by hand", path, err, missing)
		}
		if err != nil {
			return nil, fmt.Errorf("%s: %w", path, err)
		}
		added = got
		return out, nil
	})
	if err != nil {
		return nil, err
	}
	return added, nil
}

// editFile replaces the file at path with what change makes of its text (nil
// text for no file; a nil answer writes nothing), in one rename, under a lock
// of its folder, so that two writers lose nothing. A link is written through
// and stays a link; with root set, only while it leads inside root. An
// existing file keeps its mode, and a read-only one is left as it is. create
// makes the folder.
func editFile(path, root string, create bool, change func([]byte) ([]byte, error)) (err error) {
	if create {
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			return fmt.Errorf("create %s: %w", filepath.Dir(path), err)
		}
	}
	target := path
	if _, lerr := os.Lstat(path); lerr == nil {
		if target, err = filepath.EvalSymlinks(path); err != nil {
			return fmt.Errorf("resolve %s: %w", path, err)
		}
	}
	dir := filepath.Dir(target)
	lock, err := os.Open(dir) // #nosec G304 -- the settings file's own folder
	if errors.Is(err, os.ErrNotExist) {
		return nil // nothing there, and nothing to create
	}
	if err != nil {
		return err
	}
	defer func() { _ = lock.Close() }() // closing releases it
	//nolint:gosec // a file descriptor fits in an int
	if err := syscall.Flock(int(lock.Fd()), syscall.LOCK_EX); err != nil {
		return fmt.Errorf("lock %s: %w", dir, err)
	}
	if root != "" {
		r, err1 := filepath.EvalSymlinks(root)
		d, err2 := filepath.EvalSymlinks(dir)
		if err := errors.Join(err1, err2); err != nil {
			return err
		}
		if rel, err := filepath.Rel(r, d); err != nil || !filepath.IsLocal(rel) {
			return fmt.Errorf("%s leads outside the project", path)
		}
	}
	mode := os.FileMode(0o600)
	raw, err := os.ReadFile(target) // #nosec G304 -- a CLI's settings file, named by the caller
	exists := err == nil
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("read %s: %w", path, err)
	}
	if exists {
		info, err := os.Stat(target)
		if err != nil {
			return err
		}
		mode = info.Mode().Perm()
	}
	out, err := change(raw)
	if err != nil || out == nil {
		return err
	}
	if mode&0o200 == 0 {
		return fmt.Errorf("write %s: it is read-only", path)
	}
	tmp, err := os.CreateTemp(dir, ".orch-*")
	if err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	defer func() { _ = os.Remove(tmp.Name()) }() // gone already once renamed
	_, err = tmp.Write(out)
	if err = errors.Join(err, tmp.Chmod(mode), tmp.Sync(), tmp.Close()); err != nil {
		return fmt.Errorf("write %s: %w", path, err)
	}
	return os.Rename(tmp.Name(), target)
}

// RemoveAllowRules is raw with rules taken out of permissions.allow, and those
// it had; every other key, rule and order is kept. A nil out means nothing to
// write.
func RemoveAllowRules(raw []byte, rules []string) (out []byte, removed []string, err error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		return nil, nil, nil
	}
	top, err := decodeOrdered(raw)
	if err != nil {
		return nil, nil, fmt.Errorf("%w (%w)", ErrNotAnObject, err)
	}
	p, ok := top.get("permissions")
	if !ok {
		return nil, nil, nil
	}
	perms, err := decodeOrdered(p)
	if err != nil {
		return nil, nil, fmt.Errorf("permissions is not an object (%w)", err)
	}
	a, ok := perms.get("allow")
	if !ok {
		return nil, nil, nil
	}
	var allow []json.RawMessage
	if err := json.Unmarshal(a, &allow); err != nil {
		return nil, nil, fmt.Errorf("permissions.allow is not a list (%w)", err)
	}
	kept := []json.RawMessage{}
	for _, r := range allow {
		var s string
		if json.Unmarshal(r, &s) == nil && slices.Contains(rules, s) {
			removed = append(removed, s)
			continue
		}
		kept = append(kept, r)
	}
	if len(removed) == 0 {
		return nil, nil, nil
	}
	list, _ := json.Marshal(kept)
	perms.set("allow", list)
	top.set("permissions", perms.encode())
	var b bytes.Buffer
	if err := json.Indent(&b, top.encode(), "", "  "); err != nil {
		return nil, nil, fmt.Errorf("format the settings: %w", err)
	}
	b.WriteByte('\n')
	return b.Bytes(), removed, nil
}

// ErrNotAnObject is MergeAllowRules' answer for a settings file that is not
// a JSON object at all.
var ErrNotAnObject = errors.New("is not a JSON object")

// MergeAllowRules is raw, a claude settings file's text (nil or empty for no
// file), with the rules its permissions.allow does not hold yet appended,
// each once, and those rules. Every other key, rule and order is kept; the
// result is indented two spaces with a final newline. Nothing to add is a nil
// out and no rules: the caller writes nothing. A document that is not an
// object, or whose permissions or allow has another shape, is an error, never
// a rewrite.
//
// It is the pure half of AllowClaudeRules, for a caller that reads and writes
// the file itself: the desktop, through a server for a remote folder.
func MergeAllowRules(raw []byte, rules []string) (out []byte, added []string, err error) {
	if len(bytes.TrimSpace(raw)) == 0 {
		raw = []byte("{}")
	}
	top, err := decodeOrdered(raw)
	if err != nil {
		return nil, nil, fmt.Errorf("%w (%w)", ErrNotAnObject, err)
	}
	perms := &orderedObject{}
	if p, ok := top.get("permissions"); ok {
		if perms, err = decodeOrdered(p); err != nil {
			return nil, nil, fmt.Errorf("permissions is not an object (%w)", err)
		}
	}
	var allow []json.RawMessage
	if a, ok := perms.get("allow"); ok {
		if err := json.Unmarshal(a, &allow); err != nil {
			return nil, nil, fmt.Errorf("permissions.allow is not a list (%w)", err)
		}
	}
	have := map[string]bool{}
	for _, r := range allow {
		var s string
		if json.Unmarshal(r, &s) == nil {
			have[s] = true
		}
	}
	for _, rule := range rules {
		if have[rule] {
			continue
		}
		have[rule] = true
		added = append(added, rule)
		q, _ := json.Marshal(rule)
		allow = append(allow, q)
	}
	if len(added) == 0 {
		return nil, nil, nil
	}
	a, _ := json.Marshal(allow)
	perms.set("allow", a)
	top.set("permissions", perms.encode())

	var b bytes.Buffer
	if err := json.Indent(&b, top.encode(), "", "  "); err != nil {
		return nil, nil, fmt.Errorf("format the settings: %w", err)
	}
	b.WriteByte('\n')
	return b.Bytes(), added, nil
}

// orderedObject is a JSON object that remembers its key order, so a file
// orch adds to reads as the operator left it.
type orderedObject struct {
	keys []string
	vals map[string]json.RawMessage
}

func decodeOrdered(raw []byte) (*orderedObject, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	if tok, err := dec.Token(); err != nil || tok != json.Delim('{') {
		return nil, errors.New("not an object")
	}
	o := &orderedObject{vals: map[string]json.RawMessage{}}
	for dec.More() {
		tok, err := dec.Token()
		if err != nil {
			return nil, err
		}
		key, _ := tok.(string)
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return nil, err
		}
		if _, dup := o.vals[key]; !dup {
			o.keys = append(o.keys, key)
		}
		o.vals[key] = v
	}
	return o, nil
}

func (o *orderedObject) get(key string) (json.RawMessage, bool) {
	v, ok := o.vals[key]
	return v, ok
}

func (o *orderedObject) set(key string, v json.RawMessage) {
	if o.vals == nil {
		o.vals = map[string]json.RawMessage{}
	}
	if _, ok := o.vals[key]; !ok {
		o.keys = append(o.keys, key)
	}
	o.vals[key] = v
}

func (o *orderedObject) remove(key string) {
	delete(o.vals, key)
	o.keys = slices.DeleteFunc(o.keys, func(k string) bool { return k == key })
}

func (o *orderedObject) encode() json.RawMessage {
	var b bytes.Buffer
	b.WriteByte('{')
	for i, k := range o.keys {
		if i > 0 {
			b.WriteByte(',')
		}
		q, _ := json.Marshal(k)
		b.Write(q)
		b.WriteByte(':')
		b.Write(o.vals[k])
	}
	b.WriteByte('}')
	return b.Bytes()
}
