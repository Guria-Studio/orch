package verify_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The suite of the moment (verify.e2e_smoke): which commands run for the
// closing flags the engine fills, and whether the app is started for them.
func TestVerifyRunsTheSuiteOfTheMoment(t *testing.T) {
	const report = `echo '{"stats":{"expected":1,"unexpected":0,"flaky":0,"skipped":0},"suites":[]}' > r.json`
	full, smoke := []string{"touch full", report}, []string{"touch smoke", report}
	for _, c := range []struct {
		name       string
		e2e, smoke []string
		pkg, phase bool
		ran, suite string // the mark left, and the suite recorded
	}{
		{"without e2e_smoke, an ordinary task", full, nil, false, false, "full", ""},
		{"without e2e_smoke, whatever it closes", full, nil, true, true, "full", ""},
		{"an ordinary task", full, smoke, false, false, "", ""},
		{"a package closer", full, smoke, true, false, "smoke", "smoke"},
		{"a phase closer", full, smoke, false, true, "full", "full"},
		{"a closer of both", full, smoke, true, true, "full", "full"},
		{"a phase closer with no e2e", nil, smoke, false, true, "smoke", "smoke"},
		{"a package closer with no e2e", nil, smoke, true, false, "smoke", "smoke"},
	} {
		t.Run(c.name, func(t *testing.T) {
			v, req, _ := appFixture(t, 200)
			v.Cfg.E2E, v.Cfg.E2ESmoke, v.Cfg.E2EReport = c.e2e, c.smoke, "r.json"
			req.ClosesPackage, req.ClosesPhase = c.pkg, c.phase
			req.ArtifactsDir = t.TempDir()

			res := v.Verify(context.Background(), req)

			if res.Failure != "" {
				t.Fatalf("Verify = %q, want a pass", res.Failure)
			}
			there := func(mark string) bool {
				_, err := os.Stat(filepath.Join(req.Dir, mark))
				return err == nil
			}
			for _, mark := range []string{"full", "smoke"} {
				if got := there(mark); got != (mark == c.ran) {
					t.Errorf("%s ran = %v, want %v", mark, got, mark == c.ran)
				}
			}
			if got := there("started"); got != (c.ran != "") {
				t.Errorf("app started = %v, want %v", got, c.ran != "")
			}
			suite := ""
			if res.E2E != nil {
				suite = res.E2E.Suite
			}
			if suite != c.suite || (res.E2E != nil) != (c.ran != "") {
				t.Errorf("e2e summary = %+v, want suite %q", res.E2E, c.suite)
			}
		})
	}
}

func TestVerifySendsBackAFailingSmoke(t *testing.T) {
	v, req, _ := appFixture(t, 200)
	v.Cfg.E2ESmoke = []string{"echo 'smoke: login is broken'; exit 1"}
	req.ClosesPackage = true

	got := v.Verify(context.Background(), req).Failure
	if !strings.Contains(got, "against the running app") || !strings.Contains(got, "login is broken") {
		t.Errorf("Verify = %q, want the smoke failure", got)
	}
}
