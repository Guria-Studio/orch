package usage

import (
	"testing"

	"github.com/Guria-Studio/orch/internal/state"
)

// A judge's cost is its task's, at the attempt it judged.
func TestAJudgesSpendIsNoTaskOfItsOwn(t *testing.T) {
	u := Build([]state.Spend{
		{TaskID: "T1", Attempt: 1, Backend: "claude", TokensIn: 10},
		{TaskID: state.JudgeSpendID("T1", 1), Attempt: 1, Backend: "judge", TokensIn: 5},
	})
	if len(u.ByTask) != 1 || len(u.ByTask[0].Attempts) != 1 || u.ByTask[0].Total() != 15 {
		t.Errorf("%+v", u.ByTask)
	}
}
