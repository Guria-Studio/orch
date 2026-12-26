package providers

import (
	"encoding/json"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/model"
)

// skillsLaunch is the launch of one backend with every option its adapter
// takes: what a normal route runs, and what a small one adds at the end.
type skillsLaunch struct {
	req    Request
	normal []string
	// answer is SkillsOff's, and added the arguments a small route puts after
	// normal: nothing may follow them, so a flag that takes a list
	// (claude's --disallowedTools) has nothing to swallow.
	answer string
	added  []string
	// env and smallEnv are what an EnvProvider sets, for a normal and for a
	// small route.
	env, smallEnv []string
}

// skillsLaunches has one entry per backend of model.Backends. The arguments
// that turn skills off were measured in F28: each CLI ran against a local
// fake server with marker skills, except muse, which is from its --help.
func skillsLaunches() map[model.Backend]skillsLaunch {
	budget := 5.0
	return map[model.Backend]skillsLaunch{
		model.BackendClaude: {
			req: Request{
				Route: model.RouteEntry{CLIModel: "opus"}, SessionID: "s",
				Settings: `{"permissions":{"deny":["Bash(git push)"]}}`, BudgetUSD: &budget,
			},
			normal: []string{
				"claude", "-p", "--output-format", "stream-json", "--verbose", "--model", "opus",
				"--session-id", "s", "--add-dir", ".", "--permission-mode", "acceptEdits",
				"--settings", `{"permissions":{"deny":["Bash(git push)"]}}`, "--max-budget-usd", "5.0",
			},
			answer: "all",
			added:  []string{"--disable-slash-commands", "--disallowedTools", "Workflow"},
		},
		model.BackendCodex: {
			req: Request{
				Route:      model.RouteEntry{CLIModel: "gpt-6-astra", Effort: strptr("low"), ServiceTier: strptr("default")},
				OutputPath: "/logs/T1.codex.json", WritableDirs: []string{"/state"},
			},
			normal: []string{
				"codex", "exec", "--skip-git-repo-check", "--json", "-o", "/logs/T1.codex.json",
				"-C", ".", "--approve-for-me", "-m", "gpt-6-astra",
				"-c", `mcp_servers.orch.command="orch"`,
				"-c", `mcp_servers.orch.args=["mcp"]`,
				"-c", `mcp_servers.orch.env_vars=["ORCH_PROJECT_ROOT","ORCH_PROJECT_ID"]`,
				"-c", `model_reasoning_effort="low"`, "-c", `service_tier="default"`,
				"--add-dir", "/state",
			},
			answer: "all",
			added:  []string{"-c", "skills.include_instructions=false"},
		},
		model.BackendOpencode: {
			req:    Request{Route: model.RouteEntry{CLIModel: "deepseek/deepseek-v4-flash"}},
			normal: []string{"opencode", "run", "--format", "json", "--model", "deepseek/deepseek-v4-flash", "--auto", "--standalone"},
			answer: "all",
			env:    []string{`OPENCODE_CONFIG_CONTENT={"mcp":{"orch":{"command":["orch","mcp"],"enabled":true,"type":"local"}}}`},
			smallEnv: []string{`OPENCODE_CONFIG_CONTENT={"mcp":{"orch":{"command":["orch","mcp"],"enabled":true,"type":"local"}},` +
				`"permissions":[{"action":"skill","effect":"deny","resource":"*"}]}`},
		},
		model.BackendGemini: {
			req:    Request{Route: model.RouteEntry{CLIModel: "gemini-2.5-flash"}, PromptText: "do it", StreamJSON: true},
			normal: []string{"gemini", "-p", "do it", "--model", "gemini-2.5-flash", "--output-format", "stream-json"},
			answer: "none",
		},
		model.BackendAgy: {
			req: Request{
				Route:      model.RouteEntry{CLIModel: "gemini-3.7-flash", Agent: strptr("a"), Effort: strptr("low")},
				PromptText: "do it",
			},
			normal: []string{
				"agy", "--output-format", "json", "--agent", "a", "--model", "gemini-3.7-flash",
				"--effort", "low", "--print", "do it",
			},
			answer: "none",
		},
		model.BackendMuse: {
			req: Request{
				Route: model.RouteEntry{CLIModel: "muse-wonder-1.0", Effort: strptr("low")},
				Cwd:   "/w", PromptPath: "/p.md",
			},
			normal: []string{
				"muse", "exec", "--json", "--prompt-file", "/p.md", "--workspace", "/w", "--worktree", "off",
				"--approval-mode", "never", "--disable-request-user-input", "--disable-sandbox",
				"--model", "muse-wonder-1.0", "--reasoning-effort", "low",
			},
			answer: "partial",
			added:  []string{"--no-foreign-personal-context"},
		},
		model.BackendPi: {
			req:    Request{Route: model.RouteEntry{CLIModel: "ollama/qwen3-coder", Effort: strptr("low")}},
			normal: []string{"pi", "--mode", "json", "--no-extensions", "--model", "ollama/qwen3-coder", "--thinking", "low"},
			answer: "all",
			added:  []string{"--no-skills"},
		},
		model.BackendACP: {
			req:    Request{Route: model.RouteEntry{CLIModel: "codex-acp", Effort: strptr("low")}, ConfigPath: "/c.yaml"},
			normal: []string{"orch", "acp", "run", "--config", "/c.yaml", "--agent", "codex-acp", "--effort", "low"},
			answer: "none",
		},
	}
}

