package cli

import (
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/preflight"
	"github.com/Guria-Studio/orch/internal/telemetry/capture"
	"github.com/Guria-Studio/orch/internal/telemetry/capture/capturetest"
	"github.com/Guria-Studio/orch/internal/telemetry/report"
	"github.com/Guria-Studio/orch/internal/update"
)

// reporting is a computer where a release build may report, with no update
// check. It returns the home.
func reporting(t *testing.T) string {
	t.Helper()
	home := capturetest.Permit(t)
	t.Setenv(update.DisableEnv, "1")
	return home
}

func wantFailures(t *testing.T, home string, want ...string) {
	t.Helper()
	if got := capturetest.Queued(t, home); !slices.Equal(got, want) {
		t.Errorf("queued %q, want %q", got, want)
	}
}

func noCrashFiles(t *testing.T, home string) {
	t.Helper()
	if left, _ := filepath.Glob(filepath.Join(home, ".orch", "telemetry", "crash", "*")); len(left) != 0 {
		t.Errorf("crash files left: %q", left)
	}
}

func put(t *testing.T, file, body string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(file), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestRunThatCannotStartSaysWhy(t *testing.T) {
	config := func(body string) func(*testing.T, string) {
		return func(t *testing.T, root string) { put(t, filepath.Join(root, ".orchestrator", "config.yaml"), body) }
	}
	tasks := func(body string) func(*testing.T, string) {
		return func(t *testing.T, root string) { put(t, filepath.Join(root, "tasks.json"), body) }
	}
	for name, tc := range map[string]struct {
		set  func(*testing.T, string)
		args []string
		want []string
	}{
		"broken tasks.json": {set: tasks("{"), want: []string{"cli start_failed tasks"}},
		"missing dependency": {set: tasks(`{"tasks":[{"id":"A","phase":0,"model":"sonnet","title":"a","dependencies":["B"]}]}`),
			want: []string{"cli start_failed tasks"}},
		"database": {set: func(t *testing.T, root string) {
			put(t, filepath.Join(root, ".orchestrator", "state", "parity-project", "orch.db", "x"), "")
			put(t, filepath.Join(root, ".orchestrator", "state", "orch.db", "x"), "")
		}, want: []string{"cli start_failed database"}},
		"not a git repository":    {set: config("dispatch:\n  worktree_mode: true\n"), want: []string{"cli start_failed git"}},
		"a PR without a worktree": {set: config("vcs:\n  auto_pr: true\n"), want: []string{"cli start_failed config"}},
		// The person's own mistakes, which orch explains, are not orch's.
		"a bad mode":   {args: []string{"--mode", "fast"}},
		"a bad flag":   {args: []string{"--nope"}},
		"no tasks yet": {set: tasks(`{"tasks":[]}`)},
		"not a project": {set: func(t *testing.T, root string) {
			if err := os.Remove(filepath.Join(root, "tasks.json")); err != nil {
				t.Fatal(err)
			}
		}},
		// It may say enabled: false, so nothing is reported.
		"unreadable config": {set: config(":\n\t- [")},
	} {
		t.Run(name, func(t *testing.T) {
			home := reporting(t)
			t.Setenv("ORCH_FAKE_PROVIDER", t.TempDir())
			// One task to run, in a folder that is no git repository.
			root := filepath.Join(t.TempDir(), "proj")
			put(t, filepath.Join(root, "tasks.json"), `{"tasks":[{"id":"A","phase":0,"model":"sonnet","title":"a","status":"todo"}]}`)
			put(t, filepath.Join(root, "scripts", "task-start.sh"), "")
			common := []string{"--project-root", root, "--project-id", "parity-project"}
			if tc.set != nil {
				tc.set(t, root)
			}
			if code := Run("v1.2.3", append(append([]string{"run"}, common...), tc.args...)); code == 0 {
				t.Fatal("the run did not fail")
			}
			wantFailures(t, home, tc.want...)
			noCrashFiles(t, home)
		})
	}
}

func TestUpgradeThatFailsSaysWhere(t *testing.T) {
	for name, tc := range map[string]struct {
		set  func(*testing.T)
		args []string
		want []string
	}{
		// The person's network, not a failure of orch's.
		"GitHub unreachable":   {set: func(*testing.T) { updateClient = update.Client{API: "http://127.0.0.1:1"} }},
		"download unreachable": {set: func(*testing.T) { updateDownloader = update.Downloader{Base: "http://127.0.0.1:1"} }},
		"GitHub failing": {set: func(t *testing.T) { updateClient = update.Client{API: answers(t, 500, "")} },
			want: []string{"cli update_check other"}},
		"rate limited": {set: func(t *testing.T) { updateClient = update.Client{API: answers(t, 429, "60")} }},
		"nothing to download": {set: func(t *testing.T) { updateDownloader = update.Downloader{Base: answers(t, 404, "")} },
			want: []string{"cli update_download other"}},
		"wrong checksum": {set: func(t *testing.T) { updateDownloader = update.Downloader{Base: answers(t, 200, "")} },
			want: []string{"cli update_verify checksum"}},
		"nowhere to write": {set: func(t *testing.T) {
			target := filepath.Join(t.TempDir(), "gone", "orch")
			upgradeTarget = func() (string, error) { return target, nil }
		}, want: []string{"cli update_replace disk"}},
		"not asked": {set: func(t *testing.T) { upgradeTarget = func() (string, error) { return "/x/orch", nil } },
			args: []string{"--yes=false"}},
	} {
		t.Run(name, func(t *testing.T) {
			home := reporting(t)
			fakeGitHub(t, "v9.0.0", false, []byte("new"))
			t.Setenv(update.DisableEnv, "1")
			upgradeTarget = func() (string, error) { return filepath.Join(t.TempDir(), "orch"), nil }
			tc.set(t)
			Run("v1.2.3", append([]string{"upgrade", "--yes"}, tc.args...))
			wantFailures(t, home, tc.want...)
			noCrashFiles(t, home)
		})
	}
}

func answers(t *testing.T, status int, retryAfter string) string {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if retryAfter != "" {
			w.Header().Set("Retry-After", retryAfter)
		}
		w.WriteHeader(status)
	}))
	t.Cleanup(s.Close)
	return s.URL
}

