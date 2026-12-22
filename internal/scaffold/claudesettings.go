package scaffold

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"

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
	return addAllowRules(filepath.Join(root, ".claude", "settings.json"), doctor.MissingOrchRules(root))
}

// AllowClaudeRules adds rules the caller found missing to the project's
// .claude/settings.json the same way, such as doctor.MissingToolchainRules
// (#618).
func AllowClaudeRules(root string, rules []string) ([]string, error) {
	return addAllowRules(filepath.Join(root, ".claude", "settings.json"), rules)
}

// AllowAgyTools adds the rules that are missing to agy's settings file at
// path, the same way (#383).
func AllowAgyTools(path string, rules []string) ([]string, error) {
	return addAllowRules(path, doctor.MissingAgyRules(path, rules))
}

// addAllowRules appends missing to permissions.allow in the JSON settings
// file at path, creating it when there is none.
func addAllowRules(path string, missing []string) ([]string, error) {
	if len(missing) == 0 {
		return nil, nil
	}
	raw, err := os.ReadFile(path) // #nosec G304 -- a CLI's settings file, named by the caller
	switch {
	case errors.Is(err, os.ErrNotExist):
		raw = nil
	case err != nil:
		return nil, fmt.Errorf("read %s: %w", path, err)
	}
	out, added, err := MergeAllowRules(raw, missing)
	if errors.Is(err, ErrNotAnObject) {
		return nil, fmt.Errorf("%s %w; add %v to permissions.allow by hand", path, err, missing)
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	if len(added) == 0 {
		return nil, nil
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		return nil, fmt.Errorf("create %s: %w", filepath.Dir(path), err)
	}
	if err := os.WriteFile(path, out, 0o600); err != nil {
		return nil, fmt.Errorf("write %s: %w", path, err)
	}
	return added, nil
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
