package judge

import (
	"context"
	"go/parser"
	"go/token"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
)

// Under go test a person's choice, key and approvals are never reached: with no
// folder given, there is no store and the judge is off, whatever HOME holds.
func TestNoTestReachesThePersonsJudge(t *testing.T) {
	home, root := t.TempDir(), t.TempDir()
	t.Setenv("HOME", home)
	// What a person would have, planted in this HOME.
	t.Setenv(TestDirEnv, filepath.Join(home, ".orch"))
	ctx := context.Background()
	if err := Use(ctx, root, "openrouter", "", ""); err != nil {
		t.Fatal(err)
	}
	now, err := Resolve(ctx, root, "", "")
	if err != nil || !now.Choice.On {
		t.Fatalf("planted: %v %v", now.Choice, err)
	}

	t.Setenv(TestDirEnv, "")
	if path, err := Path(); err == nil {
		t.Errorf("a store with no folder given: %s", path)
	}
	got, err := Resolve(ctx, root, "openrouter", "")
	if err != nil || got.Choice.On || got.Access.Key != "" || got.Access.URL != "" || got.Approved {
		t.Errorf("with no folder given = %+v %v", got.Choice, err)
	}
	for name, err := range map[string]error{
		"use":     Use(ctx, root, "own", "clef", ""),
		"on":      SetOn(ctx, root, true, "openrouter", ""),
		"approve": Approve(now),
		"revoke":  Revoke(root),
	} {
		if err == nil {
			t.Errorf("%s wrote with no folder given", name)
		}
	}
}

// Under go test a request reaches only a server the test said is its own.
func TestOnlyTheTestsOwnServerIsAsked(t *testing.T) {
	var reached atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		reached.Add(1)
		_, _ = io.WriteString(w, `{"answers":{"c1":{"type":"noul","noul":1},"weaken":{"type":"noul","noul":0}}}`)
	}))
	defer s.Close()
	d := Destination{URL: s.URL, Key: fakeKey}
	if _, err := Ask(context.Background(), d, State{}, asked); err != error(Down) || reached.Load() != 0 {
		t.Errorf("not said to be the test's: %v, %d requests", err, reached.Load())
	}
	forget := AllowTestServer(s.URL)
	if _, err := Ask(context.Background(), d, State{}, asked); err != nil || reached.Load() != 1 {
		t.Errorf("the test's own: %v, %d requests", err, reached.Load())
	}
	forget()
	if _, err := Ask(context.Background(), d, State{}, asked); err == nil || reached.Load() != 1 {
		t.Errorf("after forgetting it: %v, %d requests", err, reached.Load())
	}
}

// The personal file is named only here and where the sandbox closes it, so
// there is no second way to it that skips Path.
func TestOnlyThisPackageNamesThePersonalFile(t *testing.T) {
	err := filepath.WalkDir("..", func(path string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() || !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return err
		}
		if dir := filepath.Base(filepath.Dir(path)); dir == "judge" || dir == "sandbox" {
			return nil
		}
		file, err := parser.ParseFile(token.NewFileSet(), path, nil, 0) // comments left out
		if err != nil {
			return err
		}
		src, err := os.ReadFile(path) // #nosec G304 -- this module's own source
		if err != nil {
			return err
		}
		for _, line := range strings.Split(string(src), "\n") {
			if code, _, _ := strings.Cut(line, "//"); strings.Contains(code, `judge.json"`) {
				t.Errorf("%s (%s) names judge.json: go through judge.Path", path, file.Name.Name)
			}
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
}
