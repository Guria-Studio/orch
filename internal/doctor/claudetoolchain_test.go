package doctor

import (
	"slices"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/grants"
)

// noUserClaudeSettings points claude's user settings at an empty directory,
// so the machine running the tests does not change what they see.
func noUserClaudeSettings(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("CLAUDE_CONFIG_DIR", dir)
	return dir
}

func TestToolchainPrograms(t *testing.T) {
	tests := map[string]struct {
		cfg  config.Config
		want []string
	}{
		"every program of a chain, once each": {
			cfg: config.Config{Verify: config.Verify{Commands: []string{
				"cd app && pnpm install && pnpm build",
				"docker compose up -d --wait; docker compose run --rm api pytest -q",
				"uv run pytest | tee out.txt",
			}}},
			want: []string{"pnpm", "docker", "uv", "tee"},
		},
		// The verify command #618's finding came from: arithmetic, assignments,
		// redirections and a subshell must not read as programs.
		"a compose verify command with shell around it": {
			cfg: config.Config{Verify: config.Verify{Commands: []string{
				"test ! -f scraper/pyproject.toml || (set -a && . ./.env.example && DIRECTUS_PORT=$((8100 + ${ORCH_TASK_SLOT:-0})) && set +a && " +
					"docker compose -p x-${ORCH_TASK_SLOT:-0} -f directus/docker-compose.yml down -v >/dev/null 2>&1; " +
					"bash directus/scripts/aplicar.sh && uv run --directory scraper pytest -q)",
			}}},
			want: []string{"docker", "bash", "uv"},
		},
		"app and e2e commands count, a repo script keeps its path": {
			cfg: config.Config{Verify: config.Verify{
				Commands: []string{"./scripts/check.sh"},
				App:      config.VerifyApp{Start: "docker compose up -d", Stop: "docker compose down"},
				E2E:      []string{"npx playwright test"},
			}},
			want: []string{"./scripts/check.sh", "docker", "npx"},
		},
		"separators inside quotes or $(...) do not split": {
			cfg: config.Config{Verify: config.Verify{Commands: []string{
				`sh -c 'pnpm i; pnpm build'`,
				`python3 -c "import x; x.run() | y" && echo "$(date; uname)"`,
			}}},
			want: []string{"sh", "python3"},
		},
		"an absolute path is a program": {
			cfg:  config.Config{Verify: config.Verify{Commands: []string{"/usr/local/bin/pnpm build"}}},
			want: []string{"/usr/local/bin/pnpm"},
		},
		"a program the shell expands is not one": {
			cfg: config.Config{Verify: config.Verify{Commands: []string{"$TOOL test", `"pnpm" build`}}},
		},
		"worktree_setup is orch's to run, not the agent's": {
			cfg: config.Config{Dispatch: config.Dispatch{WorktreeSetup: "make deps"}},
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			if got := ToolchainPrograms(t.TempDir(), tc.cfg); !slices.Equal(got, tc.want) {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

// With no verify.commands, the programs are those of the checks verify
// itself would detect and run.
func TestToolchainProgramsFallsBackToTheDetectedChecks(t *testing.T) {
	root := t.TempDir()
	writeFile(t, root, "go.mod", "module example.com/x\n\ngo 1.22\n")
	writeFile(t, root, "main_test.go", "package x\n")
	if got := ToolchainPrograms(root, config.Config{}); !slices.Contains(got, "go") {
		t.Errorf("got %q, want it to include go", got)
	}
}

func TestToolchainGaps(t *testing.T) {
	three := []string{"pnpm test", "docker compose up -d", "uv run pytest"}
	tests := map[string]struct {
		commands        []string
		project, user   string
		missing         []string
		refused, unread int
	}{
		"nothing allowed": {
			commands: three,
			missing:  []string{"Bash(pnpm test)", "Bash(docker compose up -d)", "Bash(uv run pytest)"},
		},
		"prefix, subcommand and space-form rules allow what they name": {
			commands: three,
			project:  `{"permissions":{"allow":["Bash(pnpm:*)","Bash(docker compose:*)"]}}`,
			user:     `{"permissions":{"allow":["Bash(uv *)"]}}`,
		},
		"a rule for a longer name is not a rule for this one": {
			commands: three,
			project:  `{"permissions":{"allow":["Bash(pnpmx:*)","Bash(docker:*)","Bash(uvx:*)"]}}`,
			missing:  []string{"Bash(pnpm test)", "Bash(uv run pytest)"},
		},
		"all of Bash": {
			commands: three,
			user:     `{"permissions":{"allow":["Bash"]}}`,
		},
		// #626 review: a subcommand's rule is not the whole program's.
		"a subcommand rule does not allow another subcommand": {
			commands: []string{"docker run --rm imagen"},
			project:  `{"permissions":{"allow":["Bash(docker compose:*)"]}}`,
			missing:  []string{"Bash(docker run --rm imagen)"},
		},
		"an exact rule allows that command only": {
			commands: []string{"pnpm test", "pnpm test --coverage"},
			project:  `{"permissions":{"allow":["Bash(pnpm test)"]}}`,
			missing:  []string{"Bash(pnpm test --coverage)"},
		},
		"grouping and redirections are not part of the command": {
			commands: []string{"(docker compose up -d --wait >/dev/null 2>&1)"},
			project:  `{"permissions":{"allow":["Bash(docker compose:*)"]}}`,
		},
		"deny wins over allow": {
			commands: []string{"docker run --rm imagen", "pnpm test"},
			user:     `{"permissions":{"allow":["Bash(*)"]}}`,
			project:  `{"permissions":{"deny":["Bash(docker:*)"]}}`,
			refused:  1,
		},
		"a deny in the user's settings counts": {
			commands: []string{"docker run --rm imagen"},
			project:  `{"permissions":{"allow":["Bash(docker:*)"]}}`,
			user:     `{"permissions":{"deny":["Bash(docker run:*)"]}}`,
			refused:  1,
		},
		// #626 review: claude weighs deny, then ask, then allow, and a
		// headless agent cannot answer an ask.
		"an ask rule wins over an allow for the same command": {
			commands: []string{"docker run --rm imagen", "docker compose up -d"},
			project:  `{"permissions":{"allow":["Bash(docker:*)"],"ask":["Bash(docker run:*)"]}}`,
			refused:  1,
		},
		"an ask in the user's settings counts": {
			commands: []string{"pnpm test"},
			project:  `{"permissions":{"allow":["Bash(pnpm:*)"]}}`,
			user:     `{"permissions":{"ask":["Bash(pnpm test)"]}}`,
			refused:  1,
		},
		"an ask rule this check cannot read is taken as asking": {
			commands: []string{"pnpm test --coverage"},
			project:  `{"permissions":{"allow":["Bash(*)"],"ask":["Bash(pnpm *--coverage)"]}}`,
			refused:  1,
		},
		"an allow rule this check cannot read certifies nothing": {
			commands: []string{"docker compose up"},
			project:  `{"permissions":{"allow":["Bash(docker * up)"]}}`,
			missing:  []string{"Bash(docker compose up)"},
		},
		"a deny rule this check cannot read is taken as denying": {
			commands: []string{"docker run --privileged imagen"},
			project:  `{"permissions":{"allow":["Bash(*)"],"deny":["Bash(docker *--privileged*)"]}}`,
			refused:  1,
		},
		// The verify command #618's finding came from, fully allowed: its
		// assignments, arithmetic and subshell leave nothing unread.
		"a compose verify command with shell around it": {
			commands: []string{"test ! -f scraper/pyproject.toml || (set -a && . ./.env.example && DIRECTUS_PORT=$((8100 + ${ORCH_TASK_SLOT:-0})) && set +a && " +
				"docker compose -p x-${ORCH_TASK_SLOT:-0} -f directus/docker-compose.yml down -v >/dev/null 2>&1; " +
				"bash directus/scripts/aplicar.sh && uv run --directory scraper pytest -q)"},
			project: `{"permissions":{"allow":["Bash(docker compose:*)","Bash(bash directus/scripts/aplicar.sh)","Bash(uv run:*)"]}}`,
		},
		"a command the shell expands cannot be checked": {
			commands: []string{"$TOOL test"},
			project:  `{"permissions":{"allow":["Bash(*)"]}}`,
			unread:   1,
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			userDir := noUserClaudeSettings(t)
			t.Setenv("HOME", t.TempDir())
			root := t.TempDir()
			if tc.project != "" {
				writeClaudeSettings(t, root, "settings.json", tc.project)
			}
			if tc.user != "" {
				writeFile(t, userDir, "settings.json", tc.user)
			}
			approveApprovable(t, root)
			got := ToolchainGaps(root, config.Config{Verify: config.Verify{Commands: tc.commands}})
			if !slices.Equal(got.Missing, tc.missing) || len(got.Refused) != tc.refused || len(got.Unread) != tc.unread {
				t.Errorf("got %+v, want missing %q, %d refused, %d unread", got, tc.missing, tc.refused, tc.unread)
			}
		})
	}
}

// approveApprovable approves every rule of the project's that can be.
func approveApprovable(t *testing.T, root string) {
	t.Helper()
	path, err := grants.Path()
	if err != nil {
		t.Fatal(err)
	}
	var ids []string
	for _, it := range grants.Items(root, false) {
		if it.Kind == grants.KindRule && it.Reason == "" {
			ids = append(ids, it.ID)
		}
	}
	if len(ids) == 0 {
		return
	}
	if err := grants.Approve(path, root, ids, false, "cli", testNow); err != nil {
		t.Fatal(err)
	}
}

func TestCheckClaudeToolchain(t *testing.T) {
	noUserClaudeSettings(t)
	t.Setenv("HOME", t.TempDir())
	root := t.TempDir()
	cfg := config.Config{Verify: config.Verify{Commands: []string{"pnpm build"}}}

	if c := CheckClaudeToolchain(root, cfg, false); c.Status != StatusSkip {
		t.Errorf("no claude route: %+v, want skip", c)
	}
	if c := CheckClaudeToolchain(root, config.Config{}, true); c.Status != StatusSkip {
		t.Errorf("no commands: %+v, want skip", c)
	}
	c := CheckClaudeToolchain(root, cfg, true)
	if c.Status != StatusWarn || !strings.Contains(c.Detail, "Bash(pnpm build)") || !strings.Contains(c.Remediation, ClaudePermissionsCommand) {
		t.Errorf("missing rule: %+v, want warn naming Bash(pnpm build) and %s", c, ClaudePermissionsCommand)
	}
	writeClaudeSettings(t, root, "settings.json", `{"permissions":{"allow":["Bash(pnpm:*)"]}}`)
	approveApprovable(t, root)
	if c := CheckClaudeToolchain(root, cfg, true); c.Status != StatusOK {
		t.Errorf("rule present: %+v, want ok", c)
	}

	writeClaudeSettings(t, root, "settings.json", `{"permissions":{"allow":["Bash(*)"],"deny":["Bash(pnpm build:*)"]}}`)
	if c := CheckClaudeToolchain(root, cfg, true); c.Status != StatusWarn || !strings.Contains(c.Detail, "`pnpm build` (deny Bash(pnpm build:*))") || !strings.Contains(c.Remediation, "deny") {
		t.Errorf("denied: %+v, want warn naming the command and the deny rule", c)
	}
	writeClaudeSettings(t, root, "settings.json", `{"permissions":{"allow":["Bash(pnpm:*)"],"ask":["Bash(pnpm build)"]}}`)
	if c := CheckClaudeToolchain(root, cfg, true); c.Status != StatusWarn || !strings.Contains(c.Detail, "`pnpm build` (ask Bash(pnpm build))") || !strings.Contains(c.Remediation, "ask") {
		t.Errorf("asked: %+v, want warn naming the command and the ask rule", c)
	}

	writeClaudeSettings(t, root, "settings.json", `{"permissions":{"allow":["Bash(*)"]}}`)
	unread := config.Config{Verify: config.Verify{Commands: []string{"pnpm build", "$TOOL test"}}}
	if c := CheckClaudeToolchain(root, unread, true); c.Status == StatusOK || !strings.Contains(c.Detail, "$TOOL test") {
		t.Errorf("unreadable command: %+v, want no ok and the command named", c)
	}
}

func TestClaudeToolchainIsAPermissionsCheck(t *testing.T) {
	checks := []Check{{Name: "claude.toolchain"}}
	SetSections(checks)
	if checks[0].Section != "permissions" {
		t.Errorf("section = %q, want permissions", checks[0].Section)
	}
}
