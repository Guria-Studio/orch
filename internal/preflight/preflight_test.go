package preflight

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/approvals"
	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/project"
	"github.com/Guria-Studio/orch/internal/router"
)

// fakeCLIs puts shell scripts named after CLIs on PATH, with git and nothing
// else.
func fakeCLIs(t *testing.T, scripts map[string]string) {
	t.Helper()
	if _, err := os.Stat("/bin/sh"); err != nil {
		t.Skip("needs /bin/sh")
	}
	dir := t.TempDir()
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("needs git")
	}
	if err := os.Symlink(git, filepath.Join(dir, "git")); err != nil {
		t.Fatal(err)
	}
	for name, body := range scripts {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("#!/bin/sh\n"+body+"\n"), 0o700); err != nil { // #nosec G306 -- a fake CLI must be executable
			t.Fatal(err)
		}
	}
	t.Setenv("PATH", dir)
}

const lists = `echo opencode/listed; echo opencode/reviewer`

func routes() router.Router {
	small := model.TaskSizeSmall
	return router.Router{
		"claude/sonnet":   {Backend: model.BackendClaude, CLIModel: "sonnet"},
		"opencode/listed": {Backend: model.BackendOpencode, CLIModel: "opencode/listed"},
		"opencode/small":  {Backend: model.BackendOpencode, CLIModel: "opencode/listed", TaskSize: &small},
		"opencode/gone":   {Backend: model.BackendOpencode, CLIModel: "opencode/gone"},
		"codex/unused":    {Backend: model.BackendCodex, CLIModel: "gpt-gone"},
	}
}

func todo(id, route string, deps ...string) model.Task {
	return model.Task{ID: id, Model: route, Status: model.StatusTodo, Dependencies: deps}
}

func source(tasks ...model.Task) Source {
	return Source{Tasks: tasks, Routes: routes(), Config: config.Defaults()}
}

func got(problems []Problem) []string {
	out := []string{}
	for _, p := range problems {
		out = append(out, p.Code+" "+p.Route)
	}
	return out
}

func TestCheckRoutes(t *testing.T) {
	blocked := todo("T-9", "opencode/gone")
	blocked.Status = model.StatusBlocked
	for name, c := range map[string]struct {
		scripts map[string]string
		src     Source
		want    []string
	}{
		"healthy": {map[string]string{"opencode": lists, "claude": "exit 0"},
			source(todo("T-1", "claude/sonnet"), todo("T-2", "opencode/listed")), []string{}},
		"program missing": {nil, source(todo("T-1", "claude/sonnet"), todo("T-2", "claude/sonnet")),
			[]string{"program_missing claude/sonnet"}},
		"model not listed": {map[string]string{"opencode": lists},
			source(todo("T-1", "opencode/gone"), todo("T-2", "opencode/gone")), []string{"model_not_listed opencode/gone"}},
		"a list that fails reports nothing": {map[string]string{"opencode": "exit 1"},
			source(todo("T-1", "opencode/gone")), []string{}},
		"a list with nothing to read reports nothing": {map[string]string{"opencode": "echo log in first"},
			source(todo("T-1", "opencode/gone")), []string{}},
		"a list that hides models reports nothing": {map[string]string{"codex": `echo '{"models":[{"slug":"other","visibility":"list"}]}'`},
			source(todo("T-1", "codex/unused")), []string{}},
		"a route with no ready task": {map[string]string{"opencode": lists, "claude": "exit 0"},
			source(blocked, todo("T-1", "claude/sonnet")), []string{}},
		"no ready task asks nothing": {nil, source(blocked), []string{}},
	} {
		t.Run(name, func(t *testing.T) {
			fakeCLIs(t, c.scripts)
			if g := got(Check(context.Background(), c.src)); !slices.Equal(g, c.want) {
				t.Errorf("problems = %q, want %q", g, c.want)
			}
		})
	}
}

