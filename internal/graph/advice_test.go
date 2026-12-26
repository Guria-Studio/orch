package graph

import (
	"slices"
	"testing"

	"github.com/Guria-Studio/orch/internal/model"
)

// smallRoute is the router of these tests: "small" is a route with
// `task_size: small`, and any other key a normal one.
func smallRoute(key string) bool { return key == "small" }

func TestAdvise(t *testing.T) {
	three := []string{"a.go", "b.go", "c.go"}
	four := []string{"a.go", "b.go", "c.go", "d.go"}

	cases := []struct {
		name  string
		tasks []model.Task
		want  []Advice
	}{
		{
			name:  "small route: 3 files and 1 h are the limits, and inside them",
			tasks: []model.Task{{ID: "A", Model: "small", Files: three, EstimateHours: 1}},
		},
		{
			name:  "small route: 4 files",
			tasks: []model.Task{{ID: "A", Model: "small", Files: four, EstimateHours: 1}},
			want:  []Advice{{TaskID: "A", Kind: KindSizeFiles, Value: 4, Limit: 3}},
		},
		{
			name:  "small route: 1.5 h",
			tasks: []model.Task{{ID: "A", Model: "small", Files: three, EstimateHours: 1.5}},
			want:  []Advice{{TaskID: "A", Kind: KindSizeEstimate, Value: 1.5, Limit: 1}},
		},
		{
			name:  "small route: the value is the exact one, and only its text is rounded",
			tasks: []model.Task{{ID: "A", Model: "small", EstimateHours: 80.0 / 60}},
			want:  []Advice{{TaskID: "A", Kind: KindSizeEstimate, Value: 80.0 / 60, Limit: 1}},
		},
		{
			name:  "small route: too many files and too many hours",
			tasks: []model.Task{{ID: "A", Model: "small", Files: four, EstimateHours: 1.5}},
			want: []Advice{
				{TaskID: "A", Kind: KindSizeFiles, Value: 4, Limit: 3},
				{TaskID: "A", Kind: KindSizeEstimate, Value: 1.5, Limit: 1},
			},
		},
		{
			name: "normal route: the same tasks",
			tasks: []model.Task{
				{ID: "A", Model: "normal", Files: three, EstimateHours: 1},
				{ID: "B", Model: "normal", Files: four, EstimateHours: 1},
				{ID: "C", Model: "normal", Files: three, EstimateHours: 1.5},
				{ID: "D", Model: "normal", Files: four, EstimateHours: 1.5},
			},
		},
		{
			name: "no estimate, on both kinds of route",
			tasks: []model.Task{
				{ID: "A", Model: "small", Files: three},
				{ID: "B", Model: "normal", Files: four},
			},
			want: []Advice{
				{TaskID: "A", Kind: KindEstimateMissing},
				{TaskID: "B", Kind: KindEstimateMissing},
			},
		},
		{
			name:  "an estimate under 0 is no estimate",
			tasks: []model.Task{{ID: "A", Model: "small", EstimateHours: -2}},
			want:  []Advice{{TaskID: "A", Kind: KindEstimateMissing}},
		},
		{
			name: "a done task and a task with no id",
			tasks: []model.Task{
				{ID: "A", Model: "small", Files: four, EstimateHours: 1.5, Status: model.StatusDone},
				{ID: "B", Model: "normal", Status: model.StatusDone},
				{Model: "small", Files: four, EstimateHours: 1.5},
				{Model: "normal"},
			},
		},
		{
			// By kind first, or sorted by id, this list would be another.
			name: "the order is that of the tasks, then that of the kinds",
			tasks: []model.Task{
				{ID: "C", Model: "normal"},
				{ID: "A", Model: "small", Files: four, EstimateHours: 2},
				{ID: "B", Model: "small", Files: four},
			},
			want: []Advice{
				{TaskID: "C", Kind: KindEstimateMissing},
				{TaskID: "A", Kind: KindSizeFiles, Value: 4, Limit: 3},
				{TaskID: "A", Kind: KindSizeEstimate, Value: 2, Limit: 1},
				{TaskID: "B", Kind: KindSizeFiles, Value: 4, Limit: 3},
				{TaskID: "B", Kind: KindEstimateMissing},
			},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := Advise(c.tasks, smallRoute); !slices.Equal(got, c.want) {
				t.Errorf("Advise =\n  %+v\nwant\n  %+v", got, c.want)
			}
		})
	}
}

