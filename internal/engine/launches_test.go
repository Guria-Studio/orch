package engine

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"maps"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// launches is every place of orch that can start an agent's CLI, by file, with
// how many such calls it has and what each passes of the project's claude
// permissions. A call added anywhere fails this test until it is listed here:
// first decide what it passes. A claude that works on the project headless
// gets dispatchSettings.
var launches = map[string]int{
	// Claude, on the project, headless: dispatchSettings.
	"internal/engine/spawn.go": 2, // a task, retried too (scheduler's claudeSettings)
	"internal/cli/welcome.go":  4, // the plan (ClaudeSettings); the others start orch

	// Claude with no tools, in an empty folder: nothing of the project's.
	"internal/ci/run.go": 1, // review, verify, land, `ci review`, report summary

	// A person's own session, where claude asks them: nothing is passed, and
	// claude applies the project's settings as it does for them.
	"internal/cli/start.go":                 3, // the planner at the terminal; the others start orch
	"internal/chat/chat.go":                 1, // a chat in the app (claude-acp)
	"internal/workspace/local/terminals.go": 1, // a terminal tab

	// An ACP agent: `orch acp run` starts it unattended, allows each thing it
	// asks once, and passes no settings; claude-acp included.
	"internal/acp/client.go": 1,

	// Not an agent's session.
	"internal/cli/doctorsmoke.go":             1, // rebuilds a smoke's argv to check it
	"internal/scaffold/models.go":             1, // lists models
	"internal/doctor/backends.go":             2, // versions and sign-in status
	"internal/doctor/reviewer.go":             1, // git or ocr
	"internal/verify/ocr.go":                  1, // ocr
	"internal/ocrtool/ocrtool.go":             1,
	"internal/export/multica.go":              1,
	"internal/hooks/run.go":                   1, // the person's approved hooks
	"internal/publish/cloudsetup.go":          1,
	"internal/tunnel/install.go":              1,
	"internal/tunnel/manager.go":              1,
	"internal/vcs/exec.go":                    1,
	"internal/vcs/prs.go":                     1,
	"internal/worktree/worktree.go":           1,
	"internal/workspace/daemon/bootid.go":     1,
	"internal/workspace/daemon/linger.go":     1,
	"internal/workspace/local/envprobe.go":    1,
	"internal/workspace/local/foreignorch.go": 1,
	"internal/workspace/local/git.go":         1,
	"internal/workspace/local/init.go":        1,
	"internal/workspace/local/runs.go":        1,
	"internal/workspace/sshx/dial.go":         1,
	"desktop/askpass.go":                      1,
	"desktop/browser.go":                      1,
	"desktop/files_ops.go":                    1,
	"desktop/keepawake.go":                    1,
	"desktop/servers.go":                      1, // ssh
	"desktop/settings.go":                     1, // orch --version
	"internal/appupdate/run.go":               1, // the app's updater: system tools
	"desktop/updateswap.go":                   1,
	"desktop/usage_claude.go":                 1, // reads the keychain for the usage meter
}

// TestEveryLaunchIsListed counts the calls that can start an agent: a
// provider's argv, an ACP agent, and a program run by a name that is not a
// fixed one other than claude's.
func TestEveryLaunchIsListed(t *testing.T) {
	got := map[string]int{}
	fset := token.NewFileSet()
	for _, top := range []string{"cmd", "internal", "desktop"} {
		err := filepath.WalkDir(filepath.Join("..", "..", top), func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			if d.IsDir() {
				if d.Name() == "node_modules" || d.Name() == "testdata" || d.Name() == "frontend" {
					return fs.SkipDir
				}
				return nil
			}
			if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
				return nil
			}
			file, err := parser.ParseFile(fset, path, nil, 0)
			if err != nil {
				return err
			}
			rel := filepath.ToSlash(strings.TrimPrefix(path, filepath.Join("..", "..")+string(filepath.Separator)))
			ast.Inspect(file, func(n ast.Node) bool {
				if call, ok := n.(*ast.CallExpr); ok && startsSomething(call) {
					got[rel]++
				}
				return true
			})
			return nil
		})
		if err != nil {
			t.Fatal(err)
		}
	}
	for _, file := range slices.Sorted(maps.Keys(got)) {
		if launches[file] != got[file] {
			t.Errorf("%q: %d, // listed %d", file, got[file], launches[file])
		}
	}
	for file := range launches {
		if got[file] == 0 {
			t.Errorf("%s is listed and starts nothing", file)
		}
	}
}

func startsSomething(call *ast.CallExpr) bool {
	sel, ok := call.Fun.(*ast.SelectorExpr)
	if !ok {
		return false
	}
	pkg, _ := sel.X.(*ast.Ident)
	switch name := sel.Sel.Name; {
	case name == "Argv" && len(call.Args) == 1:
		return true
	case pkg != nil && pkg.Name == "acp" && name == "Start":
		return true
	case pkg != nil && pkg.Name == "exec" && (name == "Command" || name == "CommandContext"):
		i := 0
		if name == "CommandContext" {
			i = 1
		}
		lit, isLit := call.Args[i].(*ast.BasicLit)
		if !isLit {
			return true
		}
		program, err := strconv.Unquote(lit.Value)
		return err != nil || program == "claude"
	}
	return false
}
