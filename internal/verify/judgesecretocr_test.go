package verify

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/contract"
	"github.com/Guria-Studio/orch/internal/judge"
)

// Open Code Review's titles are cut before the judge sees them: the finding is
// checked as it was written.
func TestJudgeIsNotAskedAboutAFindingCutThroughASecret(t *testing.T) {
	var asked atomic.Int32
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		asked.Add(1)
		body, _ := io.ReadAll(r.Body)
		if strings.Contains(string(body), "ghp_") {
			t.Errorf("part of the token was sent: %s", body)
		}
		_, _ = io.WriteString(w, `{"answers":{}}`)
	}))
	defer s.Close()
	defer judge.AllowTestServer(s.URL)()

	content := strings.Repeat("a ", 50) + "ghp_" + strings.Repeat("A1b2", 9)
	out, _ := json.Marshal(map[string]any{"status": "ok", "comments": []any{
		map[string]any{"path": "a.go", "content": content, "severity": "high"},
	}})
	setup := JudgeSetup{Destination: "own", Model: "m", Access: judge.Access{URL: s.URL}, Approved: true, Tokens: 7000, MaxRequests: 4, Timeout: 20 * time.Second}
	v := Verifier{Judge: func(context.Context) *JudgeSetup { return &setup }}
	ctx, cancel := context.WithCancel(context.Background())
	j := &judging{setup: setup, req: contract.VerifyRequest{TaskID: "T-1"}, start: time.Now(), ctx: ctx, cancel: cancel, done: make(chan judged, 1)}
	j.done <- judged{sent: 1, in: judgeInput{Title: "t", Tokens: 7000, MaxRequests: 4, Files: []judgeFile{{Name: "a.go", Diff: "diff --git a/a.go b/a.go\n+x\n"}}}}
	v.finish(ctx, j, false, readOCRReport(out, 0).Findings)
	if n := asked.Load(); n != 0 {
		t.Errorf("%d requests about the finding", n)
	}
}
