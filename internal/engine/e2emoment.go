package engine

import (
	"fmt"
	"slices"
	"strings"

	"github.com/Guria-Studio/orch/internal/graph"
	"github.com/Guria-Studio/orch/internal/model"
)

// e2eMoment is what a task's verify is told it closes (verify.e2e_smoke), by
// the statuses of this moment; false without that key. Every verify asks it:
// a first run, a resumed one and both re-verifies.
//
// ClosesPhase alone says "the full suite", so it is also the answer where no
// task can be named the closer: a phase that lacks one, and an id of another
// form.
func (s *Scheduler) e2eMoment(id string) (pkg, phase bool) {
	if !s.Opts.Cfg.Verify.E2EByMoment() {
		return false, false
	}
	tasks := s.Queue.Snapshot()
	at := slices.IndexFunc(tasks, func(t model.Task) bool { return t.ID == id })
	if at < 0 || graph.PackageKey(id) == "" {
		return false, true
	}
	// The task is being verified, so it is not finished work, though its
	// agent said so and a PR's re-verify finds it done: every verify of it
	// decides the same.
	tasks[at].Status = model.StatusInProgress
	if !graph.PhaseComplete(tasks, tasks[at].Phase) {
		return false, true
	}
	return graph.Closes(tasks, id)
}

// e2eNote is the line `orch run` prints for the tasks still to run that take
// the full suite whatever they close; "" when there is none.
func e2eNote(tasks []model.Task) string {
	var phases []int
	other := false
	for _, t := range tasks {
		switch {
		case t.Status == model.StatusDone:
		case graph.PackageKey(t.ID) == "":
			other = true
		case !slices.Contains(phases, t.Phase):
			phases = append(phases, t.Phase)
		}
	}
	slices.Sort(phases)
	var lacking []string
	for _, p := range phases {
		if !graph.PhaseComplete(tasks, p) {
			lacking = append(lacking, fmt.Sprintf("phase %d (no closing task)", p))
		}
	}
	if other {
		lacking = append(lacking, "the tasks whose id is not F<n>.<pkg>.T<n>")
	}
	if len(lacking) == 0 {
		return ""
	}
	return "every task runs the full E2E suite in " + strings.Join(lacking, ", ")
}

// E2ENote is e2eNote for this run; "" when nothing is verified or the project
// does not run E2E by moment.
func (r *ProjectRun) E2ENote() string {
	cfg := r.Project.Config
	if !r.worktreeMode || !cfg.Verify.Enabled || !cfg.Verify.E2EByMoment() {
		return ""
	}
	return e2eNote(r.Queue.Snapshot())
}
