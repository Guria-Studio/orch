package scaffold

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/Guria-Studio/orch/internal/doctor"
)

func TestAllowOrchTools(t *testing.T) {
	tests := []struct {
		name      string
		before    string // "" = no file
		wantAdded []string
		want      string
	}{
		{
			name:      "no settings yet",
			wantAdded: doctor.OrchToolRules,
			want: `{
  "permissions": {
    "allow": [
      "mcp__orch",
      "Bash(scripts/task-finish.sh:*)",
      "Bash(scripts/task-block.sh:*)"
    ]
  }
}
`,
		},
		{
			name:      "the operator's keys, rules and order stay",
			before:    `{"$schema":"x","permissions":{"deny":["Bash(rm:*)"],"allow":["Bash(go test:*)","mcp__orch"]},"env":{"A":"1"}}`,
			wantAdded: []string{"Bash(scripts/task-finish.sh:*)", "Bash(scripts/task-block.sh:*)"},
			want: `{
  "$schema": "x",
  "permissions": {
    "deny": [
      "Bash(rm:*)"
    ],
    "allow": [
      "Bash(go test:*)",
      "mcp__orch",
      "Bash(scripts/task-finish.sh:*)",
      "Bash(scripts/task-block.sh:*)"
    ]
  },
  "env": {
    "A": "1"
  }
}
`,
		},
		{
			name:   "nothing missing leaves the file alone",
			before: `{"permissions":{"allow":["mcp__orch__*","Bash"]}}`,
			want:   `{"permissions":{"allow":["mcp__orch__*","Bash"]}}`,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			root := t.TempDir()
			path := filepath.Join(root, ".claude", "settings.json")
			if tt.before != "" {
				if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(path, []byte(tt.before), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			added, err := AllowOrchTools(root)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(added, tt.wantAdded) {
				t.Errorf("added = %v, want %v", added, tt.wantAdded)
			}
			got, err := os.ReadFile(path) // #nosec G304 -- under t.TempDir()
			if err != nil {
				t.Fatal(err)
			}
			if string(got) != tt.want {
				t.Errorf("file:\n%s\nwant:\n%s", got, tt.want)
			}
			if m := doctor.UnwrittenOrchRules(root); len(m) != 0 {
				t.Errorf("still missing %v", m)
			}
		})
	}
}

// A file orch cannot read as an object is reported, never overwritten.
func TestAllowOrchToolsRefusesABrokenFile(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, ".claude", "settings.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(`{"permissions": [`), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := AllowOrchTools(root); err == nil {
		t.Fatal("want an error")
	}
	if got, _ := os.ReadFile(path); string(got) != `{"permissions": [` { // #nosec G304 -- under t.TempDir()
		t.Errorf("file changed to %s", got)
	}
}

// MergeAllowRules is the write's pure half, for a caller that reads and
// writes the file itself (the desktop, through a server for a remote
// folder): it adds only the rules permissions.allow does not hold yet, each
// once, and keeps every other key, rule and order.
func TestMergeAllowRules(t *testing.T) {
	tests := []struct {
		name      string
		before    string // "" = no file
		rules     []string
		wantAdded []string
		want      string // "" = unchanged, nothing to write
	}{
		{
			name:      "no file: permissions.allow created",
			rules:     []string{"Bash(cat:*)", "Bash(ls:*)"},
			wantAdded: []string{"Bash(cat:*)", "Bash(ls:*)"},
			want:      "{\n  \"permissions\": {\n    \"allow\": [\n      \"Bash(cat:*)\",\n      \"Bash(ls:*)\"\n    ]\n  }\n}\n",
		},
		{
			name:      "no permissions key: added after the others",
			before:    `{"model":"opus","hooks":{"Stop":[]}}`,
			rules:     []string{"Bash(grep:*)"},
			wantAdded: []string{"Bash(grep:*)"},
			want:      "{\n  \"model\": \"opus\",\n  \"hooks\": {\n    \"Stop\": []\n  },\n  \"permissions\": {\n    \"allow\": [\n      \"Bash(grep:*)\"\n    ]\n  }\n}\n",
		},
		{
			name:      "no duplicates: what is there already, and repeats among the rules",
			before:    `{"permissions":{"deny":["Bash(rm:*)"],"allow":["Bash(cat:*)"],"defaultMode":"acceptEdits"}}`,
			rules:     []string{"Bash(cat:*)", "Bash(ls:*)", "Bash(ls:*)"},
			wantAdded: []string{"Bash(ls:*)"},
			want:      "{\n  \"permissions\": {\n    \"deny\": [\n      \"Bash(rm:*)\"\n    ],\n    \"allow\": [\n      \"Bash(cat:*)\",\n      \"Bash(ls:*)\"\n    ],\n    \"defaultMode\": \"acceptEdits\"\n  }\n}\n",
		},
		{
			name:   "everything allowed already: nothing to write",
			before: `{"permissions":{"allow":["Bash(cat:*)"]}}`,
			rules:  []string{"Bash(cat:*)"},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			var raw []byte
			if tt.before != "" {
				raw = []byte(tt.before)
			}
			out, added, err := MergeAllowRules(raw, tt.rules)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(added, tt.wantAdded) {
				t.Errorf("added = %v, want %v", added, tt.wantAdded)
			}
			if tt.want == "" {
				if out != nil {
					t.Errorf("out = %s, want nil: nothing to write", out)
				}
				return
			}
			if string(out) != tt.want {
				t.Errorf("out:\n%s\nwant:\n%s", out, tt.want)
			}
		})
	}
}

// A file that is not an object, or whose permissions or allow has the wrong
// shape, is an error: never a rewrite.
func TestMergeAllowRulesRefusesWhatItCannotRead(t *testing.T) {
	for _, before := range []string{`{"permissions": [`, `[]`, `{"permissions":[]}`, `{"permissions":{"allow":"Bash"}}`} {
		if out, _, err := MergeAllowRules([]byte(before), []string{"Bash(ls:*)"}); err == nil {
			t.Errorf("MergeAllowRules(%s) = %s, want an error", before, out)
		}
	}
}