// Only a command a person is watching sends: the others must not get slower.
func TestSendOnlyWhenAPersonIsReading(t *testing.T) {
	reporting(t)
	root, _ := newRootCmd("v1.2.3")
	find := func(args ...string) bool {
		cmd, rest, err := root.Find(args)
		if err != nil {
			t.Fatal(err)
		}
		if err := cmd.ParseFlags(rest); err != nil {
			t.Fatal(err)
		}
		return sendNow(cmd, true)
	}
	if !find("status") {
		t.Error("status at a terminal: not sent")
	}
	for _, args := range [][]string{{"status", "--json"}, {"mcp"}, {"task-status"}, {"workspace", "attach"}} {
		if find(args...) {
			t.Errorf("%q: sent", strings.Join(args, " "))
		}
	}
	if cmd, _, _ := root.Find([]string{"run"}); sendNow(cmd, false) {
		t.Error("no terminal: sent")
	}
	t.Setenv("ORCH_IN_RUN", "1")
	if cmd, _, _ := root.Find([]string{"run"}); sendNow(cmd, true) {
		t.Error("inside a run: sent")
	}
}

// A run goes on without an agent's program, but cannot do that agent's tasks.
func TestMissingAgentIsReported(t *testing.T) {
	home := reporting(t)
	capture.Start(capture.Options{Version: "v1.2.3", Component: report.CLI, Root: t.TempDir()})
	defer capture.End(false)
	reportProblems([]preflight.Problem{{Code: preflight.CodeBaseDirty}})
	wantFailures(t, home)
	reportProblems([]preflight.Problem{{Code: preflight.CodeProgramMissing}})
	wantFailures(t, home, "cli start_failed missing_agent")
}

// A server's daemon holds its computers' answers itself and is asked like any
// project's process; every other command asks it.
func TestWhatEachProcessIs(t *testing.T) {
	root, _ := newRootCmd("v1.2.3")
	for args, want := range map[string]struct {
		component report.Component
		connected bool
	}{
		"workspace serve": {component: report.Server},
		"dashboard":       {component: report.Dashboard, connected: true},
		"run":             {component: report.CLI, connected: true},
	} {
		o, ok := captureOptions(root, "v1.2.3", strings.Fields(args))
		if !ok || o.Component != want.component || (o.Connected != nil) != want.connected || o.NoProject {
			t.Errorf("%s: %+v (%v)", args, o, ok)
		}
	}
}
