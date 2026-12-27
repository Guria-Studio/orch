package evidence

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/contract"
)

func TestBuildKeepsTheJudgesOpinion(t *testing.T) {
	m := Build(t.TempDir(), Attempt{TaskID: "T1"}, contract.VerifyResult{Opinion: &contract.JudgeOpinion{Provider: "own", Model: "kev-latest", Unavailable: "timed out"}})
	b, err := json.Marshal(m)
	if err != nil || !strings.Contains(string(b), `"judge":{"provider":"own","model":"kev-latest","unavailable":"timed out"`) {
		t.Errorf("%s %v", b, err)
	}
	if b, _ := json.Marshal(Build(t.TempDir(), Attempt{TaskID: "T1"}, contract.VerifyResult{})); strings.Contains(string(b), `"judge"`) {
		t.Errorf("off: %s", b)
	}
}
