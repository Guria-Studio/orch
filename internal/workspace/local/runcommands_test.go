package local

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/contract"
	"github.com/Guria-Studio/orch/internal/verify"
	"github.com/Guria-Studio/orch/internal/workspace"
)

// runProject is a temp project with config.yaml (when not "") and the extra
// files, each by its path from the root.
func runProject(t *testing.T, cfg string, files map[string]string) string {
	t.Helper()
	root := t.TempDir()
	all := map[string]string{}
	for k, v := range files {
		all[k] = v
	}
	if cfg != "" {
		all[".orchestrator/config.yaml"] = cfg
	}
	for name, body := range all {
		path := filepath.Join(root, filepath.FromSlash(name))
		if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return root
}

func rc(key, command string) workspace.RunCommand {
	return workspace.RunCommand{Key: key, Command: command}
}

const everySource = `
dispatch:
  worktree_mode: true
  worktree_setup: "make deps && echo <ok>"
verify:
  enabled: true
  commands: ["make lint", "", "make test"]
  e2e: ["pnpm e2e", "pnpm e2e:mobile"]
  app:
    start: "pnpm dev &"
    url: "http://localhost:$((3000 + ORCH_TASK_SLOT))"
    stop: "pkill vite"
semantic_checks:
  - {name: zeta, kind: command, run: "./scripts/zeta.sh"}
  - {name: off, kind: command, run: "./scripts/off.sh", mode: off}
  - {name: seq, kind: sequence, paths: ["migrations/*.sql"], key: '^(\d+)', run: "./scripts/seq.sh"}
  - {name: alpha, kind: command, run: "./scripts/alpha.sh", mode: block}
acp:
  agents:
    zed: ["zed", "--acp"]
    amp: ["a b", "<x>&"]
    mute: []
`

var (
	setupCmd = rc("dispatch.worktree_setup", "make deps && echo <ok>")
	acpCmds  = []workspace.RunCommand{rc("acp.agents.amp", `["a b","<x>&"]`), rc("acp.agents.zed", `["zed","--acp"]`)}
	semCmds  = []workspace.RunCommand{
		rc("semantic_checks[zeta].run", "./scripts/zeta.sh"),
		rc("semantic_checks[alpha].run", "./scripts/alpha.sh"),
	}
)

func TestRunCommands(t *testing.T) {
	// A Go module at the root and a pnpm package in web/.
	repo := map[string]string{
		"go.mod":             "module x\n",
		"web/package.json":   `{"scripts":{"lint":"a","typecheck":"b","test":"c","build":"d"}}`,
		"web/pnpm-lock.yaml": "",
	}
	// The entry that stands for what each task's worktree will hold.
	unknown := rc("verify.detected", "")
	detected := []workspace.RunCommand{unknown}
	for i, c := range []string{
		"go mod download", "go vet ./...", "go test ./...", "go build ./...",
		"cd 'web' && pnpm install --frozen-lockfile", "cd 'web' && pnpm run lint",
		"cd 'web' && pnpm run typecheck", "cd 'web' && pnpm run test", "cd 'web' && pnpm run build",
	} {
		detected = append(detected, rc(fmt.Sprintf("verify.detected[%d]", i), c))
	}
	verifyAll := []workspace.RunCommand{
		rc("verify.commands[0]", "make lint"),
		rc("verify.commands[2]", "make test"),
		rc("verify.app.start", "pnpm dev &"),
		rc("verify.app.url", "http://localhost:$((3000 + ORCH_TASK_SLOT))"),
		rc("verify.app.stop", "pkill vite"),
		rc("verify.e2e[0]", "pnpm e2e"),
		rc("verify.e2e[1]", "pnpm e2e:mobile"),
	}

	cases := []struct {
		name  string
		cfg   string
		files map[string]string
		want  []workspace.RunCommand
	}{
		{name: "every source, in order", cfg: everySource, files: repo,
			want: slices.Concat([]workspace.RunCommand{setupCmd}, verifyAll, semCmds, acpCmds)},
		{name: "no config", files: repo},
		{name: "empty config", cfg: "# nothing\n", files: repo},
		{name: "verify off", files: repo,
			cfg:  "dispatch: {worktree_mode: true}\nverify: {enabled: false, commands: [x], e2e: [y], app: {start: z}}\n",
			want: nil},
		{name: "worktree mode off", files: repo,
			cfg: "dispatch: {worktree_setup: s}\nverify: {enabled: true, commands: [x], e2e: [y], app: {start: z}}\n" +
				"semantic_checks: [{name: n, kind: command, run: r}]\nacp: {agents: {a: [b]}}\n",
			want: []workspace.RunCommand{rc("acp.agents.a", `["b"]`)}},
		{name: "detected checks", files: repo,
			cfg: "dispatch: {worktree_mode: true}\nverify: {enabled: true}\n", want: detected},
		{name: "nothing detected in the folder", files: nil,
			cfg:  "dispatch: {worktree_mode: true}\nverify: {enabled: true}\n",
			want: []workspace.RunCommand{unknown}},
		{name: "nothing detected, another base branch", files: nil,
			cfg:  "dispatch: {worktree_mode: true, base_branch: payload}\nverify: {enabled: true}\n",
			want: []workspace.RunCommand{unknown}},
		{name: "app url and stop without a start are not run", files: nil,
			cfg:  "dispatch: {worktree_mode: true}\nverify: {enabled: true, commands: [x], app: {url: u, stop: s}}\n",
			want: []workspace.RunCommand{rc("verify.commands[0]", "x")}},
		// knowledge.curate_every makes `orch run` end with a curation that
		// forces worktree mode, so its setup and semantic checks run.
		{name: "curation forces worktrees", files: repo,
			cfg: "dispatch: {worktree_setup: s}\nverify: {enabled: true}\nknowledge: {curate_every: 3}\n" +
				"semantic_checks: [{name: n, kind: command, run: r}]\n",
			want: []workspace.RunCommand{rc("dispatch.worktree_setup", "s"), rc("semantic_checks[n].run", "r")}},
		{name: "dashboard.yaml at the root",
			files: map[string]string{"dashboard.yaml": "dispatch: {worktree_mode: true, worktree_setup: from-dashboard}\n"},
			want:  []workspace.RunCommand{rc("dispatch.worktree_setup", "from-dashboard")}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got, err := RunCommands(runProject(t, tc.cfg, tc.files))
			if err != nil {
				t.Fatal(err)
			}
			if len(got) == 0 && len(tc.want) == 0 {
				return
			}
			if !reflect.DeepEqual(got, tc.want) {
				t.Errorf("RunCommands =\n%q\nwant\n%q", got, tc.want)
			}
		})
	}
}

