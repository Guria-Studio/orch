package engine

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"

	"github.com/Guria-Studio/orch/internal/ci"
	"github.com/Guria-Studio/orch/internal/prompt"
)

// What the local verify last rejected is read back from the task's events, so
// every later attempt gets it: after a reset, or in another run of orch.

// headKeeper names the commit a task's branch is at; holder says where that
// commit is now. managerAdapter has both.
type headKeeper interface {
	Head(ctx context.Context, taskID string) (string, error)
}

type holder interface {
	Holds(ctx context.Context, taskID, commit string) (bool, string)
}

// noteRejected adds to a verify_failed the commit that was rejected, so a
// later attempt can be told whether its worktree has it.
func (s *Scheduler) noteRejected(ctx context.Context, taskID string, extra map[string]any) {
	k, ok := s.Worktree.(headKeeper)
	if !ok || extra["head_sha"] != nil {
		return
	}
	head, err := k.Head(ctx, taskID)
	if err != nil {
		s.logger().Warn("reading the rejected commit failed", "task", taskID, "err", err)
		return
	}
	extra["head_sha"] = head
}

// lastRejection is the task's last verify_failed while no verify_passed came
// after it, nil otherwise. salvaged is the branch this dispatch's worktree
// kept unpushed work under. Work set aside for a secret or a protected file is
// not quoted, and its findings may quote it.
func (s *Scheduler) lastRejection(ctx context.Context, taskID, salvaged string) *prompt.Rejection {
	reader, ok := s.Backend.(TaskEventReader)
	if !ok || s.setAside[taskID] {
		return nil
	}
	events, err := reader.TaskEvents(ctx, taskID)
	if err != nil {
		s.logger().Warn("reading what the last verify rejected failed", "task", taskID, "err", err)
		return nil
	}
	for _, e := range slices.Backward(events) {
		reason, _ := e.Extra["reason"].(string)
		if e.EventType == EventVerifyPassed || strings.Contains(reason, setAsideNote) {
			return nil
		}
		if e.EventType != EventVerifyFailed {
			continue
		}
		r := &prompt.Rejection{Reason: reason, Branch: salvaged}
		// The list comes back from the database as plain JSON values.
		var list []VerifyFinding
		if raw, err := json.Marshal(e.Extra["findings"]); err == nil && json.Unmarshal(raw, &list) == nil {
			for _, f := range list {
				if f.Severity == ci.SeverityBlocking {
					r.Findings = append(r.Findings, prompt.RejectedFinding{File: f.File, Line: f.Line, Title: f.Title, Detail: f.Detail})
				}
			}
		}
		head, _ := e.Extra["head_sha"].(string)
		if h, ok := s.Worktree.(holder); ok && fullHash.MatchString(head) {
			here, branch := h.Holds(ctx, taskID, head)
			r.Known, r.Here, r.Branch = true, here, branch
		}
		return r
	}
	return nil
}

// verifyBlocked is the block reason once the send-backs are used up: the
// blocking findings by title, after where the whole list is, so that a cut
// loses titles and not the way to them.
func (s *Scheduler) verifyBlocked(taskID string, out Outcome) string {
	var titles []string
	if out.Verify != nil && !s.setAside[taskID] {
		for _, f := range out.Verify.Findings {
			if title := strings.Join(strings.Fields(f.Title), " "); f.Severity == ci.SeverityBlocking && title != "" {
				short := []rune(title)
				titles = append(titles, string(short[:min(len(short), 100)]))
			}
		}
	}
	if len(titles) == 0 {
		return verifyBlockReason(out.VerifyFailure)
	}
	head := fmt.Sprintf("local verify still failing after the agent's retries. All findings: `orch events %s --json`. Blocking: ", taskID)
	// Room is left for what a hand-over with nowhere to go appends.
	const room = 320
	named := titles[0]
	n := 1
	for ; n < len(titles) && len([]rune(head+named+"; "+titles[n])) <= room; n++ {
		named += "; " + titles[n]
	}
	if n < len(titles) {
		named += fmt.Sprintf(" (+%d more)", len(titles)-n)
	}
	return truncateReason(head + named)
}
