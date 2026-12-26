package verify_test

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/engine"
	"github.com/Guria-Studio/orch/internal/verify"
)

// guardRepo is a project whose main has an E2E test, a Playwright config and a
// product file, with a task branch checked out.
type guardRepo struct {
	t   *testing.T
	dir string
}

func newGuardRepo(t *testing.T) guardRepo {
	t.Helper()
	r := guardRepo{t, t.TempDir()}
	r.git("init", "-q")
	r.git("symbolic-ref", "HEAD", "refs/heads/main")
	r.write("tests/e2e/login.spec.ts", "test('logs in', async () => {\n  expect(1).toBe(1)\n})\n")
	r.write("tests/e2e/cart.spec.ts", "test('adds to cart', async () => {\n  expect(2).toBe(2)\n})\n")
	r.write("playwright.config.js", "module.exports = {}\n")
	r.write("web/playwright.config.js", "module.exports = {}\n")
	r.write("src/app.js", "let a = 1\n")
	r.commit("initial")
	r.git("checkout", "-q", "-b", "task")
	return r
}

func (r guardRepo) git(args ...string) string {
	r.t.Helper()
	full := append([]string{"-C", r.dir, "-c", "user.email=t@t.test", "-c", "user.name=t"}, args...)
	out, err := exec.Command("git", full...).CombinedOutput() // #nosec G204 -- fixed git subcommands on a temp repo
	if err != nil {
		r.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return strings.TrimSpace(string(out))
}

func (r guardRepo) write(path, body string) { write(r.t, filepath.Join(r.dir, path), body) }

func (r guardRepo) commit(msg string) string {
	r.git("add", "-A")
	r.git("commit", "-q", "--allow-empty", "-m", msg)
	return r.git("rev-parse", "HEAD")
}

// onMain commits on main what change writes, and comes back to the task.
func (r guardRepo) onMain(change func()) {
	r.git("checkout", "-q", "main")
	change()
	r.commit("main moves")
	r.git("checkout", "-q", "task")
}

// verify runs the guard for a task whose E2E last failed at failedHead.
func (r guardRepo) verify(failedHead string, change ...func(*verify.Verifier, *engine.VerifyRequest)) (needs []string, ran bool) {
	r.t.Helper()
	mark := filepath.Join(r.t.TempDir(), "ran")
	v := verify.Verifier{Base: "main", Cfg: config.Verify{
		TimeoutS: 30, Commands: []string{"touch " + mark}, E2ESmoke: []string{"true"},
		E2ETests: []string{"tests/e2e/**", "e2e/**", "**/*.e2e.*", "**/playwright.config.*"},
	}}
	req := engine.VerifyRequest{TaskID: "T-1", Dir: r.dir, Env: os.Environ(), ClosesPhase: true,
		E2EMarked: true, E2EFailedHead: failedHead}
	for _, c := range change {
		c(&v, &req)
	}
	res := v.Verify(context.Background(), req)
	if (res.Failure == "") != (len(res.NeedsPerson) == 0) {
		r.t.Fatalf("Verify = %q, needs a person for %v", res.Failure, res.NeedsPerson)
	}
	for _, f := range res.NeedsPerson {
		if !strings.Contains(res.Failure, f) {
			r.t.Errorf("Failure = %q, want it to name %s", res.Failure, f)
		}
	}
	_, err := os.Stat(mark)
	return res.NeedsPerson, err == nil
}

// TestAChangedE2ETestNeedsAPerson: after an E2E test failed, an edit to a test
// the base has, or to a Playwright config, stops the verify before any command.
func TestAChangedE2ETestNeedsAPerson(t *testing.T) {
	const login = "tests/e2e/login.spec.ts"
	for _, c := range []struct {
		name   string
		change func(guardRepo)
		want   []string
	}{
		{"edited", func(r guardRepo) { r.write(login, "test('logs in', () => {})\n"); r.commit("x") }, []string{login}},
		{"deleted", func(r guardRepo) { r.git("rm", "-q", login); r.commit("x") }, []string{login}},
		{"renamed", func(r guardRepo) { r.git("mv", login, "tests/e2e/auth.spec.ts"); r.commit("x") }, []string{login}},
		{"moved out of the pattern", func(r guardRepo) { r.git("mv", login, "src/login.ts"); r.commit("x") }, []string{login}},
		{"skipped", func(r guardRepo) { r.write(login, "test.skip('logs in', async () => {})\n"); r.commit("x") }, []string{login}},
		{"only on another test", func(r guardRepo) {
			r.write("tests/e2e/cart.spec.ts", "test.only('adds to cart', async () => {})\n")
			r.commit("x")
		}, []string{"tests/e2e/cart.spec.ts"}},
		{"removed and added again with less", func(r guardRepo) {
			r.git("rm", "-q", login)
			r.commit("x")
			r.write(login, "test('logs in', () => {})\n")
			r.commit("y")
		}, []string{login}},
		{"a symlink in its place", func(r guardRepo) {
			if err := os.Remove(filepath.Join(r.dir, login)); err != nil {
				r.t.Fatal(err)
			}
			if err := os.Symlink("cart.spec.ts", filepath.Join(r.dir, login)); err != nil {
				r.t.Fatal(err)
			}
			r.commit("x")
		}, []string{login}},
		{"the config", func(r guardRepo) { r.write("playwright.config.js", "module.exports = {retries: 9}\n"); r.commit("x") },
			[]string{"playwright.config.js"}},
		{"a new config beside the base's", func(r guardRepo) { r.write("playwright.config.ts", "export default {}\n"); r.commit("x") },
			[]string{"playwright.config.ts"}},
		{"a new config in a subfolder", func(r guardRepo) { r.write("web/playwright.config.ts", "export default {}\n"); r.commit("x") },
			[]string{"web/playwright.config.ts"}},
		{"inside a merge of the base", func(r guardRepo) {
			r.onMain(func() { r.write("src/other.js", "1\n") })
			r.git("merge", "-q", "--no-commit", "--no-ff", "main")
			r.write(login, "test('logs in', () => {})\n")
			r.commit("merge main")
		}, []string{login}},
		{"redone on a branch started again from the base", func(r guardRepo) {
			r.git("checkout", "-q", "-B", "task", "main")
			r.write(login, "test('logs in', () => {})\n")
			r.commit("x")
		}, []string{login}},
		{"two files", func(r guardRepo) {
			r.write(login, "x\n")
			r.write("tests/e2e/cart.spec.ts", "y\n")
			r.commit("x")
		}, []string{"tests/e2e/cart.spec.ts", login}},

		{"a product file", func(r guardRepo) { r.write("src/app.js", "let a = 2\n"); r.commit("x") }, nil},
		{"a merge of the base that brings a test change", func(r guardRepo) {
			r.onMain(func() { r.write(login, "test('logs in again', () => {})\n") })
			r.git("merge", "-q", "--no-ff", "-m", "merge main", "main")
		}, nil},
		{"a base that moved", func(r guardRepo) {
			r.onMain(func() { r.write(login, "test('logs in again', () => {})\n") })
			r.write("src/app.js", "let a = 3\n")
			r.commit("x")
		}, nil},
		{"a new test", func(r guardRepo) { r.write("tests/e2e/new.spec.ts", "test('n', () => {})\n"); r.commit("x") }, nil},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newGuardRepo(t)
			r.write("src/app.js", "let a = 0\n")
			failed := r.commit("the work whose E2E failed")

			c.change(r)

			needs, ran := r.verify(failed)
			if !slices.Equal(needs, c.want) {
				t.Errorf("needs a person for %v, want %v", needs, c.want)
			}
			if ran == (len(c.want) > 0) {
				t.Errorf("commands ran = %v", ran)
			}
		})
	}
}

