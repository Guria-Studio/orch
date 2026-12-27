package doctor

import (
	"encoding/json"
	"maps"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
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

// A bare folder is offered four groups, its orch rules among the unvouched
// since what they name is not there; only reading comes checked, and deleting comes with a warning.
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
		if g.Risk == RiskRisky && g.Warning == "" || g.Risk == RiskRecommended && g.Warning != "" {
			t.Errorf("group %s: warning %q with risk %s", g.ID, g.Warning, g.Risk)
		}
		if g.Title == "" || g.Detail == "" {
			t.Errorf("group %s has no text", g.ID)
		}
	}
	if want := []string{"read", "web", "other", "delete"}; !slices.Equal(ids, want) {
		t.Fatalf("groups = %q, want %q", ids, want)
	}
	got := byGroup(gs)
	if !slices.Contains(got["read"], "Bash(cat:*)") || !slices.Contains(got["other"], "mcp__orch") ||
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
	t.Setenv("HOME", t.TempDir())
	root := t.TempDir()
	if out, err := exec.Command("git", "-C", root, "init", "-q").CombinedOutput(); err != nil {
		t.Fatalf("git init: %v\n%s", err, out)
	}
	cfg := config.Config{}
	cfg.Verify.Commands = []string{"cd web && pnpm test 2>&1 && docker compose up && git push"}
	rules := func(on bool) map[string]PermissionRule {
		cfg.Verify.Enabled, cfg.Dispatch.WorktreeMode = on, true
		out := map[string]PermissionRule{}
		for _, g := range Proposal(root, cfg, nil) {
			for _, r := range g.Rules {
				if r.Group != g.ID || g.Checked != (g.ID == "project" || g.ID == "read") {
					t.Errorf("%s in %s, checked %v", r.Rule, g.ID, g.Checked)
				}
				out[r.Rule] = r
			}
		}
		return out
	}
	for _, on := range []bool{true, false} {
		got := rules(on)
		exact, group, note := got["Bash(pnpm test)"], "project", NoteOrchRuns
		if !on {
			group, note = "checks", ""
		}
		if exact.Group != group || exact.Note != note {
			t.Errorf("verify %v: %+v", on, exact)
		}
		other := got["Bash(pnpm test *)"]
		if other.Group != "checks" || other.Risk != RiskDecide || other.Note != NoteOtherOptions || other.Action != "use pnpm test with other options" {
			t.Errorf("verify %v: %+v", on, other)
		}
		for rule, group := range map[string]string{"Bash(docker compose up)": "outside", "Bash(git push)": "outside"} {
			if got[rule].Group != group || got[rule].Risk != RiskRisky {
				t.Errorf("%s: %+v", rule, got[rule])
			}
			if _, ok := got[strings.TrimSuffix(rule, ")")+" *)"]; ok {
				t.Errorf("%s is offered with any options", rule)
			}
		}
		if _, ok := got["Bash(pnpm:*)"]; ok {
			t.Error("the whole program is offered")
		}
	}
}

// Only what is known to do no more than it says is below risky, however it is
// spelled.
func TestRisk(t *testing.T) {
	risky := []string{
		"Bash(BASH:*)", "Bash(CURL:*)", "Bash(RM -rf x)", "Bash(/bin/RM:*)", "Bash(nice -n 5 curl:*)", "Bash(timeout 60 rm x)",
		"Bash(env A=1 curl:*)", "Bash(sudo -u root ls)", "Bash(xcrun swift x)", "Bash(gtimeout 5 rm x)", "Bash(gxargs rm)",
		"Bash(flock /tmp/l rm x)", "Bash(busybox sh x)", "Bash(tee:*)", "Bash(python:*)", "Bash(node -e x)", "Bash(npm run x)",
		"Bash(pnpm:*)", "Bash(npx playwright:*)", "Bash(git config:*)", "Bash(git clean:*)", "Bash(git -C /x status)",
		"Bash(GIT status:*)", "Bash(env cat:*)", "Bash(rg:*)", "Bash(file:*)", "Bash(someprogram:*)", "Bash(*)", "Bash",
		"Edit(//**)", "Read(//**)", "Edit(./**)", "Edit(*/x)", "Edit(.claude/**)", "Write(./.git/hooks/x)", "Edit(scripts/**)", "Edit(.mcp.json)",
		"Bash(cat x && rm y)", "Bash(ls; curl x)", "Bash(cat $(x))", "Bash(A=1 cat:*)", "Bash(GIT_EXTERNAL_DIFF=x git diff:*)", "Read(~/**)", "Edit(**)", "Edit(../x)", "Write(/etc/x)", "Read", "Write", "Edit",
		"mcp__*", "mcp__github", "mcp__github__create_issue", "mcp__orch__*", "Task", "SomethingNew",
	}
	for _, rule := range risky {
		if _, risk := groupOf(rule); risk != RiskRisky {
			t.Errorf("%s: %s", rule, risk)
		}
	}
	for rule, want := range map[string]Risk{
		"Bash(cat:*)": RiskRecommended, "Bash(timeout 60 cat:*)": RiskRecommended, "Bash(git status:*)": RiskRecommended,
		"mcp__orch": RiskRecommended, "Read(./src/**)": RiskRecommended,
		"WebFetch": RiskDecide, "WebSearch": RiskDecide, "Edit(./src/**)": RiskDecide, "Write(docs/a.md)": RiskDecide,
	} {
		if _, risk := groupOf(rule); risk != want {
			t.Errorf("%s: %s, want %s", rule, risk, want)
		}
	}
}

