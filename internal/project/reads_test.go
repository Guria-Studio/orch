package project

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/guard"
)

func shGit(t *testing.T, dir string, args ...string) string {
	t.Helper()
	args = append([]string{"-C", dir, "-c", "user.email=t@t.test", "-c", "user.name=t"}, args...)
	out, err := exec.Command("git", args...).CombinedOutput() // #nosec G204 -- a temp repo
	if err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func sandboxOn(t *testing.T) {
	t.Helper()
	t.Setenv("GIT_NO_REPLACE_OBJECTS", "")
	guard.Sandbox(true)
	t.Cleanup(func() { guard.Sandbox(false) })
}

// lackingRepo is a partial clone by its settings, with a ref naming an object
// it lacks and a transport that leaves the returned mark behind.
func lackingRepo(t *testing.T) (dir, mark string) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	dir, mark = t.TempDir(), filepath.Join(t.TempDir(), "ran")
	shGit(t, dir, "init", "-q", "-b", "main")
	shGit(t, dir, "commit", "-q", "--allow-empty", "-m", "base")
	for k, v := range map[string]string{
		"core.repositoryformatversion": "1", "extensions.partialClone": "origin",
		"remote.origin.url": "ssh://nobody.invalid/x", "remote.origin.promisor": "true",
		"core.sshCommand": "touch " + mark + "; false", "protocol.ssh.allow": "always",
	} {
		shGit(t, dir, "config", k, v)
	}
	ref := filepath.Join(dir, ".git", "refs", "remotes", "origin")
	if err := os.MkdirAll(ref, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(ref, "main"), []byte(strings.Repeat("1", 40)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return dir, mark
}

// Under the sandbox no read starts a transport for an object it lacks.
func TestSandboxedReadsStartNothing(t *testing.T) {
	for name, read := range map[string]func(dir string){
		"BaseRef":   func(dir string) { BaseRef(dir, "main") },
		"ReadAtRef": func(dir string) { _, _ = ReadAtRef(dir, "origin/main", "f") },
		"guardRead": func(dir string) {
			_, _ = guardRead(context.Background(), dir, "x", "cat-file", "-e", "origin/main^{commit}")
		},
		"ReadRepoFile": func(dir string) {
			_ = os.WriteFile(filepath.Join(dir, "f"), []byte("x"), 0o600)
			_, _ = guard.ReadRepoFile(dir, "f", guard.Checkout{Base: "origin/main", Outside: true})
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir, mark := lackingRepo(t)
			sandboxOn(t)
			read(dir)
			if _, err := os.Stat(mark); err == nil {
				t.Error("the transport ran")
			}
		})
	}
}

// With the sandbox off a partial clone still fetches what a read needs, which
// is why only the sandbox forbids it.
func TestPartialCloneReadFetchesOnlyWithTheSandboxOff(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	origin, clone := t.TempDir(), filepath.Join(t.TempDir(), "clone")
	shGit(t, origin, "init", "-q", "-b", "main")
	shGit(t, origin, "config", "uploadpack.allowFilter", "true")
	for _, body := range []string{"old\n", "new\n"} {
		if err := os.WriteFile(filepath.Join(origin, "f"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		shGit(t, origin, "add", "f")
		shGit(t, origin, "commit", "-q", "-m", body)
	}
	shGit(t, origin, "clone", "-q", "--filter=blob:none", "file://"+origin, clone)
	t.Run("sandbox on", func(t *testing.T) {
		sandboxOn(t)
		if got, err := ReadAtRef(clone, "HEAD~1", "f"); err == nil {
			t.Errorf("read %q with no transport", got)
		}
	})
	if got, err := ReadAtRef(clone, "HEAD~1", "f"); err != nil || got != "old\n" {
		t.Errorf("sandbox off: %q %v", got, err)
	}
}

// Opening a sandboxed project, as the dashboard does for each of a portfolio,
// sets how this process's git reads.
func TestOpeningASandboxedProjectSetsHowGitReads(t *testing.T) {
	t.Setenv("GIT_NO_REPLACE_OBJECTS", "")
	t.Cleanup(func() { guard.Sandbox(false) })
	root := t.TempDir()
	var cfg config.Config
	cfg.Dispatch.Sandbox = true
	p, err := OpenWith(context.Background(), config.Paths{Root: root}, cfg)
	if err == nil {
		t.Cleanup(func() { _ = p.Close() })
	}
	if len(guard.ReadOnly(nil)) == 0 {
		t.Errorf("the switch is off (open: %v)", err)
	}
}