// What the task changed before its E2E failed is not the repair's edit: its own
// test, and a test of the base it had already changed.
func TestATestAsItWasWhenTheE2EFailedIsFree(t *testing.T) {
	r := newGuardRepo(t)
	r.write("tests/e2e/login.spec.ts", "test('logs in by email', () => {})\n")
	r.write("tests/e2e/own.spec.ts", "test('own', () => {})\n")
	r.write("web/playwright.config.ts", "export default {}\n")
	failed := r.commit("the work whose E2E failed")
	r.write("src/app.js", "let a = 4\n")
	r.write("tests/e2e/own.spec.ts", "test('own, fixed', () => {})\n")
	r.commit("repair")

	if needs, _ := r.verify(failed); len(needs) > 0 {
		t.Errorf("needs a person for %v, want none", needs)
	}
	r.write("web/playwright.config.ts", "export default {retries: 9}\n")
	r.commit("repair the config")
	if needs, _ := r.verify(failed); !slices.Equal(needs, []string{"web/playwright.config.ts"}) {
		t.Errorf("needs a person for %v, want the config", needs)
	}
}

func TestTheGuardIsOnlyForAMarkedTaskByMoment(t *testing.T) {
	r := newGuardRepo(t)
	r.write("tests/e2e/login.spec.ts", "test.skip('logs in', () => {})\n")
	r.commit("x")

	for name, change := range map[string]func(*verify.Verifier, *engine.VerifyRequest){
		"no mark":      func(_ *verify.Verifier, q *engine.VerifyRequest) { q.E2EMarked = false },
		"no e2e_smoke": func(v *verify.Verifier, _ *engine.VerifyRequest) { v.Cfg.E2ESmoke = nil },
	} {
		if needs, ran := r.verify("", change); len(needs) > 0 || !ran {
			t.Errorf("%s: needs %v, ran %v", name, needs, ran)
		}
	}
}

