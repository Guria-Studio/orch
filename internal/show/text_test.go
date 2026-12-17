package show

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

func tasksShown(t *testing.T, d TasksData) Shown {
	t.Helper()
	raw, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	return Shown{Component: Tasks, V: Version, Source: SourceOrch, Data: raw}
}

func TestTextTasksListsEveryRow(t *testing.T) {
	text := Text(tasksShown(t, TasksData{
		Filter: TaskFilter{Status: []string{"blocked"}},
		Total:  2,
		Rows: []TaskRow{
			{ID: "F2.1.T3", Title: "Wire the bridge", Status: "blocked", Phase: 2},
			{ID: "F2.1.T4", Title: "<img src=x onerror=alert(1)>", Status: "blocked", Phase: 2, Deps: 1},
		},
	}))
	for _, want := range []string{"F2.1.T3 — Wire the bridge (blocked)", "F2.1.T4 — <img src=x onerror=alert(1)> (blocked)"} {
		if !strings.Contains(text, want) {
			t.Errorf("text lacks %q:\n%s", want, text)
		}
	}
	if strings.Contains(text, "more") {
		t.Errorf("text says more with every row shown:\n%s", text)
	}
}

func TestTextTasksSaysHowManyMore(t *testing.T) {
	rows := make([]TaskRow, MaxTaskRows)
	for i := range rows {
		rows[i] = TaskRow{ID: fmt.Sprintf("T%d", i), Title: "t", Status: "todo"}
	}
	text := Text(tasksShown(t, TasksData{Total: 250, Rows: rows}))
	if !strings.HasSuffix(text, "and 50 more") {
		t.Errorf("text ends %q, want \"and 50 more\"", text[max(0, len(text)-40):])
	}
}

func TestTextTasksNamesAnEmptyFilter(t *testing.T) {
	text := Text(tasksShown(t, TasksData{Filter: TaskFilter{Status: []string{"blocked", "todo"}, Milestone: "F2"}, Rows: []TaskRow{}}))
	if !strings.HasPrefix(text, "No tasks match") || !strings.Contains(text, "blocked") || !strings.Contains(text, "todo") || !strings.Contains(text, "F2") {
		t.Errorf("text = %q, want \"No tasks match\" naming the filter", text)
	}
}
