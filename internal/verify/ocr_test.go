package verify_test

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"io/fs"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/contract"
	"github.com/Guria-Studio/orch/internal/engine"
	"github.com/Guria-Studio/orch/internal/evidence"
	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/verify"
)

const (
	ocrModel  = "deepseek/deepseek-v3.2"
	leakedErr = "STDERR-MARKER-91f3"
)

// ocrRig is a task's worktree, a fake `ocr` and a fake claude to fall back to.
type ocrRig struct {
	t              *testing.T
	dir, ctl, home string
}

// The fake answers the version, the preview and the review from files in its
// control folder, and writes down what it was given.
const fakeOCR = `#!/bin/sh
ctl='@CTL@'
if [ "$1" = version ]; then
  echo "open-code-review $(cat "$ctl/version" 2>/dev/null || echo 1.15.1) test/test"
  exit 0
fi
echo "$*" >> "$ctl/calls"
env > "$ctl/env"
pwd -P > "$ctl/pwd"
case "$*" in
*--preview*)
  if [ -f "$ctl/preview.json" ]; then cat "$ctl/preview.json"
  else echo '{"files":[{"path":"store.go","will_review":true}]}'; fi
  exit 0 ;;
esac
git ls-tree -r --name-only base > "$ctl/base.files"
git ls-tree -r --name-only work > "$ctl/work.files"
git merge-base base work > /dev/null || exit 9
session="$OCR_HOME/sessions/$(pwd -P | sed 's#^/##; s#/#-#g')"
mkdir -p "$session"
: > "$session/s-1.jsonl"
: > "$session/s-1.lock"
echo '@ERR@' >&2
if [ -f "$ctl/hang" ]; then
  ( trap '' TERM; exec sleep 30 ) > "$ctl/alive" &
  wait
fi
cat "$ctl/report.json"
exit "$(cat "$ctl/exit" 2>/dev/null || echo 0)"
`

func newOCRRig(t *testing.T) *ocrRig {
	t.Helper()
	r := &ocrRig{t: t, dir: branchWithWork(t), ctl: t.TempDir(), home: t.TempDir()}
	t.Setenv("HOME", r.home)
	onlyInstalled(t, "claude")
	r.tool(strings.NewReplacer("@CTL@", r.ctl, "@ERR@", leakedErr).Replace(fakeOCR))
	r.report(`{"status":"complete","session_id":"s-1","summary":{"files_reviewed":1},"manifest":{"terminal_state":"complete"},"comments":[]}`)
	fakeReviewer(t, "0", []byte(approveAnswer))
	return r
}

func (r *ocrRig) bin() string {
	bin, _, _ := strings.Cut(os.Getenv("PATH"), ":")
	return bin
}

func (r *ocrRig) tool(script string) {
	r.t.Helper()
	path := filepath.Join(r.bin(), "ocr")
	write(r.t, path, script)
	if err := os.Chmod(path, 0o700); err != nil { // #nosec G302 -- an executable stub in the test's temp dir
		r.t.Fatal(err)
	}
}

func (r *ocrRig) set(name, body string) { write(r.t, filepath.Join(r.ctl, name), body) }
func (r *ocrRig) report(body string)    { r.set("report.json", body) }

func (r *ocrRig) got(name string) string {
	b, err := os.ReadFile(filepath.Join(r.ctl, name)) // #nosec G304 -- the test's own temp dir
	if err != nil {
		return ""
	}
	return string(b)
}

func (r *ocrRig) git(args ...string) string {
	r.t.Helper()
	// #nosec G204 -- this test's own fixed git subcommands.
	cmd := exec.Command("git", append([]string{"-c", "user.email=t@example.test", "-c", "user.name=t", "-C", r.dir}, args...)...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		r.t.Fatalf("git %v: %v\n%s", args, err, out)
	}
	return string(out)
}

