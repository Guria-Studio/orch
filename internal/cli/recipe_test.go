package cli

import (
	"encoding/json"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/router"
)

// recipeCLIs puts fake CLIs on PATH: claude, and opencode and pi with a list.
// git is kept, gh is not there.
func recipeCLIs(t *testing.T, names ...string) {
	t.Helper()
	scripts := map[string]string{
		"claude":   "exit 0",
		"opencode": "echo openrouter/qwen/qwen3-coder; echo openrouter/z-ai/glm-4.6",
		"pi": "printf 'provider model context max-out thinking images\\n" +
			"mine qwen3-coder 32.8K 4.1K no no\\n' >&2",
	}
	bin := t.TempDir()
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("needs git")
	}
	if err := os.Symlink(git, filepath.Join(bin, "git")); err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		script := scripts[name]
		// "-empty" lists nothing; "-free" only a model that is not OpenRouter's.
		if name == "opencode-free" {
			name, script = "opencode", "echo opencode/free-model"
		}
		name = strings.TrimSuffix(name, "-empty")
		if err := os.WriteFile(filepath.Join(bin, name), []byte("#!/bin/sh\n"+script+"\n"), 0o700); err != nil { // #nosec G306 -- a fake CLI must be executable
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", bin)
	t.Setenv("HOME", t.TempDir())
}

var (
	economicFlags = []string{"--recipe", "economic", "--exec", "openrouter/qwen/qwen3-coder", "--review", "z-ai/glm-4.6"}
	ownFlags      = []string{"--recipe", "own", "--exec", "mine/qwen3-coder", "--review", "glm-4.6", "--ocr-provider", "lab"}
)

func initProject(t *testing.T, args ...string) (dir, out string, err error) {
	t.Helper()
	dir = filepath.Join(t.TempDir(), "proj")
	out, err = runOrch(t, "", append([]string{"init", dir, "--no-permissions"}, args...)...)
	return dir, out, err
}

