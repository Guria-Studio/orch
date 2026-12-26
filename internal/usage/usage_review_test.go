package usage

import (
	"testing"

	"github.com/Guria-Studio/orch/internal/state"
)

// A review's spend is filed under the task and attempt it reviewed, not as a
// task of its own.
func TestBuildFilesAReviewUnderItsTask(t *testing.T) {
	u := Build([]state.Spend{
		{TaskID: "T1", Attempt: 1, TokensIn: 10},
		{TaskID: state.ReviewSpendID("T1", 2), Attempt: 1, TokensIn: 5},
	})
	if len(u.ByTask) != 1 || u.ByTask[0].TaskID != "T1" || u.ByTask[0].Total() != 15 {
		t.Fatalf("by task = %+v", u.ByTask)
	}
	if a := u.ByTask[0].Attempts; len(a) != 2 || a[1].Attempt != 2 || u.RetryTokens != 5 {
		t.Errorf("attempts = %+v, retry tokens %d", a, u.RetryTokens)
	}
}
