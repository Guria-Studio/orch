package project

// Accept of a changed E2E test (F30): it merges nothing. It records what the
// person saw, and the next run checks that work again with no agent.

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"time"

	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/state"
	"github.com/Guria-Studio/orch/internal/worktree"
)

// EventE2EApproved records the changed tests a person let through: the commit
// of the task's branch, and each file's blob there, "" for a removed file.
const EventE2EApproved = "e2e_approved"

// E2EApproval is what a person approved.
type E2EApproval struct {
	Head  string
	Files map[string]string
}

// PendingE2EApproval is the approval of a task that is still to be used, from
// its events, oldest first, and its comments. It is used once: any dispatch or
// verdict after it ends it, and so does anything the operator wrote since,
// which only an agent can read.
func PendingE2EApproval(events []state.Event, comments []json.RawMessage) (E2EApproval, bool) {
	for i := len(comments) - 1; i >= 0; i-- {
		var c struct {
			Author string `json:"author"`
			Kind   string `json:"kind"`
		}
		if json.Unmarshal(comments[i], &c) != nil {
			continue
		}
		if c.Kind == state.NoteKindE2EApproval {
			break
		}
		if c.Kind == state.NoteKindAllowed || c.Kind == state.NoteKindDecision {
			continue
		}
		if c.Author == OperatorAuthor {
			return E2EApproval{}, false
		}
	}
	for i := len(events) - 1; i >= 0; i-- {
		switch e := events[i]; e.EventType {
		case "dispatch", "verify_passed", "verify_failed":
			return E2EApproval{}, false
		case EventE2EApproved:
			a := E2EApproval{Files: map[string]string{}}
			a.Head, _ = e.Extra["head_sha"].(string)
			files, _ := e.Extra["files"].(map[string]any)
			for file, blob := range files {
				a.Files[file], _ = blob.(string)
			}
			return a, a.Head != ""
		}
	}
	return E2EApproval{}, false
}

// needsPersonFiles are the test files the task's last verdict stopped over,
// which is what the screens ask a person to look at.
func needsPersonFiles(events []state.Event) []string {
	for i := len(events) - 1; i >= 0; i-- {
		switch e := events[i]; e.EventType {
		case "verify_passed":
			return nil
		case "verify_failed":
			var files []string
			list, _ := e.Extra["needs_person"].([]any)
			for _, f := range list {
				if s, ok := f.(string); ok {
					files = append(files, s)
				}
			}
			return files
		}
	}
	return nil
}

// acceptTests is Accept for a task that waits for a person over a test;
// handled is false for any other, which is merged or refused as ever.
func (s Steer) acceptTests(ctx context.Context, t state.TaskRuntime) (msg string, handled bool, err error) {
	if t.Status == model.StatusDone {
		return "", false, nil
	}
	events, err := s.Backend.Events(ctx, t.ID, 0)
	if err != nil {
		return "", true, fmt.Errorf("%s is not accepted, and nothing was merged: reading its events: %w", t.ID, err)
	}
	// Approved and not checked yet: a second Accept must not merge it.
	if _, ok := PendingE2EApproval(events, t.Comments); ok {
		return fmt.Sprintf("%s: the test change is approved already and orch has not checked it yet; nothing was merged", t.ID), true, nil
	}
	files := needsPersonFiles(events)
	if t.Status != model.StatusBlocked || len(files) == 0 {
		return "", false, nil
	}
	if err := s.notDispatched(ctx, t.ID); err != nil {
		return "", true, err
	}
	m := worktree.NewManager(s.Root, false)
	head, err := m.Tip(t.ID)
	if err != nil {
		return "", true, fmt.Errorf("%s is not accepted, and nothing was merged: reading %s: %w", t.ID, m.BranchName(t.ID), err)
	}
	blobs, err := m.Blobs(t.ID, head, files)
	if err != nil {
		return "", true, fmt.Errorf("%s is not accepted, and nothing was merged: reading the tests at %.7s: %w", t.ID, head, err)
	}
	if err := s.Backend.AppendEvent(ctx, "", state.Event{
		EventType: EventE2EApproved,
		TaskID:    t.ID,
		TS:        state.FormatTS(time.Now()),
		Extra:     map[string]any{"head_sha": head, "files": blobs, "accepted_by": s.Source, "pid": os.Getpid()},
	}); err != nil {
		return "", true, fmt.Errorf("%s is not accepted, and nothing was merged: recording the approval: %w", t.ID, err)
	}
	// The PR is kept for the push, and not polled until then.
	note := state.Note{Author: OperatorAuthor, Kind: state.NoteKindE2EApproval, Body: "E2E test change approved", KeepPR: true, HoldCI: true, Decision: "approved_tests", Via: s.via()}
	if err := s.Backend.Transition(ctx, t.ID, model.StatusTodo, note); err != nil {
		return "", true, fmt.Errorf("%s is not accepted, and nothing was merged: queueing it: %w", t.ID, err)
	}
	return fmt.Sprintf("%s: test change approved; orch checks the work again on its next run. Nothing was merged", t.ID), true, nil
}
