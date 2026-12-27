package acpgate

import (
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/approvals"
	"github.com/Guria-Studio/orch/internal/grants"
)

// hideRecords makes the personal files unreadable, as a sandbox does.
func hideRecords(t *testing.T) {
	t.Helper()
	if os.Geteuid() == 0 {
		t.Skip("root reads every file")
	}
	for _, path := range []func() (string, error){grants.Path, approvals.Path} {
		p, err := path()
		if err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(p, 0); err != nil && !os.IsNotExist(err) {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(p, 0o600) })
	}
}

// The bridge of a sandboxed dispatch cannot read the records: it goes by the
// pin the engine checked, for exactly the command it is about to start.
func TestTheHandedPinStandsInForUnreadableRecords(t *testing.T) {
	for name, answered := range map[string]bool{"answered": true, "never answered": false} {
		t.Run(name, func(t *testing.T) {
			root := project(t)
			pin := look(t, root).Pin
			if answered {
				answer(t, root)
				if err := Approve(ctx, root, "fake", pin); err != nil {
					t.Fatal(err)
				}
			} else {
				// A record that exists, of another folder.
				other := t.TempDir()
				git(t, other, "init", "-q")
				answer(t, other)
			}
			hideRecords(t)
			argv := []string{"fake-agent", "acp"}
			if a := Check(ctx, root, root, "fake", argv); a.HeldWith(pin) || !a.HeldWith("") || !a.HeldWith("other") {
				t.Errorf("handed %v, none %v", a.HeldWith(pin), a.HeldWith(""))
			}
			if a := Check(ctx, root, root, "fake", append(argv, "--yolo")); !a.HeldWith(pin) {
				t.Error("the pin of another command was taken")
			}
		})
	}
}

// Records that can be read decide, whatever was handed.
func TestAHandedPinOpensNothingWhereRecordsAreRead(t *testing.T) {
	root := project(t)
	answer(t, root)
	if a := look(t, root); !a.HeldWith(a.Pin) {
		t.Error("an unapproved agent started on a handed pin")
	}
}

// An interpreter, a shell, a build tool or a package manager is approvable
// only when what runs is outside the project.
func TestCommandsThatMayRunTheProjectCannotBeApproved(t *testing.T) {
	root := project(t)
	outside := filepath.Join(t.TempDir(), "agent.js")
	write(t, outside, "x")
	for _, command := range []string{
		`[node, "."]`, `[node, agent]`, `[node, "-r./hook.js"]`, `[npm, start]`, `[make, agent]`, `[go, run, "."]`,
		`[bun, run, agent]`, `[env, "NODE_OPTIONS=--require=./hook.js", node]`, `[python3.12, -m, agent]`,
		`[/usr/bin/node]`, "[node, -r, hook, '" + outside + "']", `[sh, -c, "make agent"]`,
		`[pnpm, run, agent]`, `[yarn, agent]`, `[npx, -p, "a@1.0.0", agent]`,
		"[bun, '" + outside + "']", "[deno, '" + outside + "']", "[tsx, '" + outside + "']",
		"[ts-node, '" + outside + "']", "[lua, '" + outside + "']", "[lua5.4, '" + outside + "']", `[npx, "file:agent"]`, `[uvx, --from, "x", y]`,
		"[sudo, '" + outside + "']",
	} {
		agents(t, root, command)
		a := look(t, root)
		if a.ProblemCode != "unverifiable_command" || a.Pin != "" || a.ProblemParams["program"] == "" {
			t.Errorf("%s: code %q %v pin %q", command, a.ProblemCode, a.ProblemParams, a.Pin)
		}
	}
	for _, command := range []string{`[npx, agent]`, `[npx, -y, "agent@latest"]`, `[bunx, "@a/agent@^1.0.0"]`, `[uvx, agent]`, `[pnpm, dlx, "agent@1"]`} {
		agents(t, root, command)
		if a := look(t, root); a.ProblemCode != "no_fixed_version" || a.ProblemParams["package"] == "" {
			t.Errorf("%s: code %q %v", command, a.ProblemCode, a.ProblemParams)
		}
	}
	for command, may := range map[string]bool{
		"[node, '" + outside + "', acp]": false, "[sh, '" + outside + "']": false, "[java, -jar, '" + outside + "']": false,
		`[npx, -y, "@a/agent@1.2.3", --acp]`: false, `[uvx, "agent==0.10.66", -x]`: false, `[uvx, "agent@0.1.44", acp]`: false,
		`[bunx, "agent@1.0.0-rc.1"]`: false, `[pnpm, dlx, "agent@1.0.0"]`: false,
		`[fake-agent, acp]`: true, "['" + outside + "']": true,
	} {
		agents(t, root, command)
		a := look(t, root)
		if a.Problem != "" || a.Pin == "" || a.MayRunProjectFiles != may {
			t.Errorf("%s: %q may %v", command, a.Problem, a.MayRunProjectFiles)
		}
		warned := strings.HasSuffix(a.Sentence, "orch cannot know whether this program runs files of the project.")
		if warned != may {
			t.Errorf("%s: sentence %q", command, a.Sentence)
		}
	}
}

// ACP has an answer of its own: any decision on an agent holds the unapproved
// ones of the folder, and says nothing about claude's permissions.
func TestADecisionOnAnACPAgentHoldsTheUnapproved(t *testing.T) {
	for name, decide := range map[string]func(root string){
		"approve then another command": func(root string) {
			if err := Approve(ctx, root, "fake", look(t, root).Pin); err != nil {
				t.Fatal(err)
			}
			agents(t, root, `[fake-agent, acp, --yolo]`)
		},
		"revoke": func(root string) {
			if err := Revoke(root, "fake"); err != nil {
				t.Fatal(err)
			}
		},
		"leave": func(root string) {
			if err := Leave(ctx, root, "", []string{"fake"}); err != nil {
				t.Fatal(err)
			}
			if a := look(t, root); !a.Left {
				t.Error("not said as left")
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			root := project(t)
			decide(root)
			if a := look(t, root); !a.Required || !a.Held() {
				t.Errorf("after deciding: %+v", a)
			}
			if Required(root) {
				t.Error("claude's permissions count as answered")
			}
		})
	}
}

