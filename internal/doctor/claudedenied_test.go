package doctor

import (
	"slices"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/config"
)

// The rules proposed for the calls a claude agent was denied: one
// `Bash(<program>:*)` per program a denied command line runs, the other tools
// by name, never a rule that allows every command.
func TestDeniedCallRules(t *testing.T) {
	for _, tc := range []struct {
		name   string
		denied []string
		want   []string
	}{
		{
			name:   "the run log's compound command: one rule per program, cd left out",
			denied: []string{"Bash(cd /srv/app && cat go.mod; grep -n foo main.go; ls -la)"},
			want:   []string{"Bash(cat:*)", "Bash(grep:*)", "Bash(ls:*)"},
		},
		{
			name:   "pipes, assignments and redirections",
			denied: []string{"Bash(GOFLAGS=-mod=mod go test ./... 2>&1 | tail -20)"},
			want:   []string{"Bash(go:*)", "Bash(tail:*)"},
		},
		{
			name:   "once each, in the order first seen, across calls",
			denied: []string{"Bash(ls src)", "Bash(cat a && ls b)", "Bash(ls)"},
			want:   []string{"Bash(ls:*)", "Bash(cat:*)"},
		},
		{
			name:   "other tools by name: an MCP tool, a web fetch",
			denied: []string{"mcp__github__create_issue", "WebFetch", "mcp__github__create_issue"},
			want:   []string{"mcp__github__create_issue", "WebFetch"},
		},
		{
			name:   "a bare Bash says nothing to allow but everything: no rule",
			denied: []string{"Bash", "Bash()", "Bash(   )"},
			want:   nil,
		},
		{
			name:   "programs that run other commands are not offered: allowing them allows anything",
			denied: []string{"Bash(sudo rm -rf /tmp/x)", "Bash(xargs grep foo)", "Bash(bash -c 'cat x')", "Bash(env FOO=1 make)", "Bash(npx prettier .)"},
			want:   nil,
		},
		{
			// claude matches a rule past these wrappers, so the rule is the
			// wrapped program's.
			name:   "a wrapper claude looks past gives the program it wraps",
			denied: []string{"Bash(timeout -k 2 5 curl x)", "Bash(time nice -n 5 make)", "Bash(nohup node a.js &)", "Bash(command ffmpeg -i a)"},
			want:   []string{"Bash(curl:*)", "Bash(make:*)", "Bash(node:*)", "Bash(ffmpeg:*)"},
		},
		{
			name:   "a for loop: the body's programs, never do and done",
			denied: []string{"Bash(for f in a b; do cat $f; done)"},
			want:   []string{"Bash(cat:*)"},
		},
		{
			name:   "if, elif, else, fi and while",
			denied: []string{"Bash(if ls a; then cat b; elif grep x c; then head d; else wc e; fi)", "Bash(while read l; do du $l; done < f)"},
			want:   []string{"Bash(ls:*)", "Bash(cat:*)", "Bash(grep:*)", "Bash(head:*)", "Bash(wc:*)", "Bash(du:*)"},
		},
		{
			name:   "case arms, functions and a called function",
			denied: []string{"Bash(case $x in a) cat a;; b|c) ls;; esac)", "Bash(function f { wc -l; }; f)", "Bash(g() { du .; }; g)", "Bash(for x in *; do case $x in *.go) head $x;; esac; done)"},
			want:   []string{"Bash(cat:*)", "Bash(ls:*)", "Bash(wc:*)", "Bash(du:*)", "Bash(head:*)"},
		},
		{
			name:   "subshells, tests and arithmetic",
			denied: []string{"Bash((test -f x && cat y))", "Bash([[ -f a && -d b ]] && ls)", "Bash(((i++)); wc f)"},
			want:   []string{"Bash(cat:*)", "Bash(ls:*)", "Bash(wc:*)"},
		},
		{
			name:   "assignments, and what a substitution runs",
			denied: []string{`Bash(D=$(mktemp -d) && S=x ffmpeg -i "$D/a")`, "Bash(echo \"n: $(wc -l < f)\" `date`)", "Bash(a=(x y); ls)", "Bash(echo $((1+2)) '$(rm x)')"},
			want:   []string{"Bash(mktemp:*)", "Bash(ffmpeg:*)", "Bash(wc:*)", "Bash(date:*)", "Bash(ls:*)"},
		},
		{
			name:   "comments and heredoc bodies are not commands",
			denied: []string{"Bash(cat > f <<'EOF'\nrm -rf x\ncurl y\nEOF\nls # then; rm z)"},
			want:   []string{"Bash(cat:*)", "Bash(ls:*)"},
		},
		{
			name:   "git by subcommand, whole only when it cannot be told",
			denied: []string{"Bash(git status && git push origin x)", "Bash(git -C d log)"},
			want:   []string{"Bash(git status:*)", "Bash(git push:*)", "Bash(git:*)"},
		},
		{
			// An agent allowed to run orch could grant itself rules.
			name:   "orch itself is never offered",
			denied: []string{"Bash(orch claude-permissions --yes)", "Bash(./bin/orch approve ocr)"},
			want:   nil,
		},
		{
			name:   "a program the shell would expand is not a rule",
			denied: []string{"Bash($EDITOR file)", "Bash(`which go` version)"},
			// The substitution itself runs `which`; what it prints names no rule.
			want: []string{"Bash(which:*)"},
		},
		{
			name:   "a path to a program is its own rule",
			denied: []string{"Bash(./scripts/check.sh --fast)"},
			want:   []string{"Bash(./scripts/check.sh:*)"},
		},
		{
			name:   "a tool name that is not a plain name is left out",
			denied: []string{"*", ""},
			want:   nil,
		},
		// #1035: the narrowest rule, the one file; claude matches a file
		// edit of any tool against Edit rules.
		{
			name: "a refused file call asks for that file only",
			denied: []string{"Edit(.npmrc)", "Write(.npmrc)", "Write(src/config/env.ts)", "NotebookEdit(notes/a.ipynb)",
				"Read(/work/shared/settings.toml)"},
			want: []string{"Edit(./.npmrc)", "Edit(src/config/env.ts)", "Edit(notes/a.ipynb)", "Read(//work/shared/settings.toml)"},
		},
		{
			name: "a path a rule would read as a pattern, or out of the folder, gives none",
			denied: []string{"Edit(app/[id]/page.tsx)", "Write(a*b)", "Read(../x)", "Write(~x)", "Edit(dir/)", "Read(/)",
				"Edit({a,b})", "Write(!x)"},
			want: nil,
		},
		{
			name:   "an event from before the path was recorded",
			denied: []string{"Edit", "Write"},
			want:   []string{"Edit", "Write"},
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			if got := DeniedCallRules(tc.denied); !slices.Equal(got, tc.want) {
				t.Errorf("DeniedCallRules(%q) = %q, want %q", tc.denied, got, tc.want)
			}
		})
	}
}

