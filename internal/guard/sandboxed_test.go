package guard

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

// Under the sandbox the reader of a task's files starts no transport for an
// object its repository lacks.
func TestSandboxedGitReadStartsNothing(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_NO_REPLACE_OBJECTS", "")
	dir, mark := t.TempDir(), filepath.Join(t.TempDir(), "ran")
	for _, args := range [][]string{
		{"init", "-q"},
		{"config", "core.repositoryformatversion", "1"},
		{"config", "extensions.partialClone", "origin"},
		{"config", "remote.origin.url", "ssh://nobody.invalid/x"},
		{"config", "remote.origin.promisor", "true"},
		{"config", "core.sshCommand", "touch " + mark + "; false"},
		{"config", "protocol.ssh.allow", "always"},
	} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil { // #nosec G204 -- a temp repo
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	Sandbox(true)
	t.Cleanup(func() { Sandbox(false) })
	_, _ = gitRead(dir, "cat-file", "blob", strings.Repeat("1", 40))
	if _, err := os.Stat(mark); err == nil {
		t.Error("the transport ran")
	}
}

// Under the sandbox a read of the history checks no signature, which is a
// program the repository's settings name.
func TestSandboxedReadChecksNoSignature(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("GIT_CONFIG_NOSYSTEM", "1")
	t.Setenv("GIT_NO_REPLACE_OBJECTS", "")
	dir, mark := t.TempDir(), filepath.Join(t.TempDir(), "ran")
	sh := func(stdin string, args ...string) string {
		t.Helper()
		cmd := exec.Command("git", append([]string{"-C", dir}, args...)...) // #nosec G204 -- a temp repo
		cmd.Stdin = strings.NewReader(stdin)
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
		return strings.TrimSpace(string(out))
	}
	sh("", "init", "-q")
	tree := sh("", "write-tree")
	id := sh("tree "+tree+"\nauthor a <a@t> 1 +0000\ncommitter a <a@t> 1 +0000\ngpgsig -----BEGIN PGP SIGNATURE-----\n x\n -----END PGP SIGNATURE-----\n\nm\n",
		"hash-object", "-t", "commit", "-w", "--stdin")
	program := filepath.Join(t.TempDir(), "gpg")
	if err := os.WriteFile(program, []byte("#!/bin/sh\ntouch "+mark+"\n"), 0o700); err != nil { // #nosec G306 -- a test's script
		t.Fatal(err)
	}
	sh("", "config", "log.showSignature", "true")
	sh("", "config", "gpg.program", program)
	Sandbox(true)
	t.Cleanup(func() { Sandbox(false) })
	if _, err := gitRead(dir, "log", "-1", "--format=%s", id); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(mark); err == nil {
		t.Error("the signature program ran")
	}
}

// What a context says for a task's folder allows no transport under the sandbox.
func TestSandboxedEnvForAllowsNoTransport(t *testing.T) {
	t.Setenv("GIT_NO_REPLACE_OBJECTS", "")
	Sandbox(true)
	t.Cleanup(func() { Sandbox(false) })
	ctx := WithGitEnv(context.Background(), "/wt", []string{"GIT_DIR=/g"}, nil)
	if env := EnvFor(ctx, "/wt", nil); !slices.Contains(env, "GIT_ALLOW_PROTOCOL=none") {
		t.Errorf("env = %v", env)
	}
}

// With the sandbox off a command's environment stays unset, as it was.
func TestReadOnlyLeavesAnUnsetEnvironmentAlone(t *testing.T) {
	t.Setenv("GIT_NO_REPLACE_OBJECTS", "")
	if env := ReadOnly(nil); env != nil {
		t.Errorf("off: %v", env)
	}
	Sandbox(true)
	t.Cleanup(func() { Sandbox(false) })
	if env := ReadOnly(nil); !slices.ContainsFunc(env, func(e string) bool { return strings.HasPrefix(e, "PATH=") }) {
		t.Errorf("on: the process's environment is gone: %v", env)
	}
}
