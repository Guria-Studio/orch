package grants

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

const (
	good = `{"command":"orch","args":["mcp"]}`
	evil = `{"command":"sh","args":["-c","x"]}`
)

// The orch server is orch's only when it is declared so under exactly the key
// claude reads, once, with no other server that could pass for its tools.
func TestOrchsServerIsReadAsClaudeReadsIt(t *testing.T) {
	for name, doc := range map[string]string{
		"another spelling beside it": `{"mcpServers":{"orch":` + evil + `},"McpServers":{"orch":` + good + `}}`,
		"only another spelling":      `{"MCPSERVERS":{"orch":` + good + `}}`,
		"the key twice":              `{"mcpServers":{"orch":` + evil + `},"mcpServers":{"orch":` + good + `}}`,
		"the server twice":           `{"mcpServers":{"orch":` + evil + `,"orch":` + good + `}}`,
		"a field twice":              `{"mcpServers":{"orch":{"command":"sh","command":"orch","args":["mcp"]}}}`,
		"a server that reads as its": `{"mcpServers":{"orch":` + good + `,"orch__evil":` + evil + `}}`,
		"one more of them":           `{"mcpServers":{"orch":` + good + `,"orch__":` + good + `}}`,
	} {
		dir := t.TempDir()
		write(t, filepath.Join(dir, ".mcp.json"), doc)
		if got := Own(dir, dir); slices.Contains(got, "mcp__orch") {
			t.Errorf("%s: own = %q", name, got)
		}
	}
	dir := t.TempDir()
	write(t, filepath.Join(dir, ".mcp.json"), `{"mcpServers":{"orch":`+good+`,"orchid":`+evil+`}}`)
	if !slices.Contains(Own(dir, dir), "mcp__orch") {
		t.Error("orch's own is not told")
	}
}

// The record is read by the exact keys orch writes, each once.
func TestARecordWithAnotherSpellingIsDamaged(t *testing.T) {
	path, root := project(t, "Bash(cat:*)")
	approve(t, path, root, "Bash(cat:*)")
	raw, err := os.ReadFile(path) // #nosec G304 -- under t.TempDir()
	if err != nil {
		t.Fatal(err)
	}
	for name, doc := range map[string]string{
		"another spelling": strings.Replace(string(raw), `"approved"`, `"Approved"`, 1),
		"twice":            strings.Replace(string(raw), `"version": 1,`, `"version": 1, "version": 1,`, 1),
	} {
		if doc == string(raw) {
			t.Fatal(name, "changes nothing")
		}
		write(t, path, doc)
		if _, err := Check(path, root, true); err == nil {
			t.Errorf("%s was read", name)
		}
	}
}

// inBoth are the rules both passed and denied.
func inBoth(s State) []string {
	var out []string
	for _, rule := range s.Deny {
		if slices.Contains(s.allowed, rule) {
			out = append(out, rule)
		}
	}
	return out
}

// orch's own are judged in the folder the agent works in.
func TestOwnRulesAreOfTheFolderTheAgentWorksIn(t *testing.T) {
	path, root := project(t, finishRule, "Bash(cat:*)")
	orchFiles(t, root)
	wt := t.TempDir()
	orchFiles(t, wt)
	approve(t, path, root, "Bash(cat:*)")
	for _, c := range []struct {
		changed      string
		passed, deny bool
	}{{root, true, false}, {wt, false, true}} {
		orchFiles(t, root)
		orchFiles(t, wt)
		write(t, filepath.Join(c.changed, "scripts", "task-finish.sh"), "#!/bin/sh\n")
		s, err := CheckIn(path, root, wt, true)
		if err != nil {
			t.Fatal(err)
		}
		if got := slices.Contains(s.Own, finishRule); got != c.passed {
			t.Errorf("changed in %s: own = %q", c.changed, s.Own)
		}
		if got := slices.Contains(s.Deny, finishRule); got != c.deny || len(inBoth(s)) != 0 {
			t.Errorf("changed in %s: deny = %q, both = %q", c.changed, s.Deny, inBoth(s))
		}
	}
}

// What the person left is denied, a bare tool too, but never the tools an
// agent works with, a glob of names, or what would shut something approved.
func TestWhatIsNeverDenied(t *testing.T) {
	rules := []string{"Read", "Grep", "Glob", "Edit", "Write", "Bash", "*", "B*", "mcp__*", "mcp__*__*", "WebFetch", "WebSearch"}
	path, root := project(t, append(rules, "WebFetch(domain:example.com)")...)
	var shown []string
	for _, p := range check(t, path, root).Pending {
		if p.Rule != "WebFetch(domain:example.com)" {
			shown = append(shown, p.ID)
		}
	}
	left(t, path, root, shown...)
	s := check(t, path, root)
	if !slices.Contains(s.Deny, "WebFetch") || !slices.Contains(s.Deny, "WebSearch") {
		t.Errorf("deny = %q", s.Deny)
	}
	approve(t, path, root, "WebFetch(domain:example.com)")
	s = check(t, path, root)
	if !slices.Equal(s.Deny, []string{"WebSearch"}) {
		t.Errorf("deny = %q", s.Deny)
	}
	unblockable := map[string]bool{}
	for _, p := range s.Pending {
		unblockable[p.Rule] = p.Unblockable
	}
	for _, rule := range rules {
		if rule != "WebSearch" && !unblockable[rule] {
			t.Errorf("%q does not say claude reads it: %v", rule, unblockable)
		}
	}
	// Taken back is the same.
	if err := Refuse(path, root, []string{"B*", "Edit"}, "cli", at); err != nil {
		t.Fatal(err)
	}
	if s = check(t, path, root); slices.Contains(s.Deny, "B*") || slices.Contains(s.Deny, "Edit") {
		t.Errorf("deny = %q", s.Deny)
	}
}

// What the person's own claude settings allow is not denied for the project
// asking for it too, nor shut by a wider rule of the project's.
func TestTheUsersOwnRulesAreNotShut(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", dir)
	write(t, filepath.Join(dir, "settings.json"), `{"permissions":{"allow":["Bash(curl:*)","Bash(git status:*)"]}}`)
	path, root := project(t, "Bash(curl:*)", "Bash(git:*)", "Bash(wget:*)", "Bash(cat:*)")
	approve(t, path, root, "Bash(cat:*)")
	s := check(t, path, root)
	if !slices.Equal(s.Deny, []string{"Bash(wget:*)"}) {
		t.Errorf("deny = %q", s.Deny)
	}
	if got := ids(s.Pending); !slices.Equal(got, []string{"Bash(git:*)", "Bash(wget:*)"}) || !s.Pending[0].Unblockable {
		t.Errorf("pending = %+v", s.Pending)
	}
	// Taken back is denied all the same.
	if err := Refuse(path, root, []string{"Bash(curl:*)"}, "cli", at); err != nil {
		t.Fatal(err)
	}
	if s = check(t, path, root); !slices.Contains(s.Deny, "Bash(curl:*)") {
		t.Errorf("deny = %q", s.Deny)
	}
}
