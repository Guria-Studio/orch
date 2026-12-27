package verify

import "testing"

func planBytes(p judgePlan) (n int) {
	for _, r := range p.Requests {
		n += len(r.State.Task) + len(r.State.Diff)
		for _, q := range r.Questions {
			n += sizeOf(q)
		}
	}
	return n
}

// Lowering a limit never sends more, added up, than the limit it lowers.
func TestLoweringALimitNeverSendsMore(t *testing.T) {
	criteria := []string{"alpha loads", "bravo saves", "charlie prints", "delta stops"}
	var files []judgeFile
	for _, name := range []string{"alpha", "bravo", "charlie", "delta"} {
		files = append(files, part(name+".go", name, 16_000), part(name+"_test.go", name, 2_000))
	}
	for _, c := range []struct{ tokens, requests int }{{20_000, 4}, {10_000, 4}, {2_000, 4}, {1_000, 4}, {30_000, 2}, {20_000, 16}, {5_000, 1}} {
		high := input(30_000, criteria, files...)
		low := high
		low.Tokens, low.MaxRequests, low.CeilTokens, low.CeilRequests = c.tokens, c.requests, 30_000, 4
		most, got := planBytes(planJudge(high)), planBytes(planJudge(low))
		if got > most {
			t.Errorf("%d tokens, %d requests: %d bytes, over %d", c.tokens, c.requests, got, most)
		}
		findings := []string{"alpha.go: rows are lost"}
		most, got = planBytes(planFindings(high, findings)), planBytes(planFindings(low, findings))
		if got > most {
			t.Errorf("findings at %d tokens: %d bytes, over %d", c.tokens, got, most)
		}
		checkRoom(t, planJudge(low), c.tokens)
	}
}

func TestJudgeTokensAreCappedPerAnswerNotPerAttempt(t *testing.T) {
	var sum tally
	for range 2 {
		sum.add(tally{tokens: 800_000, cost: 8})
	}
	if sum.tokens != 1_600_000 || sum.cost != 16 {
		t.Errorf("%d tokens, %v", sum.tokens, sum.cost)
	}
}