// launchOf is the argv and the extra environment the adapter of b gives req,
// on a route that takes small tasks or on a normal one.
func launchOf(t *testing.T, b model.Backend, req Request, small bool) (argv, env []string) {
	t.Helper()
	p, err := Get(b)
	if err != nil {
		t.Fatal(err)
	}
	req.Route.Backend = b
	if small {
		req.Route.TaskSize = strptr(model.TaskSizeSmall)
	}
	if ep, ok := p.(EnvProvider); ok {
		if env, err = ep.Env(req, nil); err != nil {
			t.Fatal(err)
		}
	}
	return p.Argv(req), env
}

// F28: a route with `task_size: small` launches its CLI with skills off, and
// what the adapters do is what SkillsOff says they do. A route without the
// field runs exactly what it ran before.
func TestASmallRouteTurnsSkillsOffWhereTheCLICan(t *testing.T) {
	launches := skillsLaunches()
	for _, b := range model.Backends {
		t.Run(string(b), func(t *testing.T) {
			want, ok := launches[b]
			if !ok {
				t.Fatalf("no launch for %s: say in skillsLaunches what a small route adds to it", b)
			}
			if got := SkillsOff(b); got != want.answer {
				t.Errorf("SkillsOff = %q, want %q", got, want.answer)
			}

			argv, env := launchOf(t, b, want.req, false)
			assertArgv(t, argv, want.normal)
			if !slices.Equal(env, want.env) {
				t.Errorf("a normal route's environment = %q, want %q", env, want.env)
			}

			smallArgv, smallEnv := launchOf(t, b, want.req, true)
			assertArgv(t, smallArgv, slices.Concat(want.normal, want.added))
			wantEnv := want.smallEnv
			if wantEnv == nil {
				wantEnv = want.env
			}
			if !slices.Equal(smallEnv, wantEnv) {
				t.Errorf("a small route's environment = %q, want %q", smallEnv, wantEnv)
			}

			changed := !slices.Equal(argv, smallArgv) || !slices.Equal(env, smallEnv)
			if off := SkillsOff(b) != SkillsOffNone; changed != off {
				t.Errorf("a small route changes the launch: %v, but SkillsOff says %q", changed, SkillsOff(b))
			}
		})
	}
}

func TestSkillsOffOfAnUnknownBackend(t *testing.T) {
	if got := SkillsOff("someone-else"); got != SkillsOffNone {
		t.Errorf("SkillsOff = %q, want %q: orch turns off nothing it does not know", got, SkillsOffNone)
	}
}

// opencodeConfig is what OpencodeProvider.Env makes of the operator's config.
func opencodeConfig(t *testing.T, env []string, err error) map[string]any {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
	if len(env) != 1 || !strings.HasPrefix(env[0], "OPENCODE_CONFIG_CONTENT=") {
		t.Fatalf("env = %q, want OPENCODE_CONFIG_CONTENT", env)
	}
	return jsonObject(t, strings.TrimPrefix(env[0], "OPENCODE_CONFIG_CONTENT="))
}

