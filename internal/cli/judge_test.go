package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/judge"
)

const fakeJudgeKey = "FAKE-judge-key-do-not-leak-1234"

func runJudge(t *testing.T, stdin string, args ...string) (string, error) {
	t.Helper()
	root, _ := newRootCmd("test")
	var out bytes.Buffer
	root.SetArgs(args)
	root.SetIn(strings.NewReader(stdin))
	root.SetOut(&out)
	root.SetErr(&out)
	err := root.Execute()
	if err != nil {
		out.WriteString(err.Error())
	}
	return out.String(), err
}

// fakeSystemOne answers every question with p, and keeps the key it was sent.
func fakeSystemOne(t *testing.T, sent *[]string) string {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Model     string         `json:"model"`
			Questions map[string]any `json:"questions"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		*sent = append(*sent, r.Header.Get("Authorization"))
		answers := map[string]any{}
		for id := range body.Questions {
			answers[id] = map[string]any{"type": "noul", "noul": 0.93}
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"model": body.Model, "answers": answers})
	}))
	t.Cleanup(s.Close)
	t.Cleanup(judge.AllowTestServer(s.URL))
	return s.URL
}

func judgeState(t *testing.T, root string) judge.Configured {
	t.Helper()
	out, err := runJudge(t, "", "judge", "status", "--json", "--project-root", root)
	if err != nil {
		t.Fatalf("status: %v %s", err, out)
	}
	var c judge.Configured
	if err := json.Unmarshal([]byte(out), &c); err != nil {
		t.Fatalf("status --json: %v %s", err, out)
	}
	return c
}

// judgeProjectFixture is approveProject with the judge's folder given.
func judgeProjectFixture(t *testing.T, config string) (root, home string) {
	t.Helper()
	root, home = approveProject(t, config)
	t.Setenv(judge.TestDirEnv, filepath.Join(home, ".orch"))
	return root, home
}

func TestJudgeFromTheCommandLine(t *testing.T) {
	root, home := judgeProjectFixture(t, "verify:\n  judge:\n    destination: openrouter\n")
	atTerminal(t, true)
	var sent []string
	address := fakeSystemOne(t, &sent)
	var all strings.Builder
	orch := func(stdin string, args ...string) string {
		t.Helper()
		out, err := runJudge(t, stdin, append(args, "--project-root", root)...)
		all.WriteString(out)
		if err != nil {
			t.Fatalf("%v: %v", args, err)
		}
		return out
	}

	// The project's suggestion is shown, off.
	if c := judgeState(t, root); c.On || c.Destination != "openrouter" || c.Approved || c.KeySet {
		t.Errorf("before anything = %+v", c)
	}
	orch("", "judge", "use", "own", "--model", "clef-flash", "--address", address)
	if c := judgeState(t, root); !c.On || c.Destination != "own" || c.Model != "clef-flash" || c.URL != address || c.Approved {
		t.Errorf("after use = %+v", c)
	}
	orch(fakeJudgeKey+"\n", "judge", "key", "own")
	info, err := os.Stat(filepath.Join(home, ".orch", "judge.json"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("judge.json: %v %v", info, err)
	}
	// Not the word yes: nothing is approved.
	if out, err := runJudge(t, "y\n", "approve", "judge", "--project-root", root); err == nil {
		t.Errorf("approved on y: %s", out)
	}
	shown := orch("yes\n", "approve", "judge")
	if !strings.Contains(shown, "at "+address+" (model clef-flash)") {
		t.Errorf("approve did not say what it approves: %s", shown)
	}
	if c := judgeState(t, root); !c.On || !c.Approved || !c.KeySet {
		t.Errorf("after approve = %+v", c)
	}
	// What the command line approved is what the gate and the window read.
	if c, err := judge.Resolve(context.Background(), root, "openrouter", ""); err != nil || !c.Approved {
		t.Errorf("Resolve: %v %v", c.Approved, err)
	}
	orch("", "judge", "off")
	if c := judgeState(t, root); c.On || !c.Approved || !c.KeySet || c.Destination != "own" {
		t.Errorf("off keeps the rest: %+v", c)
	}
	if len(sent) != 0 {
		t.Errorf("something was sent before the test: %d requests", len(sent))
	}
	if out := orch("", "judge", "test"); !strings.Contains(out, "yes") || len(sent) != 1 || sent[0] != "Bearer "+fakeJudgeKey {
		t.Errorf("test: %d requests, %s", len(sent), out)
	}
	orch("", "judge", "on")
	if out := orch("", "judge", "status"); !strings.Contains(out, "limits: 4 requests an attempt, 20s, 7000 tokens each") {
		t.Errorf("status: %s", out)
	}
	orch("", "approve", "judge", "--revoke")
	if c := judgeState(t, root); c.Approved {
		t.Errorf("still approved: %+v", c)
	}
	orch("", "judge", "key", "own", "--remove")
	if c := judgeState(t, root); c.KeySet {
		t.Errorf("key still set: %+v", c)
	}
	if strings.Contains(all.String(), fakeJudgeKey) {
		t.Error("the key is in the output")
	}
}

// An approval written by the window's function is one the command line reads.
func TestAnApprovalFromTheFunctionCounts(t *testing.T) {
	root, _ := judgeProjectFixture(t, "")
	ctx := context.Background()
	if err := judge.Use(ctx, root, "9router", "", ""); err != nil {
		t.Fatal(err)
	}
	c, err := judge.Resolve(ctx, root, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := judge.Approve(c); err != nil {
		t.Fatal(err)
	}
	if got := judgeState(t, root); !got.On || !got.Approved || got.URL != "http://localhost:20128" {
		t.Errorf("%+v", got)
	}
}

func TestJudgeIsForAPerson(t *testing.T) {
	for _, args := range [][]string{
		{"judge", "use", "openrouter"}, {"judge", "on"}, {"judge", "off"}, {"judge", "key", "openrouter"},
		{"judge", "test"}, {"judge", "status"}, {"approve", "judge"}, {"approve", "judge", "--revoke"},
	} {
		t.Run(strings.Join(args, " "), func(t *testing.T) {
			root, home := judgeProjectFixture(t, "verify:\n  judge:\n    destination: openrouter\n")
			atTerminal(t, true)
			t.Setenv("ORCH_TASK_ID", "F1.T1")
			_, err := runJudge(t, "yes\n", append(args, "--project-root", root)...)
			if err == nil || !strings.Contains(err.Error(), "ORCH_TASK_ID") {
				t.Errorf("err = %v", err)
			}
			if _, err := os.Lstat(filepath.Join(home, ".orch")); !os.IsNotExist(err) {
				t.Errorf("something was written under ~/.orch (%v)", err)
			}
		})
	}
}

func TestJudgeRefuses(t *testing.T) {
	root, _ := judgeProjectFixture(t, "")
	atTerminal(t, false)
	for name, args := range map[string][]string{
		"no terminal to approve":    {"approve", "judge"},
		"nothing chosen":            {"judge", "on"},
		"an unknown destination":    {"judge", "use", "elsewhere"},
		"a key as an argument":      {"judge", "key", "own", fakeJudgeKey},
		"an address it cannot take": {"judge", "use", "own", "--address", "http://example.com"},
		"an address of a fixed one": {"judge", "use", "typesafe", "--address", "https://example.com"},
	} {
		out, err := runJudge(t, "", append(args, "--project-root", root)...)
		if err == nil {
			t.Errorf("%s: accepted: %s", name, out)
		}
		if strings.Contains(out, fakeJudgeKey) {
			t.Errorf("%s: the key is in the output", name)
		}
	}
}

// status says when the judge is on and no run would reach it.
func TestJudgeStatusSaysItWillNotRun(t *testing.T) {
	for _, tc := range []struct {
		config, want string
	}{
		{"verify:\n  enabled: true\ndispatch:\n  worktree_mode: true\n", ""},
		{"verify:\n  enabled: true\n", "will not run: dispatch.worktree_mode off in config.yaml"},
		{"dispatch:\n  worktree_mode: true\n", "will not run: verify.enabled off in config.yaml"},
		{"{}\n", "will not run: verify.enabled and dispatch.worktree_mode off in config.yaml"},
	} {
		root, _ := judgeProjectFixture(t, tc.config)
		status := func() string {
			t.Helper()
			out, err := runJudge(t, "", "judge", "status", "--project-root", root)
			if err != nil {
				t.Fatalf("%v %s", err, out)
			}
			return out
		}
		atTerminal(t, true)
		if out, err := runJudge(t, "", "judge", "use", "openrouter", "--project-root", root); err != nil {
			t.Fatalf("%v %s", err, out)
		}
		if got := status(); tc.want == "" && strings.Contains(got, "will not run") || !strings.Contains(got, tc.want) {
			t.Errorf("%q: %s", tc.config, got)
		}
		if out, err := runJudge(t, "", "judge", "off", "--project-root", root); err != nil {
			t.Fatalf("%v %s", err, out)
		}
		if got := status(); strings.Contains(got, "will not run") {
			t.Errorf("off, %q: %s", tc.config, got)
		}
	}
}
