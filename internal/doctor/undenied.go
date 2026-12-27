package doctor

import (
	"slices"

	"github.com/Guria-Studio/orch/internal/grants"
)

// NoteUndenied is what is said of a rule taken back that no deny holds.
const NoteUndenied = "orch cannot deny it without shutting something approved or a tool agents work with, " +
	"so claude may still have it from its own settings"

// UndeniedRule is a rule the person refused or took back that claude is not
// denied.
type UndeniedRule struct {
	ID   string `json:"id"`
	Rule string `json:"rule"`
	Note string `json:"note"`
}

// Undenied are those rules of the project at root, never nil.
func Undenied(root string) []UndeniedRule {
	out := []UndeniedRule{}
	st, err := claudeState(root)
	if err != nil {
		return out // ClaudeSettingsProblem says why
	}
	for _, rule := range slices.Sorted(slices.Values(st.Undenied)) {
		out = append(out, UndeniedRule{ID: grants.RuleID(rule), Rule: rule, Note: NoteUndenied})
	}
	return out
}
