package grants

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// OrchTools are the tools orch's MCP server has (internal/mcp): the only ones
// orch vouches for under its name.
var OrchTools = []string{
	"orch_ask", "orch_block", "orch_budget", "orch_context", "orch_events", "orch_get_task", "orch_knowledge_search",
	"orch_learn", "orch_list_tasks", "orch_report_finding", "orch_run_status", "orch_set_status", "orch_show",
	"orch_task_note", "orch_task_stop",
}

// strictObject reads one JSON object, by the exact keys it has, and refuses one
// that names a key twice anywhere: which of the two counts is the reader's
// choice, and orch must not choose other than claude does.
func strictObject(raw []byte) (map[string]any, error) {
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	v, err := strictValue(dec)
	if err != nil {
		return nil, err
	}
	if _, err := dec.Token(); !errors.Is(err, io.EOF) {
		return nil, errors.New("more than one value")
	}
	obj, ok := v.(map[string]any)
	if !ok {
		return nil, errors.New("not an object")
	}
	return obj, nil
}

func strictValue(dec *json.Decoder) (any, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	var out any
	switch tok {
	case json.Delim('{'):
		obj := map[string]any{}
		for dec.More() {
			key, err := dec.Token()
			if err != nil {
				return nil, err
			}
			name, ok := key.(string)
			if !ok {
				return nil, errors.New("a key that is not a string")
			}
			if _, twice := obj[name]; twice {
				return nil, errors.New("a key is named twice")
			}
			if obj[name], err = strictValue(dec); err != nil {
				return nil, err
			}
		}
		out = obj
	case json.Delim('['):
		list := []any{}
		for dec.More() {
			v, err := strictValue(dec)
			if err != nil {
				return nil, err
			}
			list = append(list, v)
		}
		out = list
	default:
		return tok, nil
	}
	_, err = dec.Token() // the closing delimiter
	return out, err
}

// misspelled reports whether obj has a key that is one of keys in another
// letter case, which Go's decoding would read as that key.
func misspelled(obj map[string]any, keys ...string) bool {
	for name := range obj {
		if !slices.Contains(keys, name) && slices.ContainsFunc(keys, func(k string) bool { return strings.EqualFold(k, name) }) {
			return true
		}
	}
	return false
}

// exactRecord reports whether every key of the record that orch reads is
// written as orch writes it, once.
func exactRecord(raw []byte) error {
	doc, err := strictObject(raw)
	if err != nil {
		return err
	}
	bad := errors.New("a key is not written as orch writes it")
	if misspelled(doc, "version", "projects") {
		return bad
	}
	projects, _ := doc["projects"].(map[string]any)
	for _, p := range projects {
		origins, _ := p.(map[string]any)
		for _, r := range origins {
			rec, _ := r.(map[string]any)
			if misspelled(rec, "approved", "refused", "shown", "asked") {
				return bad
			}
			for _, list := range rec {
				entries, _ := list.([]any)
				for _, e := range entries {
					if entry, _ := e.(map[string]any); misspelled(entry, "rule", "at", "via") {
						return bad
					}
				}
			}
		}
	}
	return nil
}

// PermissionLists are the allow, ask and deny rules of a claude settings file,
// by the exact keys claude reads; ok is false when the file is not an object or
// holds something else there.
func PermissionLists(raw []byte) (allow, ask, deny []string, ok bool) {
	var doc map[string]any
	if json.Unmarshal(Text(raw), &doc) != nil {
		return nil, nil, nil, false
	}
	perms, isObject := doc["permissions"].(map[string]any)
	if !isObject {
		return nil, nil, nil, doc["permissions"] == nil
	}
	ok = true
	list := func(key string) (out []string) {
		items, isList := perms[key].([]any)
		ok = ok && (isList || perms[key] == nil)
		for _, v := range items {
			s, isString := v.(string)
			ok = ok && (isString || v == nil)
			out = append(out, s)
		}
		return out
	}
	allow, ask, deny = list("allow"), list("ask"), list("deny")
	if !ok {
		return nil, nil, nil, false
	}
	return allow, ask, deny, true
}

// UserSettings is the person's own claude settings file, or "".
func UserSettings() string {
	if dir := os.Getenv("CLAUDE_CONFIG_DIR"); dir != "" {
		return filepath.Join(dir, "settings.json")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return ""
	}
	return filepath.Join(home, ".claude", "settings.json")
}

// userRules are what the person's own claude settings allow: theirs already,
// which no deny of orch's shuts.
func userRules() []string {
	raw, err := os.ReadFile(UserSettings())
	if err != nil {
		return nil
	}
	allow, _, _, _ := PermissionLists(raw)
	return allow
}
