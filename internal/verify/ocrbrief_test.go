package verify_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/contract"
)

const private = "PRIVATE-MARKER-7781"

func (r *ocrRig) link(name, target string) {
	r.t.Helper()
	path := filepath.Join(r.dir, name)
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		r.t.Fatal(err)
	}
	if err := os.Symlink(target, path); err != nil {
		r.t.Fatal(err)
	}
	r.git("add", "-f", name)
}

// OCR's background is read from the base commit: nothing outside it, no link,
// no secret or protected file, and nothing the change itself wrote.
func TestOCRBriefRefuses(t *testing.T) {
	outside := func(r *ocrRig, name string) {
		write(r.t, filepath.Join(filepath.Dir(r.dir), name), private+"\n")
	}
	for name, set := range map[string]func(r *ocrRig) (checklist, spec, leftOut string){
		"untracked .env": func(r *ocrRig) (string, string, string) {
			write(r.t, filepath.Join(r.dir, ".env"), private+"\n")
			return ".env", "", ".env: a secret or protected file"
		},
		"outside the repository": func(r *ocrRig) (string, string, string) {
			outside(r, "outside.txt")
			return "../outside.txt", "", "../outside.txt: outside the repository"
		},
		"a link on the base": func(r *ocrRig) (string, string, string) {
			outside(r, "secrets")
			r.git("checkout", "-q", "main")
			r.link(".orch/review.md", filepath.Join(filepath.Dir(r.dir), "secrets"))
			r.git("commit", "-q", "-m", "link")
			r.git("checkout", "-q", "orch/T-1")
			r.git("merge", "-q", "--no-edit", "main")
			return "", "", ".orch/review.md: a symbolic link"
		},
		"a linked folder": func(r *ocrRig) (string, string, string) {
			folder := r.t.TempDir()
			write(r.t, filepath.Join(folder, "review.md"), private+"\n")
			r.git("checkout", "-q", "main")
			r.link("docs", folder)
			r.git("commit", "-q", "-m", "link")
			r.git("checkout", "-q", "orch/T-1")
			r.git("merge", "-q", "--no-edit", "main")
			return "docs/review.md", "", "docs/review.md: a symbolic link"
		},
		"a spec outside": func(r *ocrRig) (string, string, string) {
			outside(r, "notes.md")
			return "", "../notes.md", "../notes.md: outside the repository"
		},
		"a protected file": func(r *ocrRig) (string, string, string) {
			r.onBase(map[string]string{"private/review.md": private + "\n"})
			return "private/review.md", "", "private/review.md: a secret or protected file"
		},
		"a checklist the change adds": func(r *ocrRig) (string, string, string) {
			r.commit(map[string]string{".orch/review.md": private + "\n"})
			return "", "", ".orch/review.md: not in the base commit"
		},
	} {
		t.Run(name, func(t *testing.T) {
			r := newOCRRig(t)
			checklist, spec, leftOut := set(r)
			v := r.verifier()
			v.Cfg.Checklist, v.Protected = checklist, []string{"private/**"}
			req := request(r.dir)
			req.SpecRef = spec
			res := v.Verify(context.Background(), req)
			if calls := r.got("calls"); strings.Contains(calls, private) || !strings.Contains(calls, "--background") {
				t.Errorf("sent: %s", calls)
			}
			var said []string
			for _, f := range res.BriefLeftOut {
				said = append(said, f.File+": "+f.Reason)
			}
			if res.Reviewer != "ocr" || strings.Join(said, "; ") != leftOut {
				t.Errorf("reviewer %q, left out %q, want %q", res.Reviewer, said, leftOut)
			}
		})
	}
}

