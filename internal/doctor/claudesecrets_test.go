package doctor

import (
	"slices"
	"testing"

	"github.com/Guria-Studio/orch/internal/config"
)

// A rule from a refused command that names a file which may hold secrets is
// not recommended; one from a command whose files cannot be told is the
// person's to decide.
func TestRefusedCommandsThatMayReachSecrets(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	root := t.TempDir()
	cfg := config.Config{Guard: config.Guard{ProtectedPaths: []string{"deploy/"}}}
	for command, want := range map[string]string{
		"cat .env":                        "named",
		`cat ".env"`:                      "named",
		"cat '.env'":                      "named",
		`cat .e\nv`:                       "named",
		"cat ./apps/web/.env":             "named",
		"cat /srv/app/prod.env":           "named",
		"cat ~/.ssh/config":               "named",
		"cat < .env":                      "named",
		"cat <.env":                       "named",
		"grep --file=.env README.md":      "named",
		"grep -f.env README.md":           "named",
		"ls && cat .env":                  "named",
		"echo $(cat .env)":                "named",
		"echo `cat .env`":                 "named",
		"git show HEAD:.env":              "named",
		"git diff -- .env":                "named",
		"cat certs/server.pem":            "named",
		"cat deploy/prod.yml":             "named",
		"cat /srv/app/deploy/prod.yml":    "named",
		"head .claude/settings.json":      "named",
		"timeout 5 cat .npmrc":            "named",
		"cat .e*":                         "named",
		"cat *":                           "unknown",
		"cat src/{a,b}":                   "unknown",
		`cat "$FILE"`:                     "unknown",
		"cat $(ls)":                       "unknown",
		"grep -r x .":                     "unknown",
		"grep -Rn x src":                  "unknown",
		"grep --recursive x .":            "unknown",
		"rg x .":                          "unknown",
		"find . -name '*.go' | head -n 1": "unknown",
		"diff -r a b":                     "unknown",
		"git diff":                        "unknown",
		"git show HEAD":                   "unknown",
		"git log -p":                      "unknown",
		"git -C sub diff":                 "unknown",
		"cat go.mod":                      "",
		"grep -n func ./main.go":          "",
		`grep 'a.*b' main.go`:             "",
		`grep -v '\.go' list.txt`:         "",
		"awk '{print $1}' list.txt":       "",
		"ls -la":                          "",
		"cat ../docs/a.md":                "",
		"jq . package.json":               "",
		"git log --oneline -5":            "",
		"git status":                      "",
		"git diff --stat":                 "",
		"git show HEAD:src/main.go":       "",
		"cat main.go # not .env":          "",
		"cat .env.example.md | head -n 1": "named",
	} {
		rules, _ := DeniedPermissions(root, cfg, []string{"Bash(" + command + ")"})
		if len(rules) == 0 {
			t.Errorf("%s: no rule", command)
			continue
		}
		for _, r := range rules {
			if r.Secrets != want {
				t.Errorf("%s: %s secrets = %q, want %q", command, r.Rule, r.Secrets, want)
			}
			if want == "" {
				continue
			}
			if r.Risk == RiskRecommended || want == "named" && r.Risk != RiskRisky {
				t.Errorf("%s: %s is %s", command, r.Rule, r.Risk)
			}
			if r.Note == "" || len(r.Examples) == 0 || r.Examples[0] != "Bash("+command+")" {
				t.Errorf("%s: note %q, examples %q", command, r.Note, r.Examples)
			}
		}
	}
}

// The rule arrives ticked nowhere: not in the project's proposal, whose
// baseline has it, not in another task's notice, and not as the project's own
// rule waiting for approval.
func TestRefusedSecretCommandReachesEveryList(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	root := t.TempDir()
	cfg := config.Config{}
	denied := []string{"Bash(cat go.mod)", "Bash(cat a)", "Bash(cat b)", "Bash(cat .env)"}

	found := false
	for _, g := range Proposal(root, cfg, denied) {
		for _, r := range g.Rules {
			if r.Rule != "Bash(cat:*)" {
				continue
			}
			found = true
			if g.Checked || g.ID != "secret" || r.Examples[0] != "Bash(cat .env)" {
				t.Errorf("proposal: group %s checked %v examples %q", g.ID, g.Checked, r.Examples)
			}
		}
	}
	if !found {
		t.Fatal("no Bash(cat:*) in the proposal")
	}

	other, _ := DeniedPermissions(root, cfg, []string{"Bash(cat go.mod)"}, denied...)
	if len(other) != 1 || other[0].Risk != RiskRisky || !slices.Contains(other[0].Examples, "Bash(cat .env)") {
		t.Errorf("another task's notice = %+v", other)
	}

	writeClaudeSettings(t, root, "settings.json", `{"permissions":{"allow":["Bash(cat *)","Bash(ls:*)"]}}`)
	for _, u := range Unapproved(root, cfg, denied...) {
		want := map[string]Risk{"Bash(cat *)": RiskRisky, "Bash(ls:*)": RiskRecommended}[u.Rule]
		if u.Risk != want {
			t.Errorf("unapproved %s = %s, want %s", u.Rule, u.Risk, want)
		}
	}

	// What the person approved stays approved.
	approveProject(t, root)
	for _, g := range Proposal(root, cfg, denied) {
		for _, r := range g.Rules {
			if r.Rule == "Bash(cat:*)" {
				t.Errorf("an approved rule is proposed again in %s", g.ID)
			}
		}
	}
	got, _ := DeniedPermissions(root, cfg, []string{"Bash(cat .env)"})
	if len(got) != 1 || !got[0].Granted {
		t.Errorf("an approved rule = %+v, want granted", got)
	}
}