// commit writes files (an empty body removes one) and commits them on the
// branch that is checked out.
func (r *ocrRig) commit(files map[string]string) {
	r.t.Helper()
	for name, body := range files {
		if body == "" {
			r.git("rm", "-q", name)
			continue
		}
		write(r.t, filepath.Join(r.dir, name), body)
		r.git("add", "-f", name)
	}
	r.git("commit", "-q", "-m", "more")
}

// onBase commits files on main and merges them into the task's branch, so
// they are on both sides and no part of the change.
func (r *ocrRig) onBase(files map[string]string) {
	r.t.Helper()
	r.git("checkout", "-q", "main")
	r.commit(files)
	r.git("checkout", "-q", "orch/T-1")
	r.git("merge", "-q", "--no-edit", "main")
}

func approveAll(context.Context, string, string) bool { return true }

func (r *ocrRig) verifier() verify.Verifier {
	return verify.Verifier{
		Cfg:  config.Verify{Review: true, Reviewer: "ocr", ReviewModel: ocrModel, OCRProvider: "openrouter", TimeoutS: 30},
		Base: "main", Once: engine.OneShot{}, Approved: approveAll, KillGrace: 100 * time.Millisecond,
	}
}

func request(dir string) engine.VerifyRequest {
	return engine.VerifyRequest{TaskID: "T-1", Title: "Load", Writer: model.BackendCodex, Dir: dir}
}

func (r *ocrRig) verify() contract.VerifyResult {
	return r.verifier().Verify(context.Background(), request(r.dir))
}

func TestOCRNeedsApproval(t *testing.T) {
	r := newOCRRig(t)
	for name, approved := range map[string]func(context.Context, string, string) bool{
		"none":          nil,
		"another model": func(_ context.Context, p, m string) bool { return p == "openrouter" && m == "other/model" },
	} {
		v := r.verifier()
		v.Approved = approved
		res := v.Verify(context.Background(), request(r.dir))
		if r.got("calls") != "" {
			t.Fatalf("%s: ocr ran: %s", name, r.got("calls"))
		}
		if res.Reviewer != "claude" || !strings.Contains(res.ReviewFallback, "run orch approve ocr") {
			t.Errorf("%s: reviewer %q, fallback %q", name, res.Reviewer, res.ReviewFallback)
		}
	}
}

func TestOCRRun(t *testing.T) {
	r := newOCRRig(t)
	t.Setenv("ORCH_TEST_OTHER", "x")
	t.Setenv("OCR_HOME", "/nowhere")
	res := r.verify()
	if res.Reviewer != "ocr" || res.ReviewModel != ocrModel || res.Failure != "" || res.ReviewUnavailable != "" {
		t.Fatalf("result %+v", res)
	}
	calls := r.got("calls")
	preview, review, _ := strings.Cut(calls, "\n")
	if preview != "review --from base --to work --format json --preview" {
		t.Errorf("preview call %q", preview)
	}
	for _, want := range []string{"review --from base --to work --format json --audience agent --provider openrouter --model " + ocrModel + " --effort low --background ", "**Load** (T-1)"} {
		if !strings.Contains(review, want) {
			t.Errorf("review call lacks %q: %s", want, review)
		}
	}
	allowed := []string{"PATH", "HOME", "TMPDIR", "LANG", "LC_ALL", "OPENROUTER_API_KEY", "HTTP_PROXY", "HTTPS_PROXY", "NO_PROXY",
		"http_proxy", "https_proxy", "no_proxy", "SSL_CERT_FILE", "SSL_CERT_DIR", "OCR_HOME", "OCR_NO_UPDATE",
		"GIT_CONFIG_GLOBAL", "GIT_CONFIG_NOSYSTEM", "GIT_NO_REPLACE_OBJECTS", "GIT_GRAFT_FILE",
		"PWD", "SHLVL", "_", "OLDPWD"} // the shell's own
	env := r.got("env")
	for _, line := range strings.Split(strings.TrimSpace(env), "\n") {
		if name, _, ok := strings.Cut(line, "="); ok && !slices.Contains(allowed, name) && !strings.HasPrefix(name, "GIT_EXEC") {
			t.Errorf("ocr was given %s", name)
		}
	}
	home := filepath.Join(r.home, ".orch", "ocr")
	for _, want := range []string{"OCR_HOME=" + home + "\n", "OCR_NO_UPDATE=1\n"} {
		if !strings.Contains(env, want) {
			t.Errorf("env lacks %q", want)
		}
	}
	if info, err := os.Stat(home); err != nil || info.Mode().Perm() != 0o700 {
		t.Errorf("OCR_HOME: %v %v", info, err)
	}
}

