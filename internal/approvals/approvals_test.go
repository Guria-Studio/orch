package approvals

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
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
	if err := ApproveHooks(path, []string{"abc"}, at); err != nil {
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
		"mine":       "Open Code Review will send this project's code to the provider mine of your OCR settings (model v/m).",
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
			if err := ApproveHooks(path, []string{"new"}, at); err == nil {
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
	if err == nil || !strings.Contains(err.Error(), "another user") {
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
		{"user:" + pw + "@host:o/r", "host:o/r"},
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
		"https://user:" + pw + "%zz@host/o/r",
	} {
		got := scrubOrigin(raw)
		if strings.Contains(got, pw) || !strings.Contains(got, "sha256:") {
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
	approve(t, path, key, OCR{Provider: "openrouter", Model: "m"})
	if err := ApproveHooks(path, []string{"abc"}, at); err != nil {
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