// Only the CLIs of what the run would dispatch are asked, each once.
func TestCheckAsksEachCLIOnce(t *testing.T) {
	asked := filepath.Join(t.TempDir(), "asked")
	script := `echo "$0" >>` + asked + `; echo opencode/listed`
	fakeCLIs(t, map[string]string{"opencode": script, "codex": script})

	Check(context.Background(), source(todo("T-1", "opencode/listed"), todo("T-2", "opencode/small")))

	raw, err := os.ReadFile(asked) // #nosec G304 -- this test's own file
	if err != nil {
		t.Fatal(err)
	}
	if n := strings.Count(string(raw), "\n"); n != 1 || !strings.Contains(string(raw), "opencode") {
		t.Errorf("asked:\n%s", raw)
	}
}

// A provider the operator turned off is one the run does not use: it is not
// asked for its models, and nothing is reported of it.
func TestCheckSkipsAProviderTurnedOff(t *testing.T) {
	asked := filepath.Join(t.TempDir(), "asked")
	fakeCLIs(t, map[string]string{"opencode": `echo x >>` + asked + `; ` + lists})
	src := source(todo("T-1", "opencode/gone"), todo("T-2", "claude/sonnet"))
	src.Providers = []project.ProviderState{{Backend: "opencode", Disabled: true}, {Backend: "claude", Disabled: true}}
	if g := got(Check(context.Background(), src)); len(g) != 0 {
		t.Errorf("turned off: %q", g)
	}

	// The reviewer's too: verify looks for another.
	src = source(todo("T-1", "claude/sonnet"))
	src.WorktreeMode = true
	src.Config.Verify.Enabled, src.Config.Verify.Review = true, true
	src.Config.Verify.Reviewer, src.Config.Verify.ReviewModel = "opencode", "opencode/gone"
	src.Providers = []project.ProviderState{{Backend: "opencode", Disabled: true}}
	if g := got(Check(context.Background(), src)); !slices.Equal(g, []string{"program_missing claude/sonnet"}) {
		t.Errorf("reviewer turned off: %q", g)
	}
	if _, err := os.Stat(asked); !os.IsNotExist(err) {
		t.Error("a provider turned off was asked for its models")
	}

	// Turned back on, it is checked again.
	src = source(todo("T-1", "opencode/gone"))
	src.Providers = []project.ProviderState{{Backend: "opencode"}}
	if g := got(Check(context.Background(), src)); !slices.Equal(g, []string{"model_not_listed opencode/gone"}) {
		t.Errorf("turned back on: %q", g)
	}
}

func TestCheckSelection(t *testing.T) {
	fakeCLIs(t, map[string]string{"opencode": lists})
	src := source(todo("T-1", "claude/sonnet"), todo("T-2", "opencode/gone"))
	src.Only = "T-2"
	if g := got(Check(context.Background(), src)); !slices.Equal(g, []string{"model_not_listed opencode/gone"}) {
		t.Errorf("--only: %q", g)
	}
	// A small task behind a big one that is not run does not run either.
	src = source(todo("T-1", "claude/sonnet"), todo("T-2", "opencode/small", "T-1"), todo("T-3", "opencode/small"))
	src.OnlySmall = true
	if g := got(Check(context.Background(), src)); len(g) != 0 {
		t.Errorf("only small: %q", g)
	}
}

// A task handed to another route runs there.
func TestCheckFollowsAHandOver(t *testing.T) {
	fakeCLIs(t, map[string]string{"opencode": lists})
	src := source(todo("T-1", "opencode/listed"))
	src.Events = []project.Event{{TaskID: "T-1", EventType: "escalate",
		Extra: map[string]any{"from_route": "opencode/listed", "to_route": "claude/sonnet", "cause": "verify"}}}
	if g := got(Check(context.Background(), src)); !slices.Equal(g, []string{"program_missing claude/sonnet"}) {
		t.Errorf("problems = %q", g)
	}
}

