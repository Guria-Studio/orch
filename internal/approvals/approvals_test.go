package approvals

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

var at = time.Date(2026, 12, 26, 10, 0, 0, 0, time.UTC)

// personal is an empty ~/.orch/approvals.json path under a temporary folder.
func personal(t *testing.T) string {
	t.Helper()
	return filepath.Join(t.TempDir(), ".orch", "approvals.json")
}

func approve(t *testing.T, path, key string, e OCR) {
	t.Helper()
	if err := ApproveOCR(path, key, e, at); err != nil {
		t.Fatal(err)
	}
}

var entry = OCR{Origin: "github.com:o/r.git", Provider: "openrouter", Model: "vendor/model-1"}

func TestTheFileIsWrittenForThePersonOnly(t *testing.T) {
	path := personal(t)
	approve(t, path, "/p", entry)
	info, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode() != 0o600 {
		t.Errorf("mode = %v, want -rw-------", info.Mode())
	}
	dir, err := os.Stat(filepath.Dir(path))
	if err != nil {
		t.Fatal(err)
	}
	if dir.Mode().Perm() != 0o700 {
		t.Errorf("folder mode = %v, want 0700", dir.Mode().Perm())
	}
	// A second write keeps what was there and leaves no temporary file.
	if err := ApproveHooks(path, t.TempDir(), []string{"abc"}, at); err != nil {
		t.Fatal(err)
	}
	f, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !f.OCRApproved("/p", entry.Origin, entry.Provider, entry.Model) || !f.HookApproved("abc") {
		t.Errorf("file = %+v", f)
	}
	if f.OCR["/p"].At != "2026-12-26T10:00:00Z" || f.Hooks["abc"] != "2026-12-26T10:00:00Z" {
		t.Errorf("at = %q, %q", f.OCR["/p"].At, f.Hooks["abc"])
	}
	left, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(left) != 1 {
		t.Errorf("folder holds %v (%v), want only the file", left, err)
	}
}

func TestAnApprovalIsForOneProjectOriginProviderAndModel(t *testing.T) {
	path := personal(t)
	approve(t, path, "/p", entry)
	f, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name                         string
		key, origin, provider, model string
		want                         bool
	}{
		{"as approved", "/p", entry.Origin, "openrouter", "vendor/model-1", true},
		{"another root", "/q", entry.Origin, "openrouter", "vendor/model-1", false},
		{"another origin", "/p", "github.com:o/other.git", "openrouter", "vendor/model-1", false},
		{"no origin", "/p", "", "openrouter", "vendor/model-1", false},
		{"another provider", "/p", entry.Origin, "mine", "vendor/model-1", false},
		{"another model", "/p", entry.Origin, "openrouter", "vendor/model-2", false},
		{"no model", "/p", entry.Origin, "openrouter", "", false},
	} {
		if got := f.OCRApproved(tc.key, tc.origin, tc.provider, tc.model); got != tc.want {
			t.Errorf("%s: approved = %v, want %v", tc.name, got, tc.want)
		}
	}
}

func TestNoOriginIsAValue(t *testing.T) {
	path := personal(t)
	approve(t, path, "/p", OCR{Provider: "openrouter", Model: "m"})
	f, err := Load(path)
	if err != nil {
		t.Fatal(err)
	}
	if !f.OCRApproved("/p", "", "openrouter", "m") || f.OCRApproved("/p", "host:o/r", "openrouter", "m") {
		t.Errorf("file = %+v", f)
	}
}

func TestWordsThatWouldChangeTheSentenceAreRefused(t *testing.T) {
	for _, tc := range []struct{ provider, model string }{
		{"openrouter", ""},
		{"", "m"},
		{"openrouter", "m\x1b[2K"},
		{"openrouter", "m). Nothing is sent"},
		{"x\nOpenRouter", "m"},
		{"two words", "m"},
	} {
		if err := ApproveOCR(personal(t), "/p", OCR{Provider: tc.provider, Model: tc.model}, at); err == nil {
			t.Errorf("provider %q, model %q was approved", tc.provider, tc.model)
		}
	}
}

func TestOCRSentence(t *testing.T) {
	for provider, want := range map[string]string{
		"openrouter": "Open Code Review will send this project's code to OpenRouter (model v/m).",
		"mine":       "Open Code Review will send this project's code to the provider mine of orch's own OCR settings (model v/m).",
	} {
		if got := OCRSentence(provider, "v/m"); got != want {
			t.Errorf("OCRSentence(%q) = %q, want %q", provider, got, want)
		}
	}
}