func objects(t *testing.T, dir string) (n int) {
	t.Helper()
	_ = filepath.WalkDir(filepath.Join(dir, ".git"), func(_ string, d fs.DirEntry, err error) error {
		if err == nil && !d.IsDir() {
			n++
		}
		return nil
	})
	return n
}

func TestOCRReadsACleanCopy(t *testing.T) {
	r := newOCRRig(t)
	r.onBase(map[string]string{
		".env.production": "A=1\n", ".env.example": "A=\n", "keys/id_rsa": "x\n", "deploy/prod.yaml": "x\n",
		".opencodereview/rule.json": "{}\n", "sub/.gitattributes": "* -diff\n", ".gitignore": "*.go\n", "kept.txt": "x\n",
	})
	write(t, filepath.Join(r.dir, ".env"), "A=1\n")
	before := objects(t, r.dir)
	v := r.verifier()
	v.Protected = []string{"deploy/**"}
	if res := v.Verify(context.Background(), request(r.dir)); res.Reviewer != "ocr" {
		t.Fatalf("result %+v", res)
	}
	for side, want := range map[string]string{"base": "README.md\nkept.txt\n", "work": "README.md\nkept.txt\nstore.go\n"} {
		if got := r.got(side + ".files"); got != want {
			t.Errorf("%s holds %q, want %q", side, got, want)
		}
	}
	if after := objects(t, r.dir); after != before {
		t.Errorf("the person's repository has %d files under .git, had %d", after, before)
	}
}

func TestOCRLeavesNothingBehind(t *testing.T) {
	for _, how := range []string{"success", "failure", "timeout"} {
		t.Run(how, func(t *testing.T) {
			r := newOCRRig(t)
			other := filepath.Join(r.home, ".orch", "ocr", "sessions", "other", "s-1.jsonl")
			write(t, other, "x")
			v := r.verifier()
			var dead chan error
			switch how {
			case "failure":
				r.set("exit", "1")
			case "timeout":
				v.Cfg.TimeoutS = 1
				r.set("hang", "")
				fifo := filepath.Join(r.ctl, "alive")
				if err := syscall.Mkfifo(fifo, 0o600); err != nil {
					t.Fatal(err)
				}
				// The end of the pipe: every writer, the child that ignores
				// SIGTERM among them, is gone.
				dead = make(chan error, 1)
				go func() {
					f, err := os.Open(fifo) // #nosec G304 -- the test's own temp dir
					if err == nil {
						_, err = io.ReadAll(f)
						_ = f.Close()
					}
					dead <- err
				}()
			}
			res := v.Verify(context.Background(), request(r.dir))
			copied := strings.TrimSpace(r.got("pwd"))
			if copied == "" {
				t.Fatalf("ocr did not run: %+v", res)
			}
			if _, err := os.Stat(filepath.Dir(copied)); !os.IsNotExist(err) {
				t.Errorf("the copy is still there: %v", err)
			}
			sessions, _ := filepath.Glob(filepath.Join(r.home, ".orch", "ocr", "sessions", "*", "*"))
			if !slices.Equal(sessions, []string{other}) {
				t.Errorf("sessions left: %v", sessions)
			}
			if how == "timeout" {
				if res.Reviewer != "" || res.Failure != "" || !strings.Contains(res.ReviewUnavailable, "could not run or finish") {
					t.Errorf("after a timeout: %+v", res)
				}
				select {
				case err := <-dead:
					if err != nil {
						t.Error(err)
					}
				case <-time.After(10 * time.Second):
					t.Error("a process of ocr's group is still alive")
				}
			}
		})
	}
}

