package verify_test

import (
	"context"
	"os"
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
	fakeReviewer(t, "0", []byte(approveAnswer))
	seen := recordReviews(t, "")
	v := verify.Verifier{Cfg: config.Verify{Review: true, Reviewer: "claude", TimeoutS: 30, Checklist: checklist},
		Base: "main", SpecRoot: "specs", Rules: true, Once: engine.OneShot{}}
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
			return "", "", ".orch/review.md: a link that leads outside the repository"
		},
		"a checklist outside": func(t *testing.T, dir string) (string, string, string) {
			outside(t, dir, private)
			return "../outside.md", "", "../outside.md: outside the repository"
		},
		"a secret checklist": func(t *testing.T, dir string) (string, string, string) {
			write(t, filepath.Join(dir, ".env"), private)
			return ".env", "", ".env: a secret file"
		},
		"a linked rule": func(t *testing.T, dir string) (string, string, string) {
			symlink(t, filepath.Join(dir, ".orch", "knowledge", "a.md"), outside(t, dir, lesson+private))
			return "", "", ".orch/knowledge/a.md: a link that leads outside the repository"
		},
		"a linked spec": func(t *testing.T, dir string) (string, string, string) {
			symlink(t, filepath.Join(dir, "specs", "f1.md"), outside(t, dir, spec))
			return "", "f1.md#load", "specs/f1.md: a link that leads outside the repository"
		},
		"a spec linked to a secret": func(t *testing.T, dir string) (string, string, string) {
			write(t, filepath.Join(dir, ".env"), spec)
			symlink(t, filepath.Join(dir, "specs", "f1.md"), "../.env")
			return "", "f1.md#load", "specs/f1.md: a secret file"
		},
		"a spec outside": func(t *testing.T, dir string) (string, string, string) {
			outside(t, dir, spec)
			return "", "../outside.md#load", "../outside.md: outside the repository"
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