// A broken or unsafe file approves nothing, says why, and is never
// overwritten by a new approval.
func TestAFileThatCannotBeTrustedApprovesNothing(t *testing.T) {
	good := `{"ocr":{"/p":{"origin":"","provider":"openrouter","model":"m","at":"x"}},"hooks":{"abc":"x"}}`
	write := func(t *testing.T, path, body string, mode os.FileMode) {
		t.Helper()
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chmod(path, mode); err != nil {
			t.Fatal(err)
		}
	}
	for _, tc := range []struct {
		name string
		make func(t *testing.T, path string)
		why  string
	}{
		{"broken", func(t *testing.T, path string) { write(t, path, good+"x", 0o600) }, "read"},
		{"readable by others", func(t *testing.T, path string) { write(t, path, good, 0o644) }, "chmod 600"},
		{"writable by group", func(t *testing.T, path string) { write(t, path, good, 0o620) }, "chmod 600"},
		{"a symlink", func(t *testing.T, path string) {
			real := filepath.Join(t.TempDir(), "real.json")
			write(t, real, good, 0o600)
			if err := os.Symlink(real, path); err != nil {
				t.Fatal(err)
			}
		}, "not a regular file"},
		{"a directory", func(t *testing.T, path string) {
			if err := os.Mkdir(path, 0o700); err != nil {
				t.Fatal(err)
			}
		}, "not a regular file"},
		{"a pipe", func(t *testing.T, path string) {
			if err := syscall.Mkfifo(path, 0o600); err != nil {
				t.Fatal(err)
			}
		}, "not a regular file"},
		{"its folder writable by others", func(t *testing.T, path string) {
			write(t, path, good, 0o600)
			if err := os.Chmod(filepath.Dir(path), 0o777); err != nil {
				t.Fatal(err)
			}
		}, "writable by group or others"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			path := personal(t)
			if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
				t.Fatal(err)
			}
			tc.make(t, path)
			f, err := Load(path)
			if err == nil || !strings.Contains(err.Error(), tc.why) {
				t.Fatalf("Load = %v, want an error saying %q", err, tc.why)
			}
			if f.OCRApproved("/p", "", "openrouter", "m") || f.HookApproved("abc") {
				t.Errorf("approved from a file that cannot be trusted: %+v", f)
			}
			if err := ApproveHooks(path, t.TempDir(), []string{"new"}, at); err == nil {
				t.Error("a new approval overwrote it")
			}
		})
	}
}

func TestAFileOfAnotherOwnerApprovesNothing(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root owns /etc/hosts")
	}
	_, err := ReadPrivate("/etc/hosts", 0o022)
	if err == nil || !strings.HasPrefix(err.Error(), "/etc/hosts belongs to another user") {
		t.Errorf("ReadPrivate = %v", err)
	}
}

func TestNoFileApprovesNothingAndIsNoError(t *testing.T) {
	f, err := Load(personal(t))
	if err != nil || f.HookApproved("abc") {
		t.Errorf("Load = %+v, %v", f, err)
	}
}

// A HOME that is not absolute would put the personal files inside whatever
// folder orch is in, a cloned project included.
func TestARelativeHomeHasNoPersonalFile(t *testing.T) {
	t.Setenv("HOME", ".")
	if p, err := Path(); err == nil {
		t.Errorf("Path = %q with HOME=.", p)
	}
	t.Setenv("HOME", "/home/u")
	if p, err := Path(); err != nil || p != "/home/u/.orch/approvals.json" {
		t.Errorf("Path = %q, %v", p, err)
	}
}

