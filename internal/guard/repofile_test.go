package guard

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
)

// A task that breaks git in its worktree does not make its own link the
// person's: a question git cannot answer is a refusal.
func TestReadRepoFileRefusesATaskLinkGitCannotJudge(t *testing.T) {
	git := func(t *testing.T, dir string, args ...string) string {
		t.Helper()
		out, err := gitRead(dir, append([]string{"-c", "user.name=t", "-c", "user.email=t@t", "-c", "commit.gpgsign=false"}, args...)...)
		if err != nil {
			t.Fatalf("git %v: %v", args, err)
		}
		return out
	}
	put := func(t *testing.T, name, text string) {
		t.Helper()
		if err := os.WriteFile(name, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// repo is the person's checkout, work a task's worktree of it, inside it
	// as orch makes them, holding a link to a file outside.
	setup := func(t *testing.T) (repo, work, base, outside string) {
		t.Helper()
		outside = filepath.Join(t.TempDir(), "notes.md")
		put(t, outside, "not for a provider")
		repo = t.TempDir()
		git(t, repo, "init", "-q", "-b", "main")
		put(t, filepath.Join(repo, "a.md"), "a")
		git(t, repo, "add", "a.md")
		git(t, repo, "commit", "-qm", "a")
		base = git(t, repo, "rev-parse", "HEAD")[:40]
		work = filepath.Join(repo, ".orchestrator", "wt")
		git(t, repo, "worktree", "add", "-q", "-b", "task", work)
		if err := os.Symlink(outside, filepath.Join(work, "spec.md")); err != nil {
			t.Fatal(err)
		}
		return repo, work, base, outside
	}
	// ownRepo replaces the worktree's repository with one of the agent's own,
	// whose main already has the link.
	ownRepo := func(t *testing.T, work string) {
		t.Helper()
		if err := os.Remove(filepath.Join(work, ".git")); err != nil {
			t.Fatal(err)
		}
		git(t, work, "init", "-q", "-b", "main")
		git(t, work, "add", "spec.md")
		git(t, work, "commit", "-qm", "mine")
	}
	refused := func(t *testing.T, dir string, from Checkout) {
		t.Helper()
		text, err := ReadRepoFile(dir, "spec.md", from)
		var no *Refused
		if !errors.As(err, &no) {
			t.Fatalf("read %q, %v; want it refused", text, err)
		}
	}

	t.Run("garbage .git", func(t *testing.T) {
		repo, work, base, _ := setup(t)
		put(t, filepath.Join(work, ".git"), "garbage")
		refused(t, work, Checkout{Base: base, Own: repo})
	})
	t.Run("no .git in the worktree", func(t *testing.T) {
		repo, work, base, _ := setup(t)
		if err := os.Remove(filepath.Join(work, ".git")); err != nil {
			t.Fatal(err)
		}
		refused(t, work, Checkout{Base: base, Own: repo})
	})
	t.Run("another repository", func(t *testing.T) {
		repo, work, _, _ := setup(t)
		ownRepo(t, work)
		refused(t, work, Checkout{Base: "main", Own: repo})
	})
	t.Run("a base id that is not there", func(t *testing.T) {
		repo, work, _, _ := setup(t)
		git(t, work, "add", "spec.md")
		git(t, work, "commit", "-qm", "link")
		refused(t, work, Checkout{Base: "0123456789012345678901234567890123456789", Own: repo})
	})
	// Without a worktree, a project whose base is not there (on master, none
	// configured) keeps its linked folder, tracked or not.
	t.Run("an unknown base in the person's own checkout", func(t *testing.T) {
		notes := t.TempDir()
		put(t, filepath.Join(notes, "f1.md"), "the spec")
		for _, state := range []string{"tracked", "untracked", "no commits"} {
			repo := t.TempDir()
			git(t, repo, "init", "-q", "-b", "master")
			if state != "no commits" {
				put(t, filepath.Join(repo, "a.md"), "a")
				git(t, repo, "add", "a.md")
				git(t, repo, "commit", "-qm", "a")
			}
			if err := os.Symlink(notes, filepath.Join(repo, "specs")); err != nil {
				t.Fatal(err)
			}
			if state == "tracked" {
				git(t, repo, "add", "specs")
				git(t, repo, "commit", "-qm", "specs")
			}
			if _, err := ReadRepoFile(repo, "specs/f1.md", Checkout{Base: "main", Own: repo}); err != nil {
				t.Errorf("%s: %v", state, err)
			}
		}
	})
	t.Run("the person's links are still read", func(t *testing.T) {
		repo, work, base, outside := setup(t)
		if err := os.Symlink(outside, filepath.Join(repo, "spec.md")); err != nil {
			t.Fatal(err)
		}
		plain := t.TempDir()
		if err := os.Symlink(outside, filepath.Join(plain, "spec.md")); err != nil {
			t.Fatal(err)
		}
		for dir, own := range map[string]string{repo: repo, work: repo, plain: plain} {
			if _, err := ReadRepoFile(dir, "spec.md", Checkout{Base: base, Own: own}); err != nil {
				t.Errorf("%s: %v", dir, err)
			}
		}
	})
}
