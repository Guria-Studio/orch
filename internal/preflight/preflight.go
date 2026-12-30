// Package preflight is what would stop the next run, found before it starts
// (F31.2.T1): a CLI that is not installed, a model its CLI does not list, a
// base folder a local merge could not move, a check a claude agent may not
// run. `orch run` prints it and goes on,
// and GET /api/preflight serves it.
package preflight

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/Guria-Studio/orch/internal/approvals"
	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/doctor"
	"github.com/Guria-Studio/orch/internal/estimate"
	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/project"
	"github.com/Guria-Studio/orch/internal/router"
	"github.com/Guria-Studio/orch/internal/scaffold"
	"github.com/Guria-Studio/orch/internal/vcs"
	"github.com/Guria-Studio/orch/internal/worktree"
)

// Problem codes.
const (
	CodeProgramMissing       = "program_missing"
	CodeModelNotListed       = "model_not_listed"
	CodeReviewModelNotListed = "review_model_not_listed"
	CodeBaseDirty            = "base_dirty"
	CodeOCRNotReady          = "ocr_not_ready"
	// The project's checks run commands a claude agent is not let run
	// (#1062): orch proposes a rule for it, orch adds none since it would
	// allow any command, or a deny or ask rule refuses it.
	CodeClaudeCommandsMissing = "claude_commands_missing"
	CodeClaudeCommandsManual  = "claude_commands_manual"
	CodeClaudeCommandsRefused = "claude_commands_refused"
)

// Problem is one thing that would stop the run. Route is the router key, ""
// for what is not a route's. Detail never holds a key. Commands are those of
// a claude_commands_* problem.
type Problem struct {
	Code     string   `json:"code"`
	Route    string   `json:"route"`
	Detail   string   `json:"detail"`
	Commands []string `json:"commands,omitempty"`
}

// Source is what a check reads.
type Source struct {
	// Providers is which the operator turned off or back on.
	Providers []project.ProviderState
	// Tasks carry their runtime status.
	Tasks  []model.Task
	Events []project.Event
	Root   string
	Routes router.Router
	Config config.Config
	// Only and MaxTasks are `orch run`'s flags; OnlySmall keeps the tasks of
	// a small route.
	Only      string
	MaxTasks  int
	OnlySmall bool
	// WorktreeMode is the run's: the config's, or its flag.
	WorktreeMode bool
}

// budget is how long everything asked before a run may take, all at once. A
// command cut off may keep its pipe a second more.
const budget = 4 * time.Second

// listsEveryModel are the CLIs whose list holds every model they run, so that
// one it lacks can be said to be missing. codex hides some of its own.
var listsEveryModel = map[model.Backend]bool{model.BackendOpencode: true}

// Check is what would stop the run of src, never nil. It runs each CLI's
// model list once, and only for the CLIs of what the run would dispatch, along
// with the other questions, all at once and within budget. What does not
// answer reports nothing: a slow machine is not a missing key. Programs are
// those of ctx's environment (router.WithEnv).
func Check(ctx context.Context, src Source) []Problem {
	out := []Problem{}
	keys, writers := dispatched(src)
	if len(keys) == 0 {
		return out
	}

	ctx, cancel := context.WithTimeout(ctx, budget)
	defer cancel()

	reviewer, reviewModel := reviewWith(src, writers)
	wanted := map[model.Backend]bool{}
	for _, b := range writers {
		wanted[b] = true
	}
	if reviewer != "" {
		wanted[reviewer] = true
	}
	onPath := func(b model.Backend) bool { return router.OnPathIn(ctx, b) }

	var (
		wg      sync.WaitGroup
		lists   scaffold.ModelLists
		ocr     *doctor.Check
		dirtyAt string
		gaps    doctor.ToolchainCoverage
	)
	wg.Go(func() {
		lists, _ = scaffold.DiscoverModels(scaffold.WithDir(ctx, src.Root), func(b model.Backend) bool { return wanted[b] && listsEveryModel[b] && onPath(b) })
	})
	// The run's and `orch doctor`'s own check of Open Code Review (F30), so
	// the three say one thing.
	if doctor.OCRReviews(src.Config) {
		names := make([]string, len(writers))
		for i, b := range writers {
			names[i] = string(b)
		}
		wg.Go(func() {
			c := doctor.CheckRunReviewer(ctx, src.Root, src.Config, names, func(cli string) bool { return onPath(model.Backend(cli)) })
			ocr = &c
		})
	}
	// As `orch run`'s own note (#618). Claude's settings are read only when
	// the checks run something.
	if src.Root != "" && slices.Contains(writers, model.BackendClaude) && onPath(model.BackendClaude) {
		wg.Go(func() {
			if len(doctor.ToolchainPrograms(src.Root, src.Config)) > 0 {
				gaps = doctor.ToolchainGaps(src.Root, src.Config)
			}
		})
	}
	base := cmp.Or(src.Config.Dispatch.BaseBranch, "main")
	if src.WorktreeMode && src.Config.VCS.Provider == config.VCSProviderLocal {
		wg.Go(func() { dirtyAt = worktree.DirtyCheckout(ctx, src.Root, base, src.Config.Dispatch.Sandbox) })
	}
	wg.Wait()

	listed := func(b model.Backend, id string) (known, ok bool) {
		ids, known := lists[b]
		return known, slices.Contains(ids, id)
	}
	for _, key := range keys {
		e := src.Routes[key]
		if !onPath(e.Backend) {
			out = append(out, Problem{Code: CodeProgramMissing, Route: key, Detail: fmt.Sprintf("%s is not installed (not on PATH)", e.Backend)})
		} else if known, ok := listed(e.Backend, e.CLIModel); known && !ok {
			out = append(out, Problem{Code: CodeModelNotListed, Route: key, Detail: fmt.Sprintf("%s does not list %s", e.Backend, e.CLIModel)})
		}
	}
	if known, ok := listed(reviewer, reviewModel); known && !ok {
		out = append(out, Problem{Code: CodeReviewModelNotListed,
			Detail: fmt.Sprintf("verify.review_model: %s does not list %s", reviewer, reviewModel)})
	}
	if ocr != nil && ocr.Status != doctor.StatusOK {
		out = append(out, Problem{Code: CodeOCRNotReady, Detail: strings.TrimSpace(ocr.Detail + " " + ocr.Remediation)})
	}
	if dirtyAt != "" {
		out = append(out, Problem{Code: CodeBaseDirty,
			Detail: fmt.Sprintf("the base %s is checked out in %s with uncommitted changes", base, dirtyAt)})
	}
	out = append(out, claudeCommands(gaps)...)
	// A model id or a path may be an address with credentials in it.
	for i := range out {
		out[i].Detail = vcs.HideUserinfo(out[i].Detail, "")
	}
	return out
}

