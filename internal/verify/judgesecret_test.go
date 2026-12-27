package verify_test

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/judge"
	"github.com/Guria-Studio/orch/internal/verify"
)

// A token across the place where a text is cut is no longer a token once cut:
// every text is checked as it was written, so its first characters never go.
func TestJudgeChecksEveryTextBeforeItIsCut(t *testing.T) {
	token := "ghp_" + strings.Repeat("A1b2", 9)
	// The cut at 400 bytes falls inside the token.
	long := strings.Repeat("a ", 190) + token
	spec := func(body string) func(*testing.T, string, *string, *string, *string) {
		return func(t *testing.T, dir string, _, _, ref *string) {
			gitIn(t, dir, "checkout", "-q", "main")
			write(t, filepath.Join(dir, "specs", "s.md"), "### F1.1.T1 — The store\n\n"+body+"\n")
			gitIn(t, dir, "add", "-A")
			gitIn(t, dir, "commit", "-q", "-m", "spec")
			gitIn(t, dir, "checkout", "-q", "orch/T-1")
			gitIn(t, dir, "merge", "-q", "-m", "m", "main")
			*ref = "specs/s.md#F1.1.T1"
		}
	}
	commit := func(t *testing.T, dir, name, body string) {
		write(t, filepath.Join(dir, name), body)
		gitIn(t, dir, "add", "-A")
		gitIn(t, dir, "commit", "-q", "-m", "more")
	}
	for name, set := range map[string]func(t *testing.T, dir string, title, description, ref *string){
		"title": func(_ *testing.T, _ string, title, _, _ *string) { *title = long },
		"description": func(_ *testing.T, _ string, _, description, _ *string) {
			*description = "Done when: " + long
		},
		"spec section":          spec("About it: " + long),
		"criterion of the spec": spec("Done when:\n\n- " + long),
		"file name": func(t *testing.T, dir string, _, _, _ *string) {
			commit(t, dir, strings.Repeat("d/", 190)+token+".go", "package d\n")
		},
		"diff": func(t *testing.T, dir string, _, _, _ *string) {
			commit(t, dir, "big.go", strings.Repeat("// filler\n", 5000)+"// "+token+"\n")
		},
	} {
		s := newJudge(t, judgeAnswering{p: 0.9})
		dir := branchWithWork(t)
		req := judged(dir)
		set(t, dir, &req.Title, &req.Description, &req.SpecRef)
		v := verify.Verifier{Base: "main", Judge: judging(s.setup())}
		res := v.Verify(context.Background(), req)
		if res.Opinion == nil || res.Opinion.Unavailable != string(judge.HoldsSecret) || len(s.sent()) != 0 {
			t.Errorf("%s: %+v, %d requests", name, res.Opinion, len(s.sent()))
		}
	}
}
