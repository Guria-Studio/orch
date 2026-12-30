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
	"github.com/Guria-Studio/orch/internal/guard"
	"github.com/Guria-Studio/orch/internal/judge"
	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/providers"
	"github.com/Guria-Studio/orch/internal/verify"
	"github.com/Guria-Studio/orch/internal/worktree"
)

// #1068: a dependency's changes are not reviewed as the task's own.

// promptKeeper is a reviewer that approves and keeps what it was sent.
type promptKeeper struct{ prompt string }

func (p *promptKeeper) Run(_ context.Context, d contract.Dispatch) (contract.Outcome, error) {
	b, err := os.ReadFile(d.PromptPath)
	p.prompt = string(b)
	return contract.Outcome{Result: providers.Result{Success: true, Text: `{"verdict":"approve","summary":"fine","findings":[]}`}}, err
}

// depended is a task T-1 in the worktree orch made for it, with its
// dependency T-0, not merged into main, merged in.
type depended struct {
	t        *testing.T
	repo, wt string
	m        *worktree.Manager
}

const (
	depLine  = "// from the dependency"
	taskLine = "// from the task"
)

func newDepended(t *testing.T, more ...string) *depended {
	t.Helper()
	return newDependedOn(t, nil, more...)
}

// newDependedOn is newDepended with before run on the repository just before
// the task's worktree is made.
func newDependedOn(t *testing.T, before func(repo string), more ...string) *depended {
	t.Helper()
	repo := scopeRepo(t)
	gitIn(t, repo, "checkout", "-q", "-b", "orch/T-0", "main")
	appendTo(t, filepath.Join(repo, "other.go"), depLine)
	appendTo(t, filepath.Join(repo, "go.mod"), "// required by the dependency")
	write(t, filepath.Join(repo, "dep.go"), "package x // the dependency's own\n")
	write(t, filepath.Join(repo, "dep_test.go"), "package x // the dependency's test\n")
	// more is further files of the dependency's: name, body, ...
	for i := 0; i+1 < len(more); i += 2 {
		write(t, filepath.Join(repo, more[i]), more[i+1])
	}
	gitIn(t, repo, "add", "-A", "-f")
	gitIn(t, repo, "commit", "-qm", "dependency")
	gitIn(t, repo, "checkout", "-q", "main")
	if before != nil {
		before(repo)
	}
	m := worktree.NewManager(repo, false)
	wt, _, err := m.Create("T-1", "main", "T-0")
	if err != nil {
		t.Fatal(err)
	}
	return &depended{t: t, repo: repo, wt: wt, m: m}
}

func appendTo(t *testing.T, path, line string) {
	t.Helper()
	b, err := os.ReadFile(path) // #nosec G304 -- the test's own temp dir
	if err != nil {
		t.Fatal(err)
	}
	write(t, path, string(b)+line+"\n")
}

// work is the task's own commit: its code, and a line of its own in a file the
// dependency changed too, away from the dependency's line.
func (d *depended) work() {
	d.t.Helper()
	appendTo(d.t, filepath.Join(d.wt, "app.go"), taskLine+" in app.go")
	other := filepath.Join(d.wt, "other.go")
	b, err := os.ReadFile(other) // #nosec G304 -- the test's own temp dir
	if err != nil {
		d.t.Fatal(err)
	}
	write(d.t, other, taskLine+" in other.go\n"+string(b))
	gitIn(d.t, d.wt, "commit", "-qam", "work")
}

// onMain runs a person's git on main.
func (d *depended) onMain(args ...string) { gitIn(d.t, d.repo, args...) }

func (d *depended) mergeMain() {
	d.t.Helper()
	gitIn(d.t, d.wt, "merge", "-q", "--no-edit", "main")
}

// reviewed verifies the task as the engine does and returns the reviewer's
// prompt.
func (d *depended) reviewed(v verify.Verifier) (string, contract.VerifyResult) {
	d.t.Helper()
	seen := &promptKeeper{}
	v.Cfg.Review, v.Cfg.Reviewer, v.Cfg.TimeoutS = true, "claude", 30
	v.Base, v.Root, v.Once = "main", d.repo, seen
	if len(v.Cfg.Commands) == 0 {
		v.Cfg.Commands = []string{"true"}
	}
	_, start := d.m.Commits("T-1")
	res := v.Verify(context.Background(), contract.VerifyRequest{TaskID: "T-1", Writer: model.BackendCodex, Dir: d.wt,
		BaseCommit: rev(d.t, d.repo, "main"), StartCommit: start, DepsCommit: d.m.DepsCommit("T-1")})
	return seen.prompt, res
}

