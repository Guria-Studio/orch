package verify_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/contract"
	"github.com/Guria-Studio/orch/internal/verify"
)

// scopeRepo is a repository on a task branch: main holds base, with existing
// tests and manifests.
func scopeRepo(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	gitIn(t, dir, "init", "-q", "-b", "main")
	for _, f := range []string{"app.go", "other.go", "other_test.go", "pkg/a.go", "go.mod"} {
		write(t, filepath.Join(dir, f), "package x // "+f+"\n// line\n// line\n// line\n")
	}
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "-m", "base")
	gitIn(t, dir, "checkout", "-q", "-b", "orch/T-1")
	return dir
}

// F31.3.T4: what a small route's task may change.
func TestSmallTaskStaysInItsFiles(t *testing.T) {
	list := []string{"app.go", "pkg/"}
	for name, c := range map[string]struct {
		do    func(t *testing.T, dir string)
		named []string // in the failure; none is a pass
	}{
		"its own file and a directory's": {do: edit("app.go", "pkg/a.go", "pkg/new.go")},
		"an outside edit":                {do: edit("app.go", "other.go"), named: []string{"other.go"}},
		"a lockfile and new tests": {do: edit("app.go", "go.sum", "web/pnpm-lock.yaml", "Cargo.lock", "uv.lock",
			"new_test.go", "web/a.test.ts", "web/a.spec.ts", "test_login.py")},
		"an existing test":  {do: edit("other_test.go"), named: []string{"other_test.go"}},
		"a manifest":        {do: edit("go.mod"), named: []string{"go.mod"}},
		"a removed file":    {do: remove("other.go"), named: []string{"other.go"}},
		"a rename out":      {do: move("app.go", "moved.go"), named: []string{"moved.go"}},
		"a rename in":       {do: move("other.go", "pkg/other.go"), named: []string{"other.go"}},
		"orch's own files":  {do: edit(".orch-ci-feedback.md", ".orch-package.diff", ".orch/knowledge/a.md", ".orchestrator/x.log")},
		"the review's list": {do: edit(".orch/review.md"), named: []string{".orch/review.md"}},
		"a name not ascii":  {do: edit("año.go"), named: []string{"año.go"}},
	} {
		t.Run(name, func(t *testing.T) {
			dir := scopeRepo(t)
			c.do(t, dir)
			gitIn(t, dir, "add", "-A", "-f")
			gitIn(t, dir, "commit", "-q", "-m", "work")
			v := verify.Verifier{Cfg: config.Verify{Commands: []string{"true"}, TimeoutS: 10}, Base: "main"}
			got := v.Verify(context.Background(), contract.VerifyRequest{TaskID: "T-1", Dir: dir, ScopeFiles: list}).Failure
			if len(c.named) == 0 && got != "" {
				t.Errorf("failed: %s", got)
			}
			for _, f := range c.named {
				if !strings.Contains(got, "`"+f+"`") {
					t.Errorf("failure %q does not name %s", got, f)
				}
			}
			// A normal route has no list to stay in.
			if got := v.Verify(context.Background(), contract.VerifyRequest{TaskID: "T-1", Dir: dir}).Failure; got != "" {
				t.Errorf("a normal route failed: %s", got)
			}
		})
	}
}

func edit(files ...string) func(*testing.T, string) {
	return func(t *testing.T, dir string) {
		for _, f := range files {
			write(t, filepath.Join(dir, f), "package x // changed\n")
		}
	}
}

func remove(file string) func(*testing.T, string) {
	return func(t *testing.T, dir string) {
		if err := os.Remove(filepath.Join(dir, file)); err != nil {
			t.Fatal(err)
		}
	}
}

func move(from, to string) func(*testing.T, string) {
	return func(t *testing.T, dir string) { gitIn(t, dir, "mv", from, to) }
}

// The list is what a spec or a person wrote: globs, anchors, lines, the whole
// project, or only words.
func TestSmallTaskFileListSpellings(t *testing.T) {
	dir := scopeRepo(t)
	edit("app.go", "pkg/a.go")(t, dir)
	write(t, filepath.Join(dir, "src", "deep", "x.ts"), "x\n")
	gitIn(t, dir, "add", "-A")
	gitIn(t, dir, "commit", "-q", "-m", "work")
	v := verify.Verifier{Cfg: config.Verify{Commands: []string{"true"}, TimeoutS: 10}, Base: "main"}

	for name, c := range map[string]struct {
		list []string
		pass bool
	}{
		"globs":                 {[]string{"src/**/*.ts", "**/*.go"}, true},
		"a tree":                {[]string{"src/**", "app.go", "pkg"}, true},
		"dot":                   {[]string{"."}, true},
		"dot slash":             {[]string{"./"}, true},
		"two stars":             {[]string{"**"}, true},
		"a line and an anchor":  {[]string{"app.go:12", "pkg/a.go#Foo", "src/deep/x.ts:3-9"}, true},
		"ticks and slashes":     {[]string{"`app.go`", "/pkg/a.go", "./src/"}, true},
		"only words":            {[]string{"Clock", "the parser", ""}, true},
		"words and a path":      {[]string{"Clock", "app.go"}, false},
		"a file yet to be made": {[]string{"Dockerfile"}, false},
		"a directory's name":    {[]string{"pkg"}, false},
		"a narrower glob":       {[]string{"src/*.ts", "app.go", "pkg/"}, false},
	} {
		got := v.Verify(context.Background(), contract.VerifyRequest{TaskID: "T-1", Dir: dir, ScopeFiles: c.list}).Failure
		if (got == "") != c.pass {
			t.Errorf("%s %v: failure = %q", name, c.list, got)
		}
	}
}
