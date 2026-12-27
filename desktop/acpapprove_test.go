package main

import (
	"context"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/acpgate"
)

const acpConfig = "acp:\n  agents:\n    fake: [fake-agent, acp]\n"

func TestApproveACPHoldsForWhatWasShown(t *testing.T) {
	s, root, config := personalEnv(t, acpConfig)
	ctx := context.Background()
	shown, err := acpgate.Inspect(ctx, root, root, "", "fake")
	if err != nil || shown.Approved || shown.Pin == "" {
		t.Fatalf("%+v %v", shown, err)
	}

	write(t, config, "acp:\n  agents:\n    fake: [another-agent]\n", 0o600)
	got, err := s.ApproveACP(ctx, root, "fake", shown.Pin)
	if err != nil || !got.Changed || got.Agent.Approved {
		t.Fatalf("approved a command that was not shown: %+v %v", got, err)
	}

	write(t, config, acpConfig, 0o600)
	if got, err = s.ApproveACP(ctx, root, "fake", shown.Pin); err != nil || got.Changed || !got.Agent.Approved {
		t.Fatalf("approving: %+v %v", got, err)
	}
	if got, err = s.RevokeACP(ctx, root, "fake"); err != nil || got.Agent.Approved {
		t.Fatalf("revoking: %+v %v", got, err)
	}
}

func TestApproveACPRefuses(t *testing.T) {
	s, root, _ := personalEnv(t, acpConfig)
	ctx := context.Background()
	if _, err := s.ApproveACP(ctx, remotePrefix+"host/srv/app", "fake", "x"); err == nil || !strings.Contains(err.Error(), "orch approve acp fake") {
		t.Errorf("a server folder: %v", err)
	}
	if _, err := s.ApproveACP(ctx, t.TempDir(), "fake", "x"); err == nil {
		t.Error("a folder that is not of this window")
	}
	if _, err := s.ApproveACP(ctx, root, "fake; rm", "x"); err == nil {
		t.Error("an agent id that is not one")
	}
	t.Setenv("ORCH_TASK_ID", "F1.T1")
	if _, err := s.ApproveACP(ctx, root, "fake", "x"); err == nil {
		t.Error("inside a task")
	}
}

// Leaving is always possible from the window: an agent with a problem, and a
// list with one the config no longer has.
func TestLeaveACP(t *testing.T) {
	s, root, _ := personalEnv(t, "acp:\n  agents:\n    fake: [node, \".\"]\n    \"a b\": [mine]\n")
	ctx := context.Background()
	if err := s.LeaveACP(ctx, root, []string{"fake", "a b", "gone-agent"}); err != nil {
		t.Fatal(err)
	}
	for _, agent := range []string{"fake", "a b"} {
		if a, err := acpgate.Inspect(ctx, root, root, "", agent); err != nil || !a.Left {
			t.Errorf("%s: %+v %v", agent, a, err)
		}
	}
	if err := s.LeaveACP(ctx, remotePrefix+"host/srv/app", []string{"fake"}); err == nil {
		t.Error("a server folder")
	}
	t.Setenv("ORCH_TASK_ID", "F1.T1")
	if err := s.LeaveACP(ctx, root, []string{"fake"}); err == nil {
		t.Error("inside a task")
	}
}
