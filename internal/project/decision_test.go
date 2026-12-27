package project_test

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/engine"
	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/project"
	"github.com/Guria-Studio/orch/internal/prompt"
	"github.com/Guria-Studio/orch/internal/state"
)

type decided struct{ Author, Body, Kind, Decision, Via string }

func lastComment(t *testing.T, steer project.Steer) decided {
	t.Helper()
	comments := taskRow(t, steer.Backend).Comments
	var c decided
	if err := json.Unmarshal(comments[len(comments)-1], &c); err != nil {
		t.Fatal(err)
	}
	return c
}

// What a person decides about a task is on its trail, with who asked, so the
// screens can say it in place of the old block reason.
func TestAPersonsDecisionIsRecorded(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name, want string
		from       model.Status
		do         func(project.Steer) error
	}{
		{"unblock", "unblocked", model.StatusBlocked, func(s project.Steer) error {
			_, err := s.Move(ctx, "T-1", model.StatusTodo, "the API is up")
			return err
		}},
		{"block", "blocked", model.StatusTodo, func(s project.Steer) error {
			_, err := s.Move(ctx, "T-1", model.StatusBlocked, "wait")
			return err
		}},
		{"done by hand", "done", model.StatusTodo, func(s project.Steer) error {
			_, err := s.Move(ctx, "T-1", model.StatusDone, "")
			return err
		}},
		{"send back", "sent_back", model.StatusDone, func(s project.Steer) error {
			_, err := s.SendBack(ctx, "T-1", "rename it")
			return err
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			steer := commentSteer(t, tc.from)
			steer.Via = "desktop"
			if err := tc.do(steer); err != nil {
				t.Fatal(err)
			}
			if got := lastComment(t, steer); got.Decision != tc.want || got.Via != "desktop" || got.Author != project.OperatorAuthor {
				t.Errorf("last comment = %+v, want decision %q via desktop", got, tc.want)
			}
		})
	}
}

// Allowed rules are a record only: they move nothing, reach no prompt, and
// close no open question.
func TestAllowedRulesAreARecordOnly(t *testing.T) {
	ctx := context.Background()
	steer := commentSteer(t, model.StatusTodo)
	if err := project.Ask(ctx, steer.Backend, "T-1", "which one?", nil, "claude"); err != nil {
		t.Fatal(err)
	}
	if err := steer.Allowed(ctx, "T-1", []string{"Bash(ffmpeg:*)", "WebFetch"}); err != nil {
		t.Fatal(err)
	}
	row := taskRow(t, steer.Backend)
	if got := lastComment(t, steer); got.Decision != "allowed" || got.Via != "dashboard" || got.Body != "Bash(ffmpeg:*)\nWebFetch" {
		t.Errorf("comment = %+v", got)
	}
	if row.Status != model.StatusBlocked {
		t.Errorf("status = %s, want it untouched", row.Status)
	}
	if _, open := project.OpenQuestion(row.Status, row.Comments); !open {
		t.Error("allowing closed the agent's question")
	}
	if len(prompt.OperatorNotes(row.Comments)) != 0 || strings.Contains(prompt.AgentComment(row.Comments), "ffmpeg") {
		t.Error("the allowed rules reach a prompt")
	}
	if got := project.WithoutQuestions(row.Comments); strings.Contains(string(got[len(got)-1]), "ffmpeg") {
		t.Error("a client's view carries the allowed rules")
	}
}

func TestAllowedRefusesNothingToRecord(t *testing.T) {
	steer := commentSteer(t, model.StatusTodo)
	for _, rules := range [][]string{nil, {" "}, {"Bash(a\x00b)"}, {strings.Repeat("x", 201)}} {
		if err := steer.Allowed(context.Background(), "T-1", rules); err == nil {
			t.Errorf("Allowed(%q) was accepted", rules)
		}
	}
}

// While a run is live a stop only writes a request, and the run's own note of
// it says nothing about who decided: the decision is recorded here, out of
// every prompt and of the block reason.
func TestAStopOnARunningTaskRecordsTheDecision(t *testing.T) {
	ctx := context.Background()
	for _, tc := range []struct {
		name, want, said string
		do               func(project.Steer) error
	}{
		{"hold", "held", "wait", func(s project.Steer) error { _, err := s.Stop(ctx, "T-1", true, "wait"); return err }},
		{"stop", "stopped", "stopped", func(s project.Steer) error { _, err := s.Stop(ctx, "T-1", false, ""); return err }},
		{"send back", "sent_back", "rename it", func(s project.Steer) error { _, err := s.SendBack(ctx, "T-1", "rename it"); return err }},
		{"block", "held", "why", func(s project.Steer) error {
			_, err := s.Move(ctx, "T-1", model.StatusBlocked, "why")
			return err
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			steer := commentSteer(t, model.StatusInProgress)
			steer.Via = "desktop"
			lock, err := engine.AcquireRunLock(steer.StateDir)
			if err != nil {
				t.Fatal(err)
			}
			defer lock.Release()
			reason := project.BlockReason(taskRow(t, steer.Backend).Comments)
			if err := tc.do(steer); err != nil {
				t.Fatal(err)
			}
			row := taskRow(t, steer.Backend)
			got := lastComment(t, steer)
			if got.Decision != tc.want || got.Via != "desktop" || got.Body != tc.said || got.Kind != state.NoteKindDecision {
				t.Errorf("last comment = %+v, want decision %q saying %q", got, tc.want, tc.said)
			}
			if row.Status != model.StatusInProgress || project.BlockReason(row.Comments) != reason {
				t.Errorf("status = %s, block reason = %q", row.Status, project.BlockReason(row.Comments))
			}
			if prompt.AgentComment(row.Comments[len(row.Comments)-1:]) != "" {
				t.Error("the record reads as the agent's report")
			}
		})
	}
}

// A forge that only queues the merge leaves the task unmerged: the trail says
// it is queued.
func TestAQueuedMergeIsRecorded(t *testing.T) {
	steer, fake, _, _ := forgeSteer(t)
	fake.queued, steer.Via = true, "desktop"
	msg, err := steer.Accept(context.Background(), "T-1")
	if err != nil || !strings.Contains(msg, "queued to merge") {
		t.Fatalf("Accept = %q, %v", msg, err)
	}
	if got := lastComment(t, steer); got.Decision != "merge_queued" || got.Kind != state.NoteKindDecision {
		t.Errorf("last comment = %+v", got)
	}
	if got := taskRow(t, steer.Backend).Status; got != model.StatusBlocked {
		t.Errorf("status = %s, want it untouched", got)
	}
}

// Without a hold the run ends only an attempt: on a task that is not running
// it answers not_running, and there is no decision to show.
func TestAStopThatStopsNothingRecordsNothing(t *testing.T) {
	for _, status := range []model.Status{model.StatusBlocked, model.StatusTodo, model.StatusDone} {
		t.Run(string(status), func(t *testing.T) {
			steer := commentSteer(t, status)
			lock, err := engine.AcquireRunLock(steer.StateDir)
			if err != nil {
				t.Fatal(err)
			}
			defer lock.Release()
			before := len(taskRow(t, steer.Backend).Comments)
			if _, err := steer.Stop(context.Background(), "T-1", false, ""); err != nil {
				t.Fatal(err)
			}
			if got := len(taskRow(t, steer.Backend).Comments); got != before {
				t.Errorf("comments = %d, want %d: %+v", got, before, lastComment(t, steer))
			}
		})
	}
}
