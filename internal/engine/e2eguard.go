package engine

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/Guria-Studio/orch/internal/contract"
	"github.com/Guria-Studio/orch/internal/state"
)

// eventReader reads a task's events back, for the mark an E2E failure leaves.
type eventReader interface {
	TaskEvents(ctx context.Context, taskID string) ([]state.Event, error)
}

var _ eventReader = StateRecorder{}

// TaskEvents is every event of a task, oldest first.
func (r StateRecorder) TaskEvents(ctx context.Context, taskID string) ([]state.Event, error) {
	return r.Backend.Events(ctx, taskID, 0)
}

// e2eMark reports whether an E2E test of the task failed with no passed verify
// since in which the E2E really ran, at which commit and with what reason. No
// block, send-back, new run or accept ends it: only that pass. Without
// verify.e2e_smoke there is no mark. Events that cannot be read leave the task
// marked with no commit, so a changed test is not let through unseen.
func (s *Scheduler) e2eMark(id string) (marked bool, head, reason string) {
	events, ok := s.Backend.(eventReader)
	if !ok || !s.Opts.Cfg.Verify.E2EByMoment() {
		return false, "", ""
	}
	all, err := events.TaskEvents(context.Background(), id)
	if err != nil {
		s.logger().Error("reading the task's events failed; a changed E2E test stops it", "task", id, "err", err)
		return true, "", ""
	}
	for i := len(all) - 1; i >= 0; i-- {
		switch e := all[i]; {
		case e.EventType == EventVerifyPassed && e.Extra["e2e_ran"] == true:
			return false, "", ""
		case e.EventType == EventVerifyFailed && e.Extra["e2e_failed"] == true:
			head, _ = e.Extra["head_sha"].(string)
			reason, _ = e.Extra["reason"].(string)
			return true, head, reason
		}
	}
	return false, "", ""
}

// needsPersonReason is what a person reads on a task stopped for a changed E2E
// test: the files, what had failed, and what to do with commands that exist.
func (s *Scheduler) needsPersonReason(id string, files, notRun []string) string {
	if len(notRun) > 0 {
		return truncateReason(fmt.Sprintf("needs you: E2E tests that had failed did not run in the pass (or its report cannot say). "+
			"See `git diff %s...orch/%s`. Right: commit it on %s, then `orch task set --id %s --status todo`. Wrong: run only that command. "+
			"Not run: %s", s.baseBranch(), id, s.baseBranch(), id, strings.Join(notRun, "; ")))
	}
	_, _, failure := s.e2eMark(id)
	named := strings.Join(files, ", ")
	if len(files) > 3 {
		named = fmt.Sprintf("%s and %d more", strings.Join(files[:3], ", "), len(files)-3)
	}
	base := s.baseBranch()
	// What to do comes before what failed: the reason is cut at its limit.
	return truncateReason(fmt.Sprintf("needs you: E2E test changed after it failed: %s. See `git diff %s...orch/%s`. "+
		"Change right: commit it on %s, then `orch task set --id %s --status todo`. Wrong: run only that command. Failed: %s",
		named, base, id, base, id, failedTests(failure)))
}

// failedTests are the tests an E2E failure names, or else its first line, which
// names the command.
func failedTests(failure string) string {
	var tests []string
	for _, line := range strings.Split(failure, "\n") {
		if t, ok := strings.CutPrefix(line, "- "); ok {
			tests = append(tests, t)
		}
	}
	if len(tests) == 0 {
		first, _, _ := strings.Cut(strings.TrimSpace(failure), "\n")
		return first
	}
	return strings.Join(tests, "; ")
}

// reverifyE2E records what a PR's re-verify found about its E2E, and blocks on
// a changed test without asking the agent again, which it reports.
func (p *CIPoller) reverifyE2E(ctx context.Context, s *Scheduler, row state.TaskRuntime, res VerifyResult) bool {
	stop := len(res.NeedsPerson) > 0
	if !stop && !res.E2EFailed {
		return false
	}
	extra := map[string]any{
		"attempt": p.conflictAttempts[row.ID] + 1, "reason": truncateReason(res.Failure),
		"sent_back": !stop && p.conflictAttempts[row.ID] < p.ConflictRetries,
	}
	e2eExtra(extra, res)
	p.emit(ctx, s, EventVerifyFailed, row, extra)
	if !stop {
		return false
	}
	reason := s.needsPersonReason(row.ID, res.NeedsPerson, res.NotRun)
	p.dropWorktree(ctx, s, row.ID)
	p.block(ctx, s, row, reason, false)
	return true
}

const maxFailedTests = contract.MaxFailedTests

// fillE2EMark tells a verify about the task's mark: where the E2E last failed,
// and every test that failed since the last good pass, by suite.
func (s *Scheduler) fillE2EMark(req *VerifyRequest, id string) {
	req.E2EMarked, req.E2EFailedHead, _ = s.e2eMark(id)
	events, ok := s.Backend.(eventReader)
	if !ok || !req.E2EMarked {
		return
	}
	// A read that fails has already marked the task.
	all, _ := events.TaskEvents(context.Background(), id)
	for i := range all {
		e := all[i]
		if e.EventType == EventVerifyPassed && e.Extra["e2e_ran"] == true {
			req.E2EFailedSmoke, req.E2EFailedFull = nil, nil
			continue
		}
		list := &req.E2EFailedSmoke
		if e.Extra["suite"] == contract.SuiteFull {
			list = &req.E2EFailedFull
		}
		for _, name := range names(e.Extra["e2e_failed_tests"]) {
			if len(*list) < maxFailedTests && !slices.Contains(*list, name) {
				*list = append(*list, name)
			}
		}
	}
}

// names reads a list of an event's extra, as written or as the database
// returns it.
func names(v any) []string {
	switch l := v.(type) {
	case []string:
		return l
	case []any:
		out := make([]string, 0, len(l))
		for _, x := range l {
			if s, ok := x.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

// e2eExtra adds what a verify found about its E2E to its event.
func e2eExtra(extra map[string]any, res VerifyResult) {
	if res.E2EFailed {
		extra["e2e_failed"], extra["head_sha"] = true, res.HeadSHA
		if len(res.E2EFailedTests) > 0 {
			extra["e2e_failed_tests"], extra["suite"] = res.E2EFailedTests, ""
			if res.E2E != nil {
				extra["suite"] = res.E2E.Suite
			}
		}
	}
	if len(res.NeedsPerson) > 0 {
		extra["needs_person"] = res.NeedsPerson
	}
}