func TestLeftIsOfOneCommand(t *testing.T) {
	root := project(t)
	if err := Approve(ctx, root, "fake", look(t, root).Pin); err != nil {
		t.Fatal(err)
	}
	if err := Leave(ctx, root, "", []string{"fake"}); err != nil {
		t.Fatal(err)
	}
	if a := look(t, root); !a.Left || a.Approved {
		t.Fatalf("leaving an approved agent: %+v", a)
	}
	agents(t, root, `[fake-agent, acp, --yolo]`)
	if a := look(t, root); a.Left {
		t.Error("another command is left too")
	}
	agents(t, root, `[fake-agent, acp]`)
	if err := Approve(ctx, root, "fake", look(t, root).Pin); err != nil {
		t.Fatal(err)
	}
	if a := look(t, root); a.Left || !a.Approved {
		t.Errorf("approved after leaving: %+v", a)
	}
}

// Two agents run with one command are two approvals.
func TestThePinNamesTheAgent(t *testing.T) {
	root := project(t)
	write(t, filepath.Join(root, ".orchestrator", "config.yaml"),
		"acp:\n  agents:\n    fake: [fake-agent, acp]\n    other: [fake-agent, acp]\n")
	a := Check(ctx, root, root, "fake", []string{"fake-agent", "acp"})
	b := Check(ctx, root, root, "other", []string{"fake-agent", "acp"})
	if a.Pin == "" || a.Pin == b.Pin {
		t.Errorf("pins %q %q", a.Pin, b.Pin)
	}
}

// Leaving is always possible, or a run could never start: what cannot be
// pinned is left by its id, until it can be pinned.
func TestWhatCannotBeApprovedCanBeLeft(t *testing.T) {
	for _, command := range []string{`[node, "."]`, `[./demo]`, `[npx, agent]`, `[]`} {
		t.Run(command, func(t *testing.T) {
			root := project(t)
			agents(t, root, command)
			if err := Leave(ctx, root, "", []string{"fake"}); err != nil {
				t.Fatal(err)
			}
			if a := look(t, root); !a.Left || !a.Held() || a.Problem == "" {
				t.Errorf("%+v", a)
			}
			agents(t, root, `[fake-agent, acp]`)
			if a := look(t, root); a.Left || !a.Held() {
				t.Errorf("pinnable now: %+v", a)
			}
		})
	}
}

func TestLeavingSeveralAgents(t *testing.T) {
	root := project(t)
	write(t, filepath.Join(root, ".orchestrator", "config.yaml"),
		"acp:\n  agents:\n    fake: [fake-agent]\n    other: [node, \".\"]\n    \"a b\": [mine]\n")
	// An agent the config does not have is left too.
	if err := Leave(ctx, root, "", []string{"fake", "gone-agent", "other", "a b", ""}); err != nil {
		t.Fatal(err)
	}
	path, err := approvals.Path()
	if err != nil {
		t.Fatal(err)
	}
	f, err := approvals.Load(path)
	if err != nil {
		t.Fatal(err)
	}
	key, err := approvals.ProjectKey(root)
	if err != nil {
		t.Fatal(err)
	}
	if got := slices.Sorted(maps.Keys(f.ACPLeft[key])); !slices.Equal(got, []string{"a b", "fake", "gone-agent", "other"}) {
		t.Errorf("left = %q", got)
	}
}

// An agent left before the config has it is held once it does.
func TestAnAgentLeftBeforeItIsDefinedIsHeld(t *testing.T) {
	root := project(t)
	if err := Leave(ctx, root, "", []string{"later"}); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(root, ".orchestrator", "config.yaml"), "acp:\n  agents:\n    later: [fake-agent]\n")
	a, err := Inspect(ctx, root, root, "", "later")
	if err != nil || !a.Held() || a.Left {
		t.Errorf("%+v %v", a, err)
	}
}

// A package runner starts in a folder of orch's, so a relative path in its
// arguments would not be the project's: it is a problem before the approval.
func TestARunnerTakesNoRelativePath(t *testing.T) {
	root := project(t)
	for command, path := range map[string]string{
		`[npx, "demo@1.0.0", "."]`: ".", `[npx, "demo@1.0.0", ".."]`: "..", `[uvx, "demo==1.0.0", "--config=sub/a.json"]`: "sub/a.json",
		`[bunx, "demo@1.0.0", "sub/a"]`: "sub/a", `[pnpm, dlx, "demo@1.0.0", "-x", "a/b"]`: "a/b",
	} {
		agents(t, root, command)
		if a := look(t, root); a.ProblemCode != "project_file" || a.ProblemParams["path"] != path || a.Pin != "" {
			t.Errorf("%s: %q %v", command, a.ProblemCode, a.ProblemParams)
		}
	}
	for _, command := range []string{
		`[npx, -y, "@a/demo@1.0.0", acp, --stdio, "--url=https://example.invalid/a", "/opt/demo/a.json", "@a/b"]`,
		`[fake-agent, "a/b", "."]`,
	} {
		agents(t, root, command)
		if a := look(t, root); a.Problem != "" {
			t.Errorf("%s: %s", command, a.Problem)
		}
	}
}