// Only what is missing is shown, and when nothing is missing nothing is asked.
func TestProposalShowsOnlyWhatIsMissing(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	root := t.TempDir()
	var all []string
	for _, g := range Proposal(root, config.Config{}, nil) {
		for _, r := range g.Rules {
			all = append(all, r.Rule)
		}
	}
	b, err := json.Marshal(map[string]any{"permissions": map[string]any{"allow": all}})
	if err != nil {
		t.Fatal(err)
	}
	put(t, root, ".claude/settings.json", string(b))
	approveProject(t, root)
	if gs := Proposal(root, config.Config{}, nil); len(gs) != 0 {
		t.Errorf("still asks for %v", byGroup(gs))
	}
}

// approveProject is the person approving all of root's rules.
func approveProject(t *testing.T, root string) {
	t.Helper()
	path, err := grants.Path()
	if err != nil {
		t.Fatal(err)
	}
	if err := grants.Approve(path, root, grants.ProjectRules(root), false, "cli", testNow); err != nil {
		t.Fatal(err)
	}
}

// A rule added after the person approved the others is not
// dispatched, so it is still asked for, and listed as waiting.
func TestProposalAsksForAnUnapprovedRule(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	root := t.TempDir()
	put(t, root, ".claude/settings.json", `{"permissions":{"allow":["Bash(cat:*)"]}}`)
	path, err := grants.Path()
	if err != nil {
		t.Fatal(err)
	}
	if err := grants.Approve(path, root, []string{"Bash(cat:*)"}, false, "cli", testNow); err != nil {
		t.Fatal(err)
	}
	put(t, root, ".claude/settings.json", `{"permissions":{"allow":["Bash(cat:*)","Bash(ls:*)","Bash(rm:*)","Bash(*)"]}}`)
	got := byGroup(Proposal(root, config.Config{}, nil))
	if slices.Contains(got["read"], "Bash(cat:*)") || !slices.Contains(got["read"], "Bash(ls:*)") {
		t.Errorf("read = %q, want ls still asked and cat not", got["read"])
	}
	rule := func(rule, action string, risk Risk, group, reason string) UnapprovedRule {
		return UnapprovedRule{ClaudeItem: ClaudeItem{ID: rule, Kind: grants.KindRule, Rule: rule, Action: action, Risk: risk, Group: group},
			Source: "project", Approvable: reason == "", Reason: reason}
	}
	all := rule("Bash(*)", "use *", RiskRisky, "outside", grants.ReasonNoProgram)
	all.Unblockable = true
	want := []UnapprovedRule{
		rule("Bash(ls:*)", "use ls", RiskRecommended, "read", ""),
		rule("Bash(rm:*)", "delete files with rm", RiskRisky, "delete", ""),
		all,
	}
	if u := Unapproved(root, config.Config{}); !slices.Equal(u, want) {
		t.Errorf("unapproved = %+v", u)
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
	t.Setenv("HOME", t.TempDir())
	root := t.TempDir()
	put(t, root, ".claude/settings.json", `{"permissions":{"allow":["Bash(cat:*)"]}}`)
	approveProject(t, root)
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
		"a bad record": {func(t *testing.T, _ string) { put(t, os.Getenv("HOME"), ".orch/"+grants.Name, `[`) }, "claude.grants_invalid"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("HOME", t.TempDir())
			root := t.TempDir()
			tc.setup(t, root)
			if code, reason := ClaudeSettingsProblem(root); code != tc.code || (code != "") != (reason != "") {
				t.Errorf("= %q, %q; want %q", code, reason, tc.code)
			}
		})
	}
}

