package doctor

import (
	"slices"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/config"
)

// A program whose job is to run another one is never a rule.
func TestProgramsThatRunAnythingAreNoRule(t *testing.T) {
	for _, p := range []string{"find", "arch", "setsid", "caffeinate", "script", "stdbuf", "exec", "eval", "command"} {
		if !IsBlanketRule("Bash(" + p + ":*)") {
			t.Errorf("Bash(%s:*) is not refused", p)
		}
	}
	if got := DeniedCallRules([]string{"Bash(find . -name x)", "Bash(caffeinate -i make)", "Bash(setsid ./x)"}); len(got) != 0 {
		t.Errorf("rules = %q, want none", got)
	}
}

// The group that says it reads holds no program that can also run or write.
func TestTheReadGroupOnlyReads(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	gs := Proposal(t.TempDir(), config.Config{}, []string{"Bash(rg foo)", "Bash(file x)", "Bash(sort -o a b)", "Bash(sed -i s/a/b/ f)", "Bash(awk 1 f)", "Bash(tee f)", "Bash(less f)", "Bash(man ls)", "Bash(tar xf a)", "Bash(git diff)"})
	got := byGroup(gs)
	for _, p := range []string{"rg", "file", "sort", "sed", "awk", "tee", "less", "man", "tar", "git diff"} {
		if slices.Contains(got["read"], "Bash("+p+":*)") {
			t.Errorf("%s is in the read group", p)
		}
	}
	// What the project group allows runs programs, and says so.
	for _, p := range []string{"rg", "file"} {
		if !slices.Contains(got["project"], "Bash("+p+":*)") {
			t.Errorf("%s is not in the project group: %v", p, got)
		}
	}
	for _, g := range gs {
		if g.ID == "project" && !strings.Contains(g.Detail, "as you") {
			t.Errorf("project detail = %q", g.Detail)
		}
	}
}
