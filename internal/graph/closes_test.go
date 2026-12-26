package graph

import (
	"fmt"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/model"
)

// dag builds tasks from "id:dep,dep" specs, all in phase 1.
func dag(specs ...string) []model.Task {
	out := make([]model.Task, 0, len(specs))
	for _, s := range specs {
		id, deps, _ := strings.Cut(s, ":")
		t := model.Task{ID: id, Phase: 1, Model: "claude/sonnet"}
		if deps != "" {
			t.Dependencies = strings.Split(deps, ",")
		}
		out = append(out, t)
	}
	return out
}

func TestCloses(t *testing.T) {
	cases := []struct {
		name  string
		tasks []model.Task
		// want holds, per id that closes something, "package", "phase" or both;
		// every other id closes nothing.
		want map[string]string
	}{
		{
			name:  "a chain: the end of it",
			tasks: dag("F1.1.T1", "F1.1.T2:F1.1.T1", "F1.1.T3:F1.1.T2"),
			want:  map[string]string{"F1.1.T3": "package phase"},
		},
		{
			name:  "a fan-in",
			tasks: dag("F1.1.T1", "F1.1.T2", "F1.1.T3:F1.1.T1,F1.1.T2"),
			want:  map[string]string{"F1.1.T3": "package phase"},
		},
		{
			name:  "two loose ends: none",
			tasks: dag("F1.1.T1", "F1.1.T2:F1.1.T1", "F1.1.T3:F1.1.T1"),
		},
		{
			name:  "a package of one task",
			tasks: dag("F1.1.T1", "F1.2.T1", "F1.2.T2:F1.2.T1"),
			want:  map[string]string{"F1.1.T1": "package", "F1.2.T2": "package"},
		},
		{
			name:  "the phase closer depends on the other packages through their closers",
			tasks: dag("F1.1.T1", "F1.1.T2:F1.1.T1", "F1.2.T1", "F1.2.T2:F1.2.T1,F1.1.T2"),
			want:  map[string]string{"F1.1.T2": "package", "F1.2.T2": "package phase"},
		},
		{
			name:  "a dependency through a task of another package counts",
			tasks: dag("F1.1.T1", "F1.2.T1:F1.1.T1", "F1.1.T2:F1.2.T1"),
			want:  map[string]string{"F1.1.T2": "package phase", "F1.2.T1": "package"},
		},
		{
			name:  "a task of another form is in the phase and closes nothing",
			tasks: dag("gh-7", "F1.1.T1", "F1.1.T2:F1.1.T1"),
			want:  map[string]string{"F1.1.T2": "package"},
		},
		{
			name:  "ids of another form",
			tasks: dag("F0.T1", "F0.T2:F0.T1", "gh-7:F0.T2"),
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := map[string]string{}
			for _, task := range c.tasks {
				pkg, phase := Closes(c.tasks, task.ID)
				switch {
				case pkg && phase:
					got[task.ID] = "package phase"
				case pkg:
					got[task.ID] = "package"
				case phase:
					got[task.ID] = "phase"
				}
			}
			want := c.want
			if want == nil {
				want = map[string]string{}
			}
			if !reflect.DeepEqual(got, want) {
				t.Errorf("Closes: got %v, want %v", got, want)
			}
		})
	}
	if pkg, phase := Closes(dag("F1.1.T1"), "F1.1.T9"); pkg || phase {
		t.Error("an id that is no task closes nothing")
	}
}

func TestPhaseIsTheTaskFieldNotTheID(t *testing.T) {
	tasks := dag("F1.1.T1", "F2.1.T1")
	tasks[1].Phase = 2
	if _, phase := Closes(tasks, "F1.1.T1"); !phase {
		t.Error("F1.1.T1 is alone in phase 1, so it closes it")
	}
}

