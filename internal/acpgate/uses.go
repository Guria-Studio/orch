package acpgate

import (
	"github.com/Guria-Studio/orch/internal/acp"
	"github.com/Guria-Studio/orch/internal/model"
)

// Uses are the ACP agents the tasks not done can reach: each one's own route,
// which holds the task, then those a run can move it to (escalation, failover,
// supervision.handover_to), which hold none yet.
func Uses(tasks []model.Task, routes map[string]model.RouteEntry, handover []string) []Use {
	var out []Use
	add := func(task, key string) {
		if r, ok := routes[key]; ok && r.Backend == model.BackendACP {
			id, _ := acp.SplitSpec(r.CLIModel)
			out = append(out, Use{Task: task, Agent: id})
		}
	}
	for _, t := range tasks {
		if t.Status == model.StatusDone {
			continue
		}
		add(t.ID, t.Model)
		route := routes[t.Model]
		if route.EscalationModel != nil {
			add("", *route.EscalationModel)
		}
		for _, key := range route.Failover {
			add("", key)
		}
		for _, key := range handover {
			add("", key)
		}
	}
	return out
}
