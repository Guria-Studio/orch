package engine

import (
	"context"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/graph"
	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/project"
	"github.com/Guria-Studio/orch/internal/state"
)

// momentTask is a task of the DAG the E2E suite is chosen over.
func momentTask(id string, status model.Status, deps ...string) model.Task {
	// An id of another form, B-n, is in a phase of its own.
	phase := 3
	if key := graph.PackageKey(id); key != "" {
		phase = int(key[0] - '0')
	}
	t := task(id, phase, "claude/opus", deps...)
	t.Status = status
	return t
}

func momentScheduler(t *testing.T, v Verifier, smoke []string, tasks ...model.Task) *Scheduler {
	t.Helper()
	q, err := NewTaskQueue(tasks)
	if err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{}
	cfg.Verify.E2ESmoke = smoke
	return &Scheduler{Queue: q, Verifier: v, slots: NewTaskSlots(), Opts: SchedulerOptions{Cfg: cfg}}
}

// startedReverify is the flags of the re-verify of a PR's merge, which the CI
// poller and the merge queue start.
func startedReverify(t *testing.T, s *Scheduler, id string) (pkg, phase bool) {
	t.Helper()
	p := &CIPoller{spawn: func(f func()) { f() }}
	p.startReverify(context.Background(), s, state.TaskRuntime{ID: id}, t.TempDir(), "main", false)
	reqs := s.Verifier.(*cmdVerifier).requests()
	last := reqs[len(reqs)-1]
	return last.ClosesPackage, last.ClosesPhase
}

// TestTheSuiteOfTheMomentIsChosenOverTheDAG: the flags a verify is given, by
// the current statuses. A phase that lacks a closing task, and an id of
// another form, take the full suite, which is said as ClosesPhase.
func TestTheSuiteOfTheMomentIsChosenOverTheDAG(t *testing.T) {
	const todo, done = model.StatusTodo, model.StatusDone
	closed := []model.Task{
		momentTask("F1.1.T1", todo), momentTask("F1.1.T2", todo, "F1.1.T1"),
		momentTask("F1.2.T1", todo), momentTask("F1.2.T2", todo, "F1.2.T1", "F1.1.T2"),
		momentTask("B-1", done),
	}
	// F1.2 has no closing task, so neither does the phase.
	lacking := []model.Task{
		momentTask("F1.1.T1", todo), momentTask("F1.1.T2", todo, "F1.1.T1"),
		momentTask("F1.2.T1", todo), momentTask("F1.2.T2", todo),
	}
	// F1.1 is finished and never had a closer: it asks for none.
	finished := []model.Task{
		momentTask("F1.1.T1", done), momentTask("F1.1.T2", done),
		momentTask("F1.2.T1", todo), momentTask("F1.2.T2", todo, "F1.2.T1"),
	}
	for _, c := range []struct {
		name       string
		tasks      []model.Task
		id         string
		pkg, phase bool
	}{
		{"an ordinary task", closed, "F1.1.T1", false, false},
		{"a package closer", closed, "F1.1.T2", true, false},
		{"a closer of package and phase", closed, "F1.2.T2", true, true},
		{"an id of another form", closed, "B-1", false, true},
		{"a task the run does not have", closed, "F9.9.T9", false, true},
		{"a phase lacking a closer, ordinary task", lacking, "F1.1.T1", false, true},
		{"a phase lacking a closer, package closer", lacking, "F1.1.T2", false, true},
		{"beside a finished package, ordinary task", finished, "F1.2.T1", false, false},
		{"beside a finished package, closer", finished, "F1.2.T2", true, true},
	} {
		t.Run(c.name, func(t *testing.T) {
			v := &cmdVerifier{cmd: "true"}
			s := momentScheduler(t, v, []string{"smoke"}, c.tasks...)
			if pkg, phase := startedReverify(t, s, c.id); pkg != c.pkg || phase != c.phase {
				t.Errorf("flags = %v, %v; want %v, %v", pkg, phase, c.pkg, c.phase)
			}
			s.Opts.Cfg.Verify.E2ESmoke = nil
			if pkg, phase := startedReverify(t, s, c.id); pkg || phase {
				t.Errorf("without e2e_smoke, flags = %v, %v; want none", pkg, phase)
			}
		})
	}
}

