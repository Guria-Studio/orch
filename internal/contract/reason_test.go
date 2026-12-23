package contract

import "testing"

func TestShortReviewReason(t *testing.T) {
	for reason, want := range map[string]string{
		"": "",
		"no provider other than claude, which wrote the task, is installed to review it": "no provider other than claude, which wrote the task, is installed to review it",
		"codex is over its budget window: 5 used: cap 4":                                 "codex is over its budget window",
		"codex is not installed; then gemini's review failed: gemini failed: x":          "codex is not installed; then gemini's review failed",
	} {
		if got := ShortReviewReason(reason); got != want {
			t.Errorf("ShortReviewReason(%q) = %q, want %q", reason, got, want)
		}
	}
}