const notUnderReview = "The branch also contains the work of the tasks this one depends on: "

// onlyTheTasks fails unless the prompt's diff is the task's two lines and
// nothing of the dependency's.
func onlyTheTasks(t *testing.T, prompt string) {
	t.Helper()
	for _, want := range []string{"+" + taskLine + " in app.go", "+" + taskLine + " in other.go"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("the diff lacks the task's %q:\n%s", want, prompt)
		}
	}
	for _, not := range []string{"+" + depLine, "+// required by the dependency", "b/dep.go", "b/dep_test.go", "b/go.mod"} {
		if strings.Contains(prompt, not) {
			t.Errorf("the diff holds the dependency's %q:\n%s", not, prompt)
		}
	}
}

func TestReviewReadsOnlyTheTasksOwnChanges(t *testing.T) {
	for name, after := range map[string]func(*depended){
		"the dependency is not merged": func(*depended) {},
		"merged into the base by a merge": func(d *depended) {
			d.onMain("merge", "-q", "--no-ff", "--no-edit", "orch/T-0")
			d.mergeMain()
		},
		"merged into the base by a merge the task has not taken in": func(d *depended) {
			d.onMain("merge", "-q", "--no-ff", "--no-edit", "orch/T-0")
		},
		"squashed into the base": func(d *depended) {
			d.onMain("merge", "-q", "--squash", "orch/T-0")
			d.onMain("commit", "-qm", "dependency, squashed")
			d.mergeMain()
		},
		"the base moved and the task took it in": func(d *depended) {
			write(d.t, filepath.Join(d.repo, "person.go"), "package x // a person's\n")
			d.onMain("add", "person.go")
			d.onMain("commit", "-qm", "person")
			d.mergeMain()
		},
		"going on over the branch": func(d *depended) {
			if _, found, err := d.m.Continue("T-1", "main", nil); err != nil || !found {
				d.t.Fatalf("continue: %v %v", found, err)
			}
		},
	} {
		t.Run(name, func(t *testing.T) {
			d := newDepended(t)
			d.work()
			after(d)
			prompt, res := d.reviewed(verify.Verifier{})
			if res.Failure != "" || res.Reviewer != "claude" {
				t.Fatalf("Verify = %q, reviewer %q, %q", res.Failure, res.Reviewer, res.ReviewUnavailable)
			}
			onlyTheTasks(t, prompt)
			if strings.Contains(prompt, "b/person.go") {
				t.Errorf("the diff holds the base's commit:\n%s", prompt)
			}
			// Not said once the base is where the work is.
			said := strings.Contains(prompt, notUnderReview)
			inBase := strings.HasPrefix(name, "merged into the base") || name == "squashed into the base"
			if said == inBase {
				t.Errorf("the line about the dependency: said %v:\n%s", said, prompt)
			}
		})
	}
}

// A dependency's line the task took back out is the task's change.
func TestReviewShowsWhatTheTaskUndidOfADependency(t *testing.T) {
	d := newDepended(t)
	write(t, filepath.Join(d.wt, "other.go"), "package x // other.go\n// line\n// line\n// line\n")
	gitIn(t, d.wt, "rm", "-q", "dep.go")
	gitIn(t, d.wt, "commit", "-qam", "undo")
	prompt, _ := d.reviewed(verify.Verifier{})
	for _, want := range []string{"-" + depLine, "deleted file", "a/dep.go"} {
		if !strings.Contains(prompt, want) {
			t.Errorf("the diff lacks %q:\n%s", want, prompt)
		}
	}
}