func TestAdviceProblem(t *testing.T) {
	cases := []struct {
		advice                            Advice
		field, kind, message, remediation string
	}{
		{
			Advice{TaskID: "F1.T1", Kind: KindSizeFiles, Value: 5, Limit: 3},
			"files", "size.files",
			"names 5 files; a task for a small route names up to 3",
			"Split the task in its spec. `orch atomize` keeps the files of a task that is already in tasks.json: " +
				"change those with `orch task edit --id F1.T1 --files a,b`.",
		},
		{
			Advice{TaskID: "F1.T1", Kind: KindSizeEstimate, Value: 2, Limit: 1},
			"estimateHours", "size.estimate",
			"is estimated at 2h; a task for a small route takes up to 1h",
			"Split the task in its spec.",
		},
		{
			Advice{TaskID: "F1.T1", Kind: KindSizeEstimate, Value: 1.5, Limit: 1},
			"estimateHours", "size.estimate",
			"is estimated at 1.5h; a task for a small route takes up to 1h",
			"Split the task in its spec.",
		},
		{
			// 80m in a spec.
			Advice{TaskID: "F1.T1", Kind: KindSizeEstimate, Value: 80.0 / 60, Limit: 1},
			"estimateHours", "size.estimate",
			"is estimated at 1.33h; a task for a small route takes up to 1h",
			"Split the task in its spec.",
		},
		{
			// "1h, up to 1h" would not say what is wrong.
			Advice{TaskID: "F1.T1", Kind: KindSizeEstimate, Value: 1.001, Limit: 1},
			"estimateHours", "size.estimate",
			"is estimated at 1.01h; a task for a small route takes up to 1h",
			"Split the task in its spec.",
		},
		{
			Advice{TaskID: "F1.T1", Kind: KindSizeEstimate, Value: 100, Limit: 1},
			"estimateHours", "size.estimate",
			"is estimated at 100h; a task for a small route takes up to 1h",
			"Split the task in its spec.",
		},
		{
			// The next `orch atomize --apply` takes the spec's estimate again.
			Advice{TaskID: "F1.T1", Kind: KindEstimateMissing},
			"estimateHours", "estimate.missing",
			"has no estimate; its agent gets the default time limit",
			"Write `- **Estimate**: 1h` in the task's spec or, for a task with no spec, " +
				"run `orch task edit --id F1.T1 --estimate 1`.",
		},
	}
	for _, c := range cases {
		t.Run(c.message, func(t *testing.T) {
			p := c.advice.Problem()
			if p.TaskID == nil || *p.TaskID != "F1.T1" {
				t.Errorf("task_id = %s, want F1.T1", showOptional(p.TaskID))
			}
			if p.Field != c.field || p.Kind != c.kind || p.Message != c.message {
				t.Errorf("got %q %q %q, want %q %q %q", p.Field, p.Kind, p.Message, c.field, c.kind, c.message)
			}
			if p.Remediation == nil || *p.Remediation != c.remediation {
				t.Errorf("remediation = %s, want %q", showOptional(p.Remediation), c.remediation)
			}
			if p.Severity != "advice" {
				t.Errorf("severity = %q, want advice", p.Severity)
			}
		})
	}
}

// Validate is also what `orch doctor`, the task editor and the site read:
// advice there would refuse an edit or fail a check.
func TestValidateGivesNoAdvice(t *testing.T) {
	tasks := []model.Task{{ID: "A", Model: "small", Files: []string{"a", "b", "c", "d"}}}
	if len(Advise(tasks, smallRoute)) == 0 {
		t.Fatal("the task has no advice, so this test shows nothing")
	}
	if got := Validate(tasks, []string{"small"}); len(got) != 0 {
		t.Errorf("Validate = %s, want nothing", render(got))
	}
}
