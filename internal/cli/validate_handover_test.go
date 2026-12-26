package cli

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// handoverRouter has a normal Claude and Codex route, two small routes and an
// opencode one; extra is appended to the first small route.
func handoverRouter(size, extra string) string {
	return "claude/sonnet:\n  backend: claude\n  cli_model: sonnet\n  tier: standard\n" +
		"codex/gpt:\n  backend: codex\n  cli_model: gpt-5\n  tier: standard\n" +
		"opencode/big:\n  backend: opencode\n  cli_model: x/big\n  tier: cheap\n" +
		"pi/other:\n  backend: pi\n  cli_model: x/other\n  tier: cheap\n" + size +
		"pi/qwen:\n  backend: pi\n  cli_model: x/qwen\n  tier: cheap\n" + size + extra
}

const smallSize = "  task_size: small\n"

func handoverProject(t *testing.T, routes, cfg string) string {
	t.Helper()
	root := t.TempDir()
	for name, body := range map[string]string{
		"tasks.json": `{"tasks":[{"id":"T1","phase":1,"title":"a task","model":"claude/sonnet",` +
			`"status":"todo","estimateHours":1,"dependencies":[]}]}`,
		".orchestrator/model_router.yaml": routes,
		".orchestrator/config.yaml":       cfg,
	} {
		path := filepath.Join(root, name)
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

// outputOf is what a command prints; its exit code is not what is asked here.
func outputOf(t *testing.T, root, command string, args ...string) string {
	t.Helper()
	out, _ := runOrch(t, "", append([]string{command, "--project-root", root, "--project-id", "p"}, args...)...)
	return out
}

func TestValidateHandoverTargets(t *testing.T) {
	for _, tc := range []struct {
		name   string
		routes string
		cfg    string
		// want are the messages of the errors; none means no handover error.
		want []string
	}{
		{name: "escalation to a small route",
			routes: handoverRouter(smallSize, "  escalation_model: pi/other\n"),
			want:   []string{"entry 'pi/qwen' has escalation_model 'pi/other', which is a task_size: small route"}},
		{name: "handover_to with no route",
			routes: handoverRouter(smallSize, ""),
			cfg:    "supervision:\n  handover_to: [claude/nope]\n",
			want:   []string{"supervision.handover_to names 'claude/nope', which is not a route in model_router.yaml"}},
		{name: "handover_to a small route",
			routes: handoverRouter(smallSize, ""),
			cfg:    "supervision:\n  handover_to: [claude/sonnet, pi/other]\n",
			want:   []string{"supervision.handover_to names 'pi/other', which is a task_size: small route"}},
		{name: "normal targets",
			routes: handoverRouter(smallSize, "  escalation_model: claude/sonnet\n"),
			cfg:    "supervision:\n  handover_to: [codex/gpt, opencode/big]\n"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := handoverProject(t, tc.routes, tc.cfg)
			out, err := runOrch(t, "", "validate", "--project-root", root, "--project-id", "p")
			for _, want := range tc.want {
				if !strings.Contains(out, want) {
					t.Errorf("output lacks %q:\n%s", want, out)
				}
			}
			if len(tc.want) > 0 {
				if err == nil || !strings.Contains(out, "1 error(s)") {
					t.Errorf("err = %v, want one error:\n%s", err, out)
				}
			} else if err != nil || strings.Contains(out, "handover") || strings.Contains(out, "escalation") {
				t.Errorf("err = %v, want nothing about the targets:\n%s", err, out)
			}
		})
	}
}

// F29: a project with no small route, or with no written target, is as before.
func TestHandoverChecksLeaveOtherProjectsAlone(t *testing.T) {
	// The doctor asks the CLIs on PATH and npm for versions: neither here.
	t.Setenv("PATH", t.TempDir())
	t.Setenv("ORCH_NO_UPDATE_CHECK", "1")

	t.Run("no small route", func(t *testing.T) {
		root := handoverProject(t, handoverRouter("", "  escalation_model: pi/other\n"), "")
		config := filepath.Join(root, ".orchestrator", "config.yaml")
		for _, command := range [][]string{{"validate"}, {"validate", "--json"}, {"doctor"}, {"doctor", "--json"}} {
			if err := os.WriteFile(config, nil, 0o600); err != nil {
				t.Fatal(err)
			}
			// The first run may leave files behind that the next one reads.
			outputOf(t, root, command[0], command[1:]...)
			before := outputOf(t, root, command[0], command[1:]...)
			written := "supervision:\n  handover_to: [claude/nope, pi/other, opencode/big]\n"
			if err := os.WriteFile(config, []byte(written), 0o600); err != nil {
				t.Fatal(err)
			}
			if after := outputOf(t, root, command[0], command[1:]...); after != before {
				t.Errorf("%v changed:\n%s\n---\n%s", command, before, after)
			}
		}
	})

	t.Run("nothing written", func(t *testing.T) {
		root := handoverProject(t, handoverRouter(smallSize, ""), "")
		for _, command := range [][]string{{"validate"}, {"validate", "--json"}, {"doctor"}, {"doctor", "--json"}} {
			if out := outputOf(t, root, command[0], command[1:]...); strings.Contains(out, "handover") {
				t.Errorf("%v speaks of hand-overs:\n%s", command, out)
			}
		}
	})
}

func TestDoctorRunsTheHandoverCheck(t *testing.T) {
	t.Setenv("PATH", t.TempDir())
	t.Setenv("ORCH_NO_UPDATE_CHECK", "1")
	root := handoverProject(t, handoverRouter(smallSize, ""), "supervision:\n  handover_to: [opencode/big]\n")
	if out := outputOf(t, root, "doctor"); !strings.Contains(out, "config.handover") ||
		!strings.Contains(out, "supervision.handover_to names 'opencode/big'") {
		t.Errorf("doctor:\n%s", out)
	}
}
