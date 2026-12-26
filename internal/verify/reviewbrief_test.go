package verify_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/contract"
	"github.com/Guria-Studio/orch/internal/engine"
	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/verify"
)

func symlink(t *testing.T, path, target string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
}

// reviewed verifies dir with claude reviewing and returns what it was sent.
func reviewed(t *testing.T, dir, checklist, specRef string) (string, contract.VerifyResult) {
	t.Helper()
	return reviewedFrom(t, dir, "", checklist, specRef)
}

// reviewedFrom is reviewed with dir a worktree of the person's checkout root.
func reviewedFrom(t *testing.T, dir, root, checklist, specRef string) (string, contract.VerifyResult) {
	t.Helper()
	fakeReviewer(t, "0", []byte(approveAnswer))
	seen := recordReviews(t, "")
	v := verify.Verifier{Cfg: config.Verify{Review: true, Reviewer: "claude", TimeoutS: 30, Checklist: checklist},
		Base: "main", Root: root, SpecRoot: "specs", Rules: true, Once: engine.OneShot{}}
	res := v.Verify(context.Background(), engine.VerifyRequest{TaskID: "T-1", Writer: model.BackendCodex, Dir: dir, SpecRef: specRef})
	got := reviews(t, seen)
	if len(got) != 1 {
		t.Fatalf("reviews = %d, result %+v", len(got), res)
	}
	return got[0], res
}

const lesson = "---\nkind: rule\ntitle: A\narea: ['**']\n---\n"

// The worktree the reviewer's brief is read from is the agent's: it must not
// reach a file outside the repository, or a secret one.
func TestReviewBriefRefuses(t *testing.T) {
	outside := func(t *testing.T, dir, body string) string {
		path := filepath.Join(filepath.Dir(dir), "outside.md")
		write(t, path, body)
		return path
	}
	spec := "## Load {#load}\n" + private + "\n"
	for name, set := range map[string]func(t *testing.T, dir string) (checklist, specRef, leftOut string){
		"a linked checklist": func(t *testing.T, dir string) (string, string, string) {
			symlink(t, filepath.Join(dir, ".orch", "review.md"), outside(t, dir, private))
			commitAll(t, dir)
			return "", "", ".orch/review.md: a link that leads outside the repository"
		},
		"a secret checklist": func(t *testing.T, dir string) (string, string, string) {
			write(t, filepath.Join(dir, ".env"), private)
			return ".env", "", ".env: a secret file"
		},
		"a linked rule": func(t *testing.T, dir string) (string, string, string) {
			symlink(t, filepath.Join(dir, ".orch", "knowledge", "a.md"), outside(t, dir, lesson+private))
			commitAll(t, dir)
			return "", "", ".orch/knowledge/a.md: a link that leads outside the repository"
		},
		"a linked spec": func(t *testing.T, dir string) (string, string, string) {
			symlink(t, filepath.Join(dir, "specs", "f1.md"), outside(t, dir, spec))
			commitAll(t, dir)
			return "", "f1.md#load", "specs/f1.md: a link that leads outside the repository"
		},
		"a spec linked to a secret": func(t *testing.T, dir string) (string, string, string) {
			write(t, filepath.Join(dir, ".env"), spec)
			symlink(t, filepath.Join(dir, "specs", "f1.md"), "../.env")
			return "", "f1.md#load", "specs/f1.md: a secret file"
		},
	} {
		t.Run(name, func(t *testing.T) {
			dir := branchWithWork(t)
			checklist, specRef, leftOut := set(t, dir)
			sent, res := reviewed(t, dir, checklist, specRef)
			if strings.Contains(sent, private) {
				t.Errorf("sent: %s", sent)
			}
			var said []string
			for _, f := range res.BriefLeftOut {
				said = append(said, f.File+": "+f.Reason)
			}
			if strings.Join(said, "; ") != leftOut {
				t.Errorf("left out %q, want %q", said, leftOut)
			}
		})
	}
}