// claudeCommands are the problems of what gaps says a claude agent is not let
// run, each command once.
func claudeCommands(gaps doctor.ToolchainCoverage) []Problem {
	var missing, manual, refused []string
	clean := func(command string) string { return approvals.Printable(vcs.HideUserinfo(command, "")) }
	add := func(list *[]string, command string) {
		if command = clean(command); !slices.Contains(*list, command) {
			*list = append(*list, command)
		}
	}
	for _, rule := range gaps.Missing {
		command := strings.TrimSuffix(strings.TrimPrefix(rule, "Bash("), ")")
		if doctor.IsBlanketRule(rule) {
			add(&manual, command)
		} else {
			add(&missing, command)
		}
	}
	// Each is "`<command>` (<rule>)".
	for _, r := range gaps.Refused {
		if _, after, ok := strings.Cut(r, "`"); ok {
			if command, _, ok := strings.Cut(after, "` ("); ok {
				add(&refused, command)
			}
		}
	}
	var out []Problem
	for _, p := range []struct {
		code, format string
		commands     []string
	}{
		{CodeClaudeCommandsMissing, "claude agents are not allowed to run %s, which the project's checks run (allow them in the project's permissions, or with `" +
			doctor.ClaudePermissionsCommand + "`)", missing},
		{CodeClaudeCommandsManual, "claude agents are not allowed to run %s, and orch adds no rule for it (add it to .claude/settings.json and approve it, or change the check)", manual},
		{CodeClaudeCommandsRefused, "claude's deny or ask rules refuse %s (remove the rule, or change the check)", refused},
	} {
		if len(p.commands) > 0 {
			out = append(out, Problem{Code: p.code, Commands: p.commands,
				Detail: fmt.Sprintf(p.format, "`"+strings.Join(p.commands, "`, `")+"`")})
		}
	}
	return out
}

// off is whether the operator turned b off.
func (s Source) off(b model.Backend) bool {
	return slices.ContainsFunc(s.Providers, func(p project.ProviderState) bool {
		return p.Disabled && model.Backend(p.Backend) == b
	})
}

// dispatched is the routes of the tasks the run would dispatch, sorted, and
// the CLIs that would write them. A task handed over runs on that route; one
// whose key the router lacks is `orch validate`'s to report.
func dispatched(src Source) (keys []string, writers []model.Backend) {
	events := map[string][]project.Event{}
	for _, e := range src.Events {
		events[e.TaskID] = append(events[e.TaskID], e)
	}
	routeOf := map[string]string{}
	tasks := slices.Clone(src.Tasks)
	for i, t := range tasks {
		routeOf[t.ID] = t.Model
		if h, ok := project.CurrentHandover(t, events[t.ID]); ok {
			routeOf[t.ID] = h.To
		}
		// As --only: a task left out never runs, so neither do its dependents.
		if src.OnlySmall && !src.Routes[routeOf[t.ID]].SmallTasks() &&
			(t.Status == model.StatusTodo || t.Status == model.StatusInProgress) {
			tasks[i].Status = model.StatusBacklog
		}
	}
	for _, id := range estimate.RunSet(estimate.Input{Tasks: tasks, Only: src.Only, MaxTasks: src.MaxTasks}) {
		key := routeOf[id]
		e, ok := src.Routes[key]
		// A CLI turned off gets no task: neither asked nor reported.
		if !ok || src.off(e.Backend) {
			continue
		}
		keys = append(keys, key)
		writers = append(writers, e.Backend)
	}
	slices.Sort(keys)
	slices.Sort(writers)
	return slices.Compact(keys), slices.Compact(writers)
}

// reviewWith is the CLI and model verify's review would be asked with, "" when
// there is none to check: no review, no model named, or a reviewer that wrote
// every task, which another stands in for without the model.
func reviewWith(src Source, writers []model.Backend) (model.Backend, string) {
	v := src.Config.Verify
	reviewer := model.Backend(v.Reviewer)
	if !src.WorktreeMode || !v.Enabled || !v.Review || v.ReviewModel == "" || reviewer == "" ||
		src.off(reviewer) || !slices.ContainsFunc(writers, func(w model.Backend) bool { return w != reviewer }) {
		return "", ""
	}
	return reviewer, v.ReviewModel
}
