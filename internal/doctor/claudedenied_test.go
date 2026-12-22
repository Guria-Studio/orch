package doctor

import (
	"slices"
	"testing"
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
			denied: []string{"Bash(sudo rm -rf /tmp/x)", "Bash(xargs grep foo)", "Bash(bash -c 'cat x')", "Bash(env FOO=1 make)", "Bash(timeout 5 curl x)"},
			want:   nil,
		},
		{
			name:   "a program the shell would expand is not a rule",
			denied: []string{"Bash($EDITOR file)", "Bash(`which go` version)"},
			want:   nil,
		},
		{
			name:   "a path to a program is its own rule",
			denied: []string{"Bash(./scripts/check.sh --fast)"},
			want:   []string{"Bash(./scripts/check.sh:*)"},
		},
		{
			name:   "a tool name that is not a plain name is left out",
			denied: []string{"Read(/etc/passwd)", "*", ""},
			want:   nil,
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
	for _, rule := range []string{"", "  ", "Bash", "Bash(*)", "Bash(:*)", "Bash( *)", "*", "Bash(sudo:*)", "Bash(xargs:*)", "mcp__*"} {
		if !IsBlanketRule(rule) {
			t.Errorf("IsBlanketRule(%q) = false, want true", rule)
		}
	}
	for _, rule := range []string{"Bash(cat:*)", "Bash(go test:*)", "WebFetch", "mcp__github__create_issue", "mcp__orch"} {
		if IsBlanketRule(rule) {
			t.Errorf("IsBlanketRule(%q) = true, want false", rule)
		}
	}
}
