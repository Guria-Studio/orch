package doctor

import (
	"slices"
	"strings"

	"github.com/Guria-Studio/orch/internal/ci"
	"github.com/Guria-Studio/orch/internal/config"
)

// CheckReviewer warns when verify's review cannot happen for some task
// (#624): no installed provider but the one that wrote a task is left to
// review it, and the work merges unreviewed; or verify.reviewer names a CLI
// that is not installed, and another reviews in its place (#1002). It knows
// what is installed, nothing more: a provider that is over its budget or turns
// orch away is found out when it is asked. writers are the backends the
// project's tasks route to; onPath says whether a CLI is installed.
func CheckReviewer(cfg config.Config, writers []string, onPath func(string) bool) Check {
	const name = "verify.reviewer"
	if !cfg.Verify.Enabled || !cfg.Verify.Review {
		return Check{Name: name, Status: StatusSkip, Detail: "verify.review is off: no review to make"}
	}
	var missing, installed []string
	for _, b := range ci.ReviewBackends {
		if onPath(string(b)) {
			installed = append(installed, string(b))
		} else {
			missing = append(missing, string(b))
		}
	}
	configured := cfg.Verify.Reviewer
	configuredMissing := configured != "" && !slices.Contains(installed, configured)
	// Per writer, as verify picks: the configured reviewer unless it wrote
	// the task (#539) or is not installed, else another installed one.
	var covered, replaced, uncovered []string
	for _, w := range writers {
		switch r := reviewerFor(configured, w, installed); {
		case r == "":
			uncovered = append(uncovered, w+"'s tasks")
		case configuredMissing && configured != w:
			replaced = append(replaced, w+"'s tasks by "+r)
		default:
			covered = append(covered, w+"'s tasks by "+r)
		}
	}
	var detail, fix []string
	if configuredMissing && (len(replaced) > 0 || len(uncovered) > 0 || len(writers) == 0) {
		d := "verify.reviewer is " + configured + ", which is not installed"
		if onPath(configured) {
			d = "verify.reviewer is " + configured + ", which orch cannot run read-only, as a review needs"
		}
		if len(replaced) > 0 {
			d += ": another provider reviews in its place (" + strings.Join(replaced, ", ") + ")"
		}
		detail = append(detail, d)
		f := "leave verify.reviewer empty and orch picks an installed provider that did not write the task"
		if onPath(configured) {
			f = "Set verify.reviewer to another provider, or " + f
		} else {
			f = "Install " + configured + ", or " + f
		}
		if len(installed) > 0 {
			f += " (installed: " + strings.Join(installed, ", ") + ")"
		}
		fix = append(fix, f+".")
	}
	if len(uncovered) > 0 {
		detail = append(detail, "no installed provider but the one that wrote them can review "+
			strings.Join(uncovered, ", ")+": they merge unreviewed")
		fix = append(fix, "Install one of "+strings.Join(missing, ", ")+
			" (a task is reviewed by a provider that did not write it), or set verify.review: false to say the work goes unreviewed.")
	}
	if len(detail) > 0 {
		if len(covered) > 0 {
			detail = append(detail, "the others have a reviewer: "+strings.Join(covered, ", "))
		}
		return Check{Name: name, Status: StatusWarn, Detail: strings.Join(detail, "; "), Remediation: strings.Join(fix, " ")}
	}
	if len(covered) == 0 {
		return Check{Name: name, Status: StatusSkip, Detail: "no task routes to a provider yet"}
	}
	return Check{Name: name, Status: StatusOK, Detail: "every task has an installed reviewer: " + strings.Join(covered, ", ") +
		" (whether it is logged in, within its budget and turned on shows when it is asked)"}
}

// reviewerFor is who verify asks to review writer's work: the configured
// reviewer unless it wrote the task or is not installed, else the first
// installed one that did not write it (internal/verify's Verifier.review).
func reviewerFor(configured, writer string, installed []string) string {
	if configured != "" && configured != writer && slices.Contains(installed, configured) {
		return configured
	}
	for _, b := range installed {
		if b != writer {
			return b
		}
	}
	return ""
}
