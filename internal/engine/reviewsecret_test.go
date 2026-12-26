package engine

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/providers"
	"github.com/Guria-Studio/orch/internal/verify"
	"github.com/Guria-Studio/orch/internal/worktree"
)

// recordingReviewer approves, and keeps every prompt it was given.
type recordingReviewer struct{ prompts []string }

func (r *recordingReviewer) Run(_ context.Context, d Dispatch) (Outcome, error) {
	body, err := os.ReadFile(d.PromptPath)
	if err != nil {
		return Outcome{}, err
	}
	r.prompts = append(r.prompts, string(body))
	return Outcome{Result: providers.Result{Success: true, Text: `{"verdict":"approve","summary":"fine","findings":[]}`}}, nil
}

// TestAChangeWithASecretIsNotSentToTheReviewer (#484): the review runs before
// the guard, so what the guard will block must not reach another provider.
func TestAChangeWithASecretIsNotSentToTheReviewer(t *testing.T) {
	type work struct {
		title, description, spec, mode, base string
		commits                              []string // content of app.txt, one commit each
	}
	key := guardFakeToken
	for name, tc := range map[string]struct {
		work
		sent bool
	}{
		"a clean change":                  {work{commits: []string{"fine\n"}}, true},
		"a key in the change":             {work{commits: []string{"token=" + key + "\n"}}, false},
		"a key a later commit removes":    {work{commits: []string{"token=" + key + "\n", "fine\n"}}, false},
		"a key in the title":              {work{title: "use " + key, commits: []string{"fine\n"}}, false},
		"a key in the description":        {work{description: "use " + key, commits: []string{"fine\n"}}, false},
		"a key in the spec's section":     {work{spec: "use " + key, commits: []string{"fine\n"}}, false},
		"commits that cannot be read":     {work{base: "--no-such-option", commits: []string{"fine\n"}}, false},
		"guard.secrets warn sends it":     {work{mode: "warn", commits: []string{"token=" + key + "\n"}}, true},
		"guard.secrets off sends it":      {work{mode: "off", commits: []string{"token=" + key + "\n"}}, true},
		"guard.secrets warn, in the task": {work{mode: "warn", title: "use " + key, commits: []string{"fine\n"}}, true},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			gitRun(t, root, "init", "-q")
			gitRun(t, root, "symbolic-ref", "HEAD", "refs/heads/main")
			write(t, filepath.Join(root, "specs", "s.md"), "# A\n\n"+tc.spec+"\n")
			gitRun(t, root, "add", "-A")
			gitRun(t, root, "commit", "-q", "-m", "initial")
			m := NewWorktreeManager(worktree.NewManager(root, false))
			dir, _, err := m.Create(context.Background(), "C-1", "main", nil)
			if err != nil {
				t.Fatal(err)
			}
			for _, content := range tc.commits {
				write(t, filepath.Join(dir, "app.txt"), content)
				gitRun(t, dir, "add", "-A")
				gitRun(t, dir, "commit", "-q", "-m", "work")
			}

			mode, base := tc.mode, tc.base
			if mode == "" {
				mode = "block"
			}
			if base == "" {
				base = "main"
			}
			reviewer := &recordingReviewer{}
			cfg := config.Config{Guard: config.Guard{Secrets: mode}}
			s := &Scheduler{
				Worktree: m,
				Verifier: verify.Verifier{Cfg: config.Verify{Commands: []string{"true"}, Review: true, Reviewer: "codex", TimeoutS: 30},
					Base: "main", SpecRoot: "specs", Once: reviewer},
				Opts: SchedulerOptions{Cfg: cfg, WorktreeMode: true, BaseBranch: base, StateDir: t.TempDir()},
			}
			task := model.Task{ID: "C-1", Title: tc.title, Description: tc.description, SpecRef: "s.md"}
			out := Outcome{Result: providers.Result{Success: true}}
			d := Dispatch{Cwd: dir}
			d.Req.TaskID, d.Req.Route.Backend = "C-1", model.BackendClaude

			s.verifyOutcome(task, d, 1, &out, false)

			res := out.Verify
			if res == nil || res.Failure != "" || len(res.Commands) != 1 {
				t.Fatalf("verify = %+v, not committed %q; want the command run and no failure", res, out.NotCommitted)
			}
			if tc.sent {
				if len(reviewer.prompts) != 1 || res.Reviewer != "codex" || res.ReviewUnavailable != "" {
					t.Errorf("asked %d times, reviewer %q, unavailable %q; want one review", len(reviewer.prompts), res.Reviewer, res.ReviewUnavailable)
				}
				return
			}
			if len(reviewer.prompts) != 0 {
				t.Errorf("the reviewer was asked %d times, want never", len(reviewer.prompts))
			}
			const why = "the change looks like it holds a secret, so it was not sent for review"
			if res.Reviewer != "" || res.ReviewUnavailable != why || strings.Contains(res.ReviewUnavailable, key) {
				t.Errorf("reviewer %q, unavailable %q; want none, %q", res.Reviewer, res.ReviewUnavailable, why)
			}
		})
	}
}