// Every rule DeniedCallRules proposes is one IsBlanketRule lets through, and
// the blanket ones are refused by name.
func TestIsBlanketRule(t *testing.T) {
	for _, rule := range []string{"", "  ", "Bash", "Bash(*)", "Bash(:*)", "Bash( *)", "*", "Bash(sudo:*)", "Bash(xargs:*)", "mcp__*", "Bash(orch:*)", "Bash(/usr/local/bin/orch:*)", "Bash(orch claude-permissions:*)", "Bash(npx:*)",
		"Edit(*)", "Edit(**)", "Edit(src/**)", "Read(//**)", "Edit(./**)", "Edit(../x)", "Read(~/**)", "Edit()", "Read(/)", "Read(//etc)", "Write(a.txt)"} {
		if !IsBlanketRule(rule) {
			t.Errorf("IsBlanketRule(%q) = false, want true", rule)
		}
	}
	for _, rule := range []string{"Bash(cat:*)", "Bash(go test:*)", "WebFetch", "mcp__github__create_issue", "mcp__orch",
		"Edit(./.npmrc)", "Edit(src/config/env.ts)", "Read(//work/shared/settings.toml)", "Read(~/.zshrc)", "Edit(app/(auth)/page.tsx)"} {
		if IsBlanketRule(rule) {
			t.Errorf("IsBlanketRule(%q) = true, want false", rule)
		}
	}
}