func TestCheckReviewModel(t *testing.T) {
	for name, c := range map[string]struct {
		reviewer, model, writer string
		worktree                bool
		want                    []string
	}{
		"gone":                      {"opencode", "opencode/gone", "claude/sonnet", true, []string{"review_model_not_listed "}},
		"listed":                    {"opencode", "opencode/reviewer", "claude/sonnet", true, []string{}},
		"a CLI with no list":        {"claude", "anything", "opencode/listed", true, []string{}},
		"the reviewer wrote it all": {"opencode", "opencode/gone", "opencode/listed", true, []string{}},
		"no worktree, no review":    {"opencode", "opencode/gone", "claude/sonnet", false, []string{}},
	} {
		t.Run(name, func(t *testing.T) {
			fakeCLIs(t, map[string]string{"opencode": lists, "claude": "exit 0"})
			src := source(todo("T-1", c.writer))
			src.WorktreeMode = c.worktree
			src.Config.Verify.Enabled, src.Config.Verify.Review = true, true
			src.Config.Verify.Reviewer, src.Config.Verify.ReviewModel = c.reviewer, c.model
			if g := got(Check(context.Background(), src)); !slices.Equal(g, c.want) {
				t.Errorf("problems = %q, want %q", g, c.want)
			}
		})
	}
}

