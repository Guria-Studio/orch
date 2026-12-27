package state

import (
	"fmt"
	"strconv"
	"strings"
)

// A dispatch outside the task loop (engine.OneShot) writes its spend row
// under a synthetic task id: its cost counts in every total, but it is not a
// task, nor a task's attempt. Both writers take their id from here, and
// IsSyntheticSpend is the one rule that tells such a row from a task's.
const (
	summarySpendPrefix = "summary-" // `orch report summary --ai` (#461)
	reviewSpendInfix   = "-verify-" // the local verify's review (#470)
	judgeSpendInfix    = "-judge-"  // the judge's opinion (ARCH 009)
)

// SummarySpendID names the spend of the AI summary of run runID.
func SummarySpendID(runID string) string { return summarySpendPrefix + runID }

// ReviewSpendID names the spend of the local verify's review of a task's
// attempt. Under ORCH_FAKE_PROVIDER it is also the reviewer's canned
// response name.
func ReviewSpendID(taskID string, attempt int) string {
	return fmt.Sprintf("%s%s%d", taskID, reviewSpendInfix, attempt)
}

// JudgeSpendID names the spend of the judge's opinion of a task's attempt.
func JudgeSpendID(taskID string, attempt int) string {
	return fmt.Sprintf("%s%s%d", taskID, judgeSpendInfix, attempt)
}

// ReviewedTask is the task and attempt a review's spend row names; false for
// any other task id.
func ReviewedTask(spendID string) (task string, attempt int, ok bool) {
	return ofAttempt(spendID, reviewSpendInfix)
}

// PartOf is the task and attempt a review's or a judge's row is part of.
func PartOf(spendID string) (task string, attempt int, ok bool) {
	if task, attempt, ok = ReviewedTask(spendID); ok {
		return task, attempt, ok
	}
	return ofAttempt(spendID, judgeSpendInfix)
}

func ofAttempt(spendID, infix string) (task string, attempt int, ok bool) {
	i := strings.LastIndex(spendID, infix)
	if i <= 0 {
		return "", 0, false
	}
	attempt, err := strconv.Atoi(spendID[i+len(infix):])
	if err != nil {
		return "", 0, false
	}
	return spendID[:i], attempt, true
}

// IsSyntheticSpend reports whether a spend row's task id is one of the above.
func IsSyntheticSpend(taskID string) bool {
	_, _, part := PartOf(taskID)
	return part || strings.HasPrefix(taskID, summarySpendPrefix)
}
