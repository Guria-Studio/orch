package main

import (
	"bytes"
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"testing"
	"time"
)

const goodSha = "0123456789abcdef0123456789abcdef01234567"

// capBuffer keeps the first 4 KiB a process prints and drops the rest, saying
// so: a test's git output is for the failure message, not for memory.
type capBuffer struct {
	b         bytes.Buffer
	truncated bool
}

func (c *capBuffer) Write(p []byte) (int, error) {
	const limit = 4 << 10
	if room := limit - c.b.Len(); len(p) > room {
		c.b.Write(p[:max(room, 0)])
		c.truncated = true
	} else {
		c.b.Write(p)
	}
	return len(p), nil
}

func (c *capBuffer) String() string {
	if c.truncated {
		return c.b.String() + "\n[output truncated]"
	}
	return c.b.String()
}

// setConfig writes the project's .orchestrator/config.yaml.
func setConfig(t *testing.T, proj, body string) {
	t.Helper()
	path := filepath.Join(proj, ".orchestrator", "config.yaml")
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func TestTaskSourceLiveWorktree(t *testing.T) {
	p, proj, wt := worktreeFixture(t)
	src := newGit(p).TaskSource(proj, "T1")
	if src.Kind != "worktree" || src.Root != wt || src.Ref != "orch/T1" || src.Error != "" || src.ErrorCode != "" {
		t.Errorf("TaskSource = %+v; want a worktree at %s on orch/T1", src, wt)
	}
}

func TestTaskSourceLegacyWorktree(t *testing.T) {
	p, proj, wt := worktreeFixture(t)
	g := newGit(p)
	// Move the worktree to the legacy layout <P>/.worktrees/T1.
	legacy := filepath.Join(proj, ".worktrees", "T1")
	if err := os.MkdirAll(filepath.Dir(legacy), 0o750); err != nil {
		t.Fatal(err)
	}
	// A deadline on the process and a cap on what it may print: a stuck git
	// fails this test instead of holding the suite.
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()
	mv := exec.CommandContext(ctx, "git", "worktree", "move", wt, legacy) // #nosec G204 -- the fixture's own temp paths
	mv.Dir = proj
	var out capBuffer
	mv.Stdout, mv.Stderr = &out, &out
	if err := mv.Run(); err != nil {
		t.Fatalf("git worktree move: %v\n%s", err, out.String())
	}
	src := g.TaskSource(proj, "T1")
	if src.Kind != "worktree" || src.Root != legacy {
		t.Errorf("TaskSource = %+v; want a worktree at %s", src, legacy)
	}
}

func TestTaskSourceNoWorktreeIsNone(t *testing.T) {
	p, proj, _ := worktreeFixture(t)
	src := newGit(p).TaskSource(proj, "T2")
	if src.Kind != "none" || src.ErrorCode != "git.task_no_source" || src.Params["task"] != "T2" || src.Error == "" {
		t.Errorf("TaskSource = %+v; want none with git.task_no_source {task: T2}", src)
	}
}

func TestTaskSourceRefusesProjects(t *testing.T) {
	p, proj, _ := worktreeFixture(t)
	g := newGit(p)

	if src := g.TaskSource(filepath.Join(filepath.Dir(proj), "elsewhere"), "T1"); src.Kind != "none" || src.ErrorCode != "files.not_added" {
		t.Errorf("a folder that was not added: %+v", src)
	}

	// Added, but no orch project: no tasks.json, so not in the portfolio's projects.
	plain, root := addedFolder(t, map[string]string{"a.txt": "x"})
	if src := newGit(plain).TaskSource(root, "T1"); src.Kind != "none" || src.ErrorCode != "files.not_added" {
		t.Errorf("a folder that is no orch project: %+v", src)
	}
}

func TestTaskSourceRefusesBadTaskIDs(t *testing.T) {
	p, proj, _ := worktreeFixture(t)
	g := newGit(p)
	for _, id := range []string{"../x", "-p", "a.lock", "", "a/b", "a..b"} {
		src := g.TaskSource(proj, id)
		if src.Kind != "none" || src.ErrorCode != "git.bad_task_id" || src.Params["task"] != id {
			t.Errorf("task %q: %+v; want git.bad_task_id", id, src)
		}
	}
}

func TestTaskSourceBaseBranch(t *testing.T) {
	p, proj, wt := worktreeFixture(t)
	g := newGit(p)
	for _, bad := range []string{"a..b", "-x", "a//b", "a@{1}", "main.lock", "a/", "a b", "a/b.lock"} {
		setConfig(t, proj, "dispatch:\n  base_branch: \""+bad+"\"\n")
		src := g.TaskSource(proj, "T1")
		if src.ErrorCode != "git.bad_ref" || src.Params["ref"] != bad || src.Kind != "none" {
			t.Errorf("base %q: %+v; want git.bad_ref", bad, src)
		}
	}
	setConfig(t, proj, "dispatch:\n  base_branch: desktop/wails-ide\n")
	if src := g.TaskSource(proj, "T1"); src.Error != "" || src.Kind != "worktree" || src.Root != wt {
		t.Errorf("desktop/wails-ide: %+v; want accepted", src)
	}
}

func TestResolveTaskBase(t *testing.T) {
	p, proj, _ := worktreeFixture(t)
	g := newGit(p)

	// The fixture's config says nothing about the base.
	if _, base := g.resolveTask(proj, "T1"); base != "main" {
		t.Errorf("default base = %q; want main", base)
	}
	setConfig(t, proj, "dispatch:\n  base_branch: desktop/wails-ide\n")
	if _, base := g.resolveTask(proj, "T1"); base != "desktop/wails-ide" {
		t.Errorf("configured base = %q; want desktop/wails-ide", base)
	}
	// dashboard.yaml still wins over config.yaml, as config.Load has it.
	if err := os.WriteFile(filepath.Join(proj, "dashboard.yaml"), []byte("dispatch:\n  base_branch: release\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, base := g.resolveTask(proj, "T1"); base != "release" {
		t.Errorf("dashboard.yaml base = %q; want release", base)
	}
}

func TestResolveTaskMissingConfigFallsBackToMain(t *testing.T) {
	p, proj, wt := worktreeFixture(t)
	if err := os.Remove(filepath.Join(proj, ".orchestrator", "config.yaml")); err != nil {
		t.Fatal(err)
	}
	src, base := newGit(p).resolveTask(proj, "T1")
	if base != "main" || src.Kind != "worktree" || src.Root != wt || src.Error != "" {
		t.Errorf("resolveTask = %+v, %q; want the worktree and main", src, base)
	}
}

// A config.yaml that is a symlink out of the added folder is not followed: the
// config is read through the folder's os.Root, never by pathname.
func TestResolveTaskConfigSymlinkOutIsNotRead(t *testing.T) {
	p, proj, _ := worktreeFixture(t)
	outside := filepath.Join(t.TempDir(), "evil.yaml")
	if err := os.WriteFile(outside, []byte("dispatch:\n  base_branch: evil\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	cfg := filepath.Join(proj, ".orchestrator", "config.yaml")
	if err := os.Remove(cfg); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, cfg); err != nil {
		t.Skipf("symlinks: %v", err)
	}
	src, base := newGit(p).resolveTask(proj, "T1")
	if base == "evil" {
		t.Fatalf("the config outside the folder was read: %+v, %q", src, base)
	}
	if src.Kind != "none" || src.ErrorCode != "git.config_unreadable" || src.Params["file"] != filepath.Join(".orchestrator", "config.yaml") {
		t.Errorf("a config that leaves the folder: %+v; want git.config_unreadable {file}", src)
	}
}

// A FIFO at the config path must be refused at once, not wait for a writer.
func TestResolveTaskConfigFIFOIsRefusedNotBlocked(t *testing.T) {
	p, proj, _ := worktreeFixture(t)
	cfg := filepath.Join(proj, ".orchestrator", "config.yaml")
	if err := os.Remove(cfg); err != nil {
		t.Fatal(err)
	}
	if err := syscall.Mkfifo(cfg, 0o600); err != nil {
		t.Skipf("fifo: %v", err)
	}
	src, _ := newGit(p).resolveTask(proj, "T1")
	if src.ErrorCode != "git.config_unreadable" || src.Kind != "none" {
		t.Errorf("a FIFO config: %+v; want git.config_unreadable", src)
	}
}

func TestResolveTaskConfigThatDoesNotLoadIsRefused(t *testing.T) {
	p, proj, _ := worktreeFixture(t)
	setConfig(t, proj, "dispatch: [unclosed\n")
	src, _ := newGit(p).resolveTask(proj, "T1")
	if src.ErrorCode != "git.config_invalid" || src.Kind != "none" {
		t.Errorf("an unparsable config: %+v; want git.config_invalid", src)
	}
	// The loader's own words (a temp path, the YAML parser's) stay in Go.
	if strings.Contains(src.Error, "yaml") || strings.Contains(src.Error, os.TempDir()) {
		t.Errorf("the raw config error reached the page: %q", src.Error)
	}
}

// A config past maxConfigBytes is refused with its own code, not truncated
// and not passed off as any other config failure.
func TestResolveTaskOversizedConfigIsRefused(t *testing.T) {
	p, proj, _ := worktreeFixture(t)
	setConfig(t, proj, "# "+strings.Repeat("x", maxConfigBytes)+"\n")
	src, base := newGit(p).resolveTask(proj, "T1")
	if src.Kind != "none" || src.ErrorCode != "git.config_too_large" || base != "" ||
		src.Params["file"] != filepath.Join(".orchestrator", "config.yaml") || src.Params["limit"] != strconv.Itoa(maxConfigBytes) {
		t.Errorf("an oversized config: %+v, %q; want git.config_too_large {file, limit}", src, base)
	}
	// The older dashboard.yaml is capped the same way.
	setConfig(t, proj, "dispatch:\n  base_branch: main\n")
	big := filepath.Join(proj, "dashboard.yaml")
	if err := os.WriteFile(big, []byte("# "+strings.Repeat("x", maxConfigBytes)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if src, _ := newGit(p).resolveTask(proj, "T1"); src.ErrorCode != "git.config_too_large" || src.Params["file"] != "dashboard.yaml" {
		t.Errorf("an oversized dashboard.yaml: %+v; want git.config_too_large", src)
	}
}

// A dashboard.yaml that is a symlink out of the folder is refused too.
func TestResolveTaskDashboardSymlinkOutIsRefused(t *testing.T) {
	p, proj, _ := worktreeFixture(t)
	outside := filepath.Join(t.TempDir(), "evil.yaml")
	if err := os.WriteFile(outside, []byte("dispatch:\n  base_branch: evil\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(outside, filepath.Join(proj, "dashboard.yaml")); err != nil {
		t.Skipf("symlinks: %v", err)
	}
	src, base := newGit(p).resolveTask(proj, "T1")
	if base == "evil" || src.ErrorCode != "git.config_unreadable" || src.Params["file"] != "dashboard.yaml" {
		t.Errorf("a dashboard.yaml that leaves the folder: %+v, %q; want git.config_unreadable", src, base)
	}
}

// Every code the task diff emits, and those its later packages emit
// (git.no_base, git.no_merge_base), has a message in en, es and pt.
func TestTaskDiffCodesAreTranslated(t *testing.T) {
	codes := map[string]bool{"git.no_base": true, "git.no_merge_base": true}
	emit := regexp.MustCompile(`(?:codedErr|newCoded|noSource)\(\s*"([a-z]+\.[a-z_.]+)"`)
	srcs, err := filepath.Glob("taskdiff*.go")
	if err != nil {
		t.Fatal(err)
	}
	for _, f := range srcs {
		if strings.HasSuffix(f, "_test.go") {
			continue
		}
		b, err := os.ReadFile(f) // #nosec G304 -- this package's own sources
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range emit.FindAllStringSubmatch(string(b), -1) {
			codes[m[1]] = true
		}
	}
	if len(codes) < 5 { // the regexp still finds what the sources emit
		t.Fatalf("found only %d codes: %v", len(codes), codes)
	}
	b, err := os.ReadFile(filepath.Join("frontend", "src", "i18n", "parts", "taskdiff.ts"))
	if err != nil {
		t.Fatal(err)
	}
	part := string(b)
	for _, lang := range []string{"en", "es", "pt"} {
		start := strings.Index(part, "export const "+lang+" = {")
		if start < 0 {
			t.Fatalf("taskdiff.ts has no %s dictionary", lang)
		}
		block := part[start:]
		if end := strings.Index(block, "\n}"); end >= 0 {
			block = block[:end]
		}
		for code := range codes {
			if !strings.Contains(block, `"code.`+code+`":`) {
				t.Errorf("%s has no message for %s", lang, code)
			}
		}
	}
}

func TestTaskDiffResolvesAndDelegates(t *testing.T) {
	g, proj, wt := listFixture(t) // a project with a base branch to compare against

	list := g.TaskDiff(proj, "T1")
	if list.Source.Kind != "worktree" || list.Source.Root != wt || list.Error != "" || list.Files == nil || len(list.Files) != 0 {
		t.Errorf("TaskDiff = %+v; want the worktree and an empty, non-nil list", list)
	}

	for _, id := range []string{"../x", "T2"} {
		list = g.TaskDiff(proj, id)
		if list.Error == "" || list.ErrorCode == "" || list.Source.Kind != "none" || list.Files == nil {
			t.Errorf("TaskDiff %q = %+v; want the source's error carried", id, list)
		}
	}
}

func TestTaskDiffFileChecksShas(t *testing.T) {
	p, proj, _ := worktreeFixture(t)
	g := newGit(p)
	e := TaskDiffEntry{Status: "M", Path: "tasks.json"}

	for _, mb := range []string{"", "abc123", "zz23456789abcdef0123456789abcdef01234567", goodSha + "0", "-p"} {
		if _, err := g.TaskDiffFile(proj, "T1", e, mb, ""); err == nil {
			t.Errorf("mergeBase %q accepted", mb)
		} else if code, _ := codeOf(err); code == "" {
			t.Errorf("mergeBase %q: error %v has no code", mb, err)
		}
	}
	for _, head := range []string{"abc123", "zz23456789abcdef0123456789abcdef01234567", "--output=x", goodSha + "0"} {
		if _, err := g.TaskDiffFile(proj, "T1", e, goodSha, head); err == nil {
			t.Errorf("head %q accepted", head)
		} else if code, _ := codeOf(err); code == "" {
			t.Errorf("head %q: error %v has no code", head, err)
		}
	}

	// A full sha for mergeBase passes the check, with an empty head (live) or a
	// full one, sha-1 or sha-256. No such object is in the repo, so git show
	// runs and fails: git.show_failed, not a bad ref.
	for _, head := range []string{"", goodSha, strings.ToUpper(goodSha), goodSha + "0123456789abcdef01234567"} {
		_, err := g.TaskDiffFile(proj, "T1", e, goodSha, head)
		if code, _ := codeOf(err); code != "git.show_failed" {
			t.Errorf("head %q: %v (code %q); want git.show_failed from git show", head, err, code)
		}
	}
}

func TestTaskDiffFileReresolvesTheSource(t *testing.T) {
	p, proj, _ := worktreeFixture(t)
	g := newGit(p)
	e := TaskDiffEntry{Status: "M", Path: "tasks.json"}

	for id, code := range map[string]string{"../x": "git.bad_task_id", "T2": "git.task_no_source"} {
		_, err := g.TaskDiffFile(proj, id, e, goodSha, "")
		if got, _ := codeOf(err); got != code {
			t.Errorf("task %q: %v (code %q); want %s", id, err, got, code)
		}
	}
	if _, err := g.TaskDiffFile(filepath.Join(filepath.Dir(proj), "elsewhere"), "T1", e, goodSha, ""); err == nil {
		t.Error("a folder that was not added was accepted")
	}
}

// stubConfigLoad replaces the config loader and the deadline's context for
// one test: load runs in place of the real read, under ctx.
func stubConfigLoad(t *testing.T, ctx context.Context, load func(*os.Root) (string, error)) {
	t.Helper()
	oldLoad, oldCtx := loadBaseBranch, configReadContext
	loadBaseBranch = load
	configReadContext = func() (context.Context, context.CancelFunc) { return context.WithCancel(ctx) }
	t.Cleanup(func() { loadBaseBranch, configReadContext = oldLoad, oldCtx })
}

// A config read that has not returned when its deadline passes leaves the
// method with git.config_timeout; the read is left to finish on its own.
func TestResolveTaskConfigDeadline(t *testing.T) {
	p, proj, _ := worktreeFixture(t)
	ctx, cancel := context.WithCancel(context.Background())
	started, release, finished := make(chan struct{}), make(chan struct{}), make(chan struct{})
	stubConfigLoad(t, ctx, func(*os.Root) (string, error) {
		defer close(finished)
		close(started)
		<-release // a read stuck on the filesystem
		return "main", nil
	})
	go func() { <-started; cancel() }() // the deadline passes mid-read
	src, base := newGit(p).resolveTask(proj, "T1")
	if src.Kind != "none" || src.ErrorCode != "git.config_timeout" || base != "" {
		t.Errorf("a config read past its deadline: %+v, %q; want git.config_timeout", src, base)
	}
	close(release)
	<-finished
}

// Reads the deadline gave up on hold their slot until they return: with
// every slot held, a call times out without starting another read, so a
// stuck filesystem cannot pile up goroutines.
func TestResolveTaskStuckConfigReadsAreBounded(t *testing.T) {
	p, proj, _ := worktreeFixture(t)
	g := newGit(p)
	release := make(chan struct{})
	// Released on every way out, so a failure here leaves no slot held for
	// the tests after it.
	releaseAll := sync.OnceFunc(func() { close(release) })
	t.Cleanup(releaseAll)
	var calls atomic.Int32
	stuck := make(chan struct{}, cap(configLoads))
	ctx, cancel := context.WithCancel(context.Background())
	stubConfigLoad(t, ctx, func(*os.Root) (string, error) {
		calls.Add(1)
		stuck <- struct{}{}
		<-release
		return "main", nil
	})
	// Each call waits for its read to be stuck, then its deadline passes.
	for range cap(configLoads) {
		done := make(chan TaskSource, 1)
		ctx, cancel := context.WithCancel(context.Background())
		configReadContext = func() (context.Context, context.CancelFunc) { return ctx, cancel }
		go func() { src, _ := g.resolveTask(proj, "T1"); done <- src }()
		<-stuck
		cancel()
		if src := <-done; src.ErrorCode != "git.config_timeout" {
			t.Fatalf("a stuck read: %+v; want git.config_timeout", src)
		}
	}
	// The reads given up on still hold every slot...
	if n := len(configLoads); n != cap(configLoads) {
		t.Fatalf("slots held by stuck reads = %d; want %d", n, cap(configLoads))
	}
	// ...so an expired deadline refuses at once, starting no read.
	cancel()
	configReadContext = func() (context.Context, context.CancelFunc) { return context.WithCancel(ctx) }
	if src, _ := g.resolveTask(proj, "T1"); src.ErrorCode != "git.config_timeout" {
		t.Errorf("with every slot held: %+v; want git.config_timeout", src)
	}
	if n := int(calls.Load()); n != cap(configLoads) {
		t.Errorf("reads started = %d; want %d, none past the slots", n, cap(configLoads))
	}
	releaseAll()
	// The stuck reads give their slots back once they return.
	for range cap(configLoads) {
		configLoads <- struct{}{}
	}
	for range cap(configLoads) {
		<-configLoads
	}
}

// Only a live source has no tip commit: an empty head is refused for a
// branch or a remote source, which F4.2 will return.
func TestCheckDiffShasHeadPerSource(t *testing.T) {
	for _, tc := range []struct {
		kind, head string
		ok         bool
	}{
		{"worktree", "", true},
		{"worktree", goodSha, true},
		{"branch", "", false},
		{"remote", "", false},
		{"branch", goodSha, true},
		{"remote", strings.ToUpper(goodSha), true},
		{"branch", "abc123", false},
	} {
		err := checkDiffShas(TaskSource{Kind: tc.kind}, goodSha, tc.head)
		if (err == nil) != tc.ok {
			t.Errorf("%s source, head %q: %v; want ok=%v", tc.kind, tc.head, err, tc.ok)
		}
		if code, params := codeOf(err); err != nil && (code != "git.bad_ref" || params["ref"] != tc.head) {
			t.Errorf("%s source, head %q: code %q %v; want git.bad_ref {ref}", tc.kind, tc.head, code, params)
		}
	}
	if code, _ := codeOf(checkDiffShas(TaskSource{Kind: "worktree"}, "abc", "")); code != "git.bad_ref" {
		t.Errorf("a short merge-base: code %q; want git.bad_ref", code)
	}
}
