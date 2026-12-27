package verify_test

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/judge"
	"github.com/Guria-Studio/orch/internal/verify"
)

// The keys providers print in their documentation are nobody's, and only those
// exact words are let through.
func TestJudgeLetsPublishedExampleKeysThroughAndNamesWhatElseHeldOne(t *testing.T) {
	for text, held := range map[string]bool{
		"it reads AKIAIOSFODNN7EXAMPLE":                           false,
		"(AKIAIOSFODNN7EXAMPLE)":                                  false,
		"key=ASIAIOSFODNN7EXAMPLE.":                               false,
		"it reads AKIAIOSFODNN7EXAMPLF":                           true,
		"it reads AKIA" + strings.Repeat("Q", 16):                 true,
		"AKIAIOSFODNN7EXAMPLE and AKIA" + strings.Repeat("Q", 16): true,
	} {
		s := newJudge(t, judgeAnswering{p: 0.9})
		req := judged(branchWithWork(t))
		req.Description = "Done when: " + text
		v := verify.Verifier{Base: "main", Judge: judging(s.setup())}
		o := v.Verify(context.Background(), req).Opinion
		switch {
		case !held && (o.Unavailable != "" || len(s.sent()) == 0):
			t.Errorf("%s: %q, %v", text, o.Unavailable, o.SecretIn)
		case held && (o.Unavailable != string(judge.HoldsSecret) || !slices.Equal(o.SecretIn, []string{"description"}) || len(s.sent()) != 0):
			t.Errorf("%s: %q, %v", text, o.Unavailable, o.SecretIn)
		}
	}
}