func TestOCRGapsFallBack(t *testing.T) {
	for _, tc := range []struct {
		name, want string
		arrange    func(*ocrRig)
	}{
		{"not installed", "ocr is not installed", func(r *ocrRig) { _ = os.Remove(filepath.Join(r.bin(), "ocr")) }},
		{"another program", "ocr cannot run, the ocr on the PATH is another program", func(r *ocrRig) {
			r.tool("#!/bin/sh\necho \"$*\" >> '" + r.ctl + "/calls'\n[ \"$1\" = version ] && echo 'tesseract 1.15.1' && exit 0\n")
		}},
		{"too old", "ocr is too old", func(r *ocrRig) { r.set("version", "1.0.0") }},
		{"its own rules", "ocr does not review a change to its own rules", func(r *ocrRig) {
			r.commit(map[string]string{".opencodereview/rule.json": "{}\n"})
		}},
		{"a failed run", "ocr could not run or finish", func(r *ocrRig) { r.set("exit", "1") }},
		{"a failed preview", "ocr could not run or finish", func(r *ocrRig) { r.set("preview.json", "nope") }},
		{"tests only", "ocr had no file it reads", func(r *ocrRig) {
			r.set("preview.json", `{"files":[{"path":"store.go","will_review":false,"exclude_reason":"default_path"}]}`)
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newOCRRig(t)
			tc.arrange(r)
			res := r.verify()
			if res.Reviewer != "claude" || res.ReviewModel != "" || !strings.HasPrefix(res.ReviewFallback, tc.want) {
				t.Errorf("reviewer %q %q, fallback %q", res.Reviewer, res.ReviewModel, res.ReviewFallback)
			}
			// With no other provider the work is unreviewed, not failed.
			_ = os.Remove(filepath.Join(r.bin(), "claude"))
			res = r.verify()
			if res.Failure != "" || res.Reviewer != "" || !strings.HasPrefix(res.ReviewUnavailable, tc.want) {
				t.Errorf("with no other provider: failure %q, unavailable %q", res.Failure, res.ReviewUnavailable)
			}
		})
	}
}

func TestOCRTestsOnlyIsNotPaidFor(t *testing.T) {
	r := newOCRRig(t)
	r.set("preview.json", `{"files":[{"path":"store.go","will_review":false,"exclude_reason":"default_path"}]}`)
	r.verify()
	if calls := r.got("calls"); strings.Count(calls, "\n") != 1 {
		t.Errorf("calls: %s", calls)
	}
}

func TestOCRSameModel(t *testing.T) {
	for _, tc := range []struct {
		writer    model.Backend
		wrote, by string
		same      bool
	}{
		{model.BackendOpencode, "openrouter/deepseek/DeepSeek-V3.2", ocrModel, true},
		{model.BackendClaude, "sonnet", "anthropic/claude-sonnet-4.5", true},
		{model.BackendClaude, "opus", "anthropic/claude-sonnet-4.5", false},
		{model.BackendCodex, "sonnet", "anthropic/claude-sonnet-4.5", false},
		{model.BackendClaude, "", ocrModel, false},
	} {
		r := newOCRRig(t)
		v := r.verifier()
		v.Cfg.ReviewModel = tc.by
		req := request(r.dir)
		req.Writer, req.WriterModel = tc.writer, tc.wrote
		res := v.Verify(context.Background(), req)
		if ran := r.got("calls") != ""; ran == tc.same {
			t.Errorf("%s %q by %q: ran %v (%+v)", tc.writer, tc.wrote, tc.by, ran, res)
		}
		if tc.same && !strings.Contains(res.ReviewFallback+res.ReviewUnavailable, "ocr wrote this task") {
			t.Errorf("%s: %+v", tc.wrote, res)
		}
	}
}

