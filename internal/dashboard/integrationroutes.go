package dashboard

import (
	"cmp"
	"context"
	"fmt"
	"net/http"
	"os/exec"
	"strings"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/guard"
	"github.com/Guria-Studio/orch/internal/project"
	"github.com/Guria-Studio/orch/internal/vcs"
	"github.com/Guria-Studio/orch/internal/worktree"
)

// /api/integration is what a local-branch project's work branch holds that its
// pull request's base does not, and the two commands that would send it
// (F31.3.T1). orch runs neither. Operator only.

func (s *Server) integrationRoutes() []route {
	return []route{{pattern: "GET /api/integration", name: "api_integration", handler: s.handleIntegration}}
}

type integrationTask struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

type integration struct {
	Base            string            `json:"base"`
	PRBase          string            `json:"pr_base"`
	Ahead           int               `json:"ahead"`
	Files           []string          `json:"files"`
	Tasks           []integrationTask `json:"tasks"`
	PushCmd         string            `json:"push_cmd"`
	PRCmd           string            `json:"pr_cmd"`
	CheckedOutDirty bool              `json:"checked_out_dirty"`
}

func (s *Server) handleIntegration(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	cfg := config.Defaults()
	if loaded, err := config.Load(s.paths.ConfigYAML, s.paths.Root); err == nil {
		cfg = loaded.Config
	}
	if cfg.VCS.Provider != config.VCSProviderLocal || !cfg.Dispatch.WorktreeMode {
		writeJSON(w, http.StatusNotFound, errorPayload{Detail: "the project does not merge into a local branch"})
		return
	}
	if s.state == nil {
		s.failRead(w, "integration", errNoBackend)
		return
	}
	got, err := s.integration(ctx, cfg)
	if err != nil {
		s.failRead(w, "integration", err)
		return
	}
	writeJSON(w, http.StatusOK, got)
}

func (s *Server) integration(ctx context.Context, cfg config.Config) (integration, error) {
	git := func(args ...string) (string, error) {
		// #nosec G204 -- fixed git subcommands; branch names go as full refs.
		cmd := exec.CommandContext(ctx, "git", append([]string{"-C", s.paths.Root}, args...)...)
		cmd.Env = guard.ReadOnly(nil)
		out, err := cmd.Output()
		if err != nil {
			return "", fmt.Errorf("git %s: %w", args[0], err)
		}
		return strings.TrimSpace(string(out)), nil
	}
	exists := func(ref string) bool {
		_, err := git("rev-parse", "--verify", "--quiet", ref+"^{commit}")
		return err == nil
	}

	// origin's default branch; errors here mean there is none.
	origin, _ := git("symbolic-ref", "--quiet", "--short", "refs/remotes/origin/HEAD")
	got := integration{
		Base:   cmp.Or(cfg.Dispatch.BaseBranch, "main"),
		PRBase: cmp.Or(cfg.VCS.PRBase, strings.TrimPrefix(origin, "origin/"), "main"),
		Files:  []string{},
		Tasks:  []integrationTask{},
	}
	got.CheckedOutDirty = worktree.DirtyCheckout(ctx, s.paths.Root, got.Base, cfg.Dispatch.Sandbox) != ""

	base, onto := "refs/heads/"+got.Base, "refs/remotes/origin/"+got.PRBase
	if !exists(onto) {
		onto = "refs/heads/" + got.PRBase
	}
	if !exists(base) || !exists(onto) {
		return got, nil
	}
	commits, err := git("rev-list", onto+".."+base)
	if err != nil {
		return got, err
	}
	ahead := map[string]bool{}
	for _, c := range strings.Fields(commits) {
		ahead[c] = true
	}
	got.Ahead = len(ahead)
	if got.Ahead == 0 {
		return got, nil
	}
	files, err := git("diff", "--name-only", "-z", onto+"..."+base)
	if err != nil {
		return got, err
	}
	for f := range strings.SplitSeq(files, "\x00") {
		if f != "" {
			got.Files = append(got.Files, f)
		}
	}

	view, err := s.loadView(ctx)
	if err != nil {
		return got, err
	}
	events, err := s.state.AllEvents(ctx, 0)
	if err != nil {
		return got, fmt.Errorf("reading the event log: %w", err)
	}
	merged := map[string]bool{}
	for _, e := range events {
		if commit, _ := e.Extra["commit"].(string); e.EventType == project.EventMergedLocally && ahead[commit] {
			merged[e.TaskID] = true
		}
	}
	for _, t := range view.Tasks {
		if merged[t.ID] {
			got.Tasks = append(got.Tasks, integrationTask{ID: t.ID, Title: t.Title})
		}
	}

	if url, err := git("remote", "get-url", "origin"); err == nil {
		got.PushCmd = "git push -u origin " + quoted(got.Base)
		host, _ := vcs.RemoteHost(url)
		if strings.Contains(host, "gitlab") {
			got.PRCmd = "glab mr create --source-branch " + quoted(got.Base) + " --target-branch " + quoted(got.PRBase)
		} else {
			got.PRCmd = "gh pr create --head " + quoted(got.Base) + " --base " + quoted(got.PRBase)
		}
	}
	return got, nil
}

// quoted is s as one word of a POSIX shell.
func quoted(s string) string { return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'" }