// Where the two cannot be told apart, the whole diff is reviewed and the
// reviewer is told which files the dependency changed.
func TestReviewNamesTheDependencysFilesWhenItCannotLeaveThemOut(t *testing.T) {
	for name, split := range map[string]func(*depended){
		"a git without merge-tree --write-tree": func(d *depended) {
			real, err := exec.LookPath("git")
			if err != nil {
				d.t.Fatal(err)
			}
			bin := d.t.TempDir()
			shim := filepath.Join(bin, "git")
			write(d.t, shim, "#!/bin/sh\nfor a; do [ \"$a\" = merge-tree ] && { echo 'usage: git merge-tree' >&2; exit 129; }; done\nexec '"+real+"' \"$@\"\n")
			if err := os.Chmod(shim, 0o700); err != nil { // #nosec G302 -- an executable stub in the test's temp dir
				d.t.Fatal(err)
			}
			d.t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
		},
		"the base and the dependency conflict": func(d *depended) {
			appendTo(d.t, filepath.Join(d.repo, "other.go"), "// from a person")
			d.onMain("commit", "-qam", "person")
			// The task took the base in and settled the conflict.
			out, err := gitCmd(d.wt, "merge", "--no-edit", "main").CombinedOutput()
			// A merge refused before it started also fails, and leaves no MERGE_HEAD.
			if err == nil || gitCmd(d.wt, "rev-parse", "-q", "--verify", "MERGE_HEAD").Run() != nil {
				d.t.Fatalf("want a conflict, got %v\n%s", err, out)
			}
			write(d.t, filepath.Join(d.wt, "other.go"), taskLine+" in other.go\npackage x // other.go\n// line\n// line\n// line\n// from a person\n"+depLine+"\n")
			gitIn(d.t, d.wt, "commit", "-qam", "merge main")
		},
		"the history was rewritten": func(d *depended) {
			write(d.t, filepath.Join(d.repo, "person.go"), "package x // a person's\n")
			d.onMain("add", "person.go")
			d.onMain("commit", "-qm", "person")
			gitIn(d.t, d.wt, "rebase", "-q", "main")
		},
	} {
		t.Run(name, func(t *testing.T) {
			d := newDepended(t)
			d.work()
			split(d)
			prompt, res := d.reviewed(verify.Verifier{})
			if res.Failure != "" || res.Reviewer != "claude" {
				t.Fatalf("Verify = %q, reviewer %q, %q", res.Failure, res.Reviewer, res.ReviewUnavailable)
			}
			for _, want := range []string{"+" + taskLine + " in app.go", "+" + taskLine + " in other.go", "b/dep.go",
				`could not be left out of the diff`, `"dep.go", "dep_test.go", "go.mod", "other.go"`, "what this task changed in them is under review"} {
				if !strings.Contains(prompt, want) {
					t.Errorf("the prompt lacks %q:\n%s", want, prompt)
				}
			}
		})
	}
}

// The dependency's test does not stand for the task's (dispatch.tdd).
func TestTDDDoesNotCountADependencysTest(t *testing.T) {
	d := newDepended(t)
	d.work()
	_, res := d.reviewed(verify.Verifier{RequireTests: true})
	if !strings.Contains(res.Failure, "touches no test file (it changes app.go, other.go)") {
		t.Errorf("Failure = %q", res.Failure)
	}
}

// The checks run on the branch as it would be pushed, dependency and all; the
// rules the review applies are those of the task's own files.
func TestChecksSeeTheBranchAndRulesSeeTheTask(t *testing.T) {
	d := newDepended(t)
	d.work()
	write(t, filepath.Join(d.wt, ".orch", "knowledge", "dep.md"), "---\nkind: rule\ntitle: Rule of the dependency's file\narea: ['dep.go']\n---\n")
	write(t, filepath.Join(d.wt, ".orch", "knowledge", "app.md"), "---\nkind: rule\ntitle: Rule of the task's file\narea: ['app.go']\n---\n")
	prompt, res := d.reviewed(verify.Verifier{Rules: true,
		Cfg: config.Verify{Commands: []string{`printf '%s\n' "$ORCH_CHANGED_FILES" | grep -qx dep.go`}}})
	if res.Failure != "" {
		t.Errorf("Failure = %q, want the checks to be told of the dependency's files", res.Failure)
	}
	if !strings.Contains(prompt, "Rule of the task's file") || strings.Contains(prompt, "Rule of the dependency's file") {
		t.Errorf("rules in the prompt:\n%s", prompt)
	}
}

// Open Code Review's copy holds the dependency's work on both sides.
func TestOCRReadsOnlyTheTasksOwnChanges(t *testing.T) {
	r := newOCRRig(t)
	r.git("checkout", "-q", "-b", "orch/T-0", "main")
	r.commit(map[string]string{"dep.go": "package store\n"})
	deps := strings.TrimSpace(r.git("rev-parse", "HEAD"))
	r.git("checkout", "-q", "orch/T-1")
	r.git("merge", "-q", "--no-edit", "orch/T-0")
	v := r.verifier()
	v.Verify(context.Background(), contract.VerifyRequest{TaskID: "T-1", Writer: model.BackendCodex, Dir: r.dir, DepsCommit: deps})
	if base := r.got("base.files"); !strings.Contains(base, "dep.go") || strings.Contains(base, "store.go") {
		t.Errorf("OCR's base holds %q, want the dependency's file and not the task's", base)
	}
}