func TestUnits(t *testing.T) {
	tasks := dag("F1.1.T2:F1.1.T1", "F1.1.T1", "F1.2.T1", "F1.2.T2", "gh-7", "F0.T1")
	tasks[5].Phase = 0 // a phase with no package has no unit
	want := []Unit{
		{Phase: 1, Tasks: []string{"F1.1.T2", "F1.1.T1", "F1.2.T1", "F1.2.T2", "gh-7"}},
		{Phase: 1, Package: "1.1", Tasks: []string{"F1.1.T2", "F1.1.T1"}, Closer: "F1.1.T2"},
		{Phase: 1, Package: "1.2", Tasks: []string{"F1.2.T1", "F1.2.T2"}},
	}
	if got := Units(tasks); !reflect.DeepEqual(got, want) {
		t.Errorf("Units:\n got %+v\nwant %+v", got, want)
	}
}

func TestPhaseComplete(t *testing.T) {
	cases := []struct {
		name  string
		tasks []model.Task
		want  bool
	}{
		{"phase closer and every package closed", dag("F1.1.T1", "F1.2.T1:F1.1.T1"), true},
		// F1.2.T1 closes the phase, but package 1.1 has two loose ends.
		{"a package without a closer", dag("F1.1.T1", "F1.1.T2", "F1.2.T1:F1.1.T1,F1.1.T2"), false},
		{"two packages with two loose ends", dag("F1.1.T1", "F1.2.T1"), false},
		{"one package open", dag("F1.1.T1", "F1.1.T2", "F1.2.T1"), false},
		{"no packages", dag("F0.T1"), false},
	}
	for _, c := range cases {
		if got := PhaseComplete(c.tasks, 1); got != c.want {
			t.Errorf("%s: PhaseComplete = %v, want %v", c.name, got, c.want)
		}
	}
}

// A cycle is an error of Validate; here it only must not hang.
func TestClosesOnACycle(t *testing.T) {
	tasks := dag("F1.1.T1:F1.1.T2", "F1.1.T2:F1.1.T1")
	Closes(tasks, "F1.1.T1")
	Units(tasks)
}

func TestCheckClosers(t *testing.T) {
	small := model.TaskSizeSmall
	routes := map[string]model.RouteEntry{
		"claude/sonnet": {Backend: model.BackendClaude, CLIModel: "claude-sonnet-5"},
		"claude/haiku":  {Backend: model.BackendClaude, CLIModel: "haiku", TaskSize: &small},
		"claude/opus":   {Backend: model.BackendClaude, CLIModel: "claude-opus-5"},
		"codex/gpt":     {Backend: model.BackendCodex, CLIModel: "gpt-5"},
		"pi/x":          {Backend: model.BackendPi, CLIModel: "x"},
	}
	route := func(key string) (model.RouteEntry, bool) { e, ok := routes[key]; return e, ok }
	cases := []struct {
		model           string
		problem, advice string
	}{
		{model: "claude/sonnet"},
		{model: "codex/gpt"},
		{model: "claude/opus", advice: KindCloserModel},
		{model: "claude/haiku", problem: KindCloserRoute},
		{model: "pi/x", problem: KindCloserRoute},
		{model: "nowhere/x"}, // route.unresolved is Validate's
	}
	for _, c := range cases {
		tasks := dag("F1.1.T1")
		tasks[0].Model = c.model
		problems, advice := CheckClosers(tasks, route)
		if got := kinds(problems); got != c.problem {
			t.Errorf("%s: problems %q, want %q", c.model, got, c.problem)
		}
		if got := kinds(advice); got != c.advice {
			t.Errorf("%s: advice %q, want %q", c.model, got, c.advice)
		}
	}
}

func kinds(ps []Problem) string {
	var out []string
	for _, p := range ps {
		out = append(out, p.Kind)
	}
	return strings.Join(out, ",")
}

// BenchmarkUnits is 1,000 tasks in 100 packages of one phase, each task
// depending on the one before it.
func BenchmarkUnits(b *testing.B) {
	tasks := make([]model.Task, 0, 1000)
	for i := range 1000 {
		t := model.Task{ID: fmt.Sprintf("F1.%d.T%d", i/10, i%10), Phase: 1}
		if i > 0 {
			t.Dependencies = []string{tasks[i-1].ID}
		}
		tasks = append(tasks, t)
	}
	for b.Loop() {
		Units(tasks)
	}
}

