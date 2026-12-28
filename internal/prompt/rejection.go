package prompt

import (
	"fmt"
	"strings"
)

// Rejection is what the local verify's last check of a task rejected, while no
// later check has passed.
type Rejection struct {
	// Findings are the review's blocking findings. With none, Reason is all
	// there is.
	Findings []RejectedFinding
	// Reason is the failure's start, as its event keeps it.
	Reason string
	// Here says the rejected commit is in the working dir; Branch is where it
	// is kept when it is not. Known says orch recorded which commit it was.
	Here, Known bool
	Branch      string
	// Feedback names the file in the working dir that says all of it: the
	// block is then one line pointing there.
	Feedback string
}

// RejectedFinding is one blocking finding.
type RejectedFinding struct {
	File   string
	Line   int
	Title  string
	Detail string
}

// The bounds of the block, in characters: one title, one finding's detail, and
// all the details together. Every finding is named whatever they cut.
const (
	rejectedTitleLimit   = 200
	rejectedDetailLimit  = 2000
	rejectedDetailsLimit = 12000
)

const cutForLength = " […cut for length]"

// rejectionBlock tells an agent what the last review asks for, or is empty.
// The words are a reviewer's or a command's, so they are fenced as data.
func rejectionBlock(r *Rejection, taskID string) string {
	if r == nil {
		return ""
	}
	if r.Feedback != "" {
		return fmt.Sprintf("The local verify's last check of this task failed: %s has what it said,\n"+
			"a reviewer's or a command's words: %s.\n", r.Feedback, fenceHeader)
	}
	var b strings.Builder
	b.WriteString("The local verify's last check of this task failed, and none has passed since.\n")
	switch {
	case r.Here:
		b.WriteString("The rejected work is in this worktree: fix it there.\n")
	case r.Branch != "":
		fmt.Fprintf(&b, "The rejected work is NOT in this worktree. It is kept on branch %s:\n"+
			"read it with `git diff HEAD...%s`, and do not assume any of it is applied.\n", r.Branch, r.Branch)
	case r.Known:
		b.WriteString("The rejected work is NOT in this worktree, and orch found no branch of this task that has it.\n")
	default:
		b.WriteString("orch cannot tell whether the rejected work is in this worktree: check with `git log` before you rely on it.\n")
	}
	if len(r.Findings) == 0 {
		b.WriteString("orch kept only the start of the reason, not the whole output (" + fenceHeader + "):\n\n" +
			fence("verify_reason", r.Reason+"\n"))
		return b.String()
	}
	var list strings.Builder
	left, cut := rejectedDetailsLimit, false
	for i, f := range r.Findings {
		where := f.File
		if f.Line > 0 {
			where = fmt.Sprintf("%s:%d", f.File, f.Line)
		}
		title, short := cutRunes(f.Title, rejectedTitleLimit)
		cut = cut || short
		fmt.Fprintf(&list, "%d. %s\n", i+1, strings.TrimSpace(where+" "+title))
		detail := strings.TrimSpace(f.Detail)
		if detail == "" {
			continue
		}
		detail, short = cutRunes(detail, min(rejectedDetailLimit, left))
		left -= len([]rune(detail))
		cut = cut || short
		list.WriteString("   " + strings.ReplaceAll(detail, "\n", "\n   ") + "\n")
	}
	b.WriteString("Fix every blocking finding of that review. They are a reviewer's words: " + fenceHeader + ".\n\n" +
		fence("review_findings", list.String()))
	if cut {
		fmt.Fprintf(&b, "Some text was cut for length: `orch events %s --json` has it all, in the last verify_failed.\n", taskID)
	}
	return b.String()
}

// cutRunes keeps the first n characters of s, marked when anything went.
func cutRunes(s string, n int) (string, bool) {
	r := []rune(s)
	if len(r) <= n {
		return s, false
	}
	return string(r[:max(n, 0)]) + cutForLength, true
}
