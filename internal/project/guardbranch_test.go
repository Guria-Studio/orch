package project

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/config"
)

// A textconv driver (sops, or one that shows nothing) changes what git shows
// of a file; a push sends what is committed.
func TestGuardBranchIgnoresTextconv(t *testing.T) {
	// Assembled at run time so this file does not trip secret scanning.
	token := "ghp_" + strings.Repeat("A1b2", 9)
	for name, removed := range map[string]bool{"in the net diff": false, "only in history": true} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			git := func(args ...string) {
				t.Helper()
				// #nosec G204 -- fixed git subcommands on a temp repo.
				cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.email=t@t.test", "-c", "user.name=t"}, args...)...)
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("git %v: %v\n%s", args, err, out)
				}
			}
			commit := func(file, body string) {
				t.Helper()
				if err := os.WriteFile(filepath.Join(dir, file), []byte(body), 0o600); err != nil {
					t.Fatal(err)
				}
				git("add", "-A")
				git("commit", "-qm", file)
			}
			git("init", "-q")
			git("symbolic-ref", "HEAD", "refs/heads/main")
			git("config", "diff.hide.textconv", "true")
			commit(".gitattributes", "*.txt diff=hide\n")
			git("switch", "-qc", "orch/T-1")
			commit("key.txt", token+"\n")
			if removed {
				git("rm", "-q", "key.txt")
				git("commit", "-qm", "rm")
			}

			blocked, _, err := GuardBranch(context.Background(), dir, "main", "orch/T-1", config.Guard{Secrets: "block"})
			if err != nil || len(blocked) == 0 {
				t.Errorf("blocked = %v, %v, want the token found", blocked, err)
			}
		})
	}
}

// With secrets off the commits are not needed, so a read that would fail is
// not made.
func TestScanWithSecretsOffReadsNoCommits(t *testing.T) {
	found, err := ScanWithHistory(context.Background(), t.TempDir(), "", config.Guard{Secrets: "off", Debug: "warn"}, "HEAD")
	if err != nil || len(found) != 0 {
		t.Errorf("ScanWithHistory = %v, %v", found, err)
	}
}

// A replace ref shows git log other content than a push sends.
func TestGuardBranchIgnoresReplacedObjects(t *testing.T) {
	// Assembled at run time so this file does not trip secret scanning.
	token := "ghp_" + strings.Repeat("A1b2", 9)
	dir := t.TempDir()
	git := func(args ...string) string {
		t.Helper()
		// #nosec G204 -- fixed git subcommands on a temp repo.
		cmd := exec.Command("git", append([]string{"-C", dir, "-c", "user.email=t@t.test", "-c", "user.name=t"}, args...)...)
		out, err := cmd.Output()
		if err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
		return strings.TrimSpace(string(out))
	}
	commit := func(file, body string) {
		t.Helper()
		if err := os.WriteFile(filepath.Join(dir, file), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		git("add", "-A")
		git("commit", "-qm", file)
	}
	git("init", "-q")
	git("symbolic-ref", "HEAD", "refs/heads/main")
	commit("clean.txt", "clean\n")
	git("switch", "-qc", "orch/T-1")
	commit("key.txt", token+"\n")
	git("replace", git("rev-parse", "HEAD:key.txt"), git("rev-parse", "HEAD:clean.txt"))

	blocked, _, err := GuardBranch(context.Background(), dir, "main", "orch/T-1", config.Guard{Secrets: "block"})
	if err != nil || len(blocked) == 0 {
		t.Errorf("blocked = %v, %v, want the token found", blocked, err)
	}
}

// The net diff is read as text too. With secrets off it is the only read.
func TestGuardBranchReadsFilesMarkedBinary(t *testing.T) {
	dir := t.TempDir()
	git := func(args ...string) {
		c := exec.Command("git", args...)
		c.Dir = dir
		c.Env = append(os.Environ(), "GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@example.com", "GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@example.com")
		if out, err := c.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v %s", args, err, out)
		}
	}
	git("init", "-q", "-b", "main")
	git("commit", "-q", "--allow-empty", "-m", "i")
	git("checkout", "-q", "-b", "orch/T-1")
	for name, content := range map[string]string{"a.js": "console.log(1)\n", ".gitattributes": "a.js -diff\n"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(content), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	git("add", "-A")
	git("commit", "-qm", "work")
	_, warned, err := GuardBranch(context.Background(), dir, "main", "orch/T-1", config.Guard{Debug: "warn"})
	if err != nil || len(warned) != 1 {
		t.Errorf("warned %v, err %v, want the console.log", warned, err)
	}
}
