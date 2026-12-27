package doctor

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/grants"
)

func put(t *testing.T, root, rel, body string) {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

// byGroup is each group's rules, by group id.
func byGroup(gs []PermissionGroup) map[string][]string {
	out := map[string][]string{}
	for _, g := range gs {
		for _, r := range g.Rules {
			out[g.ID] = append(out[g.ID], r.Rule)
		}
	}
	return out
}

func find(gs []PermissionGroup, rule string) (PermissionGroup, PermissionRule, bool) {
	for _, g := range gs {
		for _, r := range g.Rules {
			if r.Rule == rule {
				return g, r, true
			}
		}
	}
	return PermissionGroup{}, PermissionRule{}, false
}

// A new project is offered four groups; only reading and the project's own
// tools come checked, and deleting comes with a warning.
func TestProposalGroups(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	gs := Proposal(t.TempDir(), config.Config{}, nil)
	var ids []string
	for _, g := range gs {
		ids = append(ids, g.ID)
		want := g.ID == "read" || g.ID == "project"
		if g.Checked != want || (g.Risk == RiskRecommended) != want {
			t.Errorf("group %s: checked=%v risk=%s", g.ID, g.Checked, g.Risk)
		}
		if (g.Warning != "") != (g.Risk == RiskRisky) {
			t.Errorf("group %s: warning %q with risk %s", g.ID, g.Warning, g.Risk)
		}
		if g.Title == "" || g.Detail == "" {
			t.Errorf("group %s has no text", g.ID)
		}
	}
	if want := []string{"read", "project", "web", "delete"}; !slices.Equal(ids, want) {
		t.Fatalf("groups = %q, want %q", ids, want)
	}
	got := byGroup(gs)
	if !slices.Contains(got["read"], "Bash(cat:*)") || !slices.Contains(got["project"], "mcp__orch") ||
		!slices.Equal(got["web"], []string{"WebFetch", "WebSearch"}) || !slices.Equal(got["delete"], []string{"Bash(rm:*)"}) {
		t.Errorf("rules = %v", got)
	}
}

// What past refusals asked for joins the proposal, classed, with how often.
func TestProposalFromPastDenials(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	gs := Proposal(t.TempDir(), config.Config{}, []string{
		"Bash(ffmpeg -i a b)", "Bash(cd x && ffmpeg -i c d)", "Bash(docker ps)", "Bash(/bin/rm x)", "Bash(git checkout main)", "Write",
	})
	for rule, group := range map[string]string{
		"Bash(ffmpeg:*)": "other", "Bash(docker:*)": "outside", "Bash(/bin/rm:*)": "delete",
		"Bash(git checkout:*)": "other", "Write": "outside",
	} {
		g, _, ok := find(gs, rule)
		if !ok || g.ID != group || g.Checked {
			t.Errorf("%s: group %q checked %v found %v, want %s unchecked", rule, g.ID, g.Checked, ok, group)
		}
	}
	_, r, _ := find(gs, "Bash(ffmpeg:*)")
	if r.Asked != 2 || r.Action != "use ffmpeg" || len(r.Examples) != 2 {
		t.Errorf("ffmpeg = %+v", r)
	}
}

// The project's own tools are recommended: what its checks run, and the git
// commands that stay on this machine. git as a whole is never recommended.
func TestProposalProjectTools(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	root := t.TempDir()
	if out, err := exec.Command("git", "-C", root, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	cfg := config.Config{}
	cfg.Verify.Commands = []string{"pnpm test && docker compose up && git push"}
	got := byGroup(Proposal(root, cfg, nil))
	for _, want := range []string{"Bash(pnpm:*)", "Bash(git status:*)", "Bash(git commit:*)"} {
		if !slices.Contains(got["project"], want) {
			t.Errorf("project misses %s: %q", want, got["project"])
		}
	}
	if slices.Contains(got["project"], "Bash(docker:*)") || slices.Contains(got["project"], "Bash(git push:*)") ||
		!slices.Contains(got["outside"], "Bash(docker:*)") || !slices.Contains(got["outside"], "Bash(git push:*)") {
		t.Errorf("groups = %v", got)
	}
}

// Only what is missing is shown, and when nothing is missing nothing is asked.
func TestProposalShowsOnlyWhatIsMissing(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	root := t.TempDir()
	var all []string
	for _, g := range Proposal(root, config.Config{}, nil) {
		for _, r := range g.Rules {
			all = append(all, r.Rule)
		}
	}
	out, _, err := grants.Merge(nil, all, "cli", testNow)
	if err != nil {
		t.Fatal(err)
	}
	put(t, root, grants.Rel, string(out))
	if gs := Proposal(root, config.Config{}, nil); len(gs) != 0 {
		t.Errorf("still asks for %v", byGroup(gs))
	}
}

// A rule in a committed settings file's uncommitted edit does not reach a
// worktree, so it is still asked for until it is granted.
func TestProposalAsksForAnUncommittedRuleOfATrackedFile(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	root := t.TempDir()
	put(t, root, ".claude/settings.json", `{"permissions":{"allow":["Bash(cat:*)"]}}`)
	for _, args := range [][]string{{"init", "-q"}, {"add", ".claude"}, {"-c", "user.name=t", "-c", "user.email=t@t", "commit", "-qm", "x"}} {
		if out, err := exec.Command("git", append([]string{"-C", root}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	put(t, root, ".claude/settings.json", `{"permissions":{"allow":["Bash(cat:*)","Bash(ls:*)"]}}`)
	got := byGroup(Proposal(root, config.Config{}, nil))["read"]
	if slices.Contains(got, "Bash(cat:*)") || !slices.Contains(got, "Bash(ls:*)") {
		t.Errorf("read = %q, want ls still asked and cat not", got)
	}
}

// A deny or an ask rule wins over a grant, and the proposal says which.
func TestProposalSaysWhatStaysBlocked(t *testing.T) {
	user := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", user)
	root := t.TempDir()
	put(t, root, ".claude/settings.json", `{"permissions":{"deny":["Bash(rm:*)"],"ask":["WebFetch"]}}`)
	put(t, user, "settings.json", `{"permissions":{"deny":["Bash(cat:*)"]}}`)
	gs := Proposal(root, config.Config{}, nil)
	for rule, by := range map[string]string{
		"Bash(rm:*)": "deny Bash(rm:*)", "WebFetch": "ask WebFetch", "Bash(cat:*)": "deny Bash(cat:*)", "Bash(ls:*)": "",
	} {
		if _, r, _ := find(gs, rule); r.BlockedBy != by {
			t.Errorf("%s: blocked_by %q, want %q", rule, r.BlockedBy, by)
		}
	}
}

// A task's refusals: what would unblock them, and what no rule can.
func TestDeniedPermissions(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	root := t.TempDir()
	put(t, root, ".claude/settings.json", `{"permissions":{"allow":["Bash(cat:*)"]}}`)
	rules, unfixable := DeniedPermissions(root, config.Config{}, []string{"Bash(cat a; ffmpeg x)", "Bash(sudo make)", "Bash"})
	if len(rules) != 2 || rules[0].Rule != "Bash(cat:*)" || !rules[0].Granted || rules[1].Rule != "Bash(ffmpeg:*)" || rules[1].Granted {
		t.Errorf("rules = %+v", rules)
	}
	if !slices.Equal(unfixable, []string{"Bash(sudo make)", "Bash"}) {
		t.Errorf("unfixable = %q", unfixable)
	}
}

// A settings file orch must not write is named with why.
func TestClaudeSettingsProblem(t *testing.T) {
	for name, tc := range map[string]struct {
		setup func(t *testing.T, root string)
		code  string
	}{
		"none":      {func(*testing.T, string) {}, ""},
		"fine":      {func(t *testing.T, r string) { put(t, r, ".claude/settings.json", `{}`) }, ""},
		"malformed": {func(t *testing.T, r string) { put(t, r, ".claude/settings.json", `{nope`) }, "claude.settings_invalid"},
		"read-only": {func(t *testing.T, r string) {
			put(t, r, ".claude/settings.json", `{}`)
			if err := os.Chmod(filepath.Join(r, ".claude", "settings.json"), 0o400); err != nil {
				t.Fatal(err)
			}
		}, "claude.settings_readonly"},
		"a link out": {func(t *testing.T, r string) {
			other := t.TempDir()
			put(t, other, "settings.json", `{}`)
			if err := os.Symlink(other, filepath.Join(r, ".claude")); err != nil {
				t.Fatal(err)
			}
		}, "claude.settings_link"},
		"a bad ledger": {func(t *testing.T, r string) { put(t, r, grants.Rel, `[`) }, "claude.grants_invalid"},
	} {
		t.Run(name, func(t *testing.T) {
			root := t.TempDir()
			tc.setup(t, root)
			if code, reason := ClaudeSettingsProblem(root); code != tc.code || (code != "") != (reason != "") {
				t.Errorf("= %q, %q; want %q", code, reason, tc.code)
			}
		})
	}
}

var testNow = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