// #1035: a file rule says which file, and that it may not be enough.
func TestRefusedFileInTheProjectsProposal(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	rules, rest := DeniedPermissions(t.TempDir(), config.Config{},
		[]string{"Edit(.npmrc)", "Write(src/a.ts)", "Read(/srv/x.toml)"})
	var got []string
	for _, r := range rules {
		got = append(got, strings.Join([]string{r.Rule, r.Action, r.Group, r.Note}, "|"))
	}
	want := []string{
		"Edit(./.npmrc)|change .npmrc|secret|" + NoteMayRefuse,
		"Edit(src/a.ts)|change src/a.ts|edit|" + NoteMayRefuse,
		"Read(//srv/x.toml)|read /srv/x.toml|outside|",
	}
	if !slices.Equal(got, want) || len(rest) != 0 {
		t.Errorf("rules = %q, rest = %q, want %q", got, rest, want)
	}
}

// A rule made from a refused call hands the agent what claude held back, so
// none of those for one file arrives ticked, and one for a file that may hold
// secrets or settings is risky to read as to change.
func TestOneFileRulesNeverArriveTicked(t *testing.T) {
	t.Setenv("CLAUDE_CONFIG_DIR", t.TempDir())
	t.Setenv("HOME", t.TempDir())
	root := t.TempDir()
	cfg := config.Config{Guard: config.Guard{ProtectedPaths: []string{"deploy/"}}}
	want := map[string]string{
		"Read(.env)":                       "secret|risky",
		"Read(apps/web/.env)":              "secret|risky",
		"Edit(apps/web/.env)":              "secret|risky",
		"Read(pkg/.npmrc)":                 "secret|risky",
		"Read(certs/server.pem)":           "secret|risky",
		"Read(.claude/settings.json)":      "secret|risky",
		"Read(sub/.claude/settings.json)":  "secret|risky",
		"Write(sub/.claude/settings.json)": "secret|risky",
		"Read(deploy/prod.yml)":            "secret|risky",
		"Read(src/a.ts)":                   "file|decide",
		"Edit(src/a.ts)":                   "edit|decide",
		"Read(/srv/x.toml)":                "outside|risky",
	}
	for call, groupRisk := range want {
		rules, _ := DeniedPermissions(root, cfg, []string{call})
		if len(rules) != 1 {
			t.Errorf("%s: rules = %v, want one", call, rules)
			continue
		}
		if got := rules[0].Group + "|" + string(rules[0].Risk); got != groupRisk {
			t.Errorf("%s: %s = %s, want %s", call, rules[0].Rule, got, groupRisk)
		}
		if got := RuleRisk(root, cfg, rules[0].Rule); got == RiskRecommended {
			t.Errorf("%s: %s is recommended", call, rules[0].Rule)
		}
		for _, g := range Proposal(root, cfg, []string{call}) {
			for _, r := range g.Rules {
				if r.Rule == rules[0].Rule && g.Checked {
					t.Errorf("%s: %s arrives ticked in %q", call, r.Rule, g.ID)
				}
			}
		}
	}
	// A pattern is the project's own rule, and keeps its group.
	for _, rule := range []string{"Read(./**)", "Read(./src/**)", "Grep(./src/**)"} {
		if group, risk := groupOf(rule); group != "read" || risk != RiskRecommended {
			t.Errorf("%s = %s|%s, want read|recommended", rule, group, risk)
		}
	}
	// A dot folder anywhere in the path, whatever the tool that changes it.
	for _, rule := range []string{"Edit(sub/.claude/**)", "Edit(apps/.github/workflows/**)", "Write(apps/web/.env)"} {
		if _, risk := groupOf(rule); risk != RiskRisky {
			t.Errorf("%s = %s, want risky", rule, risk)
		}
	}
}
