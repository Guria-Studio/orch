package local_test

import (
	"context"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/local"
)

// F31.1.T4: init with a recipe and the model lists, `orch` by argv.

// recipeOrch is a script that records its arguments, one per line, and runs
// body; its path and the record's.
func recipeOrch(t *testing.T, body string) (bin, args string) {
	t.Helper()
	dir := t.TempDir()
	bin, args = filepath.Join(dir, "orch"), filepath.Join(dir, "args")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > '" + args + "'\n" + body + "\n"
	if err := os.WriteFile(bin, []byte(script), 0o700); err != nil { // #nosec G306 -- a fake CLI must be executable
		t.Fatal(err)
	}
	return bin, args
}

func argv(t *testing.T, path string) []string {
	t.Helper()
	b, err := os.ReadFile(path) // #nosec G304 -- this test's own file
	if err != nil {
		t.Fatal(err)
	}
	return strings.Split(strings.TrimRight(string(b), "\n"), "\n")
}

// added is a host of bin with one added folder.
func added(t *testing.T, bin string) (workspace.Orch, string) {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	o := local.New(local.Options{Roots: func(context.Context) ([]string, []string, error) {
		return nil, []string{dir}, nil
	}, OrchBin: bin}).Orch()
	return o, dir
}

func TestInitRecipeArgv(t *testing.T) {
	bin, args := recipeOrch(t, "echo done")
	o, root := added(t, bin)
	base := []string{"init", root, "--project-name", filepath.Base(root)}

	for name, c := range map[string]struct {
		opts workspace.RecipeOptions
		want []string
	}{
		"simple": {workspace.RecipeOptions{Recipe: "simple"}, []string{"--recipe", "simple"}},
		"economic": {workspace.RecipeOptions{Recipe: "economic", Exec: "openrouter/a/b", Review: "c/d", WorkBranch: "orch/x"},
			[]string{"--recipe", "economic", "--exec", "openrouter/a/b", "--review", "c/d", "--work-branch", "orch/x"}},
		"own": {workspace.RecipeOptions{Recipe: "own", Exec: "mine/a", Review: "b", OCRProvider: "lab"},
			[]string{"--recipe", "own", "--exec", "mine/a", "--review", "b", "--ocr-provider", "lab"}},
	} {
		out, err := o.InitWithRecipe(t.Context(), root, c.opts)
		if err != nil || !strings.Contains(out, "done") {
			t.Fatalf("%s: %q, %v", name, out, err)
		}
		if got, want := argv(t, args), append(append([]string{}, base...), c.want...); !reflect.DeepEqual(got, want) {
			t.Errorf("%s: argv = %q, want %q", name, got, want)
		}
	}
}

func TestInitRecipeRefuses(t *testing.T) {
	bin, args := recipeOrch(t, "echo done")
	o, root := added(t, bin)
	for name, opts := range map[string]workspace.RecipeOptions{
		"an unknown recipe": {Recipe: "cheap"},
		"exec":              {Recipe: "own", Exec: "--force"},
		"review":            {Recipe: "own", Review: "-x"},
		"provider":          {Recipe: "own", OCRProvider: "-x"},
		"work branch":       {Recipe: "own", WorkBranch: "-x"},
	} {
		_, err := o.InitWithRecipe(t.Context(), root, opts)
		if code, _ := workspace.CodeOf(err); code != "init.recipe_value" {
			t.Errorf("%s: %v (%q), want init.recipe_value", name, err, code)
		}
	}
	if _, err := os.Stat(args); err == nil {
		t.Error("orch ran")
	}
	_, err := o.InitWithRecipe(t.Context(), t.TempDir(), workspace.RecipeOptions{Recipe: "simple"})
	if code, _ := workspace.CodeOf(err); code != "files.not_added" {
		t.Errorf("a folder nobody added: %v", err)
	}
}

// An orch from before the recipes says it does not know them.
func TestInitRecipeOfAnOlderOrch(t *testing.T) {
	bin, _ := recipeOrch(t, `echo "Error: unknown flag: --recipe" >&2; exit 1`)
	o, root := added(t, bin)
	_, err := o.InitWithRecipe(t.Context(), root, workspace.RecipeOptions{Recipe: "simple"})
	if code, _ := workspace.CodeOf(err); code != "init.recipe_unsupported" {
		t.Errorf("init: %v", err)
	}
	bin, _ = recipeOrch(t, `echo 'Error: unknown command "recipe" for "orch"' >&2; exit 1`)
	o, _ = added(t, bin)
	_, err = o.RecipeModels(t.Context())
	if code, _ := workspace.CodeOf(err); code != "init.recipe_unsupported" {
		t.Errorf("models: %v", err)
	}
}

func TestRecipeModels(t *testing.T) {
	// The notice of a new release goes to stderr; the JSON is stdout's alone.
	bin, args := recipeOrch(t, `echo notice >&2; echo '{"opencode":["openrouter/a/b"],"pi":[{"id":"mine/c","context":"32K"}],"errors":["x"]}'`)
	o, _ := added(t, bin)
	got, err := o.RecipeModels(t.Context())
	want := workspace.RecipeModels{Opencode: []string{"openrouter/a/b"}, Pi: []workspace.PiModel{{ID: "mine/c", Context: "32K"}}, Errors: []string{"x"}}
	if err != nil || !reflect.DeepEqual(got, want) {
		t.Errorf("models = %+v, %v", got, err)
	}
	if a := argv(t, args); !reflect.DeepEqual(a, []string{"recipe", "models", "--json"}) {
		t.Errorf("argv = %q", a)
	}
}