// What a person has not committed yet, and a link that stays in the
// repository, are still read.
func TestReviewBriefReadsTheWorktree(t *testing.T) {
	dir := branchWithWork(t)
	write(t, filepath.Join(dir, ".orch", "review.md"), "UNCOMMITTED-CHECKLIST\n")
	write(t, filepath.Join(dir, ".orch", "knowledge", "a.md"), lesson+"UNCOMMITTED-RULE\n")
	write(t, filepath.Join(dir, "docs", "f1.md"), "## Load {#load}\nLINKED-SPEC\n")
	symlink(t, filepath.Join(dir, "specs", "f1.md"), "../docs/f1.md")
	sent, res := reviewed(t, dir, "", "f1.md#load")
	for _, want := range []string{"UNCOMMITTED-CHECKLIST", "UNCOMMITTED-RULE", "LINKED-SPEC"} {
		if !strings.Contains(sent, want) {
			t.Errorf("the prompt lacks %s: %s", want, sent)
		}
	}
	if len(res.BriefLeftOut) != 0 {
		t.Errorf("left out %v", res.BriefLeftOut)
	}
}

func gitDo(t *testing.T, dir string, args ...string) {
	t.Helper()
	// #nosec G204 -- this test's own fixed git subcommands.
	cmd := exec.Command("git", append([]string{"-c", "user.email=t@example.test", "-c", "user.name=t", "-C", dir}, args...)...)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("git %v: %v\n%s", args, err, out)
	}
}

func commitAll(t *testing.T, dir string) {
	t.Helper()
	gitDo(t, dir, "add", "-A")
	gitDo(t, dir, "commit", "-q", "-m", "more")
}

// commitOnBase commits what is in dir on main and merges it into the branch.
func commitOnBase(t *testing.T, dir string) {
	t.Helper()
	gitDo(t, dir, "checkout", "-q", "main")
	commitAll(t, dir)
	gitDo(t, dir, "checkout", "-q", "orch/T-1")
	gitDo(t, dir, "merge", "-q", "--no-edit", "main")
}

// vault is a folder of the person's outside the repository, with a spec, a
// lesson and a checklist.
func vault(t *testing.T, mark string) string {
	t.Helper()
	v := t.TempDir()
	write(t, filepath.Join(v, "f1.md"), "## Load {#load}\n"+mark+"-SPEC\n")
	write(t, filepath.Join(v, "review.md"), mark+"-CHECKLIST\n")
	write(t, filepath.Join(v, "knowledge", "a.md"), lesson+mark+"-RULE\n")
	return v
}

func linkVault(t *testing.T, dir, v string) {
	t.Helper()
	symlink(t, filepath.Join(dir, "specs"), v)
	symlink(t, filepath.Join(dir, ".orch", "knowledge"), filepath.Join(v, "knowledge"))
	symlink(t, filepath.Join(dir, ".orch", "review.md"), filepath.Join(v, "review.md"))
}

func wantSent(t *testing.T, sent string, res contract.VerifyResult) {
	t.Helper()
	for _, want := range []string{"VAULT-SPEC", "VAULT-CHECKLIST", "VAULT-RULE"} {
		if !strings.Contains(sent, want) {
			t.Errorf("the prompt lacks %s: %s", want, sent)
		}
	}
	if len(res.BriefLeftOut) != 0 {
		t.Errorf("left out %v", res.BriefLeftOut)
	}
}

// A person who keeps specs and lessons outside the repository, through a
// link, keeps them in the review.
func TestReviewBriefFollowsAPersonsLink(t *testing.T) {
	for name, commit := range map[string]func(*testing.T, string){
		"tracked in the base": commitOnBase,
		"untracked":           func(*testing.T, string) {},
	} {
		t.Run(name, func(t *testing.T) {
			dir := branchWithWork(t)
			linkVault(t, dir, vault(t, "VAULT"))
			commit(t, dir)
			sent, res := reviewed(t, dir, "", "f1.md#load")
			wantSent(t, sent, res)
		})
	}
}

func TestReviewBriefRefusesAChangedLink(t *testing.T) {
	dir := branchWithWork(t)
	symlink(t, filepath.Join(dir, "specs"), vault(t, "VAULT"))
	commitOnBase(t, dir)
	if err := os.Remove(filepath.Join(dir, "specs")); err != nil {
		t.Fatal(err)
	}
	symlink(t, filepath.Join(dir, "specs"), vault(t, private))
	commitAll(t, dir)
	sent, res := reviewed(t, dir, "", "f1.md#load")
	want := contract.UnreadFile{File: "specs/f1.md", Reason: "a link that leads outside the repository"}
	if strings.Contains(sent, private) || len(res.BriefLeftOut) != 1 || res.BriefLeftOut[0] != want {
		t.Errorf("left out %v, sent %s", res.BriefLeftOut, sent)
	}
}