var testNow = time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)

// What is pre-ticked holds only what is recommended: not the web, not edits,
// not a check in another form, not a rule of orch's whose script is not
// orch's, and not one the person took back.
func TestProposalRecommendsOnlyRecommended(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	root := t.TempDir()
	put(t, root, "scripts/task-finish.sh", "#!/bin/sh\necho other\n")
	path, err := grants.Path()
	if err != nil {
		t.Fatal(err)
	}
	if err := grants.Refuse(path, root, []string{"Bash(cat:*)"}, "cli", testNow); err != nil {
		t.Fatal(err)
	}
	cfg := config.Config{Verify: config.Verify{Commands: []string{"go test ./..."}}}
	risk := map[string]Risk{}
	for _, g := range Proposal(root, cfg, []string{"Edit(./src/a.go)"}) {
		if g.Checked != (g.Risk == RiskRecommended) {
			t.Errorf("group %s: %s, checked %v", g.ID, g.Risk, g.Checked)
		}
		for _, r := range g.Rules {
			risk[r.Rule] = r.Risk
			if r.Risk != g.Risk {
				t.Errorf("%s: %s in a %s group", r.Rule, r.Risk, g.Risk)
			}
		}
	}
	for rule, want := range map[string]Risk{
		"WebFetch": RiskDecide, "Bash(go test ./...)": RiskDecide, "Bash(go test ./... *)": RiskDecide,
		"Bash(cat:*)": RiskDecide, "Bash(scripts/task-finish.sh:*)": RiskRisky, "Bash(ls:*)": RiskRecommended,
	} {
		if risk[rule] != want {
			t.Errorf("%s: %q, want %q", rule, risk[rule], want)
		}
	}
}

// A rule that is not written the one way claude's own are is risky.
func TestARuleNotInItsExactFormIsRisky(t *testing.T) {
	for _, rule := range []string{
		"Read( /etc/**)", "Read(src/** )", " Read(src/**)", "Read(src/**) ", "mcp__orch__*x", "mcp__orch__a b", "Bash(cat:*) ", "Bash( cat:*)",
		"Bash(git  status:*)", "Bash(cat\t:*)", "Read()x",
	} {
		if _, risk := groupOf(rule); risk != RiskRisky {
			t.Errorf("%q: %s", rule, risk)
		}
	}
}

// The checks say orch's rules and the programs are missing while nothing
// approved them, whatever the settings say.
func TestMissingIsWhatWouldNotBePassed(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	root := t.TempDir()
	put(t, root, ".claude/settings.json", `{"permissions":{"allow":["mcp__orch","Bash(scripts/task-finish.sh:*)","Bash(scripts/task-block.sh:*)","Bash(go test:*)"]}}`)
	cfg := config.Config{Verify: config.Verify{Commands: []string{"go test ./..."}}}
	if got := MissingOrchRules(root); len(got) != 3 {
		t.Errorf("orch = %q", got)
	}
	if got := ToolchainGaps(root, cfg).Missing; !slices.Equal(got, []string{"Bash(go test ./...)"}) {
		t.Errorf("toolchain = %q", got)
	}
	if got := UnwrittenOrchRules(root); len(got) != 0 {
		t.Errorf("unwritten = %q", got)
	}
	approveProject(t, root)
	if got := MissingOrchRules(root); len(got) != 0 {
		t.Errorf("orch = %q", got)
	}
	if got := ToolchainGaps(root, cfg).Missing; len(got) != 0 {
		t.Errorf("toolchain = %q", got)
	}
}