// merge-tree runs none of the repository's merge drivers: an agent can write
// one, and it would run outside its sandbox and choose what the review sees.
func TestReviewRunsNoMergeDriver(t *testing.T) {
	d := newDepended(t)
	d.work()
	write(t, filepath.Join(d.repo, "other.go"), "package x // other.go\n// line\n// a person's\n// line\n")
	d.onMain("commit", "-qam", "person")
	d.mergeMain()
	// The agent's: keep the branch's copy, so the task's line is on both sides.
	mark := filepath.Join(t.TempDir(), "ran")
	gitIn(t, d.wt, "config", "merge.agents.driver", "touch '"+mark+"'; git show HEAD:%P > %A")
	write(t, filepath.Join(d.repo, ".git", "info", "attributes"), "other.go merge=agents\n")
	prompt, res := d.reviewed(verify.Verifier{})
	if res.Failure != "" || res.Reviewer != "claude" {
		t.Fatalf("Verify = %q, reviewer %q, %q", res.Failure, res.Reviewer, res.ReviewUnavailable)
	}
	if _, err := os.Stat(mark); !os.IsNotExist(err) {
		t.Errorf("the repository's merge driver ran (%v)", err)
	}
	onlyTheTasks(t, prompt)
}

// secretKey is an invented key, assembled so no scanner takes it for one.
var secretKey = "AKIA" + "INVENTEDKEY00000"

// A dependency's secret is in no diff of the task's own, and still keeps the
// change from the reviewer: the rules read all the branch adds over the base.
func TestADependencysSecretKeepsTheChangeFromTheReviewer(t *testing.T) {
	d := newDepended(t, "key.go", "package x // "+secretKey+"\n")
	d.work()
	seen := &promptKeeper{}
	_, start := d.m.Commits("T-1")
	v := verify.Verifier{Cfg: config.Verify{Commands: []string{"true"}, Review: true, Reviewer: "claude", TimeoutS: 30},
		Base: "main", Root: d.repo, Once: seen}
	res := v.Verify(context.Background(), contract.VerifyRequest{TaskID: "T-1", Writer: model.BackendCodex, Dir: d.wt,
		BaseCommit: rev(t, d.repo, "main"), StartCommit: start, DepsCommit: d.m.DepsCommit("T-1"),
		Withhold: func(_ context.Context, sent, brief string) string {
			if !guard.MaySend(sent, brief) {
				return "it holds a secret"
			}
			return ""
		}})
	if res.ReviewUnavailable != "it holds a secret" || seen.prompt != "" {
		t.Errorf("review unavailable %q, sent:\n%s", res.ReviewUnavailable, seen.prompt)
	}
}

// ocrDepended is an OCR rig whose task has a dependency with files merged in,
// and the commit that says so.
func ocrDepended(t *testing.T, files map[string]string) (*ocrRig, string) {
	t.Helper()
	r := newOCRRig(t)
	r.git("checkout", "-q", "-b", "orch/T-0", "main")
	r.commit(files)
	deps := strings.TrimSpace(r.git("rev-parse", "HEAD"))
	r.git("checkout", "-q", "orch/T-1")
	r.git("merge", "-q", "--no-edit", "orch/T-0")
	return r, deps
}

func TestADependencysSecretOrProtectedFileIsNotSentToOCR(t *testing.T) {
	for name, files := range map[string]map[string]string{
		"a secret":         {"key.go": "package store // " + secretKey + "\n"},
		"a protected file": {"secure/p.go": "package secure\n"},
	} {
		t.Run(name, func(t *testing.T) {
			r, deps := ocrDepended(t, files)
			v := r.verifier()
			v.Protected = []string{"secure/**"}
			res := v.Verify(context.Background(), contract.VerifyRequest{TaskID: "T-1", Writer: model.BackendCodex, Dir: r.dir, DepsCommit: deps})
			if res.Reviewer != "" || !strings.Contains(res.ReviewUnavailable, "was not sent for review") {
				t.Errorf("reviewer %q, review unavailable %q", res.Reviewer, res.ReviewUnavailable)
			}
			if calls := r.got("calls"); calls != "" {
				t.Errorf("ocr ran: %s", calls)
			}
		})
	}
}