func TestCheckBaseDirty(t *testing.T) {
	fakeCLIs(t, map[string]string{"claude": "exit 0"})
	root := t.TempDir()
	git := func(args ...string) {
		t.Helper()
		// #nosec G204 -- fixed git subcommands on a temp repo.
		cmd := exec.Command("git", append([]string{"-C", root, "-c", "user.email=t@t.test", "-c", "user.name=t"}, args...)...)
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	write := func(name, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(root, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	git("init", "-q")
	git("symbolic-ref", "HEAD", "refs/heads/main")
	write("a", "one")
	git("add", "a")
	git("commit", "-qm", "one")

	src := source(todo("T-1", "claude/sonnet"))
	src.Root, src.WorktreeMode = root, true
	src.Config.VCS.Provider, src.Config.Dispatch.BaseBranch = config.VCSProviderLocal, "main"
	check := func(name string, want ...string) {
		t.Helper()
		if g := got(Check(context.Background(), src)); !slices.Equal(g, append([]string{}, want...)) {
			t.Errorf("%s: problems = %q, want %q", name, g, want)
		}
	}
	check("clean")
	write("untracked", "x")
	check("an untracked file")
	write("a", "two")
	check("a change", "base_dirty ")

	src.WorktreeMode = false
	check("worktree mode off")
	src.WorktreeMode, src.Config.VCS.Provider = true, "github"
	check("a forge")
	src.Config.VCS.Provider = config.VCSProviderLocal
	git("switch", "-qc", "other")
	check("the base checked out nowhere")
}

// F30: Open Code Review that would be sent nothing is said, with doctor's words.
func TestCheckOCRNotReady(t *testing.T) {
	fakeCLIs(t, map[string]string{"claude": "exit 0"})
	t.Setenv("HOME", t.TempDir())
	src := source(todo("T-1", "claude/sonnet"))
	src.Root = t.TempDir()
	src.Config.Verify.Enabled, src.Config.Verify.Review = true, true
	src.Config.Verify.Reviewer, src.Config.Verify.ReviewModel = "ocr", "vendor/model-1"

	problems := Check(context.Background(), src)
	if len(problems) != 1 || problems[0].Code != CodeOCRNotReady {
		t.Fatalf("problems = %+v, want ocr_not_ready", problems)
	}
	for _, want := range []string{"orch approve ocr", "ocr is not installed"} {
		if !strings.Contains(problems[0].Detail, want) {
			t.Errorf("detail lacks %q: %s", want, problems[0].Detail)
		}
	}

	src.Config.Verify.Reviewer = "claude"
	if g := got(Check(context.Background(), src)); len(g) != 0 {
		t.Errorf("another reviewer: %q", g)
	}
}

// A server's daemon has a short PATH and its runs the login one: what is
// looked up and started is the run's.
func TestCheckLooksWhereTheRunWould(t *testing.T) {
	fakeCLIs(t, map[string]string{"claude": "exit 0", "opencode": lists, "ocr": "echo open-code-review v99.0.0"})
	login := []string{"PATH=" + os.Getenv("PATH"), "HOME=" + t.TempDir()}
	fakeCLIs(t, nil) // this process's own: git alone
	ctx := router.WithEnv(context.Background(), login)

	src := source(todo("T-1", "claude/sonnet"), todo("T-2", "opencode/gone"))
	src.Root = t.TempDir()
	src.Config.Verify.Enabled, src.Config.Verify.Review = true, true
	src.Config.Verify.Reviewer, src.Config.Verify.ReviewModel = "ocr", "vendor/model-1"
	problems := Check(ctx, src)
	if g, want := got(problems), []string{"model_not_listed opencode/gone", "ocr_not_ready "}; !slices.Equal(g, want) {
		t.Fatalf("problems = %q, want %q", g, want)
	}
	if strings.Contains(problems[1].Detail, "not installed") {
		t.Errorf("ocr is on the run's PATH: %s", problems[1].Detail)
	}
}

// Everything asked before a run is asked at once and given up on together:
// what did not answer is not a problem to show.
func TestCheckIsQuick(t *testing.T) {
	const hang = "exec /bin/sleep 60"
	for name, ocr := range map[string]string{
		"ocr's version": hang,
		"ocr's key":     `[ "$1" = version ] && echo open-code-review v99.0.0 && exit 0; ` + hang,
	} {
		t.Run(name, func(t *testing.T) {
			fakeCLIs(t, map[string]string{"opencode": hang, "ocr": ocr})
			home := t.TempDir()
			if err := os.MkdirAll(filepath.Join(home, ".orch", "ocr"), 0o700); err != nil {
				t.Fatal(err)
			}
			t.Setenv("HOME", home)
			src := source(todo("T-1", "opencode/gone"))
			src.Root = t.TempDir()
			src.Config.Verify.Enabled, src.Config.Verify.Review = true, true
			src.Config.Verify.Reviewer, src.Config.Verify.ReviewModel = "ocr", "vendor/model-1"

			start := time.Now()
			problems := Check(context.Background(), src)
			if took := time.Since(start); took > 6*time.Second {
				t.Errorf("took %s", took)
			}
			// Not approved is known without asking anyone.
			if g := got(problems); !slices.Equal(g, []string{"ocr_not_ready "}) {
				t.Fatalf("problems = %q", g)
			}
			for _, no := range []string{"did not answer", "could not", "failed"} {
				if strings.Contains(problems[0].Detail, no) {
					t.Errorf("detail says %q: %s", no, problems[0].Detail)
				}
			}
		})
	}
}

// approvedOCR gives this test a HOME with an approval on file, for another
// project, so that reading the approval asks git for this one's origin.
func approvedOCR(t *testing.T) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	path, err := approvals.Path()
	if err != nil {
		t.Fatal(err)
	}
	other := t.TempDir()
	if err := approvals.ApproveOCR(path, other, approvals.OCR{Provider: "openrouter", Model: "vendor/model-1"}, time.Now()); err != nil {
		t.Fatal(err)
	}
}

// fakeGit is git, but for `git -C <dir> config`, which does what script says.
func fakeGit(t *testing.T, script string) string {
	t.Helper()
	git, err := exec.LookPath("git")
	if err != nil {
		t.Skip("needs git")
	}
	return `[ "$3" = config ] && ` + script + `; exec ` + git + ` "$@"`
}

// An approval that could not be read is not a missing one.
func TestCheckDoesNotCallAnUnreadApprovalMissing(t *testing.T) {
	for name, c := range map[string]struct {
		config string
		said   bool
	}{
		"cut off":         {"exec /bin/sleep 60", false},
		"git cannot tell": {"exit 2", true},
	} {
		t.Run(name, func(t *testing.T) {
			script := fakeGit(t, "{ "+c.config+"; }")
			approvedOCR(t)
			fakeCLIs(t, map[string]string{"claude": "exit 0"})
			git := filepath.Join(os.Getenv("PATH"), "git")
			if err := os.Remove(git); err != nil && !os.IsNotExist(err) {
				t.Fatal(err)
			}
			if err := os.WriteFile(git, []byte("#!/bin/sh\n"+script+"\n"), 0o700); err != nil { // #nosec G306 -- a fake git must be executable
				t.Fatal(err)
			}
			src := source(todo("T-1", "claude/sonnet"))
			src.Root = t.TempDir()
			src.Config.Verify.Enabled, src.Config.Verify.Review = true, true
			src.Config.Verify.Reviewer, src.Config.Verify.ReviewModel = "ocr", "vendor/model-1"

			var detail string
			for _, p := range Check(context.Background(), src) {
				detail += p.Detail
			}
			if strings.Contains(detail, "is not approved") {
				t.Errorf("detail: %s", detail)
			}
			if said := strings.Contains(detail, "could not tell whether Open Code Review is approved"); said != c.said {
				t.Errorf("said = %v: %s", said, detail)
			}
		})
	}
}

// opencode reads the project's own configuration: it is asked there.
func TestCheckAsksForModelsInTheProject(t *testing.T) {
	fakeCLIs(t, map[string]string{"opencode": `[ -f opencode.json ] && echo opencode/gone; echo opencode/listed`})
	src := source(todo("T-1", "opencode/gone"))
	src.Root = t.TempDir()
	if err := os.WriteFile(filepath.Join(src.Root, "opencode.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if g := got(Check(context.Background(), src)); len(g) != 0 {
		t.Errorf("problems = %q", g)
	}
}

// #1062: the commands claude's rules do not let the project's checks run are
// said before the run, as a warning with the commands.
func TestCheckClaudeCommands(t *testing.T) {
	for name, c := range map[string]struct {
		commands []string
		settings string
		route    string
		want     []string // "code commands"
	}{
		"not allowed": {[]string{"pnpm install && pnpm test"}, "", "claude/sonnet",
			[]string{"claude_commands_missing pnpm install, pnpm test"}},
		"allowed by the person": {[]string{"pnpm test"}, `{"permissions":{"allow":["Bash(pnpm:*)"]}}`, "claude/sonnet", []string{}},
		"refused": {[]string{"pnpm test"}, `{"permissions":{"deny":["Bash(pnpm:*)"]}}`, "claude/sonnet",
			[]string{"claude_commands_refused pnpm test"}},
		"one orch adds no rule for": {[]string{"npx playwright test"}, "", "claude/sonnet",
			[]string{"claude_commands_manual npx playwright test"}},
		"credentials in a command": {[]string{"git ls-remote https://u:hunter2@example.com/r"}, "", "claude/sonnet",
			[]string{"claude_commands_missing git ls-remote https://example.com/r"}},
		"no task for claude": {[]string{"pnpm test"}, "", "opencode/listed", []string{}},
		"no commands":        {nil, "", "claude/sonnet", []string{}},
	} {
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			t.Setenv("HOME", home)
			t.Setenv("CLAUDE_CONFIG_DIR", filepath.Join(home, ".claude"))
			fakeCLIs(t, map[string]string{"claude": "exit 0", "opencode": lists})
			if c.settings != "" {
				if err := os.MkdirAll(filepath.Join(home, ".claude"), 0o700); err != nil {
					t.Fatal(err)
				}
				if err := os.WriteFile(filepath.Join(home, ".claude", "settings.json"), []byte(c.settings), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			src := source(todo("T-1", c.route))
			src.Root = t.TempDir()
			src.Config.Verify.Commands = c.commands
			said := []string{}
			for _, p := range Check(context.Background(), src) {
				said = append(said, p.Code+" "+strings.Join(p.Commands, ", "))
				if p.Route != "" || p.Detail == "" || strings.Contains(p.Detail, "hunter2") {
					t.Errorf("problem = %+v", p)
				}
			}
			if !slices.Equal(said, c.want) {
				t.Errorf("Check = %q, want %q", said, c.want)
			}
		})
	}
}
