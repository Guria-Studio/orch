package doctor

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/router"
)

func withFakeBin(t *testing.T) {
	t.Helper()
	dir, err := filepath.Abs("testdata/fakebin")
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
}

func withNoBin(t *testing.T) {
	t.Helper()
	t.Setenv("PATH", t.TempDir())
}

// ---- ReferencedBackends -----------------------------------------------

func TestReferencedBackendsFromRouter(t *testing.T) {
	tasks := []model.Task{{ID: "T1", Model: "claude/opus"}, {ID: "T2", Model: "codex/gpt"}}
	r := router.Router{
		"claude/opus": model.RouteEntry{Backend: model.BackendClaude},
		"codex/gpt":   model.RouteEntry{Backend: model.BackendCodex},
	}
	got := ReferencedBackends(tasks, r)
	if want := []string{"claude", "codex"}; !equalStrSlices(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func TestReferencedBackendsFallsBackWhenNoneResolve(t *testing.T) {
	tasks := []model.Task{{ID: "T1", Model: "unknown/model"}}
	got := ReferencedBackends(tasks, router.Router{})
	if want := []string{"claude", "codex", "opencode"}; !equalStrSlices(got, want) {
		t.Errorf("got %v, want %v", got, want)
	}
}

func equalStrSlices(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// ---- CheckBackends ------------------------------------------------------

func TestCheckBackendsAllPresentAndAuthed(t *testing.T) {
	withFakeBin(t)
	checks := CheckBackends([]string{"claude", "codex", "opencode"})

	byName := map[string]Check{}
	for _, c := range checks {
		byName[c.Name] = c
	}
	if byName["backend.claude"].Status != StatusOK {
		t.Errorf("backend.claude = %+v", byName["backend.claude"])
	}
	if byName["backend.claude.auth"].Status != StatusOK {
		t.Errorf("backend.claude.auth = %+v, want ok (claude auth status says logged in)", byName["backend.claude.auth"])
	}
	if byName["backend.codex.auth"].Status != StatusOK {
		t.Errorf("backend.codex.auth = %+v, want ok (codex login status says logged in)", byName["backend.codex.auth"])
	}
	if byName["backend.opencode"].Status != StatusOK {
		t.Errorf("backend.opencode = %+v", byName["backend.opencode"])
	}
	if byName["backend.opencode.auth"].Status != StatusOK {
		t.Errorf("backend.opencode.auth = %+v", byName["backend.opencode.auth"])
	}
}

func TestCheckBackendsMissingBinaryIsError(t *testing.T) {
	withNoBin(t)
	checks := CheckBackends([]string{"claude"})
	if checks[0].Status != StatusError {
		t.Errorf("backend.claude = %+v, want error", checks[0])
	}
	if checks[1].Status != StatusSkip {
		t.Errorf("backend.claude.auth = %+v, want skip", checks[1])
	}
}

func TestCheckBackendsVersionFailureIsError(t *testing.T) {
	withFakeBin(t)
	t.Setenv("FAKE_CLAUDE_VERSION_EXIT", "1")
	checks := CheckBackends([]string{"claude"})
	if checks[0].Status != StatusError {
		t.Errorf("backend.claude = %+v, want error", checks[0])
	}
}

func TestCheckBackendsOpencodeAuthFailureIsError(t *testing.T) {
	withFakeBin(t)
	t.Setenv("FAKE_OPENCODE_AUTH_EXIT", "1")
	t.Setenv("FAKE_OPENCODE_AUTH_STDERR", "not logged in")
	checks := CheckBackends([]string{"opencode"})

	var auth Check
	for _, c := range checks {
		if c.Name == "backend.opencode.auth" {
			auth = c
		}
	}
	if auth.Status != StatusError {
		t.Errorf("backend.opencode.auth = %+v, want error", auth)
	}
	if auth.Remediation == "" {
		t.Errorf("expected a remediation hint")
	}
}

// A CLI whose login orch does not check is not reported ok:
// "auth assumed ok" let a newcomer pass doctor and fail at the first
// dispatch. It is a skip that says the login was not checked and how to.
func TestCheckBackendsUncheckedLoginIsASkipThatSaysHowToCheck(t *testing.T) {
	withFakeBin(t)
	for _, tc := range []struct{ name, how string }{
		{"gemini", "GEMINI_API_KEY"},
		{"agy", "agy"},
	} {
		auth := authOf(t, CheckBackends([]string{tc.name}), tc.name)
		if auth.Status != StatusSkip {
			t.Errorf("backend.%s.auth = %+v, want skip", tc.name, auth)
		}
		if !strings.Contains(auth.Detail, "not checked") || !strings.Contains(auth.Remediation, tc.how) {
			t.Errorf("backend.%s.auth = %+v, want it to say the login was not checked and how to check it", tc.name, auth)
		}
	}
	for _, name := range []string{"muse", "pi"} {
		if c := authCheck(name, true); c.Status != StatusSkip || c.Remediation == "" {
			t.Errorf("backend.%s.auth = %+v, want a skip with how to check", name, c)
		}
	}
}

// claude and codex have a local, free status command; not logged in is an
// error naming the login command, as opencode's is.
func TestCheckBackendsNotLoggedInIsError(t *testing.T) {
	withFakeBin(t)
	t.Setenv("ANTHROPIC_API_KEY", "")
	t.Setenv("OPENAI_API_KEY", "")
	t.Setenv("CODEX_API_KEY", "")
	t.Setenv("FAKE_CLAUDE_AUTH_STATUS_EXIT", "1")
	t.Setenv("FAKE_CLAUDE_AUTH_STATUS_STDOUT", `{"loggedIn": false, "authMethod": "none"}`)
	t.Setenv("FAKE_CODEX_LOGIN_STATUS_EXIT", "1")
	t.Setenv("FAKE_CODEX_LOGIN_STATUS_STDOUT", "Not logged in")
	checks := CheckBackends([]string{"claude", "codex"})
	for name, login := range map[string]string{"claude": "claude auth login", "codex": "codex login"} {
		auth := authOf(t, checks, name)
		if auth.Status != StatusError || !strings.Contains(auth.Remediation, login) {
			t.Errorf("backend.%s.auth = %+v, want error naming `%s`", name, auth, login)
		}
	}
	// An API key in the environment is another way in: a warning, not an error.
	t.Setenv("ANTHROPIC_API_KEY", "x")
	if auth := authOf(t, CheckBackends([]string{"claude"}), "claude"); auth.Status != StatusWarn {
		t.Errorf("backend.claude.auth with ANTHROPIC_API_KEY = %+v, want warn", auth)
	}
}

// A status command the installed CLI does not have (an older release) or
// whose answer orch cannot read is a skip, not a verdict.
func TestCheckBackendsUnreadableLoginStatusIsASkip(t *testing.T) {
	withFakeBin(t)
	t.Setenv("FAKE_CLAUDE_AUTH_STATUS_EXIT", "1")
	t.Setenv("FAKE_CLAUDE_AUTH_STATUS_STDOUT", "error: unknown command 'auth'")
	t.Setenv("FAKE_CODEX_LOGIN_STATUS_EXIT", "2")
	t.Setenv("FAKE_CODEX_LOGIN_STATUS_STDOUT", "error: unrecognized subcommand 'status'")
	checks := CheckBackends([]string{"claude", "codex"})
	for _, name := range []string{"claude", "codex"} {
		if auth := authOf(t, checks, name); auth.Status != StatusSkip || auth.Remediation == "" {
			t.Errorf("backend.%s.auth = %+v, want skip with how to check", name, auth)
		}
	}
}

func authOf(t *testing.T, checks []Check, name string) Check {
	t.Helper()
	for _, c := range checks {
		if c.Name == "backend."+name+".auth" {
			return c
		}
	}
	t.Fatalf("no backend.%s.auth in %+v", name, checks)
	return Check{}
}
