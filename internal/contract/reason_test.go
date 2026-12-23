package contract

import (
	"strings"
	"testing"
)

func TestDescribeReviewGaps(t *testing.T) {
	over := ReviewGap{Backend: "codex", What: "codex is over its budget window", Detail: "5 used: cap 4"}
	missing := ReviewGap{Backend: "codex", What: "codex is not installed"}
	// A provider's message can hold anything, orch's own separators included.
	failed := ReviewGap{Backend: "gemini", What: "gemini's review failed", Detail: "x; then /home/ana/secret; then codex: y"}

	for _, tc := range []struct {
		name        string
		gaps        []ReviewGap
		long, short string
	}{
		{"none", nil, "", ""},
		{"one", []ReviewGap{over}, "codex is over its budget window: 5 used: cap 4", "codex is over its budget window"},
		{"one without a detail", []ReviewGap{missing}, "codex is not installed", "codex is not installed"},
		{"a detail with the separators", []ReviewGap{failed}, "gemini's review failed: x; then /home/ana/secret; then codex: y", "gemini's review failed"},
		{"two", []ReviewGap{over, failed},
			"codex is over its budget window; then gemini's review failed: codex: 5 used: cap 4; gemini: x; then /home/ana/secret; then codex: y",
			"codex is over its budget window; then gemini's review failed"},
		{"the first one's detail", []ReviewGap{failed, missing},
			"gemini's review failed; then codex is not installed: gemini: x; then /home/ana/secret; then codex: y",
			"gemini's review failed; then codex is not installed"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			got := DescribeReviewGaps(tc.gaps)
			if got != tc.long {
				t.Errorf("DescribeReviewGaps = %q, want %q", got, tc.long)
			}
			short := ShortReviewReason(got)
			if short != tc.short || strings.Contains(short, "secret") {
				t.Errorf("ShortReviewReason = %q, want %q", short, tc.short)
			}
		})
	}
}
