package verify

import (
	"context"
	"testing"
)

// Ranking a huge diff stops when the judge's time is up: nothing is planned,
// for the change or for the findings.
func TestPlanStopsWhenTheJudgesTimeIsUp(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	in := judgeInput{Title: "t", Tokens: 7000, MaxRequests: 4, Criteria: []string{"the store loads rows"}, ctx: ctx,
		Files: []judgeFile{{Name: "a.go", Diff: "diff --git a/a.go b/a.go\n+rows\n"}}}
	if p := planJudge(in); len(p.Requests) != 0 {
		t.Errorf("%d requests about the change", len(p.Requests))
	}
	if p := planFindings(in, []string{"a.go: rows are lost"}); len(p.Requests) != 0 {
		t.Errorf("%d requests about the findings", len(p.Requests))
	}
}
