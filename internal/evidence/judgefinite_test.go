package evidence

import (
	"math"
	"testing"

	"github.com/Guria-Studio/orch/internal/contract"
)

func TestManifestSurvivesAnOpinionThatCannotBeSerialised(t *testing.T) {
	dir := t.TempDir()
	m := Build(dir, Attempt{TaskID: "T1"}, contract.VerifyResult{Opinion: &contract.JudgeOpinion{CostUSD: math.Inf(1)}})
	if err := Promote(dir, m); err != nil {
		t.Fatal(err)
	}
	got, err := Read(dir, "T1")
	if err != nil || got == nil || got.Judge != nil {
		t.Fatalf("%+v, %v", got, err)
	}
}
