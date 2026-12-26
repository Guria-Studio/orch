package verify

// The guard of a failing E2E test (F30): once one has failed, the repair does
// not get to change the tests, or the Playwright config, without a person.

import (
	"context"
	"fmt"
	"path"
	"slices"
	"strings"
	"time"

	"github.com/Guria-Studio/orch/internal/contract"
	"github.com/Guria-Studio/orch/internal/guard"
)

// changedTests are the files of dir's HEAD that only a person can let through:
// an E2E test (verify.e2e_tests) of the base, or any playwright.config.*, that
// differs from where the branch left the base. One left as it was at
// failedHead, a commit HEAD descends from, is not the repair's doing. So a
// base that moved or was merged is no edit, and the task's own test is free.
func (v Verifier) changedTests(ctx context.Context, dir, failedHead string, approved map[string]string) ([]string, error) {
	fork, err := run(ctx, dir, nil, "git merge-base HEAD "+shellQuote(v.baseRef(ctx, dir)), time.Minute)
	if err != nil {
		return nil, fmt.Errorf("finding where the branch left the base: %w: %s", err, tail(fork))
	}
	base, err := tree(ctx, dir, strings.TrimSpace(fork))
	if err != nil {
		return nil, err
	}
	head, err := tree(ctx, dir, "HEAD")
	if err != nil {
		return nil, err
	}
	// Nil when HEAD does not descend from the failure: nothing is excused.
	var failed map[string]string
	if failedHead != "" {
		if _, err := run(ctx, dir, nil, "git merge-base --is-ancestor "+shellQuote(failedHead)+" HEAD", time.Minute); err == nil {
			if failed, err = tree(ctx, dir, failedHead); err != nil {
				return nil, err
			}
		}
	}
	isTest := func(file string) bool {
		return slices.ContainsFunc(v.Cfg.E2ETests, func(p string) bool { return guard.MatchPath(p, file) })
	}
	isConfig := func(file string) bool {
		ok, _ := path.Match("playwright.config.*", path.Base(file))
		return ok
	}
	var hits []string
	check := func(file string) {
		switch {
		case base[file] == head[file]:
		case !isConfig(file) && (base[file] == "" || !isTest(file)):
		case failed != nil && failed[file] == head[file]:
		case approvedAs(approved, file, head[file]):
		default:
			hits = append(hits, file)
		}
	}
	for file := range base {
		check(file)
	}
	for file := range head {
		if base[file] == "" {
			check(file)
		}
	}
	slices.Sort(hits)
	return hits, nil
}

// approvedAs says whether file is, in entry of its tree, the content a person
// let through; "" in approved is its removal.
func approvedAs(approved map[string]string, file, entry string) bool {
	blob, ok := approved[file]
	fields := strings.Fields(entry)
	if blob == "" {
		return ok && len(fields) == 0
	}
	return len(fields) == 3 && fields[2] == blob
}

// tree is every file of a commit: its path, and its mode and blob.
func tree(ctx context.Context, dir, rev string) (map[string]string, error) {
	out, err := run(ctx, dir, nil, "git ls-tree -r -z --full-tree "+shellQuote(rev), time.Minute)
	if err != nil {
		return nil, fmt.Errorf("listing the files of %s: %w: %s", rev, err, tail(out))
	}
	files := map[string]string{}
	for _, entry := range strings.Split(out, "\x00") {
		if what, file, ok := strings.Cut(entry, "\t"); ok {
			files[file] = what
		}
	}
	return files, nil
}

// guardTests is the verdict on a marked task before any command runs; ok is
// false when there is none and the verify goes on.
func (v Verifier) guardTests(ctx context.Context, req contract.VerifyRequest) (res contract.VerifyResult, stop bool) {
	if !req.E2EMarked || !v.Cfg.E2EByMoment() {
		return res, false
	}
	files, err := v.changedTests(ctx, req.Dir, req.E2EFailedHead, req.E2EApproved)
	if err != nil {
		res.Failure = fmt.Sprintf("orch could not check whether the E2E tests changed since one failed: %v\n", err)
		return res, true
	}
	if len(files) == 0 {
		return res, false
	}
	res.NeedsPerson = files
	res.Failure = "E2E test files were changed after an E2E test failed, so a person has to look: " + strings.Join(files, ", ") + "\n"
	return res, true
}
