package verify_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/engine"
	"github.com/Guria-Studio/orch/internal/verify"
)

// The captured report's two tests, as orch names them: "shows the cart" passed
// and "pays with a card" failed.
const (
	paysTest = "tests/shop.spec.ts › checkout › pays with a card"
	cartTest = "tests/shop.spec.ts › checkout › shows the cart"
)

// passedCard is the captured report with the failed test given status.
func passedCard(status string) func(string) string {
	return func(report string) string {
		return strings.Replace(report, `"status": "unexpected"`, `"status": "`+status+`"`, 1)
	}
}

// run verifies a marked task whose E2E writes the captured report, changed by
// edit, and exits 0.
func (r guardRepo) run(edit func(string) string, change ...func(*verify.Verifier, *engine.VerifyRequest)) engine.VerifyResult {
	r.t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", "playwright", "1.64.1", "report.json"))
	if err != nil {
		r.t.Fatal(err)
	}
	captured := filepath.Join(r.t.TempDir(), "captured.json")
	write(r.t, captured, edit(strings.ReplaceAll(string(raw), "/capture", r.dir)))
	v := verify.Verifier{Base: "main", Cfg: config.Verify{
		TimeoutS: 30, E2ESmoke: []string{"cp " + captured + " r.json"}, E2EReport: "r.json",
	}}
	req := engine.VerifyRequest{TaskID: "T-1", Dir: r.dir, Env: os.Environ(), ClosesPackage: true,
		ArtifactsDir: r.t.TempDir(), E2EMarked: true, E2EFailedHead: r.git("rev-parse", "HEAD"),
		E2EFailedSmoke: []string{paysTest}}
	for _, c := range change {
		c(&v, &req)
	}
	return v.Verify(context.Background(), req)
}

func same(report string) string { return report }

// TestAPassThatDidNotRunTheFailedTestNeedsAPerson: a pass ends the mark only
// when its report shows each test that failed as passed.
func TestAPassThatDidNotRunTheFailedTestNeedsAPerson(t *testing.T) {
	// What test.only leaves: the report has the other test alone.
	onlyTheCart := func(report string) string {
		return strings.Replace(report, `"title": "pays with a card"`, `"title": "a trivial test"`, 1)
	}
	for _, c := range []struct {
		name string
		edit func(string) string
		ok   bool
	}{
		{"passed", passedCard("expected"), true},
		{"passed on a retry", passedCard("flaky"), true},
		{"skipped", passedCard("skipped"), false},
		{"still failing", same, false},
		{"not there", func(s string) string { return onlyTheCart(passedCard("expected")(s)) }, false},
		{"another project's", func(s string) string {
			return strings.ReplaceAll(passedCard("expected")(s), `"projectName": ""`, `"projectName": "webkit"`)
		}, false},
		{"a report cut short", func(s string) string { return s[:len(s)/2] }, false},
		{"no report", func(string) string { return "" }, false},
	} {
		t.Run(c.name, func(t *testing.T) {
			res := newGuardRepo(t).run(c.edit)
			if c.ok {
				if res.Failure != "" || !res.E2ERan || len(res.NeedsPerson) > 0 {
					t.Errorf("Verify = %q, ran %v", res.Failure, res.E2ERan)
				}
				return
			}
			if res.E2ERan || !slices.Equal(res.NeedsPerson, []string{"tests/shop.spec.ts"}) ||
				!slices.Equal(res.NotRun, []string{paysTest}) || !strings.Contains(res.Failure, "pays with a card") {
				t.Errorf("Verify = %q, ran %v, needs %v, not run %v", res.Failure, res.E2ERan, res.NeedsPerson, res.NotRun)
			}
		})
	}
}

func TestAMissingTestThatIsHonestDoesNotStop(t *testing.T) {
	gone := "tests/shop.spec.ts › checkout › removed since"

	// It failed in the full suite, and this pass is the smoke: it cannot show
	// it, so the mark stays and nothing stops.
	res := newGuardRepo(t).run(passedCard("expected"), func(_ *verify.Verifier, q *engine.VerifyRequest) {
		q.E2EFailedSmoke, q.E2EFailedFull = nil, []string{gone}
	})
	if res.Failure != "" || res.E2ERan {
		t.Errorf("full then smoke: Verify = %q, ran %v; want a pass that keeps the mark", res.Failure, res.E2ERan)
	}
	// The smoke showing every one of them ends it.
	res = newGuardRepo(t).run(passedCard("expected"), func(_ *verify.Verifier, q *engine.VerifyRequest) {
		q.E2EFailedSmoke, q.E2EFailedFull = nil, []string{cartTest}
	})
	if res.Failure != "" || !res.E2ERan {
		t.Errorf("shown anyway: Verify = %q, ran %v", res.Failure, res.E2ERan)
	}

	// The base changed the test's file and the branch merged it.
	r := newGuardRepo(t)
	failed := r.commit("the work whose E2E failed")
	r.onMain(func() { r.write("tests/shop.spec.ts", "test('renamed', () => {})\n") })
	r.git("merge", "-q", "--no-ff", "-m", "merge main", "main")
	res = r.run(passedCard("expected"), func(_ *verify.Verifier, q *engine.VerifyRequest) {
		q.E2EFailedHead, q.E2EFailedSmoke = failed, []string{gone}
	})
	if res.Failure != "" || !res.E2ERan {
		t.Errorf("changed by the base: Verify = %q, ran %v", res.Failure, res.E2ERan)
	}

	// Without a report orch cannot know, and nothing changes.
	res = newGuardRepo(t).run(passedCard("expected"), func(v *verify.Verifier, _ *engine.VerifyRequest) {
		v.Cfg.E2EReport = ""
	})
	if res.Failure != "" || !res.E2ERan {
		t.Errorf("without a report: Verify = %q, ran %v", res.Failure, res.E2ERan)
	}
}

func TestAFailedRunNamesItsFailedTests(t *testing.T) {
	res := newGuardRepo(t).run(same, func(v *verify.Verifier, _ *engine.VerifyRequest) {
		v.Cfg.E2ESmoke[0] += "; exit 1"
	})
	if !res.E2EFailed || !slices.Equal(res.E2EFailedTests, []string{paysTest}) {
		t.Errorf("failed = %v, tests = %q", res.E2EFailed, res.E2EFailedTests)
	}
}