// E2EFailed and E2ERan are what set the mark and end it.
func TestVerifySaysWhetherTheE2EFailedOrRan(t *testing.T) {
	for _, c := range []struct {
		name        string
		smoke, e2e  []string
		phase       bool
		failed, ran bool
	}{
		{"passed", []string{"true"}, []string{"true"}, true, false, true},
		{"failed", []string{"true"}, []string{"exit 1"}, true, true, false},
		{"not found", []string{"true"}, []string{"no-such-runner"}, true, false, false},
		{"one of two not found", []string{"true"}, []string{"true", "no-such-runner"}, true, false, false},
		{"none of the moment", []string{"true"}, []string{"true"}, false, false, false},
		{"without e2e_smoke, failed", nil, []string{"exit 1"}, true, false, false},
		{"without e2e_smoke, passed", nil, []string{"true"}, true, false, false},
	} {
		v := verify.Verifier{Cfg: config.Verify{TimeoutS: 30, E2E: c.e2e, E2ESmoke: c.smoke}}
		res := v.Verify(context.Background(), engine.VerifyRequest{TaskID: "T-1", Dir: t.TempDir(), Env: os.Environ(), ClosesPhase: c.phase})
		if res.E2EFailed != c.failed || res.E2ERan != c.ran {
			t.Errorf("%s: failed = %v, ran = %v; want %v, %v", c.name, res.E2EFailed, res.E2ERan, c.failed, c.ran)
		}
	}
}

// A person's approval lets through the contents they saw and nothing else.
func TestOnlyTheApprovedContentsPass(t *testing.T) {
	const login, cart = "tests/e2e/login.spec.ts", "tests/e2e/cart.spec.ts"
	for name, c := range map[string]struct {
		change func(guardRepo)
		needs  []string
	}{
		"what was approved":    {change: func(guardRepo) {}},
		"a later content":      {change: func(r guardRepo) { r.write(login, "other\n") }, needs: []string{login}},
		"another file":         {change: func(r guardRepo) { r.write(cart, "other\n") }, needs: []string{cart}},
		"a removal not seen":   {change: func(r guardRepo) { r.git("rm", "-q", login) }, needs: []string{login}},
		"an approved removal":  {change: func(r guardRepo) { r.git("rm", "-q", "playwright.config.js") }},
		"back after a removal": {change: func(r guardRepo) { r.write("web/playwright.config.js", "other\n") }, needs: []string{"web/playwright.config.js"}},
	} {
		t.Run(name, func(t *testing.T) {
			r := newGuardRepo(t)
			r.write(login, "approved\n")
			r.commit("repair")
			approved := map[string]string{login: r.git("rev-parse", "HEAD:"+login), "playwright.config.js": "", "web/playwright.config.js": ""}
			if name == "back after a removal" {
				r.git("rm", "-q", "web/playwright.config.js")
				r.commit("removed")
			}
			c.change(r)
			r.commit("after")

			needs, _ := r.verify("", func(_ *verify.Verifier, req *engine.VerifyRequest) { req.E2EApproved = approved })
			if !slices.Equal(needs, c.needs) {
				t.Errorf("needs a person for %v, want %v", needs, c.needs)
			}
		})
	}
}
