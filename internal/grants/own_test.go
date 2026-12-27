package grants

import (
	"crypto/sha256"
	"encoding/hex"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Guria-Studio/orch/internal/templates"
)

const (
	finishRule = "Bash(scripts/task-finish.sh:*)"
	blockRule  = "Bash(scripts/task-block.sh:*)"
)

// orchFiles puts in dir the two scripts and the MCP entry as `orch init`
// writes them.
func orchFiles(t *testing.T, dir string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(dir, "scripts"), 0o750); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"task-finish.sh", "task-block.sh"} {
		body, err := fs.ReadFile(templates.Files(), "scripts/"+name)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "scripts", name), body, 0o700); err != nil { // #nosec G306 -- a script
			t.Fatal(err)
		}
	}
	write(t, filepath.Join(dir, ".mcp.json"), `{"mcpServers":{"orch":{"command":"orch","args":["mcp"]}}}`)
}

func write(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// The rules that report a task need no approval while what they run is orch's.
func TestOwnRules(t *testing.T) {
	dir := t.TempDir()
	orchFiles(t, dir)
	all := []string{"mcp__orch", finishRule, blockRule}
	if got := Own(dir, dir); !slices.Equal(got, all) {
		t.Fatalf("own = %q", got)
	}
	finish := filepath.Join(dir, "scripts", "task-finish.sh")
	write(t, finish, "#!/bin/sh\necho changed\n")
	if got := Own(dir, dir); slices.Contains(got, finishRule) || !slices.Contains(got, blockRule) {
		t.Errorf("a changed script: %q", got)
	}
	// A link to orch's own script is not the script.
	other := t.TempDir()
	orchFiles(t, other)
	if err := os.Remove(finish); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(other, "scripts", "task-finish.sh"), finish); err != nil {
		t.Fatal(err)
	}
	if got := Own(dir, dir); slices.Contains(got, finishRule) {
		t.Errorf("a link: %q", got)
	}
	linked := t.TempDir()
	if err := os.Symlink(filepath.Join(other, "scripts"), filepath.Join(linked, "scripts")); err != nil {
		t.Fatal(err)
	}
	if got := Own(linked, linked); len(got) != 0 {
		t.Errorf("a linked folder: %q", got)
	}
	// The scripts are the ones where the agent works.
	if got := Own(other, t.TempDir()); !slices.Equal(got, []string{"mcp__orch"}) {
		t.Errorf("a worktree without them: %q", got)
	}
	for what, body := range map[string]string{
		"another command": `{"mcpServers":{"orch":{"command":"./orch","args":["mcp"]}}}`,
		"an environment":  `{"mcpServers":{"orch":{"command":"orch","args":["mcp"],"env":{}}}}`,
		"no entry":        `{"mcpServers":{}}`,
		"not JSON":        `{`,
	} {
		write(t, filepath.Join(other, ".mcp.json"), body)
		if got := Own(other, other); slices.Contains(got, "mcp__orch") {
			t.Errorf("%s: %q", what, got)
		}
	}
}

// Every script an orch ever wrote is its own: the ones here and the older
// ones, by the hash of their bytes.
func TestOwnScriptHashes(t *testing.T) {
	for name, hashes := range ownScripts {
		for _, path := range []string{"scripts/" + name, "../templates/testdata/python-frozen/templates/scripts/" + name} {
			body, err := fs.ReadFile(templates.Files(), path)
			if err != nil {
				body, err = os.ReadFile(path) // #nosec G304 -- fixed paths
			}
			if err != nil {
				t.Fatal(err)
			}
			sum := sha256.Sum256(body)
			if !slices.Contains(hashes, hex.EncodeToString(sum[:])) {
				t.Errorf("%s is not listed: %x", path, sum)
			}
		}
	}
}

// orch's own rules are not pending and leaving them denies nothing; a person
// who revokes one is respected.
func TestOwnRulesInTheRecord(t *testing.T) {
	path, root := project(t, finishRule, blockRule, "Bash(curl:*)")
	orchFiles(t, root)
	s := check(t, path, root)
	if got := ids(s.Pending); !slices.Equal(got, []string{"Bash(curl:*)"}) || len(s.Own) != 3 {
		t.Fatalf("pending = %q, own = %q", got, s.Own)
	}
	left(t, path, root, finishRule, blockRule, "Bash(curl:*)")
	if s = check(t, path, root); !slices.Equal(s.Deny, []string{"Bash(curl:*)"}) {
		t.Errorf("deny = %q", s.Deny)
	}
	// A script that is no longer orch's is asked about, and denied as any
	// rule not approved.
	write(t, filepath.Join(root, "scripts", "task-finish.sh"), "#!/bin/sh\n")
	if s = check(t, path, root); !slices.Contains(s.Deny, finishRule) || !slices.Contains(ids(s.Pending), finishRule) {
		t.Errorf("deny = %q", s.Deny)
	}
	if err := Refuse(path, root, []string{blockRule}, "cli", at); err != nil {
		t.Fatal(err)
	}
	allow(t, root)
	if s = check(t, path, root); slices.Contains(s.Own, blockRule) || !slices.Contains(s.Deny, blockRule) || !slices.Contains(s.Refused, blockRule) {
		t.Errorf("own = %q, deny = %q", s.Own, s.Deny)
	}
	if err := Restore(path, root, []string{blockRule}); err != nil {
		t.Fatal(err)
	}
	if s = check(t, path, root); !slices.Contains(s.Own, blockRule) || slices.Contains(s.Deny, blockRule) {
		t.Errorf("restored: own = %q, deny = %q", s.Own, s.Deny)
	}
}
