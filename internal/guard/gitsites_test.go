package guard

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// gitHelpers are the functions that start git for their caller.
var gitHelpers = []string{
	"BaseProblem", "BaseRef", "CommonDir", "DescribeRepo", "DirtyCheckout", "ExistsAtRef", "GitStateOf",
	"GuardBranch", "HasBranch", "HasRemote", "InGitRepo", "Marked", "MarkedOnBranch", "MergeTree",
	"ReadAtRef", "ReadRepoFile", "ScanWithHistory", "git", "gitAsStored", "gitAt", "gitCapture",
	"gitCommand", "gitIn", "gitOK", "gitOut", "gitOutput", "gitRead", "guardRead", "mergeTree", "runGit",
}

// gitSites is every file that starts git, how many places in it do, and why
// that is safe with dispatch.sandbox: the folder git runs in, and what it is
// told. A folder an agent writes (a task's worktree, or one a request names)
// needs its git folder pinned (EnvFor, Confine), objects read as stored
// (Sandbox does it for a command that loaded the project) and, if it only
// reads, no transport (ReadOnly). The project's root has the person's own
// settings and files, though its refs can name what an agent made.
var gitSites = map[string]struct {
	n   int
	why string
}{
	"internal/approvals/approvals.go":           {2, "root: reads one setting"},
	"internal/ci/run.go":                        {1, "task's folder (verify) or cwd (ci review): EnvFor pins the folder and allows no transport; stored objects"},
	"internal/cli/ci_review.go":                 {1, "cwd (a CI checkout): ReadRepoFile"},
	"internal/cli/doctorsmoke.go":               {1, "a temporary project doctor makes"},
	"internal/cli/init.go":                      {5, "root, before there is a task"},
	"internal/cli/knowledgecurate.go":           {3, "curate: the worktree, only after Confined, told by EnvFor; the log is the root's"},
	"internal/cli/specref.go":                   {7, "root: project.git"},
	"internal/cli/start.go":                     {1, "root, before there is a task"},
	"internal/cli/tasksalvage.go":               {9, "root: gitOut is ReadOnly and stored"},
	"internal/cli/welcome.go":                   {2, "root, before there is a task"},
	"internal/collide/collide.go":               {4, "root (land): lines is ReadOnly and stored"},
	"internal/collide/uniquekey.go":             {5, "root: git is ReadOnly and stored"},
	"internal/dashboard/integrationroutes.go":   {7, "root: ReadOnly; DirtyCheckout"},
	"internal/dashboard/reviewroutes.go":        {4, "root: runGit is ReadOnly and stored"},
	"internal/dashboard/tunnelroutes.go":        {1, "root: remote settings"},
	"internal/doctor/claudeproposal.go":         {2, "root, doctor: not ReadOnly"},
	"internal/doctor/reviewer.go":               {2, "a temporary repository doctor makes"},
	"internal/doctor/vcs.go":                    {4, "root, doctor: not ReadOnly"},
	"internal/doctor/worktrees.go":              {3, "root, doctor: lists worktrees and refs"},
	"internal/engine/fromproject.go":            {2, "root, run start: BaseProblem and HasRemote, not ReadOnly"},
	"internal/engine/guardgate.go":              {2, "a task's folder: guardRead and Marked's pinned diff"},
	"internal/engine/linecomments.go":           {1, "root: remote settings"},
	"internal/engine/packagediff.go":            {5, "closer: a task's folder or the root: gitAt is ReadOnly; objects as stored by the run's switch"},
	"internal/engine/sandbox.go":                {2, "root: where the git folder is"},
	"internal/engine/scheduler.go":              {1, "prompt: BaseRef on the task's folder: project.git is ReadOnly"},
	"internal/engine/worktreeadapter.go":        {2, "passes to the Manager"},
	"internal/grants/grants.go":                 {2, "root: a file at HEAD, not ReadOnly"},
	"internal/guard/repofile.go":                {7, "gitRead on a root or a task's folder: every GIT_ variable dropped, ReadOnly, stored"},
	"internal/knowledge/knowledge.go":           {1, "whatever folder the lessons are loaded from: guard.gitRead, ReadOnly and stored"},
	"internal/mcp/knowledge.go":                 {1, "a task's folder, mcp: BaseRef is ReadOnly"},
	"internal/preflight/preflight.go":           {1, "root: DirtyCheckout, not ReadOnly"},
	"internal/project/comments.go":              {1, "root: ls-remote, which needs its transport"},
	"internal/project/guardbranch.go":           {4, "root or a task's folder: guardRead is ReadOnly and stored"},
	"internal/project/recorded.go":              {1, "root: guardRead"},
	"internal/project/review.go":                {4, "root and task branches through the Manager"},
	"internal/project/specref.go":               {11, "root or a task's folder: project.git is ReadOnly; stored by the switch"},
	"internal/publish/git.go":                   {11, "the publish folder of the person's config; fetches and pushes"},
	"internal/recipe/workbranch.go":             {6, "root: branch setup"},
	"internal/telemetry/report/event.go":        {1, "no git: an error code name"},
	"internal/vcs/repo.go":                      {2, "root: remote and branch names"},
	"internal/verify/e2eguard.go":               {3, "task's folder: gitAsStored goes through EnvFor"},
	"internal/verify/e2enotrun.go":              {1, "task's folder: gitAsStored goes through EnvFor"},
	"internal/verify/ocrbrief.go":               {3, "task's folder: verify's git() goes through EnvFor; ReadRepoFile is ReadOnly"},
	"internal/verify/ocrcopy.go":                {14, "task's folder or verify's own copies: git() goes through EnvFor"},
	"internal/verify/ownchange.go":              {2, "task's folder: git() and MergeTree go through EnvFor"},
	"internal/verify/scope.go":                  {6, "task's folder: gitAsStored goes through EnvFor"},
	"internal/verify/verify.go":                 {6, "task's folder: EnvFor, from the context Confined returns"},
	"internal/workspace/local/git.go":           {15, "app: runGit refuses a sandboxed task's folder and reads stored; it fetches and pushes"},
	"internal/workspace/local/prs.go":           {1, "app, root: remote and branch names"},
	"internal/workspace/local/taskdiff_file.go": {1, "app: through runGit, which refuses a sandboxed task's folder"},
	"internal/workspace/local/taskdiff_list.go": {6, "app: through runGit, which refuses a sandboxed task's folder"},
	"internal/workspace/remote/git.go":          {1, "no git: the name of an unimplemented part"},
	"internal/workspace/remote/reconnect.go":    {1, "no git: the name of an unimplemented part"},
	"internal/worktree/accept.go":               {12, "Manager: under the sandbox runWith pins a task's folder; it also writes and fetches"},
	"internal/worktree/base.go":                 {6, "root: BaseProblem and HasRemote, not ReadOnly"},
	"internal/worktree/confine.go":              {4, "root: asks git where a worktree's folder is"},
	"internal/worktree/dirty.go":                {3, "root only under the sandbox; monitor off, not ReadOnly"},
	"internal/worktree/land.go":                 {18, "Manager, at the root or a pinned task's folder; fetches and pushes, so not ReadOnly"},
	"internal/worktree/lifecycle.go":            {103, "Manager.run confines a task's folder and reads stored; it fetches, pushes and checks out, so not ReadOnly"},
	"internal/worktree/merge.go":                {11, "gitIn: root, a task's folder (verify) or a bare temp folder; ReadOnly, EnvFor, repository variables dropped"},
	"internal/worktree/openop.go":               {25, "a task's own git dir by --git-dir, its folder pinned; reads no commit of a ref's"},
	"internal/worktree/origin.go":               {3, "Manager, root: remote settings"},
	"internal/worktree/reviewbase.go":           {9, "Manager, root: fetches and ls-remote, so not ReadOnly"},
}

