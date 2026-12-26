package project

import (
	"context"
	"regexp"
	"slices"

	"github.com/Guria-Studio/orch/internal/state"
)

// commitID is a full commit id, what a dispatch records: nothing else reaches
// a git command line.
var commitID = regexp.MustCompile(`^(?:[0-9a-f]{40}|[0-9a-f]{64})$`)

// IsCommitID reports whether v is a full commit id.
func IsCommitID(v string) bool { return commitID.MatchString(v) }

// RecordedReader is the slice of the backend RecordedCommits needs.
type RecordedReader interface {
	Task(ctx context.Context, id string) (state.TaskRuntime, error)
	Events(ctx context.Context, taskID string, limit int) ([]state.Event, error)
}

// Recorded is what the task's latest dispatch event says of its work.
type Recorded struct {
	// Base is what the work is compared against, Start the commit the agent
	// got; "" for work an older orch dispatched.
	Base, Start string
	// OriginID names the address the base was asked at, OriginLocal one on
	// this machine.
	OriginID    string
	OriginLocal bool
	// Reset is that a person moved the task back to todo since.
	Reset bool
}

// RecordedCommits reads taskID's recorded commits. Each dispatch records the
// base the task keeps, so the latest holds the first one's, moved only by what
// orch merged into the task.
func RecordedCommits(ctx context.Context, r RecordedReader, taskID string) (Recorded, error) {
	events, err := r.Events(ctx, taskID, 0)
	if err != nil {
		return Recorded{}, err
	}
	for _, e := range slices.Backward(events) {
		if e.EventType != "dispatch" {
			continue
		}
		read := func(key string) string {
			v, _ := e.Extra[key].(string)
			if !commitID.MatchString(v) {
				return ""
			}
			return v
		}
		out := Recorded{Base: read("base_commit"), Start: read("start_commit")}
		out.OriginID, _ = e.Extra["origin_id"].(string)
		out.OriginLocal, _ = e.Extra["origin_local"].(bool)
		task, err := r.Task(ctx, taskID)
		if err != nil {
			return Recorded{}, err
		}
		out.Reset = state.ResetSince(task.Comments, e.TS)
		return out, nil
	}
	return Recorded{}, nil
}

// ReviewBase is what a person's merge of taskID's work is checked against: the
// commit recorded at its dispatch when this clone has it, else byName. A ref
// can have been moved onto the task's own work, which would then not show.
func ReviewBase(ctx context.Context, root string, r RecordedReader, taskID, byName string) string {
	got, err := RecordedCommits(ctx, r, taskID)
	if err != nil || got.Base == "" {
		return byName
	}
	if _, err := guardRead(ctx, root, got.Base, "cat-file", "-e", got.Base+"^{commit}"); err != nil {
		return byName
	}
	return got.Base
}
