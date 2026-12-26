// Package preflight is what would stop the next run, found before it starts
// (F31.2.T1): a CLI that is not installed, a model its CLI does not list, a
// base folder a local merge could not move. `orch run` prints it and goes on,
// and GET /api/preflight serves it.
package preflight

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"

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
)

// Problem is one thing that would stop the run. Route is the router key, ""
// for what is not a route's. Detail never holds a key.
type Problem struct {
	Code   string `json:"code"`
	Route  string `json:"route"`
	Detail string `json:"detail"`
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

// Check is what would stop the run of src, never nil. It runs each CLI's
// model list once, all at once, each cut off where a person waits for it
// (scaffold.DiscoverModels), and only for the CLIs of what the run would
// dispatch. A list that cannot be read reports nothing: a slow machine is not
// a missing key.
func Check(ctx context.Context, src Source) []Problem {
	out := []Problem{}
	keys, writers := dispatched(src)
	if len(keys) == 0 {
		return out
	}

	reviewer, reviewModel := reviewWith(src, writers)
	wanted := map[model.Backend]bool{}
	for _, b := range writers {
		wanted[b] = true
	}
	if reviewer != "" {
		wanted[reviewer] = true
	}
	lists, _ := scaffold.DiscoverModels(ctx, func(b model.Backend) bool { return wanted[b] && router.OnPath(b) })
	listed := func(b model.Backend, id string) (known, ok bool) {
		ids, known := lists[b]
		return known, slices.Contains(ids, id)
	}

	for _, key := range keys {
		e := src.Routes[key]
		if !router.OnPath(e.Backend) {
			out = append(out, Problem{CodeProgramMissing, key, fmt.Sprintf("%s is not installed (not on PATH)", e.Backend)})
		} else if known, ok := listed(e.Backend, e.CLIModel); known && !ok {
			out = append(out, Problem{CodeModelNotListed, key, fmt.Sprintf("%s does not list %s", e.Backend, e.CLIModel)})
		}
	}
	if known, ok := listed(reviewer, reviewModel); known && !ok {
		out = append(out, Problem{Code: CodeReviewModelNotListed,
			Detail: fmt.Sprintf("verify.review_model: %s does not list %s", reviewer, reviewModel)})
	}
	// The run's and `orch doctor`'s own check of Open Code Review (F30), so
	// the three say one thing.
	if doctor.OCRReviews(src.Config) {
		names := make([]string, len(writers))
		for i, b := range writers {
			names[i] = string(b)
		}
		onPath := func(cli string) bool { return router.OnPath(model.Backend(cli)) }
		if c := doctor.CheckRunReviewer(ctx, src.Root, src.Config, names, onPath); c.Status != doctor.StatusOK {
			out = append(out, Problem{Code: CodeOCRNotReady, Detail: strings.TrimSpace(c.Detail + " " + c.Remediation)})
		}
	}
	if src.WorktreeMode && src.Config.VCS.Provider == config.VCSProviderLocal {
		base := cmp.Or(src.Config.Dispatch.BaseBranch, "main")
		if at := worktree.DirtyCheckout(ctx, src.Root, base); at != "" {
			out = append(out, Problem{Code: CodeBaseDirty,
				Detail: fmt.Sprintf("the base %s is checked out in %s with uncommitted changes", base, at)})
		}
	}
	// A model id or a path may be an address with credentials in it.
	for i := range out {
		out[i].Detail = vcs.HideUserinfo(out[i].Detail, "")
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
