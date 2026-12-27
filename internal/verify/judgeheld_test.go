package verify

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/contract"
	"github.com/Guria-Studio/orch/internal/judge"
)

// A finding that holds a secret is shown as not asked; the others are asked.
func TestAFindingWithASecretIsSaidAndTheOthersAreAsked(t *testing.T) {
	var bodies []string
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		bodies = append(bodies, string(body))
		_, _ = io.WriteString(w, `{"answers":{"f2":{"type":"noul","noul":0.9}}}`)
	}))
	defer s.Close()
	defer judge.AllowTestServer(s.URL)()

	setup := JudgeSetup{Destination: "own", Model: "m", Access: judge.Access{URL: s.URL}, Approved: true, Tokens: 7000, MaxRequests: 4, Timeout: 20 * time.Second}
	v := Verifier{Judge: func(context.Context) *JudgeSetup { return &setup }}
	ctx, cancel := context.WithCancel(context.Background())
	j := &judging{setup: setup, req: contract.VerifyRequest{TaskID: "T-1"}, start: time.Now(), ctx: ctx, cancel: cancel, done: make(chan judged, 1)}
	j.done <- judged{sent: 1, in: judgeInput{Title: "t", Tokens: 7000, MaxRequests: 4, Files: []judgeFile{{Name: "a.go", Diff: "diff --git a/a.go b/a.go\n+x\n"}}}}
	o := v.finish(ctx, j, false, []contract.VerifyFinding{
		{Severity: "blocking", File: "a.go", Title: "the token ghp_" + strings.Repeat("A1b2", 9) + " is committed"},
		{Severity: "blocking", File: "a.go", Title: "rows are lost"},
	})
	if len(bodies) != 1 || !strings.Contains(bodies[0], "rows are lost") || strings.Contains(bodies[0], "ghp_") {
		t.Fatalf("sent %v", bodies)
	}
	got := map[string]contract.JudgeAnswer{}
	for _, a := range o.Answers {
		got[a.ID] = a
	}
	if a := got["f1"]; !a.Held || a.Answer != judge.NotSeen || strings.Contains(a.Text, "ghp_") || a.Text == "" {
		t.Errorf("the held finding: %+v", a)
	}
	if a := got["f2"]; a.Held || a.Answer != judge.Yes {
		t.Errorf("the other: %+v", a)
	}
}
