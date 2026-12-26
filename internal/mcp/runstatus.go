package mcp

import (
	"context"
	"fmt"
	"time"

	mcpsdk "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Guria-Studio/orch/internal/project"
)

// ---- orch_run_status -------------------------------------------------------

// runStatusIn takes no arguments: the tool answers for the latest run.
type runStatusIn struct{}

// runningTask is one dispatch of the run that is still being worked on: the
// task, the provider it went to, and which attempt it is on.
type runningTask struct {
	TaskID    string `json:"task_id"`
	Title     string `json:"title"`
	Backend   string `json:"backend"`
	Attempt   int    `json:"attempt"`
	StartedAt string `json:"started_at"`
}

type runStatusOut struct {
	// Run is nil when the project has never recorded a run.
	Run *project.RunWire `json:"run"`
	// Working is the latest run's dispatches still being worked on, in task
	// order.
	Working []runningTask `json:"working"`
	// Counts is every task by status, zeroes included, so a caller can
	// iterate it without a nil check.
	Counts map[string]int `json:"counts"`
	Total  int            `json:"total"`
	// NeedsAttention is what needs a person, the most urgent first.
	NeedsAttention project.NeedsAttention `json:"needs_attention"`
}

func (s *server) runStatus(ctx context.Context, _ *mcpsdk.CallToolRequest, _ runStatusIn) (*mcpsdk.CallToolResult, runStatusOut, error) {
	tasks, _, err := s.load(ctx)
	if err != nil {
		return nil, runStatusOut{}, err
	}
	out := runStatusOut{Working: []runningTask{}, Counts: map[string]int{}, Total: len(tasks)}
	for _, t := range tasks {
		out.Counts[string(t.Status)]++
	}

	run, err := project.ReadRun(ctx, s.opts.Project.Backend, s.opts.StateDir)
	if err != nil {
		return nil, runStatusOut{}, fmt.Errorf("read the latest run: %w", err)
	}
	attention, err := project.ReadAttention(ctx, s.opts.Project.Backend, tasks, run, time.Now())
	if err != nil {
		return nil, runStatusOut{}, fmt.Errorf("read what needs attention: %w", err)
	}
	out.NeedsAttention = project.CapAttention(attention)
	if run == nil {
		return nil, out, nil
	}
	wire := run.OnTheWire()
	out.Run = &wire

	// In-flight rows span every run; a dispatch left over from an earlier
	// run is the reconciler's business, not this run's. A live run owns all of
	// its rows: one whose agent exited is work it is verifying. Of a run that is
	// over, only the agents that outlived it still work.
	flight, err := s.opts.Project.Backend.InFlightDispatches(ctx)
	if err != nil {
		return nil, runStatusOut{}, fmt.Errorf("read in-flight dispatches: %w", err)
	}
	for _, d := range flight {
		if d.RunID != run.RunID || run.State != project.RunLive && !project.DispatchAlive(d) {
			continue
		}
		title := ""
		if t, ok := findTask(tasks, d.TaskID); ok {
			title = t.Title
		}
		out.Working = append(out.Working, runningTask{
			TaskID: d.TaskID, Title: title, Backend: d.Backend,
			Attempt: d.Attempt, StartedAt: d.StartedAt,
		})
	}
	return nil, out, nil
}
