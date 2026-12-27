package acpgate

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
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

// An agent no task is routed to says how a run comes to it.
func TestAnAgentOnlyFallenBackToSaysSo(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, ".orchestrator"), 0o700); err != nil {
		t.Fatal(err)
	}
	config := "acp:\n  agents:\n    mine: [mine-agent]\n    spare: [spare-agent]\n"
	if err := os.WriteFile(filepath.Join(root, ".orchestrator", "config.yaml"), []byte(config), 0o600); err != nil {
		t.Fatal(err)
	}
	got := Agents(context.Background(), root, "", []Use{{Task: "A-1", Agent: "mine"}, {Agent: "mine"}, {Agent: "spare"}})
	if len(got) != 2 || strings.Contains(got[0].Sentence, "handover_to") || !strings.Contains(got[1].Sentence, "escalation, failover or handover_to") {
		t.Errorf("agents = %+v", got)
	}
}
