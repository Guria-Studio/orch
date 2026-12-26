package verify

// A pass ends a failing E2E test's mark only when its report shows that test
// as passed (F30): test.only in a new test, or a test that left the suite,
// passes without it.

import (
	"context"
	"log/slog"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/Guria-Studio/orch/internal/contract"
)

// testName is a test as the report tells it apart: its file in the repository,
// its titles and its project.
func (r *E2EReport) testName(t E2ETest) string {
	name := path.Join(r.root, t.File) + " › " + t.Title
	if t.Project != "" {
		name += " [" + t.Project + "]"
	}
	return name
}

// failedTests are the names of the report's failing tests, as many as are kept.
func (r *E2EReport) failedTests() []string {
	var names []string
	for _, t := range r.Tests {
		if t.Status == "failed" && len(names) < contract.MaxFailedTests {
			names = append(names, r.testName(t))
		}
	}
	return names
}

// checkFailedRan looks, on a passing run of a marked task, for each test that
// had failed; rep is nil when the report could not be read. One not shown as
// passed stops for a person, unless the base changed its file since. One that
// failed in the full suite and is missing from a smoke run only keeps the mark.
func (v Verifier) checkFailedRan(ctx context.Context, req contract.VerifyRequest, suite string, rep *E2EReport, res *contract.VerifyResult) {
	if len(req.E2EFailedSmoke) >= contract.MaxFailedTests || len(req.E2EFailedFull) >= contract.MaxFailedTests {
		slog.Warn("verify: more E2E tests failed than are recorded; only the recorded ones are looked for",
			"task", req.TaskID, "recorded", contract.MaxFailedTests)
	}
	passed := map[string]bool{}
	if rep != nil {
		for _, t := range rep.Tests {
			if t.Status == "passed" || t.Status == "flaky" {
				passed[rep.testName(t)] = true
			}
		}
	}
	var missing []string
	for _, name := range req.E2EFailedSmoke {
		if !passed[name] {
			missing = append(missing, name)
		}
	}
	for _, name := range req.E2EFailedFull {
		switch {
		case passed[name]:
		case suite == contract.SuiteFull:
			missing = append(missing, name)
		default:
			res.E2ERan = false
		}
	}
	changed := v.changedByBase(ctx, req.Dir, req.E2EFailedHead)
	var files []string
	missing = slices.DeleteFunc(missing, func(name string) bool {
		file, _, _ := strings.Cut(name, " › ")
		if changed(file) {
			return true
		}
		files = append(files, file)
		return false
	})
	// A person who approved the change to a test's file has said it need not
	// run as it did, as long as the report shows what ran.
	if len(missing) > 0 && rep != nil && len(req.E2EApproved) > 0 {
		if head, err := tree(ctx, req.Dir, "HEAD"); err == nil {
			excused := func(file string) bool { return approvedAs(req.E2EApproved, file, head[file]) }
			missing = slices.DeleteFunc(missing, func(name string) bool {
				file, _, _ := strings.Cut(name, " › ")
				return excused(file)
			})
			files = slices.DeleteFunc(files, excused)
		}
	}
	if len(missing) == 0 {
		return
	}
	slices.Sort(files)
	res.E2ERan, res.NotRun, res.NeedsPerson = false, missing, slices.Compact(files)
	why := "E2E tests that had failed did not run, so a person has to look"
	if rep == nil {
		why = "the E2E report could not be read, so nothing shows that the tests that had failed ran"
	}
	res.Failure = why + ":\n\n- " + strings.Join(missing, "\n- ") + "\n"
}

// changedByBase says whether what the branch took from the base changed a file
// since the failure at failedHead: the base removed it, renamed or rewrote it.
func (v Verifier) changedByBase(ctx context.Context, dir, failedHead string) func(string) bool {
	never := func(string) bool { return false }
	if failedHead == "" {
		return never
	}
	var trees [2]map[string]string
	for i, rev := range []string{failedHead, "HEAD"} {
		fork, err := run(ctx, dir, nil, "git merge-base "+shellQuote(rev)+" "+shellQuote(v.baseRef(ctx, dir)), time.Minute)
		if err != nil {
			return never
		}
		if trees[i], err = tree(ctx, dir, strings.TrimSpace(fork)); err != nil {
			return never
		}
	}
	return func(file string) bool { return trees[0][file] != trees[1][file] }
}