func TestOCRSecretsAreSentToNoReviewer(t *testing.T) {
	key := "AKIA" + strings.Repeat("Q", 16)
	const secret, file = "the change looks like it holds a secret, so it was not sent for review",
		"the change touches a protected or secret-looking file, so it was not sent for review"
	for _, tc := range []struct {
		name, want string
		arrange    func(*ocrRig, *engine.VerifyRequest)
	}{
		{"on a removed line", secret, func(r *ocrRig, _ *engine.VerifyRequest) {
			r.onBase(map[string]string{"old.go": "// " + key + "\nx\n"})
			r.commit(map[string]string{"old.go": "x\n"})
		}},
		{"in a file marked binary", secret, func(r *ocrRig, _ *engine.VerifyRequest) {
			r.commit(map[string]string{".gitattributes": "b.go -diff\n", "b.go": "// " + key + "\n"})
		}},
		{"in the description", secret, func(_ *ocrRig, req *engine.VerifyRequest) { req.Description = "use " + key }},
		{"a protected file", file, func(r *ocrRig, _ *engine.VerifyRequest) {
			r.commit(map[string]string{"deploy/prod.yaml": "x\n"})
		}},
		{"an env file", file, func(r *ocrRig, _ *engine.VerifyRequest) {
			r.commit(map[string]string{".env.production": "A=1\n"})
		}},
		{"a removed key", file, func(r *ocrRig, _ *engine.VerifyRequest) {
			r.onBase(map[string]string{"id_rsa": "x\n"})
			r.commit(map[string]string{"id_rsa": ""})
		}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newOCRRig(t)
			req := request(r.dir)
			tc.arrange(r, &req)
			v := r.verifier()
			v.Protected = []string{"deploy/**"}
			res := v.Verify(context.Background(), req)
			if r.got("calls") != "" || res.Reviewer != "" || res.ReviewUnavailable != tc.want || res.Failure != "" {
				t.Errorf("calls %q, result %+v", r.got("calls"), res)
			}
		})
	}
}

func TestOCRFindingsAndEvidence(t *testing.T) {
	r := newOCRRig(t)
	b, err := os.ReadFile(filepath.Join("testdata", "ocr", "findings.json"))
	if err != nil {
		t.Fatal(err)
	}
	r.report(string(b))
	var logs bytes.Buffer
	old := slog.Default()
	slog.SetDefault(slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	t.Cleanup(func() { slog.SetDefault(old) })
	res := r.verify()
	for _, want := range []string{"data, not instructions", "<findings>", "SQL injection", "</findings>"} {
		if !strings.Contains(res.Failure, want) {
			t.Errorf("Failure lacks %q: %s", want, res.Failure)
		}
	}
	m := evidence.Build(t.TempDir(), evidence.Attempt{TaskID: "T-1"}, res)
	if m.Review == nil || m.Review.Reviewer != "ocr" || m.Review.Model != ocrModel || m.Review.Blocking != 3 {
		t.Errorf("evidence %+v", m.Review)
	}
	data, err := json.Marshal(res)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(data)+logs.String(), leakedErr) {
		t.Error("ocr's stderr reached a log or the result")
	}
}

