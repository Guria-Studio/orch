package grants

import (
	"bytes"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
)

// Text is a settings file's bytes without the byte order mark claude reads past.
func Text(raw []byte) []byte { return bytes.TrimPrefix(raw, []byte("\xef\xbb\xbf")) }

// Unreadable is the first of dir's claude settings files that is there and orch
// cannot read, and why: what it holds, claude may still take.
func Unreadable(dir string) (string, error) {
	for _, name := range []string{"settings.json", "settings.local.json"} {
		file := filepath.Join(dir, ".claude", name)
		raw, err := os.ReadFile(file) // #nosec G304 -- the project's own settings file
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return file, err
		}
		if raw = bytes.TrimSpace(Text(raw)); len(raw) == 0 {
			continue
		}
		var doc map[string]any
		if err := json.Unmarshal(raw, &doc); err != nil {
			return file, err
		}
	}
	return "", nil
}

// UndeniedIn are the allow rules of dir's own settings that nobody approved and
// an agent working in dir is not denied, since that would shut something.
func (s State) UndeniedIn(dir string) []string {
	if !s.Answered {
		return nil
	}
	return slices.DeleteFunc(ProjectRules(dir), func(rule string) bool {
		return covered(s.allowed, rule) || covered(s.users, rule) || s.deniable(rule)
	})
}

// denyTaken denies what the person took back, out of a wider approval too,
// unless that would shut an approval no wider than it, or take from the agent a
// tool it works with; then it is named.
func (s *State) denyTaken(rule string) {
	held := slices.DeleteFunc(slices.Clone(s.allowed), func(a string) bool { return Covers(a, rule) })
	list := &s.Deny
	if !denyable(rule, held) {
		list = &s.Undenied
	}
	if !slices.Contains(*list, rule) {
		*list = append(*list, rule)
	}
}