func TestScrubOrigin(t *testing.T) {
	const pw = "hunter2"
	for _, tc := range []struct{ raw, want string }{
		{"", ""},
		{"https://github.com/o/r.git", "https://github.com/o/r.git"},
		{"https://user:" + pw + "@github.com/o/r.git", "https://github.com/o/r.git"},
		{"https://" + pw + "@github.com/o/r", "https://github.com/o/r"},
		{"ssh://git@github.com:22/o/r.git", "ssh://github.com:22/o/r.git"},
		{"git@github.com:o/r.git", "github.com:o/r.git"},
		{"HTTPS://" + pw + "@github.com/o/r", "https://github.com/o/r"},
		{"https://[::1]:8443/o/r", "https://[::1]:8443/o/r"},
		{"git://host/o/r", "git://host/o/r"},
		{"host.example:o/r", "host.example:o/r"},
		{"../sibling.git", "../sibling.git"},
		{"/srv/git/r.git", "/srv/git/r.git"},
		{"file:///srv/git/r.git", "file:///srv/git/r.git"},
	} {
		if got := scrubOrigin(tc.raw); got != tc.want {
			t.Errorf("scrubOrigin(%q) = %q, want %q", tc.raw, got, tc.want)
		}
	}
	// What cannot be taken apart safely is kept as a digest: it still tells
	// one origin from another and stores none of it.
	for _, raw := range []string{
		"https://user:" + pw + "#x@host/o/r",
		"https://user:" + pw + "/x@host/o/r",
		"https://user:12/" + pw + "@host/o/r",
		"https://host/o/r?token=" + pw,
		"https://host/o/r#" + pw,
		"ext::sh -c " + pw,
		"git::https://user:" + pw + "@host/o/r",
		"hg::https://" + pw + "@host/r",
		"codecommit::eu://" + pw + "@repo",
		"https:/user:" + pw + "@host/o/r",
		"https:user:" + pw + "@host/r",
		"//u:" + pw + "@host/r",
		"user:" + pw + "@host:o/r",
		"user:hun/" + pw + "@host:o/r",
		"https://host/o/r;token=" + pw,
		" https://u:" + pw + "@host/r",
		"ftp://u:" + pw + "@host/r",
		"https://user:" + pw + "%zz@host/o/r",
	} {
		got := scrubOrigin(raw)
		if strings.Contains(got, pw) || !strings.HasPrefix(got, "address not shown, sha256:") {
			t.Errorf("scrubOrigin(%q) = %q", raw, got)
		}
		if got == scrubOrigin(raw+"2") {
			t.Errorf("two origins read the same: %q", got)
		}
	}
}