// The smoke commands are confirmed like verify.e2e: listed, and a change to
// them changes the list. A project without the key lists what it did.
func TestRunCommandsListsTheSmokeCommands(t *testing.T) {
	const base = "dispatch: {worktree_mode: true}\nverify: {enabled: true, commands: [x], e2e: [full]"
	list := func(cfg string) []workspace.RunCommand {
		t.Helper()
		got, err := RunCommands(runProject(t, cfg, nil))
		if err != nil {
			t.Fatal(err)
		}
		return got
	}
	without := []workspace.RunCommand{rc("verify.commands[0]", "x"), rc("verify.e2e[0]", "full")}
	if got := list(base + "}\n"); !reflect.DeepEqual(got, without) {
		t.Errorf("without e2e_smoke: %q, want %q", got, without)
	}
	for _, smoke := range []string{"smoke", "other"} {
		want := append(slices.Clone(without), rc("verify.e2e_smoke[0]", smoke))
		if got := list(base + ", e2e_smoke: [" + smoke + "]}\n"); !reflect.DeepEqual(got, want) {
			t.Errorf("e2e_smoke %s: %q, want %q", smoke, got, want)
		}
	}
}

// What cannot be read is never an empty list.
func TestRunCommandsErrors(t *testing.T) {
	detect := "dispatch: {worktree_mode: true}\nverify: {enabled: true}\n"
	cases := []struct {
		name  string
		cfg   string
		files map[string]string
		setup func(t *testing.T, root string)
	}{
		{name: "not YAML", cfg: "dispatch: [unclosed\n"},
		{name: "a folder named config.yaml", setup: func(t *testing.T, root string) {
			if err := os.MkdirAll(filepath.Join(root, ".orchestrator", "config.yaml"), 0o755); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "a config that cannot be opened", cfg: "dispatch: {}\n", setup: func(t *testing.T, root string) {
			if os.Geteuid() == 0 {
				t.Skip("root opens any file")
			}
			if err := os.Chmod(filepath.Join(root, ".orchestrator", "config.yaml"), 0); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "dashboard.yaml not YAML", files: map[string]string{"dashboard.yaml": "a: [\n"}},
		{name: "detection fails", cfg: detect, files: map[string]string{"package.json": "{"}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			root := runProject(t, tc.cfg, tc.files)
			if tc.setup != nil {
				tc.setup(t, root)
			}
			if got, err := RunCommands(root); err == nil {
				t.Errorf("RunCommands = %q, nil; want an error", got)
			}
		})
	}
}

func TestRunCommandsHashFollowsTheProject(t *testing.T) {
	hash := func(cfg string) string {
		t.Helper()
		got, err := RunCommands(runProject(t, cfg, nil))
		if err != nil {
			t.Fatal(err)
		}
		return workspace.RunCommandsHash(got)
	}
	a, b := hash(everySource), hash(everySource)
	if a == "" || a != b {
		t.Errorf("two calls hash %q and %q, want the same and not empty", a, b)
	}
	changed := map[string]string{
		"a character": strings.Replace(everySource, "pnpm e2e:mobile", "pnpm e2e:mobilf", 1),
		"the order":   strings.Replace(everySource, `["pnpm e2e", "pnpm e2e:mobile"]`, `["pnpm e2e:mobile", "pnpm e2e"]`, 1),
		"a key":       strings.Replace(everySource, "name: zeta", "name: eta", 1),
	}
	for what, cfg := range changed {
		if hash(cfg) == a {
			t.Errorf("changing %s in the config keeps the hash", what)
		}
	}
}

// The checks of the repository's root are not in a subfolder project's own
// folder, and verify runs them in the task's worktree all the same.
func TestRunCommandsSubfolderProject(t *testing.T) {
	repo := runProject(t, "", map[string]string{
		"Makefile":                       "test:\n\t@true\n",
		"tool/.orchestrator/config.yaml": "dispatch: {worktree_mode: true}\nverify: {enabled: true}\n",
	})
	got, err := RunCommands(filepath.Join(repo, "tool"))
	if err != nil {
		t.Fatal(err)
	}
	if want := []workspace.RunCommand{rc("verify.detected", "")}; !reflect.DeepEqual(got, want) {
		t.Errorf("RunCommands = %q, want %q", got, want)
	}
}

// What is listed for a folder with a quote in its name is what the real gate
// runs there, so the two wordings cannot drift apart.
func TestRunCommandsQuotesAsVerifyRuns(t *testing.T) {
	root := runProject(t, "dispatch: {worktree_mode: true}\nverify: {enabled: true, review: false}\n",
		map[string]string{"it's/Makefile": "test:\n\t@true\n"})
	res, err := config.Load(filepath.Join(root, ".orchestrator", "config.yaml"), root)
	if err != nil {
		t.Fatal(err)
	}
	ran := verify.Verifier{Cfg: res.Config.Verify}.Verify(context.Background(),
		contract.VerifyRequest{TaskID: "T-1", Dir: root})
	if ran.Failure != "" || len(ran.Commands) != 1 {
		t.Fatalf("verify ran %+v, failure %q", ran.Commands, ran.Failure)
	}
	got, err := RunCommands(root)
	if err != nil {
		t.Fatal(err)
	}
	want := []workspace.RunCommand{rc("verify.detected", ""), rc("verify.detected[0]", ran.Commands[0].Command)}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("RunCommands = %q, want %q", got, want)
	}
}