func jsonObject(t *testing.T, s string) map[string]any {
	t.Helper()
	var v map[string]any
	if err := json.Unmarshal([]byte(s), &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func smallOpencode() Request {
	return Request{Route: model.RouteEntry{
		Backend: model.BackendOpencode, CLIModel: "m", TaskSize: strptr(model.TaskSizeSmall),
	}}
}

// opencode applies the last rule that matches, so orch's goes after the
// operator's own, one that allows a skill included. Nothing else they set is
// touched, the older `permission` key included.
func TestOpencodeSkillRuleGoesLastAndKeepsTheOperatorsConfig(t *testing.T) {
	const operator = `{"theme":"x","permission":{"skill":"allow","bash":"deny"},` +
		`"permissions":[{"action":"bash","resource":"rm *","effect":"deny"},{"action":"skill","resource":"*","effect":"allow"}],` +
		`"mcp":{"other":{"type":"local","command":["x"]}}}`
	const mcp = `"mcp":{"other":{"type":"local","command":["x"]},"orch":{"type":"local","command":["orch","mcp"],"enabled":true}}}`
	inherited := []string{"OPENCODE_CONFIG_CONTENT=" + operator}

	env, err := OpencodeProvider{}.Env(smallOpencode(), inherited)
	want := jsonObject(t, `{"theme":"x","permission":{"skill":"allow","bash":"deny"},`+
		`"permissions":[{"action":"bash","resource":"rm *","effect":"deny"},{"action":"skill","resource":"*","effect":"allow"},`+
		`{"action":"skill","resource":"*","effect":"deny"}],`+mcp)
	if got := opencodeConfig(t, env, err); !reflect.DeepEqual(got, want) {
		t.Errorf("a small route's config = %v\nwant %v", got, want)
	}

	env, err = OpencodeProvider{}.Env(Request{}, inherited)
	want = jsonObject(t, `{"theme":"x","permission":{"skill":"allow","bash":"deny"},`+
		`"permissions":[{"action":"bash","resource":"rm *","effect":"deny"},{"action":"skill","resource":"*","effect":"allow"}],`+mcp)
	if got := opencodeConfig(t, env, err); !reflect.DeepEqual(got, want) {
		t.Errorf("a normal route's config = %v\nwant %v", got, want)
	}
}

// The order of what the operator wrote is part of their rules: a small route
// adds its own at the end of the list and moves nothing, neither the rules nor
// the keys of the config or of a rule.
func TestOpencodeSkillRuleLeavesTheOperatorsRulesAsWritten(t *testing.T) {
	const (
		head  = `{"zeta":1,"permission":{"edit":{"src/**":"allow","*.env":"deny"}},`
		rules = `"permissions":[{"resource":"*","effect":"ask","action":"bash"},` +
			`{"resource":"rm *","effect":"deny","action":"bash"},` +
			`{"resource":"*","effect":"allow","action":"skill"}`
		tail = `],"alpha":2`
	)
	env, err := OpencodeProvider{}.Env(smallOpencode(), []string{"OPENCODE_CONFIG_CONTENT=" + head + rules + tail + `}`})
	if err != nil {
		t.Fatal(err)
	}
	want := "OPENCODE_CONFIG_CONTENT=" + head + rules +
		`,{"action":"skill","effect":"deny","resource":"*"}` + tail +
		`,"mcp":{"orch":{"command":["orch","mcp"],"enabled":true,"type":"local"}}}`
	if len(env) != 1 || env[0] != want {
		t.Errorf("env  = %q\nwant = %q", env, want)
	}
}

func TestOpencodeSkillRuleInAnEmptyList(t *testing.T) {
	for _, v := range []string{`[]`, "[ \n ]"} {
		env, err := OpencodeProvider{}.Env(smallOpencode(), []string{`OPENCODE_CONFIG_CONTENT={"permissions":` + v + `}`})
		want := []any{map[string]any{"action": "skill", "resource": "*", "effect": "deny"}}
		if cfg := opencodeConfig(t, env, err); !reflect.DeepEqual(cfg["permissions"], want) {
			t.Errorf("%q: permissions = %v, want %v", v, cfg["permissions"], want)
		}
	}
}

// A `permissions` orch cannot add its rule to fails the dispatch and says what
// to fix, as `mcp` does. A normal route adds no rule, so it does not look.
func TestOpencodeRefusesPermissionsThatAreNotAList(t *testing.T) {
	for _, v := range []string{`{"skill":"allow"}`, `"deny"`, `null`} {
		inherited := []string{`OPENCODE_CONFIG_CONTENT={"permissions":` + v + `}`}
		_, err := OpencodeProvider{}.Env(smallOpencode(), inherited)
		if err == nil || !strings.Contains(err.Error(), "OPENCODE_CONFIG_CONTENT") || !strings.Contains(err.Error(), `"permissions"`) {
			t.Errorf("%s: err = %v, want one naming OPENCODE_CONFIG_CONTENT and its \"permissions\"", v, err)
		}
		if _, err := (OpencodeProvider{}).Env(Request{}, inherited); err != nil {
			t.Errorf("%s: a normal route fails: %v", v, err)
		}
	}
}

// `orch ci review` runs opencode read-only in an empty directory: it is not a
// small task, and its config gets no rule about skills.
func TestOpencodeEnvWithoutOrchMCPHasNoSkillRule(t *testing.T) {
	env, err := OpencodeEnvWithoutOrchMCP(nil)
	if cfg := opencodeConfig(t, env, err); cfg["permissions"] != nil {
		t.Errorf("permissions = %v, want none", cfg["permissions"])
	}
	env, err = OpencodeEnvWithoutOrchMCP([]string{
		`OPENCODE_CONFIG_CONTENT={"permissions":[{"action":"bash","resource":"*","effect":"deny"}]}`})
	want := []any{map[string]any{"action": "bash", "resource": "*", "effect": "deny"}}
	if cfg := opencodeConfig(t, env, err); !reflect.DeepEqual(cfg["permissions"], want) {
		t.Errorf("permissions = %v, want the operator's own, %v", cfg["permissions"], want)
	}
}
