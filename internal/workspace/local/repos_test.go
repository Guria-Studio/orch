package local

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/workspace"
)

// The "Add project" menu's clone and new repository (repos.go). Production
// refuses file:// URLs, so the tests that clone a local fixture use
// testRepos, which adds the file transport to an otherwise production Repos:
// the URL check, the argv and git's own protocol policy then allow exactly
// https, ssh and file.

// testRepos is NewRepos plus the file transport, for cloning a local fixture.
func testRepos() *Repos {
	r := NewRepos()
	r.protocols = append(r.protocols, "file")
	return r
}

func codeIs(t *testing.T, err error, code string) {
	t.Helper()
	if got, _ := workspace.CodeOf(err); got != code {
		t.Fatalf("error = %v (code %q), want code %s", err, got, code)
	}
}

// fixtureRepo is a repository with one commit holding README.md, at
// <tmp>/<name>.
func fixtureRepo(t *testing.T, name string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), name)
	if err := os.Mkdir(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("hello\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	gitIn(t, dir, "init", "-q")
	gitIn(t, dir, "-c", "user.name=t", "-c", "user.email=t@t", "add", "-A")
	gitIn(t, dir, "-c", "user.name=t", "-c", "user.email=t@t", "commit", "-q", "-m", "init")
	return dir
}

// realParent is a temp directory with its symlinks resolved, so the paths
// Repos returns compare equal.
func realParent(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func TestCheckCloneURL(t *testing.T) {
	prod := NewRepos().protocols
	for _, ok := range []string{
		"https://github.com/owner/repo.git",
		"https://github.com/owner/repo",
		"https://git.example.com:8443/group/sub/repo.git",
		"https://user@host.example/r.git",
		"ssh://git@github.com/owner/repo.git",
		"ssh://host:2222/srv/repo",
		"git@github.com:owner/repo.git",
		"host:repo",
		"first.last@host.example:path/to/r.git",
		"git@host:/srv/abs.git",
	} {
		if err := checkCloneURL(ok, prod); err != nil {
			t.Errorf("checkCloneURL(%q) = %v, want accepted", ok, err)
		}
	}
	for _, bad := range []string{
		"",
		"-uhttps://x/r",
		"--upload-pack=touch /tmp/x",
		"ext::sh -c touch% /tmp/pwned",
		"ext::sh",
		"fd::17",
		"fd::0,1",
		"file:///tmp/repo",
		"/tmp/repo",
		"./repo",
		"../repo",
		"repo",
		"http://host/r.git",
		"git://host/r.git",
		"ftp://host/r.git",
		"HTTPS://host/r.git",
		"https://user:token@host/r.git",
		"https://host/r.git?x=1",
		"https://host/r.git#frag",
		"https://host/",
		"https://host",
		"https://-oProxyCommand=x/r",
		"ssh://-oProxyCommand=touch%20x/r",
		"ssh://-u@host/r",
		"-oProxyCommand=x@host:r",
		"host:-r",
		"-host:r",
		"https://host/a b",
		"https://host/r\n",
		"https://host/r\x00",
		`C:\repo`,
		`https://host/a\b`,
		"https://[::1]/r",
		"https://host:0/r",
		"https://host:99999/r",
		"https://host:x/r",
		"a@b@c:r",
		"https://" + strings.Repeat("a", maxCloneURL) + "/r",
	} {
		err := checkCloneURL(bad, prod)
		if err == nil {
			t.Errorf("checkCloneURL(%q) = nil, want git.bad_url", bad)
			continue
		}
		codeIs(t, err, "git.bad_url")
	}

	withFile := testRepos().protocols
	if err := checkCloneURL("file:///tmp/repo", withFile); err != nil {
		t.Errorf("file:///tmp/repo with the file transport = %v, want accepted", err)
	}
	for _, bad := range []string{"file://host/tmp/repo", "file://", "file://u@/r"} {
		if checkCloneURL(bad, withFile) == nil {
			t.Errorf("checkCloneURL(%q) with file = nil, want refused", bad)
		}
	}
}

// A password in a refused URL never reaches the error.
func TestBadURLHidesAPassword(t *testing.T) {
	err := checkCloneURL("https://me:s3cret@host/r.git", NewRepos().protocols)
	code, params := workspace.CodeOf(err)
	if code != "git.bad_url" {
		t.Fatalf("error = %v, want git.bad_url", err)
	}
	if strings.Contains(err.Error(), "s3cret") || strings.Contains(params["url"], "s3cret") {
		t.Errorf("error shows the password: %v %v", err, params)
	}
}

func TestCloneName(t *testing.T) {
	for url, want := range map[string]string{
		"https://github.com/owner/repo.git":  "repo",
		"https://github.com/owner/repo":      "repo",
		"https://github.com/owner/repo.git/": "repo",
		"git@github.com:owner/app.git":       "app",
		"host:app":                           "app",
		"ssh://host:2222/srv/tool.git":       "tool",
		"file:///tmp/fixtures/src":           "src",
		"git@host:.hidden.git":               "",
		"host:.git":                          "",
		"https://host/-dash.git":             "",
	} {
		if got := CloneName(url); got != want {
			t.Errorf("CloneName(%q) = %q, want %q", url, got, want)
		}
	}
}

func TestCheckRepoName(t *testing.T) {
	for _, ok := range []string{"app", "my app", "app.v2", "ñandú", "a-b_c"} {
		if err := checkRepoName(ok); err != nil {
			t.Errorf("checkRepoName(%q) = %v", ok, err)
		}
	}
	for _, bad := range []string{"", ".", "..", ".git", ".hidden", "-x", "a/b", "../x", `a\b`, "a:b", "a\nb", "a\x00b", " lead", "trail ", strings.Repeat("a", maxRepoName+1)} {
		err := checkRepoName(bad)
		if err == nil {
			t.Errorf("checkRepoName(%q) = nil, want project.bad_name", bad)
			continue
		}
		codeIs(t, err, "project.bad_name")
	}
}

// clone and init run only through Repos' own allow-list: the folder git's
// allow-list refuses both, and argv accepts only its two shapes.
func TestCloneAndInitAreNotInTheFolderAllowList(t *testing.T) {
	for _, args := range [][]string{
		{"clone", "--", "https://h/r", "/tmp/r"},
		{"init", "/tmp/r"},
		{"init"},
	} {
		for _, read := range []bool{true, false} {
			if _, err := GitArgs(read, args); err == nil {
				t.Errorf("GitArgs(%v, %v) = nil, want refused", read, args)
			}
		}
	}

	r := NewRepos()
	got, err := r.argv("clone", "https://h/o/r.git", "/p/r")
	if err != nil {
		t.Fatal(err)
	}
	want := []string{"--no-pager", "-c", "core.fsmonitor=false", "-c", "color.ui=false", "-c", "core.askPass=",
		"-c", "protocol.allow=never", "-c", "protocol.https.allow=always", "-c", "protocol.ssh.allow=always",
		"clone", "--quiet", "--", "https://h/o/r.git", "/p/r"}
	if !slices.Equal(got, want) {
		t.Errorf("argv clone =\n%q\nwant\n%q", got, want)
	}
	if got, err := r.argv("init", "/p/r"); err != nil || !slices.Equal(got[len(got)-4:], []string{"init", "--quiet", "--", "/p/r"}) {
		t.Errorf("argv init = %q, %v", got, err)
	}
	for _, bad := range [][]string{
		{"fetch", "https://h/r", "/p/r"},
		{"clone", "https://h/r"},
		{"clone", "-c", "/p/r"},
		{"clone", "https://h/r", "--bare"},
		{"clone", "https://h/r", "rel/r"},
		{"clone", "", "/p/r"},
		{"init", "rel"},
		{"init", "/p/r", "/q"},
	} {
		if _, err := r.argv(bad[0], bad[1:]...); err == nil {
			t.Errorf("argv(%q) = nil, want refused", bad)
		}
	}
}

// callRecorder is a runner that records its calls and answers with fn.
type callRecorder struct {
	mu    sync.Mutex
	calls []gitCall
	fn    func(ctx context.Context, c gitCall) (gitOut, error)
}

func (r *callRecorder) run(ctx context.Context, c gitCall) (gitOut, error) {
	r.mu.Lock()
	r.calls = append(r.calls, c)
	r.mu.Unlock()
	if r.fn == nil {
		return gitOut{}, nil
	}
	return r.fn(ctx, c)
}

// A clone runs git once, in the parent, with the hardening: the argv of
// argv, the transports and no way to prompt in its environment, the clone's
// timeout.
func TestCloneRunsGitWithTheHardening(t *testing.T) {
	parent := realParent(t)
	rec := &callRecorder{}
	r := NewRepos()
	r.run = rec.run

	got, err := r.Clone(context.Background(), parent, "", "git@github.com:owner/app.git")
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(parent, "app"); got != want {
		t.Errorf("Clone = %q, want %q", got, want)
	}
	if len(rec.calls) != 1 {
		t.Fatalf("git ran %d times, want 1", len(rec.calls))
	}
	c := rec.calls[0]
	if c.Dir != parent || c.Timeout != cloneTimeout {
		t.Errorf("call dir %q timeout %v", c.Dir, c.Timeout)
	}
	if tail := c.Args[len(c.Args)-5:]; !slices.Equal(tail, []string{"clone", "--quiet", "--", "git@github.com:owner/app.git", filepath.Join(parent, "app")}) {
		t.Errorf("args end %q", tail)
	}
	for _, kv := range []string{"GIT_ALLOW_PROTOCOL=https:ssh", "GIT_TERMINAL_PROMPT=0", "GIT_SSH_COMMAND=ssh -o BatchMode=yes", "SSH_ASKPASS=", "GCM_INTERACTIVE=never"} {
		if !slices.Contains(c.Env, kv) {
			t.Errorf("env lacks %s: %q", kv, c.Env)
		}
	}
}

// A refused URL, name or parent runs no git and makes nothing.
func TestCloneRefusalsRunNoGit(t *testing.T) {
	parent := realParent(t)
	file := filepath.Join(parent, "f")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	rec := &callRecorder{}
	r := NewRepos()
	r.run = rec.run
	ctx := context.Background()
	for _, tc := range []struct {
		parent, name, url, code string
	}{
		{parent, "", "file://" + parent, "git.bad_url"},
		{parent, "x", "ext::sh -c touch% /tmp/pwned", "git.bad_url"},
		{parent, "x", "-uhttps://h/r", "git.bad_url"},
		{parent, "../x", "https://h/r", "project.bad_name"},
		{parent, ".git", "https://h/r", "project.bad_name"},
		{parent, "", "git@host:.hidden.git", "project.name_needed"},
		{"rel/dir", "x", "https://h/r", "project.bad_parent"},
		{"", "x", "https://h/r", "project.bad_parent"},
		{parent + "/", "x", "https://h/r", "project.bad_parent"},
		{filepath.Join(parent, "missing"), "x", "https://h/r", "project.bad_parent"},
		{file, "x", "https://h/r", "project.bad_parent"},
		{parent, "f", "https://h/r", "project.exists"},
	} {
		_, err := r.Clone(ctx, tc.parent, tc.name, tc.url)
		codeIs(t, err, tc.code)
	}
	if len(rec.calls) != 0 {
		t.Errorf("git ran %d times for refused clones", len(rec.calls))
	}
	if entries, _ := os.ReadDir(parent); len(entries) != 1 {
		t.Errorf("the parent holds %d entries, want only f", len(entries))
	}
}

// A real clone of a local repository (file://, allowed in tests only) lands in
// parent/<name derived from the URL>, or in the name given.
func TestCloneALocalRepository(t *testing.T) {
	isolateGit(t)
	src := fixtureRepo(t, "src")
	parent := realParent(t)
	r := testRepos()

	got, err := r.Clone(context.Background(), parent, "", "file://"+src)
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(parent, "src"); got != want {
		t.Fatalf("Clone = %q, want %q", got, want)
	}
	if b, err := os.ReadFile(filepath.Join(got, "README.md")); err != nil || string(b) != "hello\n" { // #nosec G304 -- t.TempDir()
		t.Errorf("README.md = %q, %v", b, err)
	}
	if fi, err := os.Stat(filepath.Join(got, ".git")); err != nil || !fi.IsDir() {
		t.Errorf(".git: %v", err)
	}

	named, err := r.Clone(context.Background(), parent, "copy", "file://"+src)
	if err != nil || named != filepath.Join(parent, "copy") {
		t.Fatalf("Clone named = %q, %v", named, err)
	}

	// The same destination again: it is not empty now.
	_, err = r.Clone(context.Background(), parent, "copy", "file://"+src)
	codeIs(t, err, "project.exists")
}

// An existing empty directory is cloned into; one that holds anything, a file
// or a link in its place is refused and left as it was.
func TestCloneDestinationMustBeNewOrEmpty(t *testing.T) {
	isolateGit(t)
	src := fixtureRepo(t, "src")
	parent := realParent(t)
	r := testRepos()
	ctx := context.Background()

	if err := os.Mkdir(filepath.Join(parent, "empty"), 0o750); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Clone(ctx, parent, "empty", "file://"+src); err != nil {
		t.Fatalf("Clone into an empty dir: %v", err)
	}

	full := filepath.Join(parent, "full")
	if err := os.Mkdir(full, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(full, "keep.txt"), []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	_, err := r.Clone(ctx, parent, "full", "file://"+src)
	codeIs(t, err, "project.exists")
	if b, _ := os.ReadFile(filepath.Join(full, "keep.txt")); string(b) != "mine" { // #nosec G304 -- t.TempDir()
		t.Errorf("keep.txt = %q after a refused clone", b)
	}

	target := t.TempDir()
	if err := os.Symlink(target, filepath.Join(parent, "link")); err != nil {
		t.Fatal(err)
	}
	_, err = r.Clone(ctx, parent, "link", "file://"+src)
	codeIs(t, err, "project.exists")
	if entries, _ := os.ReadDir(target); len(entries) != 0 {
		t.Errorf("the link's target got %d entries", len(entries))
	}
}

// A clone git refuses leaves nothing it made: a folder it created is gone, an
// empty one that was there is empty again.
func TestFailedCloneLeavesTheDestinationAsItWas(t *testing.T) {
	isolateGit(t)
	parent := realParent(t)
	r := testRepos()
	ctx := context.Background()
	missing := "file://" + filepath.Join(parent, "no-such-repo")

	_, err := r.Clone(ctx, parent, "new", missing)
	codeIs(t, err, "git.clone_failed")
	if _, err := os.Lstat(filepath.Join(parent, "new")); !os.IsNotExist(err) {
		t.Errorf("new after a failed clone: %v, want gone", err)
	}

	empty := filepath.Join(parent, "empty")
	if err := os.Mkdir(empty, 0o750); err != nil {
		t.Fatal(err)
	}
	_, err = r.Clone(ctx, parent, "empty", missing)
	codeIs(t, err, "git.clone_failed")
	if entries, err := os.ReadDir(empty); err != nil || len(entries) != 0 {
		t.Errorf("empty after a failed clone: %d entries, %v", len(entries), err)
	}
}

// Defence in depth: past the URL check, git's own policy (protocol.allow=never
// and GIT_ALLOW_PROTOCOL) still refuses ext:: and, in production, file://.
func TestGitRefusesOtherTransportsWithTheReposPolicy(t *testing.T) {
	isolateGit(t)
	src := fixtureRepo(t, "src")
	parent := realParent(t)
	marker := filepath.Join(parent, "pwned")
	r := NewRepos()
	for i, u := range []string{"ext::sh -c touch% " + marker, "file://" + src} {
		dest := filepath.Join(parent, "d"+strconv.Itoa(i))
		args, err := r.argv("clone", u, dest)
		if err != nil {
			t.Fatal(err)
		}
		out, err := runGit(context.Background(), gitCall{Dir: parent, Args: args, Timeout: time.Minute, MaxOut: repoGitOut, Env: r.env()})
		if err != nil {
			t.Fatal(err)
		}
		if out.Code == 0 {
			t.Errorf("git clone %s succeeded under the production policy", u)
		}
		if !strings.Contains(string(out.Stderr), "not allowed") {
			t.Errorf("git clone %s said %q, want a transport refusal", u, out.Stderr)
		}
	}
	if _, err := os.Lstat(marker); !os.IsNotExist(err) {
		t.Errorf("the ext:: command ran: %v", err)
	}
}

// A clone git ends asking for a credential it may not prompt for is
// git.clone_auth, and what it wrote is removed.
func TestCloneNeedingCredentialsIsCoded(t *testing.T) {
	parent := realParent(t)
	r := NewRepos()
	r.run = func(_ context.Context, c gitCall) (gitOut, error) {
		dest := c.Args[len(c.Args)-1]
		if err := os.WriteFile(filepath.Join(dest, "partial"), nil, 0o600); err != nil {
			t.Error(err)
		}
		return gitOut{Code: 128, Stderr: []byte("fatal: could not read Username for 'https://github.com': terminal prompts disabled\n")}, nil
	}
	_, err := r.Clone(context.Background(), parent, "", "https://github.com/owner/private.git")
	codeIs(t, err, "git.clone_auth")
	if _, err := os.Lstat(filepath.Join(parent, "private")); !os.IsNotExist(err) {
		t.Errorf("private after an auth failure: %v, want gone", err)
	}

	r.run = func(context.Context, gitCall) (gitOut, error) {
		return gitOut{Code: 128, Stderr: []byte("Host key verification failed.\nfatal: Could not read from remote repository.\n")}, nil
	}
	_, err = r.Clone(context.Background(), parent, "", "git@unknown.example:o/r.git")
	codeIs(t, err, "git.clone_auth")
}

// A clone past its timeout is git.clone_timeout; one the caller cancels
// answers the context's error. Either way the folder is removed. The runner
// waits on its context, so nothing here waits on the clock.
func TestCloneTimeoutAndCancel(t *testing.T) {
	parent := realParent(t)
	r := NewRepos()
	r.timeout = time.Nanosecond
	r.run = func(ctx context.Context, _ gitCall) (gitOut, error) {
		<-ctx.Done()
		return gitOut{Code: -1}, nil
	}
	_, err := r.Clone(context.Background(), parent, "slow", "https://h/o/slow.git")
	codeIs(t, err, "git.clone_timeout")
	if _, err := os.Lstat(filepath.Join(parent, "slow")); !os.IsNotExist(err) {
		t.Errorf("slow after a timeout: %v, want gone", err)
	}

	r = NewRepos()
	started := make(chan struct{})
	r.run = func(ctx context.Context, _ gitCall) (gitOut, error) {
		close(started)
		<-ctx.Done()
		return gitOut{Code: -1}, nil
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := r.Clone(ctx, parent, "gone", "https://h/o/gone.git")
		done <- err
	}()
	<-started
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Fatalf("Clone after cancel = %v, want context.Canceled", err)
	}
	if _, err := os.Lstat(filepath.Join(parent, "gone")); !os.IsNotExist(err) {
		t.Errorf("gone after a cancel: %v, want gone", err)
	}
}

// Clones past maxClones wait for a slot; a waiting one whose ctx ends gives
// up without running git.
func TestClonesAreBounded(t *testing.T) {
	parent := realParent(t)
	r := NewRepos()
	release := make(chan struct{})
	running := make(chan struct{}, maxClones)
	r.run = func(context.Context, gitCall) (gitOut, error) {
		running <- struct{}{}
		<-release
		return gitOut{}, nil
	}
	var wg sync.WaitGroup
	for i := range maxClones {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := r.Clone(context.Background(), parent, "r"+strconv.Itoa(i), "https://h/o/r.git"); err != nil {
				t.Error(err)
			}
		}()
	}
	for range maxClones {
		<-running
	}
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	if _, err := r.Clone(ctx, parent, "late", "https://h/o/r.git"); !errors.Is(err, context.Canceled) {
		t.Errorf("a clone past the bound with its ctx ended = %v, want context.Canceled", err)
	}
	close(release)
	wg.Wait()
	if _, err := os.Lstat(filepath.Join(parent, "late")); !os.IsNotExist(err) {
		t.Errorf("late was created: %v", err)
	}
}

// Create makes the folder and a repository in it; it refuses a name that is
// taken, even by an empty directory.
func TestCreateMakesARepository(t *testing.T) {
	isolateGit(t)
	parent := realParent(t)
	r := NewRepos()
	ctx := context.Background()

	got, err := r.Create(ctx, parent, "fresh")
	if err != nil {
		t.Fatal(err)
	}
	if want := filepath.Join(parent, "fresh"); got != want {
		t.Fatalf("Create = %q, want %q", got, want)
	}
	if fi, err := os.Stat(filepath.Join(got, ".git")); err != nil || !fi.IsDir() {
		t.Errorf(".git: %v", err)
	}
	_, err = r.Create(ctx, parent, "fresh")
	codeIs(t, err, "project.exists")

	if err := os.Mkdir(filepath.Join(parent, "empty"), 0o750); err != nil {
		t.Fatal(err)
	}
	_, err = r.Create(ctx, parent, "empty")
	codeIs(t, err, "project.exists")
	_, err = r.Create(ctx, parent, "a/b")
	codeIs(t, err, "project.bad_name")
	_, err = r.Create(ctx, "relative", "x")
	codeIs(t, err, "project.bad_parent")
}

// Create runs `git init --quiet -- <dest>` in dest, with the same
// environment; a failure removes the folder.
func TestCreateFailureRemovesTheFolder(t *testing.T) {
	parent := realParent(t)
	rec := &callRecorder{fn: func(context.Context, gitCall) (gitOut, error) {
		return gitOut{Code: 1, Stderr: []byte("fatal: boom\n")}, nil
	}}
	r := NewRepos()
	r.run = rec.run
	_, err := r.Create(context.Background(), parent, "app")
	codeIs(t, err, "git.init_failed")
	if _, err := os.Lstat(filepath.Join(parent, "app")); !os.IsNotExist(err) {
		t.Errorf("app after a failed init: %v, want gone", err)
	}
	c := rec.calls[0]
	dest := filepath.Join(parent, "app")
	if c.Dir != dest || !slices.Equal(c.Args[len(c.Args)-4:], []string{"init", "--quiet", "--", dest}) || !slices.Contains(c.Env, "GIT_TERMINAL_PROMPT=0") {
		t.Errorf("init call = %+v", c)
	}
}
