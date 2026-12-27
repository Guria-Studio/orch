package verify

import (
	"math"
	"testing"

	"github.com/Guria-Studio/orch/internal/judge"
)

func TestJudgeTallyStaysInBounds(t *testing.T) {
	var sum tally
	for range 20 {
		sum.add(tally{cost: math.MaxFloat64, tokens: math.MaxInt, priced: true})
	}
	if sum.cost != judge.MaxMaxRequests*judge.MaxCostUSD || sum.tokens != judge.MaxMaxRequests*judge.MaxTokens {
		t.Errorf("cost %v, tokens %d", sum.cost, sum.tokens)
	}
}