func projectConfig(t *testing.T, dir string) (config.Config, router.Router) {
	t.Helper()
	res, err := config.Load(filepath.Join(dir, ".orchestrator", "config.yaml"), dir)
	if err != nil {
		t.Fatal(err)
	}
	r, err := router.Load(filepath.Join(dir, ".orchestrator", "model_router.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	return res.Config, r
}

func TestInitWithARecipe(t *testing.T) {
	recipeCLIs(t, "claude", "opencode", "pi")

	for name, c := range map[string]struct {
		flags       []string
		small       string
		approveLine bool
	}{
		"simple":   {[]string{"--recipe", "simple"}, "", false},
		"economic": {economicFlags, "opencode/qwen3-coder", true},
		"own":      {ownFlags, "pi/qwen3-coder", true},
	} {
		t.Run(name, func(t *testing.T) {
			dir, out, err := initProject(t, c.flags...)
			if err != nil {
				t.Fatalf("%v\n%s", err, out)
			}
			cfg, routes := projectConfig(t, dir)
			if c.small == "" {
				if cfg.Verify.Reviewer != "" || strings.Contains(out, "orch approve ocr") {
					t.Errorf("simple: reviewer %q\n%s", cfg.Verify.Reviewer, out)
				}
				return
			}
			if !routes[c.small].SmallTasks() || cfg.Verify.Reviewer != "ocr" || cfg.VCS.Provider != "local" {
				t.Errorf("routes %v, reviewer %q, vcs %q", routes.Keys(), cfg.Verify.Reviewer, cfg.VCS.Provider)
			}
			if strings.Contains(out, "orch approve ocr") != c.approveLine || !strings.Contains(out, "another AI reviews") {
				t.Errorf("the OCR lines:\n%s", out)
			}
			// Not the lines of a project with no forge: the recipe decided.
			if strings.Contains(out, "no git remote") {
				t.Errorf("output:\n%s", out)
			}
		})
	}
}

// Without --recipe, init writes what it wrote before there were recipes, and
// --recipe simple writes the same files.
func TestInitWithoutARecipeIsUnchanged(t *testing.T) {
	recipeCLIs(t, "claude", "opencode")
	var trees []map[string]string
	for _, flags := range [][]string{nil, {"--recipe", "simple"}} {
		dir, out, err := initProject(t, append([]string{"--project-name", "demo"}, flags...)...)
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		tree := map[string]string{}
		for _, f := range []string{"tasks.json", ".orchestrator/config.yaml", ".orchestrator/budgets.yaml", ".orchestrator/model_router.yaml"} {
			b, err := os.ReadFile(filepath.Join(dir, f)) // #nosec G304 -- this test's own file
			if err != nil {
				t.Fatal(err)
			}
			// tasks.json is stamped with the time.
			tree[f] = reStamp.ReplaceAllString(string(b), "T")
		}
		trees = append(trees, tree)
	}
	for f, body := range trees[0] {
		if body != trees[1][f] {
			t.Errorf("%s differs", f)
		}
	}
}

var reStamp = regexp.MustCompile(`\d{4}-\d\d-\d\d(T[\d:.]+Z?)?`)

// A refused recipe writes no project.
func TestInitRefusesARecipe(t *testing.T) {
	for name, c := range map[string]struct {
		clis  []string
		flags []string
		says  string
	}{
		"a model not in the list": {[]string{"claude", "opencode"},
			[]string{"--recipe", "economic", "--exec", "openrouter/gone/model", "--review", "z-ai/glm-4.6"}, "does not list"},
		"a reviewer not in the list": {[]string{"claude", "opencode"},
			[]string{"--recipe", "economic", "--exec", "openrouter/qwen/qwen3-coder", "--review", "gone/model"}, "does not list"},
		"a pi model not in the list": {[]string{"claude", "pi"},
			[]string{"--recipe", "own", "--exec", "mine/gone", "--review", "glm", "--ocr-provider", "lab"}, "does not list"},
		"not installed": {[]string{"claude"}, economicFlags, "opencode is not installed"},
		// "-empty" is a CLI that lists nothing.
		"no list":             {[]string{"claude", "opencode-empty"}, economicFlags, "opencode auth login"},
		"no claude nor codex": {[]string{"opencode"}, economicFlags, "claude or codex"},
		"a model that is not OpenRouter's": {[]string{"claude", "opencode"},
			[]string{"--recipe", "economic", "--exec", "opencode/free", "--review", "z-ai/glm-4.6"}, "openrouter/"},
		"an unknown recipe":      {[]string{"claude"}, []string{"--recipe", "cheap"}, "simple, economic or own"},
		"a model with no recipe": {[]string{"claude"}, []string{"--exec", "x/y"}, "--recipe"},
	} {
		t.Run(name, func(t *testing.T) {
			recipeCLIs(t, c.clis...)
			dir, out, err := initProject(t, c.flags...)
			if err == nil || !strings.Contains(err.Error()+out, c.says) {
				t.Errorf("err = %v, want %q\n%s", err, c.says, out)
			}
			if _, serr := os.Stat(filepath.Join(dir, "tasks.json")); serr == nil {
				t.Error("a project was written")
			}
		})
	}
}

func TestRecipeAdd(t *testing.T) {
	recipeCLIs(t, "claude", "opencode")
	dir, out, err := initProject(t)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	out, err = runOrch(t, "", "recipe", "add", "economic", "--project-root", dir,
		"--exec", "openrouter/qwen/qwen3-coder", "--review", "z-ai/glm-4.6")
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	for _, want := range []string{"set   verify.reviewer", "left  vcs.provider", "orch approve ocr", "credit limit"} {
		if !strings.Contains(out, want) {
			t.Errorf("no %q in:\n%s", want, out)
		}
	}
	if cfg, _ := projectConfig(t, dir); cfg.Verify.Reviewer != "ocr" {
		t.Errorf("reviewer = %q", cfg.Verify.Reviewer)
	}
	if out, err = runOrch(t, "", "recipe", "add", "simple", "--project-root", dir); err == nil {
		t.Errorf("simple was added:\n%s", out)
	}
}

func TestRecipeModels(t *testing.T) {
	recipeCLIs(t, "opencode", "pi")
	read := func() (got recipeModels) {
		t.Helper()
		out, err := runOrch(t, "", "recipe", "models", "--json")
		if err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		if err := json.Unmarshal([]byte(out), &got); err != nil {
			t.Fatalf("%v\n%s", err, out)
		}
		return got
	}
	got := read()
	if len(got.Opencode) != 2 || len(got.Pi) != 1 || got.Pi[0] != (piModel{ID: "mine/qwen3-coder", Context: "32.8K"}) || len(got.Errors) != 0 {
		t.Errorf("models = %+v", got)
	}
	recipeCLIs(t, "opencode")
	got = read()
	if got.Pi != nil || len(got.Errors) != 1 || !strings.Contains(got.Errors[0], "pi") {
		t.Errorf("with no pi: %+v", got)
	}
}

func TestRecipeModelsAreOpenRouters(t *testing.T) {
	recipeCLIs(t, "claude", "opencode-free", "pi")
	out, err := runOrch(t, "", "recipe", "models", "--json")
	var got recipeModels
	if err != nil || json.Unmarshal([]byte(out), &got) != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	if got.Opencode != nil || len(got.Errors) != 1 || !strings.Contains(got.Errors[0], "no OpenRouter model") ||
		!strings.Contains(got.Errors[0], "opencode auth login") {
		t.Errorf("models = %+v", got)
	}
}