func TestOCRBriefIsTheBaseCommits(t *testing.T) {
	r := newOCRRig(t)
	files := func(word string) map[string]string {
		return map[string]string{
			".orch/review.md":      word + "-CHECKLIST\n",
			".orch/knowledge/a.md": "---\nkind: rule\ntitle: A\narea: ['**']\n---\n" + word + "-RULE\n",
			"specs/f1.md":          "## Load {#load}\n" + word + "-SPEC\n",
		}
	}
	r.onBase(files("BASE"))
	r.commit(files("CHANGE"))
	// Neither is an edit that nobody committed.
	for name, body := range files("DIRTY") {
		write(t, filepath.Join(r.dir, name), body)
	}
	v := r.verifier()
	v.Rules, v.SpecRoot = true, "specs"
	req := request(r.dir)
	req.SpecRef = "f1.md#load"
	res := v.Verify(context.Background(), req)
	calls := r.got("calls")
	for _, want := range []string{"BASE-CHECKLIST", "BASE-RULE", "BASE-SPEC"} {
		if !strings.Contains(calls, want) {
			t.Errorf("the background lacks %s: %s", want, calls)
		}
	}
	if strings.Contains(calls, "CHANGE-") || strings.Contains(calls, "DIRTY-") {
		t.Errorf("the change wrote its own brief: %s", calls)
	}
	if len(res.BriefLeftOut) != 0 {
		t.Errorf("left out %v", res.BriefLeftOut)
	}
}

func TestOCRReplacedObjects(t *testing.T) {
	r := newOCRRig(t)
	secret := "AKIA" + "ABCDEFGHIJKLMNOP"
	r.commit(map[string]string{"k.go": "package a // " + secret + "\n"})
	bad := strings.TrimSpace(r.git("rev-parse", "HEAD:k.go"))
	write(t, filepath.Join(r.ctl, "clean.go"), "package a\n")
	r.git("replace", bad, strings.TrimSpace(r.git("hash-object", "-w", filepath.Join(r.ctl, "clean.go"))))
	res := r.verify()
	if r.got("calls") != "" || res.Reviewer != "" || !strings.Contains(res.ReviewUnavailable, "secret") {
		t.Errorf("reviewer %q, unavailable %q, calls %s", res.Reviewer, res.ReviewUnavailable, r.got("calls"))
	}
}

// A graft that makes the task's commit part of the base would leave no change.
func TestOCRGraftedHistory(t *testing.T) {
	r := newOCRRig(t)
	graft := strings.TrimSpace(r.git("rev-parse", "main")) + " " + strings.TrimSpace(r.git("rev-parse", "HEAD")) + "\n"
	write(t, filepath.Join(r.dir, ".git", "info", "grafts"), graft)
	res := r.verify()
	if res.Reviewer != "ocr" || !strings.Contains(r.got("work.files"), "store.go") {
		t.Errorf("reviewer %q, unavailable %q", res.Reviewer, res.ReviewUnavailable)
	}
}

func TestOCRSecondReviewersCutFile(t *testing.T) {
	r := newOCRRig(t)
	r.commit(map[string]string{"big.go": "package a\n" + strings.Repeat("// filler line filler line filler line\n", 8000)})
	r.set("preview.json", `{"files":[{"path":"store.go","will_review":true},{"path":"big.go","will_review":false,"exclude_reason":"too_large"}]}`)
	res := r.verify()
	want := []contract.UnreadFile{{File: "big.go", Reason: "too_large, and cut from claude's diff"}}
	if res.SecondReviewer != "claude" || len(res.NotRead) != 1 || res.NotRead[0] != want[0] ||
		res.ReviewUnavailable != "ocr did not read every file; then claude's diff was cut and did not hold all of big.go" {
		t.Errorf("second %q, not read %v, unavailable %q", res.SecondReviewer, res.NotRead, res.ReviewUnavailable)
	}
}

// git quotes a name outside ASCII in the diff's header.
func TestOCRSecondReviewersCutFileWithAQuotedName(t *testing.T) {
	r := newOCRRig(t)
	r.git("config", "core.quotePath", "true")
	r.commit(map[string]string{"bigé.go": "package a\n" + strings.Repeat("// filler line filler line filler line\n", 8000)})
	r.set("preview.json", `{"files":[{"path":"store.go","will_review":true},{"path":"bigé.go","will_review":false,"exclude_reason":"too_large"}]}`)
	res := r.verify()
	want := contract.UnreadFile{File: "bigé.go", Reason: "too_large, and cut from claude's diff"}
	if len(res.NotRead) != 1 || res.NotRead[0] != want {
		t.Errorf("not read %v, unavailable %q", res.NotRead, res.ReviewUnavailable)
	}
}