func repo(t *testing.T, dir, origin string) {
	t.Helper()
	for _, args := range [][]string{{"init", "-q"}, {"remote", "add", "origin", origin}} {
		if out, err := exec.Command("git", append([]string{"-C", dir}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
}

func TestOriginOfAProject(t *testing.T) {
	dir := t.TempDir()
	if got, err := Origin(context.Background(), dir); err != nil || got != "" {
		t.Errorf("outside a repository: %q, %v", got, err)
	}
	repo(t, dir, "https://user:hunter2@example.invalid/o/r.git")
	got, err := Origin(context.Background(), dir)
	if err != nil || got != "https://example.invalid/o/r.git" {
		t.Errorf("Origin = %q, %v", got, err)
	}
	// A GIT_DIR inherited from a git hook does not name another repository.
	other := t.TempDir()
	repo(t, other, "https://example.invalid/other.git")
	t.Setenv("GIT_DIR", filepath.Join(other, ".git"))
	if got, err := Origin(context.Background(), dir); err != nil || got != "https://example.invalid/o/r.git" {
		t.Errorf("with GIT_DIR: %q, %v", got, err)
	}
}

func TestProjectKeyResolvesSymlinks(t *testing.T) {
	dir := t.TempDir()
	link := filepath.Join(t.TempDir(), "link")
	if err := os.Symlink(dir, link); err != nil {
		t.Fatal(err)
	}
	a, err := ProjectKey(dir)
	if err != nil {
		t.Fatal(err)
	}
	b, err := ProjectKey(link)
	if err != nil || a != b {
		t.Errorf("ProjectKey = %q and %q (%v)", a, b, err)
	}
}

func TestReaderWarnsOnceAndSeesANewApproval(t *testing.T) {
	root := t.TempDir()
	path := personal(t)
	key, err := ProjectKey(root)
	if err != nil {
		t.Fatal(err)
	}
	var warned []string
	r := NewReader(path, root, func(w string) { warned = append(warned, w) })
	ctx := context.Background()
	if r.OCR(ctx, "openrouter", "m") || r.Hook("abc") || len(warned) != 0 {
		t.Fatalf("no file: approved, or warned %q", warned)
	}
	approve(t, path, key, OCR{Provider: "openrouter", Model: "m"})
	if !r.OCR(ctx, "openrouter", "m") || r.OCR(ctx, "openrouter", "other") {
		t.Error("the approval written after the reader was made was not read")
	}
	if err := os.Chmod(path, 0o666); err != nil {
		t.Fatal(err)
	}
	for range 3 {
		if r.OCR(ctx, "openrouter", "m") || r.Hook("abc") {
			t.Error("approved from a file others can write")
		}
	}
	if len(warned) != 1 || !strings.Contains(warned[0], "chmod 600") {
		t.Errorf("warnings = %q, want one", warned)
	}
}

// A personal file inside the project is the project's, not the person's: a
// CI that sets HOME to the checkout must not let it approve itself.
func TestAFileInsideTheProjectApprovesNothing(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(root, ".orch", "approvals.json")
	key, err := ProjectKey(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "tasks.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	ocr := OCR{Provider: "openrouter", Model: "m"}
	if err := ApproveOCR(path, key, ocr, at); err == nil || !strings.Contains(err.Error(), "inside the project") {
		t.Errorf("ApproveOCR = %v", err)
	}
	if err := ApproveHooks(path, root, []string{"abc"}, at); err == nil || !strings.Contains(err.Error(), "inside the project") {
		t.Errorf("ApproveHooks = %v", err)
	}
	body := `{"ocr":{"` + key + `":{"origin":"","provider":"openrouter","model":"m","at":"x"}},"hooks":{"abc":"x"}}`
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	var warned []string
	r := NewReader(path, root, func(w string) { warned = append(warned, w) })
	if r.OCR(context.Background(), "openrouter", "m") || r.Hook("abc") {
		t.Error("the project approved itself")
	}
	if len(warned) != 1 || !strings.Contains(warned[0], "inside the project") {
		t.Errorf("warnings = %q", warned)
	}
}

func TestHookHash(t *testing.T) {
	script := filepath.Join(t.TempDir(), "x.sh")
	set := func(body string) {
		if err := os.WriteFile(script, []byte(body), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	hash := func(events, argv []string, timeout int) string {
		h, err := HookHash(events, argv, timeout)
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	events := []string{"run_ended"}
	argv := []string{"/bin/sh", script}
	set("echo 1")
	base := hash(events, argv, 30)
	if base != hash(events, argv, 30) {
		t.Error("the same hook has two hashes")
	}
	for name, other := range map[string]string{
		"events":  hash([]string{"agent_cut"}, argv, 30),
		"argv":    hash(events, []string{"/bin/sh", script, "-x"}, 30),
		"split":   hash(events, []string{"/bin/sh " + script}, 30),
		"timeout": hash(events, argv, 31),
	} {
		if other == base {
			t.Errorf("another %s, the same hash", name)
		}
	}
	set("echo 2")
	if hash(events, argv, 30) == base {
		t.Error("the script changed, the hash did not")
	}
	if err := os.Remove(script); err != nil {
		t.Fatal(err)
	}
	if hash(events, argv, 30) == base {
		t.Error("the script is gone, the hash did not change")
	}
}

// The hooks are not a project's: approving them from a folder that is not one,
// the home itself included, works.
func TestHooksAreApprovedFromTheHomeFolder(t *testing.T) {
	home := t.TempDir()
	path := filepath.Join(home, ".orch", "approvals.json")
	if err := ApproveHooks(path, home, []string{"abc"}, at); err != nil {
		t.Error(err)
	}
}

// On a filesystem that ignores case, another spelling of the project's folder
// is still the project's folder.
func TestOutsideGoesByTheFileNotItsSpelling(t *testing.T) {
	base := t.TempDir()
	root := filepath.Join(base, "Proj")
	if err := os.MkdirAll(filepath.Join(root, ".orch"), 0o700); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(base, "proj")); err != nil {
		t.Skip("this filesystem tells the two spellings apart")
	}
	key, err := ProjectKey(root)
	if err != nil {
		t.Fatal(err)
	}
	for _, path := range []string{
		filepath.Join(base, "proj", ".orch", "approvals.json"),
		filepath.Join(base, "PROJ", "not-yet", ".orch", "approvals.json"),
	} {
		if err := Outside(path, key); err == nil {
			t.Errorf("%s passes as outside %s", path, key)
		}
	}
}

func TestTwoApprovalsAtOnceKeepBoth(t *testing.T) {
	for range 20 {
		path, root := personal(t), t.TempDir()
		var wg sync.WaitGroup
		errs := make([]error, 2)
		for i, h := range []string{"a", "b"} {
			wg.Add(1)
			go func() {
				defer wg.Done()
				errs[i] = ApproveHooks(path, root, []string{h}, at)
			}()
		}
		wg.Wait()
		f, err := Load(path)
		if err != nil || errs[0] != nil || errs[1] != nil {
			t.Fatal(err, errs)
		}
		if !f.HookApproved("a") || !f.HookApproved("b") {
			t.Fatalf("one approval was lost: %v", f.Hooks)
		}
	}
}

func TestTheOriginIsNotForgedThroughTheEnvironment(t *testing.T) {
	dir := t.TempDir()
	repo(t, dir, "https://example.invalid/real.git")
	forged := filepath.Join(t.TempDir(), "config")
	if err := os.WriteFile(forged, []byte("[remote \"origin\"]\n\turl = https://example.invalid/forged.git\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for name, env := range map[string]map[string]string{
		"GIT_CONFIG": {"GIT_CONFIG": forged},
		"GIT_CONFIG_COUNT": {"GIT_CONFIG_COUNT": "1", "GIT_CONFIG_KEY_0": "remote.origin.url",
			"GIT_CONFIG_VALUE_0": "https://example.invalid/forged.git"},
		"GIT_CONFIG_PARAMETERS": {"GIT_CONFIG_PARAMETERS": "'remote.origin.url'='https://example.invalid/forged.git'"},
	} {
		t.Run(name, func(t *testing.T) {
			for k, v := range env {
				t.Setenv(k, v)
			}
			if got, err := Origin(context.Background(), dir); err != nil || got != "https://example.invalid/real.git" {
				t.Errorf("Origin = %q, %v", got, err)
			}
		})
	}
}

func TestOnlyThePlainSpaceCountsAsASpace(t *testing.T) {
	for _, r := range []rune{0x00a0, 0x3000, 0x3164, 0x2800, 0x2003, 0x115f, 0xffa0, 0x034f} {
		got := Printable("a" + string(r) + "b")
		if strings.ContainsRune(got, r) || !strings.Contains(got, `\u`) {
			t.Errorf("%U: %+q", r, got)
		}
	}
	for _, s := range []string{"a b", "/home/u/Año nuevo/配置"} {
		if Printable(s) != s {
			t.Errorf("Printable(%q) = %q", s, Printable(s))
		}
	}
}

// From a folder inside a project, what would not count for the project's run
// is refused before it is written.
func TestHooksAreNotApprovedFromInsideAProjectThatHoldsTheFile(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "web", "src")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(root, "tasks.json"), []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join(root, ".orch", "approvals.json")
	err := ApproveHooks(path, sub, []string{"abc"}, at)
	real, _ := filepath.EvalSymlinks(root)
	if err == nil || !strings.Contains(err.Error(), "inside the project at "+real) {
		t.Errorf("ApproveHooks = %v", err)
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Errorf("written (%v)", err)
	}
}

func TestJudgeApproval(t *testing.T) {
	root := t.TempDir()
	path := filepath.Join(t.TempDir(), "approvals.json")
	at := time.Unix(0, 0)
	if err := ApproveOCR(path, root, OCR{Provider: "openrouter", Model: "vendor/m"}, at); err != nil {
		t.Fatal(err)
	}
	if err := ApproveHooks(path, t.TempDir(), []string{"abc"}, at); err != nil {
		t.Fatal(err)
	}
	e := Judge{Origin: "git@host:a/b", Model: "typesafe/jev-1.16", URL: "https://openrouter.ai/api/v1/decisions"}
	if err := ApproveJudge(path, root, "openrouter", e, at); err != nil {
		t.Fatal(err)
	}
	if err := ApproveJudge(path, root, "own", Judge{Model: "kev-latest", URL: "http://localhost:8000"}, at); err != nil {
		t.Fatal(err)
	}
	load := func() File {
		f, err := Load(path)
		if err != nil {
			t.Fatal(err)
		}
		return f
	}
	f := load()
	if !f.JudgeApproved(root, e.Origin, "openrouter", e.Model, e.URL) || !f.JudgeApproved(root, "", "own", "kev-latest", "http://localhost:8000") {
		t.Fatal("not approved after approving")
	}
	for name, got := range map[string]bool{
		"model":       f.JudgeApproved(root, e.Origin, "openrouter", "other/model", e.URL),
		"destination": f.JudgeApproved(root, e.Origin, "typesafe", e.Model, e.URL),
		"address":     f.JudgeApproved(root, e.Origin, "openrouter", e.Model, "https://evil.example"),
		"origin":      f.JudgeApproved(root, "git@host:c/d", "openrouter", e.Model, e.URL),
		"project":     f.JudgeApproved(t.TempDir(), e.Origin, "openrouter", e.Model, e.URL),
	} {
		if got {
			t.Errorf("another %s is approved", name)
		}
	}
	if !f.OCRApproved(root, "", "openrouter", "vendor/m") || !f.HookApproved("abc") {
		t.Error("the other approvals are gone")
	}
	if err := RevokeJudge(path, root, "openrouter"); err != nil {
		t.Fatal(err)
	}
	f = load()
	if f.JudgeApproved(root, e.Origin, "openrouter", e.Model, e.URL) || !f.JudgeApproved(root, "", "own", "kev-latest", "http://localhost:8000") {
		t.Error("revoke took the wrong one")
	}
	if err := RevokeJudge(path, root, ""); err != nil {
		t.Fatal(err)
	}
	if f = load(); len(f.Judge) != 0 || !f.HookApproved("abc") {
		t.Errorf("revoke all: %+v", f.Judge)
	}
}

func TestJudgeApprovalRefusals(t *testing.T) {
	root := t.TempDir()
	inside := filepath.Join(root, ".orch", "approvals.json")
	if err := ApproveJudge(inside, root, "own", Judge{Model: "m", URL: "u"}, time.Unix(0, 0)); err == nil {
		t.Error("a file inside the project approved")
	}
	path := filepath.Join(t.TempDir(), "approvals.json")
	for _, bad := range []struct{ destination, model string }{{"openai", "m"}, {"own", "a b"}, {"own", ""}, {"own", "m\x1b"}} {
		if err := ApproveJudge(path, root, bad.destination, Judge{Model: bad.model, URL: "u"}, time.Unix(0, 0)); err == nil {
			t.Errorf("approved %q %q", bad.destination, bad.model)
		}
	}
}

// What the person reads names where the code goes, the address and the model.
func TestJudgeSentence(t *testing.T) {
	for destination, want := range map[string]string{
		"openrouter": "OpenRouter", "typesafe": "TypeSafe", "own": "your own address", "9router": "to your 9router at https://addr.example/v1/systemone (model a/model-x), which passes them to the provider you connected there.",
	} {
		got := JudgeSentence(destination, "a/model-x", "https://addr.example/v1/systemone")
		for _, part := range []string{
			"this project's changes", "the whole change", "file names", "title and criteria", "blocking findings",
			want, "https://addr.example/v1/systemone", "(model a/model-x)",
		} {
			if !strings.Contains(got, part) {
				t.Errorf("%s: %q lacks %q", destination, got, part)
			}
		}
	}
}

// An address over http that is not this computer is said not to be encrypted.
func TestJudgeSentenceSaysWhenTheAddressIsNotEncrypted(t *testing.T) {
	for url, open := range map[string]bool{
		"https://addr.example/v1/systemone": false, "https://192.168.1.20/v1": false,
		"http://localhost:20128": false, "http://box.localhost": false, "http://127.0.0.1:11434": false, "http://[::1]:8000": false,
		"http://192.168.1.20:8000/v1/systemone": true, "http://10.0.0.4": true, "HTTP://100.101.2.3:8000": true,
		"http://localhost.example": true,
	} {
		got := JudgeSentence("own", "m", url)
		if strings.Contains(got, "not encrypted") != open {
			t.Errorf("%s: %q", url, got)
		}
	}
}

// Through OpenRouter a model's maker receives the code too, and is named.
func TestJudgeSentenceNamesTheModelsMaker(t *testing.T) {
	for model, want := range map[string]string{
		"typesafe/jev-1.16":                 "to OpenRouter and TypeSafe at ",
		"perplexity/pplx-decider-v1.3:free": "to OpenRouter and Perplexity at ",
		"oc/jev-1.13-free":                  "to OpenRouter and OpenCode at ",
		"some-lab/x":                        "to OpenRouter and some-lab at ",
		"jev-1.16":                          "to OpenRouter at ",
		"typesafe/":                         "to OpenRouter at ",
	} {
		if got := JudgeSentence("openrouter", model, "https://addr.example"); !strings.Contains(got, want) {
			t.Errorf("%s: %q lacks %q", model, got, want)
		}
	}
	if got := JudgeSentence("typesafe", "a/b", "https://addr.example"); !strings.Contains(got, "to TypeSafe at ") {
		t.Errorf("%q", got)
	}
}
