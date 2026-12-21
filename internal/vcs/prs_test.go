package vcs

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

const (
	ghPRCapture   = "testdata/gh/2.102.0/pr-list-open.json"
	glabMRCapture = "testdata/glab/1.135.0/mr-list-open.json"
)

func readPRCapture(t *testing.T, rel string) []byte {
	t.Helper()
	data, err := os.ReadFile(rel) // #nosec G304 -- a fixture of this package.
	if err != nil {
		t.Fatal(err)
	}
	return data
}

func absPath(t *testing.T, rel string) string {
	t.Helper()
	p, err := filepath.Abs(rel)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// fakeEnv is an environment whose PATH has the fake gh/glab first and the
// system's tools after (the fakes call cat).
func fakeEnv(t *testing.T, extra ...string) []string {
	t.Helper()
	return append([]string{"PATH=" + absPath(t, "testdata/fakebin") + ":/usr/bin:/bin"}, extra...)
}

func TestParseGHPRListDropsForks(t *testing.T) {
	list, err := parseGHPRList(readPRCapture(t, ghPRCapture), MaxOpenPRs)
	if err != nil {
		t.Fatal(err)
	}
	// The capture: 8 rows, 3 cross-repository.
	if len(list.PRs) != 5 {
		t.Fatalf("got %d PRs, want 5: %+v", len(list.PRs), list.PRs)
	}
	got := list.PRs[0]
	want := OpenPR{Number: 354298, Branch: "dmitrivMS/ci-isolate-sysroot-token"}
	if got.Number != want.Number || got.Branch != want.Branch || got.URL == "" || got.Title == "" {
		t.Errorf("first PR = %+v, want number/branch %+v and a URL and title", got, want)
	}
	for _, pr := range list.PRs {
		if pr.Number == 354300 || pr.Number == 354299 || pr.Number == 354278 {
			t.Errorf("fork PR %d kept", pr.Number)
		}
	}
	if list.Truncated {
		t.Error("Truncated at limit 100 with 8 rows")
	}
}

func TestParseGHPRListTruncatedCountsBeforeForks(t *testing.T) {
	list, err := parseGHPRList(readPRCapture(t, ghPRCapture), 8)
	if err != nil {
		t.Fatal(err)
	}
	if !list.Truncated {
		t.Error("not Truncated with limit == row count")
	}
}

func TestParseGLabMRListDropsForks(t *testing.T) {
	list, err := parseGLabMRList(readPRCapture(t, glabMRCapture), MaxOpenPRs)
	if err != nil {
		t.Fatal(err)
	}
	// The capture: 8 rows, one from a fork (iid 4799).
	if len(list.PRs) != 7 {
		t.Fatalf("got %d MRs, want 7: %+v", len(list.PRs), list.PRs)
	}
	got := list.PRs[0]
	if got.Number != 4802 || got.URL != "https://gitlab.com/gitlab-org/cli/-/merge_requests/4802" ||
		got.Branch != "andrew-jung/8891-drop-session-file-scope-and-lock" || got.Title == "" {
		t.Errorf("first MR = %+v", got)
	}
	for _, pr := range list.PRs {
		if pr.Number == 4799 {
			t.Error("fork MR 4799 kept")
		}
	}
	if list.Truncated {
		t.Error("Truncated at limit 100 with 8 rows")
	}
	list, err = parseGLabMRList(readPRCapture(t, glabMRCapture), 8)
	if err != nil {
		t.Fatal(err)
	}
	if !list.Truncated {
		t.Error("not Truncated with limit == row count")
	}
}

func TestParsePRListEmptyAndInvalid(t *testing.T) {
	for name, parse := range map[string]func([]byte, int) (PRList, error){
		"gh": parseGHPRList, "glab": parseGLabMRList,
	} {
		list, err := parse([]byte("[]"), MaxOpenPRs)
		if err != nil || len(list.PRs) != 0 || list.Truncated {
			t.Errorf("%s: [] gave %+v, %v", name, list, err)
		}
		if _, err := parse([]byte("not json"), MaxOpenPRs); err == nil {
			t.Errorf("%s: invalid JSON gave no error", name)
		}
	}
}

func TestListOpenPRsGitHub(t *testing.T) {
	withFakeBin(t)
	log := ghLog(t)
	cwdLog := filepath.Join(t.TempDir(), "cwd.log")
	t.Setenv("FAKE_GH_CWD_LOG", cwdLog)
	t.Setenv("FAKE_GH_PRLIST_FILE", absPath(t, ghPRCapture))
	dir := t.TempDir()

	list, err := ListOpenPRs(context.Background(), dir, Config{}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(list.PRs) != 5 || list.PRs[0].Number != 354298 {
		t.Errorf("list = %+v", list.PRs)
	}
	wantLog := "gh pr list --state open --json number,url,title,headRefName,isCrossRepository --limit 100\n"
	if got := readLog(t, log); got != wantLog {
		t.Errorf("gh log = %q, want %q", got, wantLog)
	}
	wantDir, _ := filepath.EvalSymlinks(dir)
	if got := strings.TrimSpace(readLog(t, cwdLog)); got != wantDir {
		t.Errorf("gh ran in %q, want %q", got, wantDir)
	}
}

func TestListOpenPRsGitLab(t *testing.T) {
	withFakeBin(t)
	log := glabLog(t)
	hostLog := filepath.Join(t.TempDir(), "host.log")
	t.Setenv("FAKE_GLAB_HOST_LOG", hostLog)
	t.Setenv("FAKE_GLAB_MRLIST_FILE", absPath(t, glabMRCapture))

	list, err := ListOpenPRs(context.Background(), t.TempDir(), Config{Provider: "gitlab", Host: "git.example.org"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(list.PRs) != 7 {
		t.Errorf("got %d MRs, want 7", len(list.PRs))
	}
	if got := readLog(t, log); got != "glab mr list --output json --per-page 100\n" {
		t.Errorf("glab log = %q", got)
	}
	if got := strings.TrimSpace(readLog(t, hostLog)); got != "git.example.org" {
		t.Errorf("GITLAB_HOST = %q", got)
	}
}

func TestListOpenPRsGitLabDefaultHost(t *testing.T) {
	withFakeBin(t)
	hostLog := filepath.Join(t.TempDir(), "host.log")
	t.Setenv("FAKE_GLAB_HOST_LOG", hostLog)
	if _, err := ListOpenPRs(context.Background(), t.TempDir(), Config{Provider: "gitlab"}, nil); err != nil {
		t.Fatal(err)
	}
	if got := strings.TrimSpace(readLog(t, hostLog)); got != "gitlab.com" {
		t.Errorf("GITLAB_HOST = %q, want gitlab.com", got)
	}
}

func TestListOpenPRsNotFound(t *testing.T) {
	withFakeBin(t) // the process PATH has gh; the given env's does not
	for _, cfg := range []Config{{}, {Provider: "gitlab"}} {
		_, err := ListOpenPRs(context.Background(), t.TempDir(), cfg, []string{"PATH=" + t.TempDir()})
		var ce *CLIError
		if !errors.As(err, &ce) || ce.Reason != "not found in PATH" {
			t.Errorf("%+v: err = %v, want CLIError not found in PATH", cfg, err)
		}
	}
	withNoBin(t)
	_, err := ListOpenPRs(context.Background(), t.TempDir(), Config{}, nil)
	var ce *CLIError
	if !errors.As(err, &ce) || ce.Reason != "not found in PATH" {
		t.Errorf("nil env: err = %v", err)
	}
}

func TestListOpenPRsUsesGivenEnvPATH(t *testing.T) {
	withNoBin(t) // the process PATH has no gh at all
	log := ghLog(t)
	t.Setenv("FAKE_GH_PRLIST_STDOUT", "[]")
	list, err := ListOpenPRs(context.Background(), t.TempDir(), Config{}, fakeEnv(t, "FAKE_GH_LOG="+log))
	if err != nil {
		t.Fatal(err)
	}
	if len(list.PRs) != 0 || !strings.HasPrefix(readLog(t, log), "gh pr list ") {
		t.Errorf("fake gh on env's PATH not run: %+v", list)
	}
}

func TestListOpenPRsNotAuthenticated(t *testing.T) {
	withFakeBin(t)
	t.Setenv("FAKE_GH_PRLIST_EXIT", "1")
	t.Setenv("FAKE_GH_PRLIST_STDERR", "warming up\nTo get started with GitHub CLI, please run:  gh auth login\n")
	t.Setenv("FAKE_GH_AUTH_EXIT", "1")
	_, err := ListOpenPRs(context.Background(), t.TempDir(), Config{}, nil)
	var ce *CLIError
	if !errors.As(err, &ce) || ce.Reason != "not authenticated" {
		t.Fatalf("err = %v, want CLIError not authenticated", err)
	}
	if !strings.Contains(err.Error(), "gh auth login") || strings.Contains(err.Error(), "warming up") {
		t.Errorf("err = %q, want the last stderr line only", err)
	}
}

func TestListOpenPRsOtherFailure(t *testing.T) {
	withFakeBin(t)
	t.Setenv("FAKE_GH_PRLIST_EXIT", "1")
	t.Setenv("FAKE_GH_PRLIST_STDERR", "first\n"+"HTTP 502: Bad Gateway\n")
	_, err := ListOpenPRs(context.Background(), t.TempDir(), Config{}, nil)
	var ce *CLIError
	if err == nil || errors.As(err, &ce) {
		t.Fatalf("err = %v, want a non-CLIError error", err)
	}
	if !strings.Contains(err.Error(), "HTTP 502: Bad Gateway") || strings.Contains(err.Error(), "first") {
		t.Errorf("err = %q, want the last stderr line", err)
	}
}

func TestListOpenPRsStderrLineTruncated(t *testing.T) {
	withFakeBin(t)
	t.Setenv("FAKE_GH_PRLIST_EXIT", "1")
	t.Setenv("FAKE_GH_PRLIST_STDERR", strings.Repeat("x", 500))
	_, err := ListOpenPRs(context.Background(), t.TempDir(), Config{}, nil)
	if err == nil || strings.Count(err.Error(), "x") != 200 {
		t.Errorf("err = %v, want 200 stderr characters", err)
	}
}

func TestListOpenPRsCancelledContext(t *testing.T) {
	withFakeBin(t)
	t.Setenv("FAKE_GH_PRLIST_EXIT", "1")
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	start := time.Now()
	_, err := ListOpenPRs(ctx, t.TempDir(), Config{}, nil)
	if !errors.Is(err, context.Canceled) {
		t.Errorf("err = %v, want context.Canceled", err)
	}
	if time.Since(start) > 2*time.Second {
		t.Errorf("took %v", time.Since(start))
	}
}
