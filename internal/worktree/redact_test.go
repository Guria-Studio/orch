package worktree

import (
	"errors"
	"strings"
	"testing"
	"time"
)

// A push URL may carry a token, and orch's own error text ends up in the
// task's reason, the log, the dashboard and notices.
const (
	madeUpToken = "invented-token-123"
	// Nothing listens on port 1: git is refused at once.
	credentialURL = "https://someone:" + madeUpToken + "@127.0.0.1:1/o/r.git"
)

func assertRedacted(t *testing.T, text string) {
	t.Helper()
	if strings.Contains(text, madeUpToken) || strings.Contains(text, "someone") {
		t.Errorf("the URL's credentials are in: %s", text)
	}
	if !strings.Contains(text, "https://127.0.0.1:1/o/r.git") {
		t.Errorf("the URL without them is not in: %s", text)
	}
}

func TestAFailedCommandsErrorHidesURLCredentials(t *testing.T) {
	project := newTestRepo(t)
	newBareRemote(t, project)
	runGit(t, project, "remote", "set-url", "--push", "origin", credentialURL)
	m := NewManager(project, true)
	if _, _, err := m.Create("T-1", "main"); err != nil {
		t.Fatal(err)
	}

	err := m.Push("T-1")
	if err == nil {
		t.Fatal("Push to a refusing address succeeded")
	}
	assertRedacted(t, err.Error())
}

func TestACommandThatDidNotRunHidesURLCredentials(t *testing.T) {
	m := NewManager(newTestRepo(t), true)
	m.timeout = time.Nanosecond // the deadline passes before git starts

	_, err := m.run("T-1", "git", "ls-remote", credentialURL)
	var exited *Error
	if err == nil || errors.As(err, &exited) {
		t.Fatalf("err = %#v, want one for a command that did not start", err)
	}
	assertRedacted(t, err.Error())
}

func TestABestEffortWarningHidesURLCredentials(t *testing.T) {
	buf := captureSlogWarnings(t)
	args := []string{"git", "fetch", credentialURL}
	logGitWarning("T-1", args, errors.New("fetching "+credentialURL+" failed"))
	assertRedacted(t, buf.String())
}

func TestErrorRedaction(t *testing.T) {
	// Cut to 200 bytes before redacting, the "@" is lost and the token stays.
	cut := &Error{TaskID: "T-1", Stderr: strings.Repeat("x", 170) + " " + credentialURL}
	if strings.Contains(cut.Error(), "invented") {
		t.Errorf("a URL the cut splits keeps its credentials: %s", cut.Error())
	}
	for _, url := range []string{"git@github.com:o/r.git", "https://github.com/o/r.git", "https://github.com/o/r@v2"} {
		e := &Error{TaskID: "T-1", Cmd: []string{"git", "fetch", url}, Stderr: "at " + url}
		if got := e.Error(); strings.Count(got, url) != 2 {
			t.Errorf("%s was changed: %s", url, got)
		}
	}
}

// An installer's output may name a private registry with its token.
func TestAFailedSetupHidesURLCredentials(t *testing.T) {
	m := NewManager(newTestRepo(t), true)
	m.Setup = "echo " + credentialURL + "; exit 1"

	err := m.runSetup("T-1", t.TempDir(), nil)
	if err == nil {
		t.Fatal("a setup that exits 1 succeeded")
	}
	assertRedacted(t, err.Error())
}