// A new file that starts git, or a new call in a listed one, fails until
// gitSites says where it runs and why that is safe.
//
// It counts calls in this module's non-test Go by name, so it does not see git
// started under a name held in a variable or through a helper that is not in
// gitHelpers, inside a script or a program orch starts, or in desktop/. Nor
// does it check that a reason is true, or notice one call swapped for another
// in a listed file.
func TestEveryGitStartIsListed(t *testing.T) {
	root := filepath.Join("..", "..")
	found := map[string][]string{}
	fset := token.NewFileSet()
	err := filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			// Another module (desktop/) and what is not Go of this one.
			if _, err := os.Stat(filepath.Join(path, "go.mod")); path != root && (err == nil || slices.Contains([]string{"testdata", "node_modules", "web"}, d.Name()) || strings.HasPrefix(d.Name(), ".")) {
				return fs.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(fset, path, nil, 0)
		if err != nil {
			return err
		}
		rel := filepath.ToSlash(strings.TrimPrefix(path, root+string(filepath.Separator)))
		site := func(n ast.Node, what string) {
			found[rel] = append(found[rel], strconv.Itoa(fset.Position(n.Pos()).Line)+" "+what)
		}
		literal := func(e ast.Expr) {
			if l, ok := e.(*ast.BasicLit); ok && l.Value == `"git"` {
				site(l, `"git"`)
			}
		}
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.CompositeLit:
				for _, e := range n.Elts {
					literal(e)
				}
			case *ast.CallExpr:
				for _, a := range n.Args {
					literal(a)
				}
				name := ""
				switch fn := n.Fun.(type) {
				case *ast.Ident:
					name = fn.Name
				case *ast.SelectorExpr:
					name = fn.Sel.Name
				}
				if slices.Contains(gitHelpers, name) || name == "lines" && strings.HasPrefix(rel, "internal/collide/") {
					site(n, name)
				}
			}
			return true
		})
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for file, sites := range found {
		if got := gitSites[file]; got.n != len(sites) || got.why == "" {
			t.Errorf("%s starts git in %d places, gitSites lists %d: say where each runs and what it is told\n\t%s",
				file, len(sites), got.n, strings.Join(sites, "\n\t"))
		}
	}
	for file := range gitSites {
		if len(found[file]) == 0 {
			t.Errorf("gitSites lists %s, which starts no git: drop it", file)
		}
	}
}
