package recipe

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/budget"
	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/router"
	"github.com/Guria-Studio/orch/internal/scaffold"
)

var presets = []string{"conservative", "aggressive", "shared"}

// project is what `orch init` writes, with its sample task.
func project(t *testing.T) string {
	t.Helper()
	root := t.TempDir()
	if _, err := scaffold.Run(scaffold.Options{
		Root: root, Name: "demo", TierDefaults: map[string]string{"cheap": "claude/haiku"},
	}); err != nil {
		t.Fatal(err)
	}
	return root
}

func installed(backends ...model.Backend) func(model.Backend) bool {
	return func(b model.Backend) bool { return slices.Contains(backends, b) }
}

func economic(root string) Request {
	return Request{Recipe: Economic, Root: root, New: true, Exec: "openrouter/qwen/qwen3-coder", Review: "z-ai/glm-4.6",
		Installed: installed(model.BackendClaude, model.BackendOpencode)}
}

func own(root string) Request {
	return Request{Recipe: Own, Root: root, New: true, Exec: "mine/qwen3-coder", Review: "glm-4.6", OCRProvider: "lab",
		Installed: installed(model.BackendClaude, model.BackendPi)}
}

type loaded struct {
	routes  router.Router
	config  config.Config
	budgets map[string]*budget.Config
}

