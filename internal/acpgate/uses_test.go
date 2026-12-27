package acpgate

import (
	"slices"
	"testing"

	"github.com/Guria-Studio/orch/internal/model"
)

func TestUsesOfTheTasks(t *testing.T) {
	up := "acp/up/m"
	routes := map[string]model.RouteEntry{
		"acp/a/m":  {Backend: model.BackendACP, CLIModel: "a/m", EscalationModel: &up},
		up:         {Backend: model.BackendACP, CLIModel: "up/m"},
		"c":        {Backend: model.BackendClaude, CLIModel: "opus", Failover: []string{"acp/fo/m"}},
		"acp/fo/m": {Backend: model.BackendACP, CLIModel: "fo/m"},
		"hand":     {Backend: model.BackendACP, CLIModel: "hand/m"},
		"idle":     {Backend: model.BackendACP, CLIModel: "idle/m"},
	}
	tasks := []model.Task{
		{ID: "1", Model: "acp/a/m", Status: model.StatusTodo},
		{ID: "2", Model: "c", Status: model.StatusBlocked},
		{ID: "3", Model: "idle", Status: model.StatusDone},
	}
	got := Uses(tasks, routes, []string{"hand"})
	want := []Use{{"1", "a"}, {"", "up"}, {"", "hand"}, {"", "fo"}, {"", "hand"}}
	if !slices.Equal(got, want) {
		t.Errorf("Uses = %v, want %v", got, want)
	}
}
