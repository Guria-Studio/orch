package graph

import (
	"fmt"
	"reflect"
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