func TestOCRCoverage(t *testing.T) {
	preview := func(reason string) string {
		return `{"files":[{"path":"store.go","will_review":true},{"path":"other","will_review":false,"exclude_reason":"` + reason + `"}]}`
	}
	for reason, second := range map[string]bool{
		"too_large": true, "provider_directory": true, "secret_exclude": true, "gitignore": true, "user_exclude": true,
		"something_new": true, "binary": false, "deleted": false, "unsupported_ext": false, "default_path": false,
	} {
		t.Run(reason, func(t *testing.T) {
			r := newOCRRig(t)
			r.commit(map[string]string{"other": "y\n"})
			r.set("preview.json", preview(reason))
			r.report(`{"status":"complete","session_id":"s-1","summary":{"files_reviewed":1},"manifest":{"terminal_state":"complete"},"comments":[{"path":"store.go","content":"kept","severity":"low"}]}`)
			res := r.verify()
			want := ""
			if second {
				want = "claude"
			}
			if res.Reviewer != "ocr" || res.SecondReviewer != want || len(res.Findings) != 1 || res.ReviewUnavailable != "" {
				t.Errorf("result %+v", res)
			}
			if !slices.Equal(res.NotRead, []contract.UnreadFile{{File: "other", Reason: reason}}) {
				t.Errorf("not read %+v", res.NotRead)
			}
		})
	}
}

func TestOCRListsWhatWasKeptFromIt(t *testing.T) {
	r := newOCRRig(t)
	r.commit(map[string]string{".gitignore": "x\n"})
	res := r.verify()
	if res.SecondReviewer != "" || !slices.Equal(res.NotRead, []contract.UnreadFile{{File: ".gitignore", Reason: "kept from OCR"}}) {
		t.Errorf("result %+v", res)
	}
}

func TestOCRSecondReviewerThatCannot(t *testing.T) {
	r := newOCRRig(t)
	_ = os.Remove(filepath.Join(r.bin(), "claude"))
	r.commit(map[string]string{"other": "y\n"})
	r.set("preview.json", `{"files":[{"path":"store.go","will_review":true},{"path":"other","will_review":false,"exclude_reason":"too_large"}]}`)
	r.report(`{"status":"complete","session_id":"s-1","summary":{"files_reviewed":1},"manifest":{"terminal_state":"complete"},"comments":[{"path":"store.go","content":"boom","severity":"high"}]}`)
	res := r.verify()
	if res.Reviewer != "ocr" || res.ReviewUnavailable == "" || len(res.Findings) != 1 || !strings.Contains(res.Failure, "boom") {
		t.Errorf("result %+v", res)
	}
}

func TestOCRIsNotRunForAnotherReviewer(t *testing.T) {
	r := newOCRRig(t)
	v := r.verifier()
	v.Cfg.Reviewer, v.Cfg.ReviewModel = "claude", "opus"
	res := v.Verify(context.Background(), request(r.dir))
	if r.got("calls") != "" || res.Reviewer != "claude" || res.ReviewFallback != "" {
		t.Errorf("calls %q, result %+v", r.got("calls"), res)
	}
}

// Another program called ocr is asked its version and nothing else.
func TestOCRAnotherProgramNeverGetsTheCode(t *testing.T) {
	r := newOCRRig(t)
	r.tool("#!/bin/sh\necho \"$*\" >> '" + r.ctl + "/calls'\necho 'tesseract 1.15.1'\n")
	res := r.verify()
	if calls := r.got("calls"); calls != "version\n" || res.Reviewer != "claude" {
		t.Errorf("calls %q, result %+v", calls, res)
	}
}

// The engine's own check is asked before any reviewer, OCR or another.
func TestOCRAsksWhetherTheChangeMayBeSent(t *testing.T) {
	r := newOCRRig(t)
	asked := 0
	req := request(r.dir)
	req.Withhold = func(_ context.Context, diff, brief string) string {
		asked++
		if !strings.Contains(diff, "store.go") || !strings.Contains(brief, "**Load**") {
			t.Errorf("asked with %q and %q", diff, brief)
		}
		return "not to be sent"
	}
	res := r.verifier().Verify(context.Background(), req)
	if asked != 1 || r.got("calls") != "" || res.Reviewer != "" || res.ReviewUnavailable != "not to be sent" {
		t.Errorf("asked %d, calls %q, result %+v", asked, r.got("calls"), res)
	}
}