func BenchmarkCloses(b *testing.B) {
	tasks := make([]model.Task, 0, 1000)
	for i := range 1000 {
		t := model.Task{ID: fmt.Sprintf("F1.%d.T%d", i/10, i%10), Phase: 1}
		if i > 0 {
			t.Dependencies = []string{tasks[i-1].ID}
		}
		tasks = append(tasks, t)
	}
	for b.Loop() {
		Closes(tasks, tasks[999].ID)
	}
}

// done marks the tasks with these ids done.
func done(tasks []model.Task, ids ...string) []model.Task {
	for i := range tasks {
		if slices.Contains(ids, tasks[i].ID) {
			tasks[i].Status = model.StatusDone
		}
	}
	return tasks
}

// A package or phase whose tasks are all done asks for no closing task, and a
// phase's closing task need not depend on it.
func TestFinishedWorkAsksForNothing(t *testing.T) {
	// Package 1.1 has two loose ends; package 1.2 is a chain apart from it.
	open := func() []model.Task {
		return dag("F1.1.T1", "F1.1.T2", "gh-7", "F1.2.T1", "F1.2.T2:F1.2.T1")
	}
	cases := []struct {
		name     string
		tasks    []model.Task
		complete bool
		missing  int  // closer_missing warnings
		phase    bool // F1.2.T2 closes the phase
	}{
		{name: "nothing done", tasks: open(), missing: 2},
		{name: "the other package and the loose task done", tasks: done(open(), "F1.1.T1", "F1.1.T2", "gh-7"),
			complete: true, phase: true},
		{name: "a task of the other package reopened", tasks: done(open(), "F1.1.T2", "gh-7"), missing: 2},
		{name: "the loose task still to do", tasks: done(open(), "F1.1.T1", "F1.1.T2"), missing: 1},
		{name: "everything done", tasks: done(open(), "F1.1.T1", "F1.1.T2", "gh-7", "F1.2.T1", "F1.2.T2"),
			complete: true},
		// The phase's closer finished, then a task it depends on was sent back:
		// it is still the phase's closing task.
		{name: "reopened under a done phase closer",
			tasks:    done(dag("F1.1.T1", "F1.2.T1:F1.1.T1"), "F1.2.T1"),
			complete: true},
	}
	for _, c := range cases {
		if got := PhaseComplete(c.tasks, 1); got != c.complete {
			t.Errorf("%s: PhaseComplete = %v, want %v", c.name, got, c.complete)
		}
		problems, _ := CheckClosers(c.tasks, func(string) (model.RouteEntry, bool) { return model.RouteEntry{}, false })
		if len(problems) != c.missing {
			t.Errorf("%s: %d warnings, want %d: %q", c.name, len(problems), c.missing, kinds(problems))
		}
		if _, phase := Closes(c.tasks, "F1.2.T2"); c.name != "everything done" && phase != c.phase {
			t.Errorf("%s: F1.2.T2 closes the phase: %v, want %v", c.name, phase, c.phase)
		}
	}
	reopened := done(dag("F1.1.T1", "F1.2.T1:F1.1.T1"), "F1.2.T1")
	if u := Units(reopened)[0]; u.Closer != "F1.2.T1" {
		t.Errorf("the phase's closer is %q, want the done F1.2.T1", u.Closer)
	}
}

// A closing task whose package and phase are finished is not asked for another
// route.
func TestFinishedWorkKeepsItsRoute(t *testing.T) {
	route := func(string) (model.RouteEntry, bool) {
		return model.RouteEntry{Backend: model.BackendPi, CLIModel: "x"}, true
	}
	problems, advice := CheckClosers(done(dag("F1.1.T1"), "F1.1.T1"), route)
	if len(problems)+len(advice) != 0 {
		t.Errorf("findings on finished work: %q %q", kinds(problems), kinds(advice))
	}
}
