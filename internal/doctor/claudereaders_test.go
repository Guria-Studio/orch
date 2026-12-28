package doctor

import (
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/config"
)

// A rule for a program that reads what files hold is the person's to decide,
// and says why; one that only names or counts them stays recommended.
func TestRulesThatReadContentsAreThePersonsToDecide(t *testing.T) {
	for _, p := range strings.Fields("cat head tail grep diff cmp cut jq column comm nl") {
		for _, rule := range []string{"Bash(" + p + ":*)", "Bash(" + p + " *)", "Bash(" + p + " a.txt)"} {
			if group, risk := groupOf(rule); group != "contents" || risk != RiskDecide {
				t.Errorf("%s = %s|%s, want contents|decide", rule, group, risk)
			}
		}
		if got := ruleInfo("Bash("+p+":*)", nil, nil).Note; got != NoteReadsOutside {
			t.Errorf("%s: note %q", p, got)
		}
		if got := ruleInfo("Bash("+p+" a.txt)", nil, nil).Note; got != "" {
			t.Errorf("%s of one file: note %q, want none", p, got)
		}
	}
	for _, sub := range strings.Fields("diff show log blame") {
		r := ruleInfo("Bash(git "+sub+":*)", nil, nil)
		if r.Group != "contents" || r.Risk != RiskDecide || r.Note != NoteShowsContents {
			t.Errorf("git %s = %s|%s %q", sub, r.Group, r.Risk, r.Note)
		}
	}
	for _, p := range strings.Fields("wc tr ls stat du which pwd basename dirname realpath readlink echo") {
		if group, risk := groupOf("Bash(" + p + ":*)"); group != "read" || risk != RiskRecommended {
			t.Errorf("%s = %s|%s, want read|recommended", p, group, risk)
		}
	}
	for _, sub := range strings.Fields("status add commit ls-files rev-parse merge-base") {
		if group, risk := groupOf("Bash(git " + sub + ":*)"); group != "project" || risk != RiskRecommended {
			t.Errorf("git %s = %s|%s, want project|recommended", sub, group, risk)
		}
	}
}

// Nothing refused: they are not proposed, so no project is asked about them.
// Refused: they are, unticked. Approved: they stay.
func TestRulesThatReadContentsAreProposedOnlyOnceRefused(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	root := t.TempDir()
	if err := os.Mkdir(filepath.Join(root, ".git"), 0o700); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{}
	rules := func(denied ...string) map[string]string {
		out := map[string]string{}
		for _, g := range Proposal(root, cfg, denied) {
			for _, r := range g.Rules {
				out[r.Rule] = g.ID
				if g.ID == "contents" && g.Checked {
					t.Errorf("%s arrives ticked", r.Rule)
				}
			}
		}
		return out
	}
	fresh := rules()
	for _, rule := range []string{"Bash(cat:*)", "Bash(head:*)", "Bash(tail:*)", "Bash(grep:*)", "Bash(diff:*)",
		"Bash(git diff:*)", "Bash(git log:*)", "Bash(git show:*)", "Bash(git blame:*)"} {
		if g, ok := fresh[rule]; ok {
			t.Errorf("nothing refused: %s is proposed in %s", rule, g)
		}
	}
	for _, rule := range []string{"Bash(ls:*)", "Bash(wc:*)", "Bash(git status:*)", "Bash(git merge-base:*)"} {
		if _, ok := fresh[rule]; !ok {
			t.Errorf("nothing refused: %s is missing", rule)
		}
	}
	got := rules("Bash(cat notes.txt)", "Bash(git diff --stat)", "Bash(head .env)", "Bash(tail *)")
	want := map[string]string{"Bash(cat:*)": "contents", "Bash(git diff:*)": "contents", "Bash(head:*)": "secret", "Bash(tail:*)": "unread"}
	for rule, group := range want {
		if got[rule] != group {
			t.Errorf("refused: %s is in %q, want %q", rule, got[rule], group)
		}
	}

	writeClaudeSettings(t, root, "settings.json", `{"permissions":{"allow":["Bash(cat:*)"]}}`)
	approveProject(t, root)
	if g, ok := rules("Bash(cat notes.txt)")["Bash(cat:*)"]; ok {
		t.Errorf("approved, and proposed again in %s", g)
	}
	granted, _ := DeniedPermissions(root, cfg, []string{"Bash(cat notes.txt)"})
	if !slices.ContainsFunc(granted, func(r PermissionRule) bool { return r.Rule == "Bash(cat:*)" && r.Granted }) {
		t.Errorf("approved = %+v, want granted", granted)
	}
}

// A line the project's settings already hold is kept or forbidden, so it is
// recommended, in the lines that wait and in what is proposed; not one that
// reaches secrets.
func TestAProjectsOwnReadingLineIsRecommended(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	root := t.TempDir()
	cfg := config.Config{}
	writeClaudeSettings(t, root, "settings.json",
		`{"permissions":{"allow":["Bash(cat:*)","Bash(git diff:*)","Bash(head .env)","Bash(tail:*)","Bash(jq:*)"]}}`)
	denied := []string{"Bash(tail .env)", "Bash(jq . *)"}
	want := map[string]string{
		"Bash(cat:*)": "read|recommended", "Bash(git diff:*)": "project|recommended",
		"Bash(head .env)": "contents|decide", "Bash(tail:*)": "secret|risky", "Bash(jq:*)": "unread|decide",
	}
	got := map[string]string{}
	for _, r := range Unapproved(root, cfg, denied...) {
		got[r.Rule] = r.Group + "|" + string(r.Risk)
	}
	for rule, is := range want {
		if got[rule] != is {
			t.Errorf("waiting: %s = %q, want %q", rule, got[rule], is)
		}
	}
	proposed := map[string]string{}
	for _, g := range Proposal(root, cfg, denied) {
		for _, r := range g.Rules {
			proposed[r.Rule] = g.ID + "|" + string(r.Risk)
		}
	}
	for _, rule := range []string{"Bash(cat:*)", "Bash(git diff:*)"} {
		if proposed[rule] != want[rule] {
			t.Errorf("proposed: %s = %q, want %q", rule, proposed[rule], want[rule])
		}
	}
}
