package judge

import (
	"context"
	"encoding/json"
	"testing"
)

// A cost no request can have is not a cost, and tokens are capped: both are
// summed and written into records that must serialise.
func TestAskBoundsWhatTheAnswerSaysItCost(t *testing.T) {
	for _, cost := range []string{"1e308", "1000000", "10.01"} {
		s := serve(t, 200, `{"answers":{},"usage":{"input_tokens":9000000000000000000,"cost":`+cost+`}}`)
		got, _ := Ask(context.Background(), Destination{URL: s.URL}, State{}, asked)
		if got.CostReported || got.CostUSD != 0 {
			t.Errorf("%s: cost %v, reported %v", cost, got.CostUSD, got.CostReported)
		}
		if got.InputTokens != MaxTokens {
			t.Errorf("%s: tokens %d", cost, got.InputTokens)
		}
		if _, err := json.Marshal(got); err != nil {
			t.Error(err)
		}
	}
}
