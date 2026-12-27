package grants

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// OwnRules are the rules an agent needs to report its task: orch's MCP tools
// and the two scripts. They need no approval while Own says what they name is
// orch's.
var OwnRules = []string{ownServerRule, ownScriptRule("task-finish.sh"), ownScriptRule("task-block.sh")}

const ownServerRule = "mcp__orch"

func ownScriptRule(name string) string { return "Bash(scripts/" + name + ":*)" }

// ownScripts are the SHA-256 of every version of the two scripts orch has
// written into a project.
var ownScripts = map[string][]string{
	"task-finish.sh": {
		"f29b526161dbf8a973ac303c4380404f3b28434b7261cbea66c141992945ae1f",
		"ffcb19dfbdaee11f0029eeac3c35024c5d28d9d240ad491b5d1167cdb35c8246",
		"a0d20ae60619a3d234fd40a0122d64308f378efee218e24b97a07e88c076ea51",
	},
	"task-block.sh": {
		"02af93a1e520ab6427c69f95968efefa29982c833432d0684d3ed4d453c7f6fe",
		"9ac8482b98afb10b21007028ca19d5f88df5402304e0cba1f2d452f78990cf98",
	},
}

// Own are the rules of OwnRules that are orch's for an agent working in
// workdir on the project in root: the `orch` MCP server is declared exactly as
// orch writes it, and a script is, byte for byte, one orch wrote, neither it
// nor its folder a link. Whether the person took one back is the record's to
// say (State.Refused).
func Own(root, workdir string) []string {
	var out []string
	if ownMCP(workdir, root) {
		out = append(out, ownServerRule)
	}
	for _, name := range []string{"task-finish.sh", "task-block.sh"} {
		if ownScript(workdir, name) {
			out = append(out, ownScriptRule(name))
		}
	}
	return out
}

func ownScript(dir, name string) bool {
	folder := filepath.Join(dir, "scripts")
	if info, err := os.Lstat(folder); err != nil || !info.IsDir() {
		return false
	}
	body, err := readPlain(filepath.Join(folder, name))
	if err != nil {
		return false
	}
	sum := sha256.Sum256(body)
	return slices.Contains(ownScripts[name], hex.EncodeToString(sum[:]))
}

// ownMCP reports whether every `orch` server the folders' .mcp.json files
// declare is orch's, and one of them declares it.
func ownMCP(dirs ...string) bool {
	found := false
	for _, dir := range dirs {
		body, err := readPlain(filepath.Join(dir, ".mcp.json"))
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return false
		}
		doc, err := strictObject(body)
		if err != nil {
			return false
		}
		servers, _ := doc["mcpServers"].(map[string]any)
		// A server whose name starts so would have tools that read as orch's.
		for name := range servers {
			if n := toolName(name); name != "orch" && (n == "orch" || strings.HasPrefix(n, "orch_")) {
				return false
			}
		}
		if server, ok := servers["orch"]; ok {
			b, err := json.Marshal(server)
			if err != nil || string(b) != orchServer {
				return false
			}
			found = true
		}
	}
	return found
}

// readPlain reads a regular file that is not a link.
func readPlain(path string) ([]byte, error) {
	info, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !info.Mode().IsRegular() {
		return nil, errors.New("not a regular file")
	}
	f, err := os.Open(path) // #nosec G304 -- fixed names under the project
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	return io.ReadAll(io.LimitReader(f, 1<<20))
}

// Restore forgets that the person was asked about or took back the ids, which
// are orch's own rules and need no approval.
func Restore(recordPath, root string, ids []string) error {
	return update(recordPath, root, func(r *record) bool {
		for _, id := range ids {
			r.Approved, r.Refused, r.Shown = drop(r.Approved, id), drop(r.Refused, id), drop(r.Shown, id)
		}
		return true
	})
}

// toolName is a server's name as claude writes it in its tools' names.
func toolName(server string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-' {
			return r
		}
		return '_'
	}, server)
}
