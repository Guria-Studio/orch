package receipt

import "github.com/Guria-Studio/orch/internal/contract"

// Unreviewed is how many tasks passed the local verify without a completed
// review, and the reason most of them share, in orch's words: none of the
// provider's output, so it can leave the machine (#1002).
type Unreviewed struct {
	Tasks  int    `json:"tasks"`
	Reason string `json:"reason"`
	// WithReason is how many of them have that reason.
	WithReason int `json:"with_reason"`
}

// CountUnreviewed counts review_unavailable reasons, one per task; nil when
// there are none. With a tie the first seen wins.
func CountUnreviewed(reasons []string) *Unreviewed {
	if len(reasons) == 0 {
		return nil
	}
	u := &Unreviewed{Tasks: len(reasons)}
	n := map[string]int{}
	for _, r := range reasons {
		n[contract.ShortReviewReason(r)]++
	}
	for _, r := range reasons {
		if short := contract.ShortReviewReason(r); n[short] > u.WithReason {
			u.Reason, u.WithReason = short, n[short]
		}
	}
	return u
}
