package state

import "testing"

func TestIsSyntheticSpend(t *testing.T) {
	for id, want := range map[string]bool{
		SummarySpendID("run-1"):   true,
		ReviewSpendID("F0.T1", 2): true,
		"F0.T1":                   false,
		"T-verify-cache":          false,
		"-verify-1":               false,
	} {
		if got := IsSyntheticSpend(id); got != want {
			t.Errorf("IsSyntheticSpend(%q) = %v, want %v", id, got, want)
		}
	}
}

func TestJudgeSpendIsSynthetic(t *testing.T) {
	id := JudgeSpendID("F0.T1", 2)
	if !IsSyntheticSpend(id) {
		t.Error("a judge's row is a task")
	}
	if task, attempt, ok := PartOf(id); !ok || task != "F0.T1" || attempt != 2 {
		t.Errorf("PartOf = %q %d %v", task, attempt, ok)
	}
	if task, _, ok := PartOf(ReviewSpendID("F0.T1", 2)); !ok || task != "F0.T1" {
		t.Error("a review's row is no longer its task's")
	}
	// It is not a review: the verify events list those.
	if _, _, ok := ReviewedTask(id); ok {
		t.Error("a judge's row counts as a review")
	}
	if _, _, ok := PartOf("F0.T1"); ok {
		t.Error("a task's own row is part of another")
	}
}