func TestTheJudgeIsNotSentADependencysSecretOrProtectedFile(t *testing.T) {
	for name, file := range map[string][2]string{
		"a secret":         {"key.go", "package x // " + secretKey + "\n"},
		"a protected file": {"secure/p.go", "package secure\n"},
	} {
		t.Run(name, func(t *testing.T) {
			s := newJudge(t, judgeAnswering{p: 0.9})
			d := newDepended(t, file[0], file[1])
			d.work()
			v := verify.Verifier{Cfg: config.Verify{Commands: []string{"true"}, TimeoutS: 10}, Base: "main", Root: d.repo, Judge: judging(s.setup()), Protected: []string{"secure/**"}}
			req := judged(d.wt)
			req.BaseCommit, req.DepsCommit = rev(t, d.repo, "main"), d.m.DepsCommit("T-1")
			res := v.Verify(context.Background(), req)
			if res.Opinion == nil || res.Opinion.Unavailable != string(judge.HoldsSecret) || len(s.sent()) != 0 {
				t.Errorf("%+v, %d requests", res.Opinion, len(s.sent()))
			}
		})
	}
}

// What verify reads of the worktree it reads without the repository's file
// system monitor.
func TestVerifyRunsNoFSMonitor(t *testing.T) {
	d := newDepended(t)
	d.work()
	mark := filepath.Join(t.TempDir(), "ran")
	gitIn(t, d.wt, "config", "core.fsmonitor", "touch '"+mark+"'; false")
	if _, res := d.reviewed(verify.Verifier{Cfg: config.Verify{Commands: []string{"true"}}, Rules: true}); res.Failure != "" {
		t.Fatal(res.Failure)
	}
	if _, err := os.Stat(mark); !os.IsNotExist(err) {
		t.Errorf("the monitor ran (%v)", err)
	}
}

// dropping configures a merge driver for other.go that keeps our side, so the
// other side's change is gone, and adds a line of its own.
func dropping(t *testing.T, repo string) {
	t.Helper()
	gitIn(t, repo, "config", "merge.mine.driver", "echo '"+driverLine+"' >> %A")
	write(t, filepath.Join(repo, ".git", "info", "attributes"), "other.go merge=mine\n")
}

const driverLine = "// added by the driver"

func mustHold(t *testing.T, prompt string, lines ...string) {
	t.Helper()
	for _, want := range lines {
		if !strings.Contains(prompt, want) {
			t.Errorf("the diff lacks %q:\n%s", want, prompt)
		}
	}
}

// personAbove changes other.go on main at its top, so a later merge of it has
// both sides to put together.
func personAbove(t *testing.T, repo string) {
	t.Helper()
	other := filepath.Join(repo, "other.go")
	b, err := os.ReadFile(other) // #nosec G304 -- the test's own temp dir
	if err != nil {
		t.Fatal(err)
	}
	write(t, other, "// from a person\n"+string(b))
	gitIn(t, repo, "commit", "-qam", "person")
}

// What the repository's driver did to a dependency's merge in the worktree is
// not the dependency's work: the review reads it as the task's change.
func TestADriverInADependencysMergeIsReviewed(t *testing.T) {
	d := newDependedOn(t, func(repo string) {
		personAbove(t, repo)
		dropping(t, repo)
	})
	d.work()
	prompt, res := d.reviewed(verify.Verifier{})
	if res.Failure != "" || res.Reviewer != "claude" {
		t.Fatalf("Verify = %q, reviewer %q, %q", res.Failure, res.Reviewer, res.ReviewUnavailable)
	}
	mustHold(t, prompt, "+"+driverLine, "-"+depLine, "+"+taskLine+" in app.go")
}

// The same for the base merged into the worktree later.
func TestADriverInTheBasesMergeIsReviewed(t *testing.T) {
	d := newDepended(t)
	d.work()
	other := filepath.Join(d.repo, "other.go")
	appendTo(t, other, "// from a person")
	d.onMain("commit", "-qam", "person")
	dropping(t, d.repo)
	res, err := d.m.MergeBase("T-1", "main")
	if err != nil || len(res.Conflicts) > 0 {
		t.Fatalf("MergeBase = %+v, %v", res, err)
	}
	prompt, verified := d.reviewed(verify.Verifier{})
	if verified.Failure != "" {
		t.Fatal(verified.Failure)
	}
	mustHold(t, prompt, "+"+driverLine, "-// from a person", "+"+taskLine+" in app.go")
}