// The task whose PR is re-verified is done by then. It is decided as on its
// first verify, so a package is not taken for finished because of it.
func TestAReverifyDecidesAsTheFirstVerifyDid(t *testing.T) {
	v := &cmdVerifier{cmd: "true"}
	s := momentScheduler(t, v, []string{"smoke"},
		momentTask("F1.1.T1", model.StatusDone), momentTask("F1.1.T2", model.StatusDone),
		momentTask("F1.2.T1", model.StatusTodo), momentTask("F1.2.T2", model.StatusTodo, "F1.2.T1"))
	if pkg, phase := startedReverify(t, s, "F1.1.T2"); pkg || !phase {
		t.Errorf("flags = %v, %v; want the full suite: its package has no closing task", pkg, phase)
	}
}

func TestTheRunSaysWhichPhasesRunTheFullSuiteOnEveryTask(t *testing.T) {
	const todo, done = model.StatusTodo, model.StatusDone
	s := momentScheduler(t, nil, []string{"smoke"},
		momentTask("F1.1.T1", todo), momentTask("F1.1.T2", todo, "F1.1.T1"),
		momentTask("F2.1.T1", todo), momentTask("F2.1.T2", todo),
		momentTask("B-1", todo), momentTask("B-2", done))
	got := e2eNote(s.Queue.Snapshot())
	for _, want := range []string{"phase 2", "no closing task", "F<n>.<pkg>.T<n>", "full E2E suite"} {
		if !strings.Contains(got, want) {
			t.Errorf("note = %q, want %q in it", got, want)
		}
	}
	if strings.Contains(got, "phase 1") || strings.Contains(got, "\n") {
		t.Errorf("note = %q, want one line without the complete phase", got)
	}
	s = momentScheduler(t, nil, []string{"smoke"},
		momentTask("F1.1.T1", todo), momentTask("F1.1.T2", todo, "F1.1.T1"), momentTask("B-2", done))
	if got := e2eNote(s.Queue.Snapshot()); got != "" {
		t.Errorf("note = %q, want none", got)
	}
}

// TestE2EReportSaysWhichSuiteRan: the suite is on the event when the verify
// named one, and the field is absent when it did not.
func TestE2EReportSaysWhichSuiteRan(t *testing.T) {
	for _, suite := range []string{"smoke", "full", ""} {
		v := &scriptedVerifier{answers: []string{""}, e2e: &E2ESummary{Passed: 1, Report: "/state/report.json", Suite: suite}}
		f, _ := verifyFixture(t, v, 1)

		f.runOnce(t)

		extra := f.backend.eventExtra("C-1", EventE2EReport)
		got, there := extra["suite"]
		if there != (suite != "") || (there && got != suite) {
			t.Errorf("suite %q: e2e_report = %v", suite, extra)
		}
	}
}

// The line is for a run that verifies, in a project that runs E2E by moment.
func TestTheRunsE2ENoteNeedsAVerifyByMoment(t *testing.T) {
	s := momentScheduler(t, nil, nil, momentTask("B-1", model.StatusTodo))
	for _, c := range []struct {
		worktrees, verify bool
		smoke             []string
		want              bool
	}{
		{true, true, []string{"smoke"}, true},
		{false, true, []string{"smoke"}, false},
		{true, false, []string{"smoke"}, false},
		{true, true, nil, false},
	} {
		cfg := config.Config{}
		cfg.Verify.Enabled, cfg.Verify.E2ESmoke = c.verify, c.smoke
		r := &ProjectRun{Project: &project.Project{Config: cfg}, Queue: s.Queue, worktreeMode: c.worktrees}
		if got := r.E2ENote(); (got != "") != c.want {
			t.Errorf("%+v: note = %q", c, got)
		}
	}
}