// Taking a rule back never lowers what it risks: it is the rule's own, and at
// least the person's to decide. It says when it was taken back.
func TestATakenBackRuleKeepsItsRisk(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	root := t.TempDir()
	path, err := grants.Path()
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]Risk{
		"Bash(rm:*)": RiskRisky, "Bash(bash:*)": RiskRisky, "Read(//**)": RiskRisky, "Bash(cat:*)": RiskDecide, "WebFetch": RiskDecide,
	}
	rules := slices.Sorted(maps.Keys(want))
	if err := grants.Refuse(path, root, rules, "cli", testNow); err != nil {
		t.Fatal(err)
	}
	got, _ := DeniedPermissions(root, config.Config{}, []string{"Bash(rm x)", "Bash(bash -c x)", "Bash(cat a)", "WebFetch"})
	for _, g := range Proposal(root, config.Config{}, []string{"Bash(rm x)", "Bash(bash -c x)", "Read(//**)", "WebFetch"}) {
		got = append(got, g.Rules...)
	}
	for _, r := range got {
		if w, ok := want[r.Rule]; ok && (r.Risk != w || r.Group != "revoked" && w == RiskDecide || r.At == "") {
			t.Errorf("%s: %s in %s at %q, want %s", r.Rule, r.Risk, r.Group, r.At, w)
		}
	}
	if len(got) == 0 {
		t.Fatal("nothing proposed")
	}
}

// Every rule that is proposed or was refused names the id a decision sends,
// a rule whose text reads as a setting's id included.
func TestEveryProposedRuleHasItsID(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	root := t.TempDir()
	got, _ := DeniedPermissions(root, config.Config{}, []string{"Bash(ffmpeg -i a)"})
	for _, g := range Proposal(root, config.Config{}, []string{"Bash(ffmpeg -i a)"}) {
		got = append(got, g.Rules...)
	}
	got = append(got, ruleInfo("setting:x", nil))
	for _, r := range got {
		if r.ID == "" || r.ID != grants.RuleID(r.Rule) {
			t.Errorf("%q: id %q", r.Rule, r.ID)
		}
	}
	if last := got[len(got)-1]; last.ID != "rule:setting:x" {
		t.Errorf("marked id = %q", last.ID)
	}
}

// Only the tools orch's server has are recommended under its name.
func TestOnlyOrchsToolsAreRecommended(t *testing.T) {
	for rule, want := range map[string]Risk{
		"mcp__orch__orch_block": RiskRecommended, "mcp__orch__evil__run": RiskRisky, "mcp__orch__run": RiskRisky, "mcp__orch__*": RiskRisky,
	} {
		if _, risk := groupOf(rule); risk != want {
			t.Errorf("%s: %s", rule, risk)
		}
	}
}

// What the run denies is not counted as there, though the user's own settings
// have it; and only the exact keys claude reads are read.
func TestToolchainAgreesWithTheDispatch(t *testing.T) {
	user := noUserClaudeSettings(t)
	t.Setenv("HOME", t.TempDir())
	root := t.TempDir()
	writeFile(t, user, "settings.json", `{"permissions":{"allow":["Bash(pnpm build)"]}}`)
	writeClaudeSettings(t, root, "settings.json", `{"permissions":{"allow":["Bash(pnpm build)"]},"Permissions":{"allow":["Bash(pnpm test)"]}}`)
	approveNothing(t, root)
	cfg := config.Config{Verify: config.Verify{Commands: []string{"pnpm build", "pnpm test"}}}
	got := ToolchainGaps(root, cfg)
	if !slices.Equal(got.Missing, []string{"Bash(pnpm test)"}) || len(got.Refused) != 0 {
		t.Errorf("gaps = %+v", got)
	}
	_, _, deny := claudeRules(root)
	if slices.Contains(deny, "Bash(pnpm build)") {
		t.Errorf("deny = %q", deny)
	}
	if got := UnwrittenOrchRules(root); len(got) != len(OrchToolRules) {
		t.Errorf("unwritten = %q", got)
	}
	// Taken back, it is denied whatever the user's own settings allow.
	path, err := grants.Path()
	if err != nil {
		t.Fatal(err)
	}
	if err := grants.Refuse(path, root, []string{"Bash(pnpm build)"}, "cli", testNow); err != nil {
		t.Fatal(err)
	}
	if got := ToolchainGaps(root, cfg); !slices.Contains(got.Refused, "pnpm build") && !slices.Contains(got.Refused, "Bash(pnpm build)") {
		t.Errorf("gaps = %+v", got)
	}
}

// approveNothing is the person answering and approving nothing.
func approveNothing(t *testing.T, root string) {
	t.Helper()
	path, err := grants.Path()
	if err != nil {
		t.Fatal(err)
	}
	if err := grants.Left(path, root, grants.ProjectRules(root), "cli", testNow); err != nil {
		t.Fatal(err)
	}
}
