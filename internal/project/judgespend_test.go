package project

import (
	"testing"

	"github.com/Guria-Studio/orch/internal/state"
)

func TestAJudgesSpendIsItsTasks(t *testing.T) {
	if got := SpendTask(state.JudgeSpendID("T1", 2)); got != "T1" {
		t.Errorf("SpendTask = %q", got)
	}
}