// load reads the project's files as a run does.
func load(t *testing.T, root string) loaded {
	t.Helper()
	dir := filepath.Join(root, ".orchestrator")
	routes, err := router.Load(filepath.Join(dir, "model_router.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	res, err := config.Load(filepath.Join(dir, "config.yaml"), root)
	if err != nil {
		t.Fatal(err)
	}
	out := loaded{routes: routes, config: res.Config, budgets: map[string]*budget.Config{}}
	for _, p := range presets {
		b, err := budget.LoadConfig(filepath.Join(dir, "budgets.yaml"), p)
		if err != nil {
			t.Fatal(err)
		}
		out.budgets[p] = b
	}
	return out
}

func read(t *testing.T, root, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join(root, rel)) // #nosec G304 -- this test's own file
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func files(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	for _, f := range []string{"tasks.json", ".orchestrator/config.yaml", ".orchestrator/budgets.yaml", ".orchestrator/model_router.yaml"} {
		out[f] = read(t, root, f)
	}
	return out
}

func edit(t *testing.T, root, rel, old, new string) {
	t.Helper()
	body := read(t, root, rel)
	if !strings.Contains(body, old) {
		t.Fatalf("%s holds no %q", rel, old)
	}
	if err := os.WriteFile(filepath.Join(root, rel), []byte(strings.Replace(body, old, new, 1)), 0o600); err != nil {
		t.Fatal(err)
	}
}

func apply(t *testing.T, req Request) Report {
	t.Helper()
	rep, err := Apply(req)
	if err != nil {
		t.Fatal(err)
	}
	return rep
}

// key is the report's line about name.
func key(t *testing.T, rep Report, name string) Key {
	t.Helper()
	for _, k := range rep.Keys {
		if k.Name == name {
			return k
		}
	}
	t.Fatalf("no line about %s in %+v", name, rep.Keys)
	return Key{}
}

func said(rep Report) string {
	out := strings.Join(rep.Notes, "\n")
	for _, k := range rep.Keys {
		out += "\n" + k.Name + ": " + k.Note
	}
	return out
}

func sampleModel(t *testing.T, root string) string {
	t.Helper()
	tf, err := model.LoadTasksFile(filepath.Join(root, "tasks.json"))
	if err != nil {
		t.Fatal(err)
	}
	return tf.Tasks[0].Model
}

func TestEconomicAtInit(t *testing.T) {
	root := project(t)
	rep := apply(t, economic(root))
	got := load(t, root)

	c := got.config
	if c.VCS.Provider != "local" || c.Dispatch.BaseBranch != "orch/work" {
		t.Errorf("vcs = %q on %q", c.VCS.Provider, c.Dispatch.BaseBranch)
	}
	if c.Verify.Reviewer != "ocr" || c.Verify.ReviewModel != "z-ai/glm-4.6" {
		t.Errorf("review = %q %q", c.Verify.Reviewer, c.Verify.ReviewModel)
	}
	if !strings.Contains(read(t, root, ".orchestrator/config.yaml"), "ocr_provider: openrouter") {
		t.Error("no ocr_provider")
	}
	if c.Concurrency.PerProvider["opencode"] != 3 {
		t.Errorf("opencode at once = %d", c.Concurrency.PerProvider["opencode"])
	}
	for _, p := range presets {
		if n := got.budgets[p].Providers["opencode"].TokenBudget; n != 20_000_000 {
			t.Errorf("%s: opencode cap = %v", p, n)
		}
		if n := got.budgets[p].Providers["pi"].TokenBudget; n == 0 {
			t.Errorf("%s: pi's entry went", p)
		}
	}
	if r := got.routes["claude/sonnet"]; r.Backend != model.BackendClaude || r.SmallTasks() {
		t.Errorf("planner route = %+v", r)
	}
	small := got.routes["opencode/qwen3-coder"]
	if small.CLIModel != "openrouter/qwen/qwen3-coder" || !small.SmallTasks() || small.Tier != model.TierCheap {
		t.Errorf("small route = %+v", small)
	}
	if m := sampleModel(t, root); m != "opencode/qwen3-coder" {
		t.Errorf("sample task on %s", m)
	}
	// What orch cannot check, and what happens before OCR is set up.
	if !strings.Contains(said(rep), "credit limit") {
		t.Errorf("no word of the key's limit:\n%s", said(rep))
	}
	if note := key(t, rep, "verify.reviewer").Note; !strings.Contains(note, "orch approve ocr") || !strings.Contains(note, "another AI reviews") {
		t.Errorf("reviewer note = %q", note)
	}
}

// Every comment the files had is still there.
func TestCommentsStay(t *testing.T) {
	for _, req := range []func(string) Request{economic, own} {
		root := project(t)
		before := files(t, root)
		apply(t, req(root))
		for _, f := range []string{".orchestrator/config.yaml", ".orchestrator/model_router.yaml", ".orchestrator/budgets.yaml"} {
			after := read(t, root, f)
			for _, line := range strings.Split(before[f], "\n") {
				if _, comment, ok := strings.Cut(line, "#"); ok && !strings.Contains(after, "#"+comment) {
					t.Errorf("%s lost %q", f, line)
				}
			}
		}
	}
}

func TestOwnAtInit(t *testing.T) {
	root := project(t)
	rep := apply(t, own(root))
	got := load(t, root)
	for _, p := range presets {
		if _, ok := got.budgets[p].Providers["pi"]; ok {
			t.Errorf("%s still caps pi", p)
		}
		if got.budgets[p].Providers["acp"].TokenBudget == 0 {
			t.Errorf("%s: the entry after pi's went", p)
		}
		if n := got.budgets[p].Providers["opencode"].TokenBudget; n == 20_000_000 {
			t.Errorf("%s raised opencode", p)
		}
	}
	small := got.routes["pi/qwen3-coder"]
	if small.CLIModel != "mine/qwen3-coder" || !small.SmallTasks() {
		t.Errorf("small route = %+v", small)
	}
	if got.config.Concurrency.PerProvider["pi"] != 1 || got.config.Verify.Reviewer != "ocr" {
		t.Errorf("config = %d, %q", got.config.Concurrency.PerProvider["pi"], got.config.Verify.Reviewer)
	}
	if !strings.Contains(read(t, root, ".orchestrator/config.yaml"), "ocr_provider: lab") {
		t.Error("no ocr_provider")
	}
	if strings.Contains(said(rep), "credit limit") {
		t.Error("an own server has no credit limit to set")
	}
}

func TestPlannerWithoutClaude(t *testing.T) {
	root := project(t)
	req := economic(root)
	req.Installed = installed(model.BackendCodex, model.BackendOpencode)
	req.Lists = scaffold.ModelLists{model.BackendCodex: {"gpt-5.6-luna"}}
	apply(t, req)
	routes := load(t, root).routes
	if _, ok := routes["claude/sonnet"]; ok {
		t.Error("a claude route with no claude")
	}
	if r := routes["codex/gpt-5.5"]; r.Backend != model.BackendCodex || r.Tier != model.TierStandard {
		t.Errorf("routes = %+v", routes)
	}
}

func TestRefused(t *testing.T) {
	for name, change := range map[string]func(*Request){
		"neither claude nor codex": func(r *Request) { r.Installed = installed(model.BackendOpencode) },
		"reviewer is the executor": func(r *Request) { r.Review = "qwen/qwen3-coder" },
		"and with its prefix":      func(r *Request) { r.Review = r.Exec },
		"no executor":              func(r *Request) { r.Exec = "" },
		"no review model":          func(r *Request) { r.Review = "" },
		"own with no ocr provider": func(r *Request) { *r = own(r.Root); r.OCRProvider = "" },
		"own, the same id":         func(r *Request) { *r = own(r.Root); r.Review = r.Exec },
		"own, the same model":      func(r *Request) { *r = own(r.Root); r.OCRProvider, r.Review = "mine", "qwen3-coder" },
		"an unknown recipe":        func(r *Request) { r.Recipe = "cheap" },
	} {
		t.Run(name, func(t *testing.T) {
			root := project(t)
			before := files(t, root)
			req := economic(root)
			change(&req)
			if _, err := Apply(req); err == nil {
				t.Fatal("applied")
			}
			for f, body := range files(t, root) {
				if body != before[f] {
					t.Errorf("%s was written", f)
				}
			}
		})
	}
}

func TestSimpleWritesNothing(t *testing.T) {
	for _, existing := range []bool{true, false} {
		root := project(t)
		before := files(t, root)
		rep := apply(t, Request{Recipe: Simple, Root: root, New: !existing, Installed: installed()})
		for f, body := range files(t, root) {
			if body != before[f] {
				t.Errorf("%s was written", f)
			}
		}
		if len(rep.Keys) != 0 {
			t.Errorf("keys = %+v", rep.Keys)
		}
	}
	if Default != Simple {
		t.Errorf("preselected = %s", Default)
	}
}

func existing(req Request) Request {
	req.New = false
	return req
}

// Row by row of the existing project's table.
func TestExistingProject(t *testing.T) {
	const cfg, budgets = ".orchestrator/config.yaml", ".orchestrator/budgets.yaml"

	t.Run("packaged values are replaced, vcs and tasks are not touched", func(t *testing.T) {
		root := project(t)
		before := files(t, root)
		rep := apply(t, existing(economic(root)))
		got := load(t, root)
		if got.config.VCS.Provider != "github" || got.config.Dispatch.BaseBranch == "orch/work" {
			t.Errorf("vcs = %q on %q", got.config.VCS.Provider, got.config.Dispatch.BaseBranch)
		}
		if read(t, root, "tasks.json") != before["tasks.json"] {
			t.Error("tasks.json was written")
		}
		if k := key(t, rep, "vcs.provider"); k.Set || !strings.Contains(k.Note, "vcs.provider: local") {
			t.Errorf("vcs.provider = %+v", k)
		}
		if k := key(t, rep, "dispatch.base_branch"); k.Set || !strings.Contains(k.Note, "orch/work") {
			t.Errorf("base_branch = %+v", k)
		}
		if !key(t, rep, "verify.reviewer").Set || got.config.Verify.Reviewer != "ocr" {
			t.Error("reviewer not set")
		}
		if got.budgets["shared"].Providers["opencode"].TokenBudget != 20_000_000 {
			t.Error("cap not raised")
		}
	})

	t.Run("edited values are left", func(t *testing.T) {
		root := project(t)
		edit(t, root, cfg, "opencode: 3", "opencode: 7")
		edit(t, root, cfg, "\n  review: true", "\n  review: false\n  reviewer: codex")
		// One preset's entry edited: the others are still the packaged ones.
		edit(t, root, budgets, "opencode:\n      window_hours: 24\n      token_budget: 2000000",
			"opencode:\n      window_hours: 24\n      token_budget: 3000000")
		rep := apply(t, existing(economic(root)))
		got := load(t, root)
		if got.config.Concurrency.PerProvider["opencode"] != 7 || key(t, rep, "concurrency.per_provider.opencode").Set {
			t.Error("per_provider replaced")
		}
		if got.config.Verify.Reviewer != "codex" || got.config.Verify.ReviewModel != "" || got.config.Verify.Review {
			t.Errorf("review = %+v", got.config.Verify)
		}
		if k := key(t, rep, "verify.reviewer"); k.Set || !strings.Contains(k.Note, "OCR will not run") {
			t.Errorf("reviewer = %+v", k)
		}
		if !strings.Contains(said(rep), "verify.review is false") {
			t.Errorf("review off not said:\n%s", said(rep))
		}
		if n := got.budgets["conservative"].Providers["opencode"].TokenBudget; n != 3_000_000 {
			t.Errorf("edited cap = %v", n)
		}
		if k := key(t, rep, "budgets.yaml conservative.opencode"); k.Set || !strings.Contains(k.Note, "still applies") {
			t.Errorf("edited preset = %+v", k)
		}
		// The others still hold their own preset's packaged value.
		if !key(t, rep, "budgets.yaml aggressive.opencode").Set {
			t.Error("aggressive not raised")
		}
	})

	t.Run("routes are added, never edited", func(t *testing.T) {
		root := project(t)
		router := ".orchestrator/model_router.yaml"
		old := read(t, root, router) + "claude/opus:\n  backend: claude\n  cli_model: opus\n  tier: premium\n" +
			"opencode/qwen3-coder:\n  backend: opencode\n  cli_model: other/qwen3-coder\n  tier: standard\n"
		if err := os.WriteFile(filepath.Join(root, router), []byte(old), 0o600); err != nil {
			t.Fatal(err)
		}
		rep := apply(t, existing(economic(root)))
		if !strings.HasPrefix(read(t, root, router), old) {
			t.Error("an existing route was edited")
		}
		routes := load(t, root).routes
		// A task handed over never goes to opus, so Sonnet is added.
		if _, ok := routes["claude/sonnet"]; !ok {
			t.Errorf("no route takes a handed-over task: %v", routes.Keys())
		}
		// The key is taken: the vendor tells them apart.
		if r := routes["opencode/qwen-qwen3-coder"]; !r.SmallTasks() {
			t.Errorf("routes = %v", routes.Keys())
		}
		if !strings.Contains(said(rep), "higher cap") {
			t.Errorf("the old route's cap not said:\n%s", said(rep))
		}
	})

	t.Run("a config with none of the keys", func(t *testing.T) {
		root := project(t)
		if err := os.WriteFile(filepath.Join(root, cfg), []byte("# mine\nspec_root: specs\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		apply(t, existing(own(root)))
		got := load(t, root)
		if got.config.Verify.Reviewer != "ocr" || got.config.Concurrency.PerProvider["pi"] != 1 {
			t.Errorf("config:\n%s", read(t, root, cfg))
		}
	})

	t.Run("economic then own keeps both", func(t *testing.T) {
		root := project(t)
		apply(t, existing(economic(root)))
		rep := apply(t, existing(own(root)))
		got := load(t, root)
		if _, ok := got.routes["opencode/qwen3-coder"]; !ok {
			t.Error("economic's route went")
		}
		if r := got.routes["pi/qwen3-coder"]; !r.SmallTasks() {
			t.Errorf("routes = %v", got.routes.Keys())
		}
		if got.config.Verify.ReviewModel != "z-ai/glm-4.6" || key(t, rep, "verify.reviewer").Set {
			t.Error("economic's reviewer replaced")
		}
		if _, ok := got.budgets["conservative"].Providers["pi"]; ok {
			t.Error("pi still capped")
		}
		if got.budgets["conservative"].Providers["opencode"].TokenBudget != 20_000_000 {
			t.Error("economic's cap went")
		}
	})
}

// A route a hand-over would pick counts, whatever its key.
func TestPlannerIsWhatAHandoverTakes(t *testing.T) {
	for _, route := range []string{
		"claude/big:\n  backend: claude\n  cli_model: claude-sonnet-5\n  tier: premium\n",
		"codex/x:\n  backend: codex\n  cli_model: gpt-5\n  tier: standard\n",
	} {
		root := project(t)
		const router = ".orchestrator/model_router.yaml"
		if err := os.WriteFile(filepath.Join(root, router), []byte(route), 0o600); err != nil {
			t.Fatal(err)
		}
		apply(t, existing(economic(root)))
		if keys := load(t, root).routes.Keys(); len(keys) != 2 {
			t.Errorf("routes = %v", keys)
		}
	}
}

func TestOwnKeepsTheCommentsOfTheEntryItRemoves(t *testing.T) {
	const budgets = ".orchestrator/budgets.yaml"
	root := project(t)
	edit(t, root, budgets, "    pi:\n", "    # above pi\n    pi: # beside pi\n")
	apply(t, existing(own(root)))
	body := read(t, root, budgets)
	for _, want := range []string{"# above pi", "# beside pi"} {
		if !strings.Contains(body, want) {
			t.Errorf("lost %q", want)
		}
	}
	if _, ok := load(t, root).budgets["conservative"].Providers["pi"]; ok {
		t.Error("pi's entry stayed")
	}
}

func TestBudgetsOrchCannotEditWriteNothing(t *testing.T) {
	const budgets = ".orchestrator/budgets.yaml"
	for name, body := range map[string]string{
		"no presets":      "other: 1\n",
		"no token_budget": "presets:\n  conservative:\n    opencode:\n      window_hours: 24\n",
	} {
		root := project(t)
		if err := os.WriteFile(filepath.Join(root, budgets), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		before := files(t, root)
		if _, err := Apply(economic(root)); err == nil {
			t.Errorf("%s: applied", name)
		}
		for f, was := range files(t, root) {
			if was != before[f] {
				t.Errorf("%s: %s was written", name, f)
			}
		}
	}
}

// linkOut moves root's file to a folder of its own and leaves a link to it.
func linkOut(t *testing.T, root, rel string) (target string) {
	t.Helper()
	path := filepath.Join(root, rel)
	target = filepath.Join(t.TempDir(), filepath.Base(rel))
	if err := os.Rename(path, target); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	return target
}

// A later file cannot be replaced after others were written: they go back.
func TestAFailedSecondWriteLeavesNothingWritten(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes a read-only folder")
	}
	for _, rel := range []string{".orchestrator/config.yaml", ".orchestrator/budgets.yaml"} {
		root := project(t)
		dir := filepath.Dir(linkOut(t, root, rel))
		if err := os.Chmod(dir, 0o500); err != nil { // #nosec G302 -- a folder of this test's own
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(dir, 0o700) }) // #nosec G302
		before := files(t, root)
		if _, err := Apply(existing(economic(root))); err == nil {
			t.Fatalf("%s: applied into a read-only folder", rel)
		}
		for f, was := range files(t, root) {
			if was != before[f] {
				t.Errorf("%s: %s was left written", rel, f)
			}
		}
	}
}

func TestLinkedFilesStayLinks(t *testing.T) {
	root := project(t)
	rels := []string{".orchestrator/config.yaml", ".orchestrator/budgets.yaml", ".orchestrator/model_router.yaml", "tasks.json"}
	targets := map[string]string{}
	for _, rel := range rels {
		targets[rel] = linkOut(t, root, rel)
	}
	before := files(t, root)
	apply(t, economic(root))
	for _, rel := range rels {
		if info, err := os.Lstat(filepath.Join(root, rel)); err != nil || info.Mode()&os.ModeSymlink == 0 {
			t.Errorf("%s is no longer a link (%v)", rel, err)
		}
		if read(t, filepath.Dir(targets[rel]), filepath.Base(rel)) == before[rel] {
			t.Errorf("%s: the file it leads to was not written", rel)
		}
	}
}

// A write replaces the file, never cuts it short in place: who holds the old
// one still reads it whole.
func TestWritesReplaceTheFile(t *testing.T) {
	root := project(t)
	const router = ".orchestrator/model_router.yaml"
	held := filepath.Join(root, "held")
	if err := os.Link(filepath.Join(root, router), held); err != nil {
		t.Fatal(err)
	}
	before := read(t, root, router)
	apply(t, economic(root))
	if read(t, root, "held") != before {
		t.Error("the router was rewritten in place")
	}
}

// Going back removes a file that was not there.
func TestKeepRemovesWhatWasNotThere(t *testing.T) {
	path := filepath.Join(t.TempDir(), "config.yaml")
	restore, err := keep(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte("a: 1\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := restore(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Errorf("%s is still there (%v)", path, err)
	}
}

// A second run leaves every file as it was and says it changed nothing.
func TestApplyingTwiceChangesNothing(t *testing.T) {
	simple := func(root string) Request {
		return Request{Recipe: Simple, Root: root, New: true, Installed: installed()}
	}
	for name, req := range map[string]func(string) Request{"simple": simple, "economic": economic, "own": own} {
		for _, isNew := range []bool{true, false} {
			root := project(t)
			// A route of the person's own on the executor's CLI.
			const router = ".orchestrator/model_router.yaml"
			mine := read(t, root, router) + "opencode/mine:\n  backend: opencode\n  cli_model: a/b\n  tier: standard\n"
			if err := os.WriteFile(filepath.Join(root, router), []byte(mine), 0o600); err != nil {
				t.Fatal(err)
			}
			r := req(root)
			r.New = isNew
			apply(t, r)
			before := files(t, root)
			rep := apply(t, r)
			for f, body := range files(t, root) {
				if body != before[f] {
					t.Errorf("%s new=%v: %s changed", name, isNew, f)
				}
			}
			for _, k := range rep.Keys {
				if k.Set || strings.Contains(k.Note, "edited") {
					t.Errorf("%s new=%v: second run says %+v", name, isNew, k)
				}
			}
			if strings.Contains(said(rep), "higher cap") {
				t.Errorf("%s new=%v: no cap was raised:\n%s", name, isNew, said(rep))
			}
		}
	}
}
