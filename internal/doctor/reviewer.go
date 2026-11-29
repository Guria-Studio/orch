package doctor

import (
	"strings"

	"github.com/Guria-Studio/orch/internal/ci"
	"github.com/Guria-Studio/orch/internal/config"
)

// CheckReviewer warns when verify's review cannot happen for some task
// (#624): verify.reviewer names a CLI that is not installed — verify still
// asks it, the review fails twice — or no installed provider but the one that
// wrote a task is left to review it. Either way the work merges unreviewed
// and only a log line says so. writers are the backends the project's tasks
// route to; onPath says whether a CLI is installed.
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
	configuredMissing := configured != "" && !onPath(configured)
	// Per writer, as verify picks: the configured reviewer unless it wrote
	// the task — then another installed one (#539) — so a missing configured
	// reviewer fails only the reviews it is asked for (#628 review).
	var covered, failing, uncovered []string
	for _, w := range writers {
		switch r := reviewerFor(configured, w, installed); {
		case r == "":
			uncovered = append(uncovered, w+"'s tasks")
		case r == configured && configuredMissing:
			failing = append(failing, w+"'s tasks")
		default:
			covered = append(covered, w+"'s tasks by "+r)
		}
	}
	if configuredMissing && len(writers) == 0 {
		failing = []string{"the tasks it is asked for"}
	}
	var detail, fix []string
	if len(failing) > 0 {
		detail = append(detail, "verify.reviewer is "+configured+", which is not installed: reviews of "+
			strings.Join(failing, ", ")+" fail and their work merges unreviewed")
		f := "Install " + configured + ", or leave verify.reviewer empty and orch picks an installed provider that did not write the task"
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
	return Check{Name: name, Status: StatusOK, Detail: "every task has a reviewer: " + strings.Join(covered, ", ")}
}

// reviewerFor is who verify asks to review writer's work: the configured
// reviewer unless it wrote the task, else the first installed one that did
// not (internal/verify's Verifier.reviewer).
func reviewerFor(configured, writer string, installed []string) string {
	if configured != "" && configured != writer {
		return configured
	}
	for _, b := range installed {
		if b != writer {
			return b
		}
	}
	return ""
}
