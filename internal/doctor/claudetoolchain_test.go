package doctor

import (
	"slices"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/config"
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

func TestMissingToolchainRules(t *testing.T) {
	cfg := config.Config{Verify: config.Verify{Commands: []string{"pnpm test", "docker compose up -d", "uv run pytest"}}}
	tests := map[string]struct {
		project, user string
		want          []string
	}{
		"nothing allowed": {
			want: []string{"Bash(pnpm:*)", "Bash(docker:*)", "Bash(uv:*)"},
		},
		"exact, narrower and space-form rules all count": {
			project: `{"permissions":{"allow":["Bash(pnpm:*)","Bash(docker compose:*)"]}}`,
			user:    `{"permissions":{"allow":["Bash(uv *)"]}}`,
		},
		"a rule for a longer name is not a rule for this one": {
			project: `{"permissions":{"allow":["Bash(pnpmx:*)","Bash(docker:*)","Bash(uvx:*)"]}}`,
			want:    []string{"Bash(pnpm:*)", "Bash(uv:*)"},
		},
		"all of Bash": {
			project: `{"permissions":{"allow":["Bash"]}}`,
		},
	}
	for name, tc := range tests {
		t.Run(name, func(t *testing.T) {
			userDir := noUserClaudeSettings(t)
			root := t.TempDir()
			if tc.project != "" {
				writeClaudeSettings(t, root, "settings.json", tc.project)
			}
			if tc.user != "" {
				writeFile(t, userDir, "settings.json", tc.user)
			}
			if got := MissingToolchainRules(root, cfg); !slices.Equal(got, tc.want) {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}

func TestCheckClaudeToolchain(t *testing.T) {
	noUserClaudeSettings(t)
	root := t.TempDir()
	cfg := config.Config{Verify: config.Verify{Commands: []string{"pnpm build"}}}

	if c := CheckClaudeToolchain(root, cfg, false); c.Status != StatusSkip {
		t.Errorf("no claude route: %+v, want skip", c)
	}
	if c := CheckClaudeToolchain(root, config.Config{}, true); c.Status != StatusSkip {
		t.Errorf("no commands: %+v, want skip", c)
	}
	c := CheckClaudeToolchain(root, cfg, true)
	if c.Status != StatusWarn || !strings.Contains(c.Detail, "Bash(pnpm:*)") || !strings.Contains(c.Remediation, ClaudePermissionsCommand) {
		t.Errorf("missing rule: %+v, want warn naming Bash(pnpm:*) and %s", c, ClaudePermissionsCommand)
	}
	writeClaudeSettings(t, root, "settings.json", `{"permissions":{"allow":["Bash(pnpm:*)"]}}`)
	if c := CheckClaudeToolchain(root, cfg, true); c.Status != StatusOK {
		t.Errorf("rule present: %+v, want ok", c)
	}
}

func TestClaudeToolchainIsAPermissionsCheck(t *testing.T) {
	checks := []Check{{Name: "claude.toolchain"}}
	SetSections(checks)
	if checks[0].Section != "permissions" {
		t.Errorf("section = %q, want permissions", checks[0].Section)
	}
}