// taskWorktree is a task's worktree, on its own branch, of a new checkout.
func taskWorktree(t *testing.T) (root, dir string) {
	t.Helper()
	root = branchWithWork(t)
	gitDo(t, root, "checkout", "-q", "main")
	dir = filepath.Join(t.TempDir(), "T-1")
	gitDo(t, root, "worktree", "add", "-q", dir, "orch/T-1")
	return root, dir
}

// In a task's worktree an untracked link is the task's, ignored or not,
// unless the person's own checkout has the same one (a setup command's).
func TestReviewBriefInATaskWorktree(t *testing.T) {
	t.Run("the task's", func(t *testing.T) {
		root, dir := taskWorktree(t)
		symlink(t, filepath.Join(dir, "specs"), vault(t, private))
		sent, res := reviewedFrom(t, dir, root, "", "f1.md#load")
		if strings.Contains(sent, private) || len(res.BriefLeftOut) != 1 {
			t.Errorf("left out %v, sent %s", res.BriefLeftOut, sent)
		}
	})
	t.Run("the person's", func(t *testing.T) {
		root, dir := taskWorktree(t)
		v := vault(t, "VAULT")
		linkVault(t, root, v)
		linkVault(t, dir, v)
		sent, res := reviewedFrom(t, dir, root, "", "f1.md#load")
		wantSent(t, sent, res)
	})
}

// A replace ref that shows the task's commit as its base would leave nothing
// to count or check.
func TestVerifyCountsTheCommitsAsStored(t *testing.T) {
	dir := branchWithWork(t)
	gitDo(t, dir, "replace", "HEAD", "main")
	v := verify.Verifier{Cfg: config.Verify{}, Base: "main", Once: engine.OneShot{}}
	res := v.Verify(context.Background(), engine.VerifyRequest{TaskID: "T-1", Dir: dir})
	if res.Diff == nil || res.Diff.Files != 1 {
		t.Errorf("diff %+v", res.Diff)
	}
}

// sharedFolder is a folder beside root with a checklist and a spec.
func sharedFolder(t *testing.T, beside, mark string) {
	t.Helper()
	dir := filepath.Join(filepath.Dir(beside), "shared")
	write(t, filepath.Join(dir, "review.md"), mark+"-CHECKLIST\n")
	write(t, filepath.Join(dir, "f1.md"), "## Load {#load}\n"+mark+"-SPEC\n")
}

// A path out of the repository that the person wrote is their choice, and is
// read from their checkout, whatever sits beside the task's worktree.
func TestReviewBriefFollowsAPersonsPathOutside(t *testing.T) {
	root, dir := taskWorktree(t)
	sharedFolder(t, root, "THEIRS")
	sharedFolder(t, dir, private)
	sent, res := reviewedFrom(t, dir, root, "../shared/review.md", "../../shared/f1.md#load")
	if !strings.Contains(sent, "THEIRS-CHECKLIST") || !strings.Contains(sent, "THEIRS-SPEC") ||
		strings.Contains(sent, private) || len(res.BriefLeftOut) != 0 {
		t.Errorf("left out %v, sent %s", res.BriefLeftOut, sent)
	}
}

// A file that only the worktree's side of such a path has is the task's.
func TestReviewBriefRefusesAPathOutsideOnlyTheWorktreeHas(t *testing.T) {
	root, dir := taskWorktree(t)
	sharedFolder(t, dir, private)
	sent, res := reviewedFrom(t, dir, root, "../shared/review.md", "")
	want := contract.UnreadFile{File: "../shared/review.md", Reason: "outside the repository"}
	if strings.Contains(sent, private) || len(res.BriefLeftOut) != 1 || res.BriefLeftOut[0] != want {
		t.Errorf("left out %v, sent %s", res.BriefLeftOut, sent)
	}
}
