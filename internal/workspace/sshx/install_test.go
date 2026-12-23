package sshx

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/workspace"
)

const testVersion = "1.2.3"

// fakeOrch is a stand-in server binary: a shell script that answers
// --version like cobra does for orch, padded so that half of it is a real
// cut in the middle of the upload.
func fakeOrch(version string) []byte {
	var b bytes.Buffer
	b.WriteString("#!/bin/sh\necho \"orch version " + version + "\"\n")
	for b.Len() < 8192 {
		b.WriteString("# padding padding padding padding padding padding padding\n")
	}
	return b.Bytes()
}

func sha(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

func gz(t *testing.T, b []byte) []byte {
	t.Helper()
	var out bytes.Buffer
	w := gzip.NewWriter(&out)
	if _, err := w.Write(b); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return out.Bytes()
}

// installEnv is a temp HOME and a directory put first on PATH for fake tools.
type installEnv struct {
	home, fake string
	// noSha leaves only fake on PATH, holding links to the tools the script
	// needs and neither sha256sum nor shasum.
	noSha bool
}

// withoutSha makes e a server that has no tool to compute a sha256.
func (e *installEnv) withoutSha(t *testing.T) {
	t.Helper()
	e.noSha = true
	for _, name := range []string{"cat", "chmod", "gunzip", "gzip", "ln", "mkdir", "mktemp", "mv", "rm", "wc"} {
		p, err := exec.LookPath(name)
		if err != nil {
			t.Skipf("no %s here: %v", name, err)
		}
		if err := os.Symlink(p, filepath.Join(e.fake, name)); err != nil {
			t.Fatal(err)
		}
	}
}

func newInstallEnv(t *testing.T) *installEnv {
	t.Helper()
	return &installEnv{home: t.TempDir(), fake: t.TempDir()}
}

func (e *installEnv) bin() string { return filepath.Join(e.home, ".orch", "bin") }

// fakeTool puts a shell script named name first on PATH.
func (e *installEnv) fakeTool(t *testing.T, name, body string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(e.fake, name), []byte("#!/bin/sh\n"+body), 0o755); err != nil {
		t.Fatal(err)
	}
}

// run runs cmd with the local sh, as ssh would hand it to the login shell,
// with stdin on its standard input.
func (e *installEnv) run(t *testing.T, cmd Command, stdin []byte) (status int, stdout, stderr string) {
	t.Helper()
	c := exec.Command("sh", "-c", cmd.String())
	path := e.fake
	if !e.noSha {
		path += string(os.PathListSeparator) + os.Getenv("PATH")
	}
	c.Env = []string{
		"HOME=" + e.home,
		"PATH=" + path,
		"LC_ALL=C",
	}
	c.Stdin = bytes.NewReader(stdin)
	var out, errb bytes.Buffer
	c.Stdout, c.Stderr = &out, &errb
	err := c.Run()
	var ee *exec.ExitError
	switch {
	case err == nil:
	case errors.As(err, &ee):
		status = ee.ExitCode()
	default:
		t.Fatal(err)
	}
	return status, out.String(), errb.String()
}

// install runs the install of bin under key and classifies the result.
func (e *installEnv) install(t *testing.T, key string, spec InstallSpec, stdin []byte) error {
	t.Helper()
	spec.Key = key
	cmd, err := InstallCommand(spec)
	if err != nil {
		t.Fatal(err)
	}
	status, _, stderr := e.run(t, cmd, stdin)
	return ClassifyInstall(status, []byte(stderr), "srv")
}

// seed installs a previous version by hand: bin/<key>/orch and current.
func (e *installEnv) seed(t *testing.T, key string) {
	t.Helper()
	dir := filepath.Join(e.bin(), key)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "orch"), fakeOrch("0.9.0"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(key, filepath.Join(e.bin(), "current")); err != nil {
		t.Fatal(err)
	}
}

func (e *installEnv) current(t *testing.T) string {
	t.Helper()
	l, err := os.Readlink(filepath.Join(e.bin(), "current"))
	if err != nil {
		t.Fatalf("current: %v", err)
	}
	return l
}

// noStrays fails when an install left a temp dir or temp symlink behind.
func (e *installEnv) noStrays(t *testing.T) {
	t.Helper()
	ents, err := os.ReadDir(e.bin())
	if err != nil {
		t.Fatal(err)
	}
	for _, ent := range ents {
		if strings.HasPrefix(ent.Name(), ".") {
			t.Errorf("stray %s left in ~/.orch/bin", ent.Name())
		}
	}
}

func codeOf(t *testing.T, err error) string {
	t.Helper()
	var c *workspace.Coded
	if !errors.As(err, &c) {
		t.Fatalf("want a coded error, got %v", err)
	}
	return c.Code
}

func TestInstallGoodUploadInstallsKeyAndFlipsCurrent(t *testing.T) {
	bin := fakeOrch(testVersion)
	for _, tc := range []struct {
		name   string
		gzip   bool
		stdin  []byte
		seeded bool
	}{
		{"plain", false, bin, false},
		{"gzip", true, gz(t, bin), false},
		{"over a previous version", false, bin, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newInstallEnv(t)
			if tc.seeded {
				e.seed(t, "0.9.0-aaaaaaaaaaaa")
			}
			key := testVersion + "-" + sha(bin)[:12]
			err := e.install(t, key, InstallSpec{Version: testVersion, SHA256: sha(bin), Gzip: tc.gzip, Size: int64(len(tc.stdin))}, tc.stdin)
			if err != nil {
				t.Fatalf("install: %v", err)
			}
			got, err := os.ReadFile(filepath.Join(e.bin(), key, "orch"))
			if err != nil || !bytes.Equal(got, bin) {
				t.Fatalf("installed binary differs (err %v)", err)
			}
			fi, err := os.Stat(filepath.Join(e.bin(), key, "orch"))
			if err != nil || fi.Mode().Perm() != 0o755 {
				t.Errorf("binary mode = %v, want 0755 (err %v)", fi.Mode(), err)
			}
			if c := e.current(t); c != key {
				t.Errorf("current -> %q, want %q", c, key)
			}
			// The daemon started from it knows its build (InstalledKey),
			// also when reached through current.
			for _, exe := range []string{filepath.Join(e.bin(), key, "orch"), filepath.Join(e.bin(), "current", "orch")} {
				if got := InstalledKey(e.home, exe); got != key {
					t.Errorf("InstalledKey(%s) = %q, want %q", exe, got, key)
				}
			}
			if _, err := os.Stat(filepath.Join(e.bin(), key, "orch.in")); !os.IsNotExist(err) {
				t.Errorf("orch.in left in the key directory")
			}
			e.noStrays(t)
		})
	}
}

func TestInstallKeepsAnExistingKey(t *testing.T) {
	e := newInstallEnv(t)
	bin := fakeOrch(testVersion)
	key := testVersion + "-" + sha(bin)[:12]
	dir := filepath.Join(e.bin(), key)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	marker := []byte("already here")
	if err := os.WriteFile(filepath.Join(dir, "orch"), marker, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := e.install(t, key, InstallSpec{Version: testVersion, SHA256: sha(bin), Size: int64(len(bin))}, bin); err != nil {
		t.Fatalf("install: %v", err)
	}
	if got, _ := os.ReadFile(filepath.Join(dir, "orch")); !bytes.Equal(got, marker) {
		t.Errorf("the existing key was replaced")
	}
	if c := e.current(t); c != key {
		t.Errorf("current -> %q, want %q", c, key)
	}
	e.noStrays(t)
}

func TestInstallCutStdinLeavesNoKeyAndCurrentUnchanged(t *testing.T) {
	bin := fakeOrch(testVersion)
	for _, tc := range []struct {
		name  string
		gzip  bool
		stdin []byte
	}{
		{"plain", false, bin},
		{"gzip", true, gz(t, bin)},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newInstallEnv(t)
			e.seed(t, "0.9.0-aaaaaaaaaaaa")
			key := testVersion + "-" + sha(bin)[:12]
			err := e.install(t, key, InstallSpec{Version: testVersion, SHA256: sha(bin), Gzip: tc.gzip, Size: int64(len(tc.stdin))},
				tc.stdin[:len(tc.stdin)/2])
			if err == nil {
				t.Fatal("a cut upload installed")
			}
			if _, serr := os.Stat(filepath.Join(e.bin(), key)); !os.IsNotExist(serr) {
				t.Errorf("key directory exists after a cut upload (%v)", err)
			}
			if c := e.current(t); c != "0.9.0-aaaaaaaaaaaa" {
				t.Errorf("current -> %q, want it unchanged", c)
			}
			e.noStrays(t)
		})
	}
}

// With no sha256sum and no shasum the bytes received are counted instead: a
// cut upload whose first half still answers --version (fakeOrch does) is
// refused, and a whole one is installed (#819).
func TestInstallWithoutAShaToolChecksTheSize(t *testing.T) {
	bin := fakeOrch(testVersion)
	key := testVersion + "-" + sha(bin)[:12]
	for _, tc := range []struct {
		name  string
		gzip  bool
		whole []byte
		sent  func(b []byte) []byte
		want  string // the code of the refusal, "" when it installs
	}{
		{"plain whole", false, bin, func(b []byte) []byte { return b }, ""},
		{"gzip whole", true, gz(t, bin), func(b []byte) []byte { return b }, ""},
		{"plain cut", false, bin, func(b []byte) []byte { return b[:len(b)/2] }, "remote.checksum"},
		{"plain one byte short", false, bin, func(b []byte) []byte { return b[:len(b)-1] }, "remote.checksum"},
		{"plain one byte more", false, bin, func(b []byte) []byte { return append(bytes.Clone(b), '\n') }, "remote.checksum"},
		{"gzip cut", true, gz(t, bin), func(b []byte) []byte { return b[:len(b)/2] }, "remote.checksum"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			e := newInstallEnv(t)
			e.withoutSha(t)
			e.seed(t, "0.9.0-aaaaaaaaaaaa")
			err := e.install(t, key, InstallSpec{Version: testVersion, SHA256: sha(bin), Gzip: tc.gzip, Size: int64(len(tc.whole))}, tc.sent(tc.whole))
			e.noStrays(t)
			if tc.want == "" {
				if err != nil {
					t.Fatalf("install: %v", err)
				}
				if got, err := os.ReadFile(filepath.Join(e.bin(), key, "orch")); err != nil || !bytes.Equal(got, bin) {
					t.Fatalf("installed binary differs (err %v)", err)
				}
				if c := e.current(t); c != key {
					t.Errorf("current -> %q, want %q", c, key)
				}
				return
			}
			if err == nil {
				t.Fatal("a cut upload installed")
			}
			if got := codeOf(t, err); got != tc.want {
				t.Errorf("code = %s, want %s (%v)", got, tc.want, err)
			}
			if _, serr := os.Stat(filepath.Join(e.bin(), key)); !os.IsNotExist(serr) {
				t.Errorf("key directory exists after a cut upload")
			}
			if c := e.current(t); c != "0.9.0-aaaaaaaaaaaa" {
				t.Errorf("current -> %q, want it unchanged", c)
			}
		})
	}
}

func TestInstallReadOnlyBinIsHomeNotWritable(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("root writes through a read-only mode")
	}
	e := newInstallEnv(t)
	if err := os.MkdirAll(e.bin(), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(e.bin(), 0o500); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(e.bin(), 0o700) })
	bin := fakeOrch(testVersion)
	err := e.install(t, "k", InstallSpec{Version: testVersion, SHA256: sha(bin), Size: int64(len(bin))}, bin)
	if got := codeOf(t, err); got != "remote.home_not_writable" {
		t.Fatalf("code = %s, want remote.home_not_writable (%v)", got, err)
	}
}

func TestInstallNoexecIsNoexec(t *testing.T) {
	// A noexec mount lets chmod succeed and then refuses to execute; a chmod
	// that does nothing leaves the file at umask 077's 0600, which the shell
	// refuses the same way (status 126); root too, with no x bit at all.
	e := newInstallEnv(t)
	e.fakeTool(t, "chmod", "exit 0\n")
	bin := fakeOrch(testVersion)
	err := e.install(t, "k", InstallSpec{Version: testVersion, SHA256: sha(bin), Size: int64(len(bin))}, bin)
	if got := codeOf(t, err); got != "remote.noexec" {
		t.Fatalf("code = %s, want remote.noexec (%v)", got, err)
	}
	if _, serr := os.Stat(filepath.Join(e.bin(), "k")); !os.IsNotExist(serr) {
		t.Errorf("key directory exists after noexec")
	}
	e.noStrays(t)
}

func TestInstallWrongChecksumIsChecksum(t *testing.T) {
	e := newInstallEnv(t)
	bin := fakeOrch(testVersion)
	err := e.install(t, "k", InstallSpec{Version: testVersion, SHA256: sha([]byte("other")), Size: int64(len(bin))}, bin)
	if got := codeOf(t, err); got != "remote.checksum" {
		t.Fatalf("code = %s, want remote.checksum (%v)", got, err)
	}
	if _, serr := os.Stat(filepath.Join(e.bin(), "k")); !os.IsNotExist(serr) {
		t.Errorf("key directory exists after a bad checksum")
	}
	e.noStrays(t)
}

func TestInstallWrongVersionIsInstallFailed(t *testing.T) {
	e := newInstallEnv(t)
	bin := fakeOrch("9.9.9")
	err := e.install(t, "k", InstallSpec{Version: testVersion, SHA256: sha(bin), Size: int64(len(bin))}, bin)
	var c *workspace.Coded
	if !errors.As(err, &c) || c.Code != "remote.install_failed" || !strings.Contains(c.Params["detail"], "version") {
		t.Fatalf("got %#v, want remote.install_failed about the version", err)
	}
	e.noStrays(t)
}

func TestInstallNoSpaceFromTheScript(t *testing.T) {
	e := newInstallEnv(t)
	e.fakeTool(t, "cat", "echo \"cat: write error: No space left on device\" >&2\nexit 1\n")
	bin := fakeOrch(testVersion)
	err := e.install(t, "k", InstallSpec{Version: testVersion, SHA256: sha(bin), Size: int64(len(bin))}, bin)
	if got := codeOf(t, err); got != "remote.no_space" {
		t.Fatalf("code = %s, want remote.no_space (%v)", got, err)
	}
	e.noStrays(t)
}

func TestClassifyInstallFixtures(t *testing.T) {
	for file, want := range map[string]string{
		"no_space.stderr": "remote.no_space",
		"quota.stderr":    "remote.home_not_writable",
	} {
		stderr, err := os.ReadFile(filepath.Join("testdata", "install", file))
		if err != nil {
			t.Fatal(err)
		}
		if got := codeOf(t, ClassifyInstall(1, stderr, "srv")); got != want {
			t.Errorf("%s: code = %s, want %s", file, got, want)
		}
	}
}

func TestClassifyInstall(t *testing.T) {
	if err := ClassifyInstall(0, []byte("noise"), "srv"); err != nil {
		t.Errorf("status 0: %v", err)
	}
	// 255 is ssh's own failure.
	err := ClassifyInstall(255, []byte("ssh: Could not resolve hostname srv: nodename nor servname provided\n"), "srv")
	if got := codeOf(t, err); got != "ssh.dns" {
		t.Errorf("255: code = %s, want ssh.dns", got)
	}
	// Unknown failure: the last non-marker line is the detail.
	err = ClassifyInstall(1, []byte("mv: cannot move: Invalid argument\nORCH-INSTALL rename\n"), "srv")
	var c *workspace.Coded
	if !errors.As(err, &c) || c.Code != "remote.install_failed" || c.Params["detail"] != "mv: cannot move: Invalid argument" {
		t.Errorf("got %#v", err)
	}
	// A marker alone gives its English reason.
	err = ClassifyInstall(1, []byte("ORCH-INSTALL current\n"), "srv")
	if !errors.As(err, &c) || c.Params["detail"] != installReasons["current"] {
		t.Errorf("got %#v", err)
	}
	// Nothing at all still says something.
	err = ClassifyInstall(2, nil, "srv")
	if !errors.As(err, &c) || c.Params["detail"] == "" {
		t.Errorf("got %#v", err)
	}
}

func TestInstallCommandRefusesBadInput(t *testing.T) {
	good := InstallSpec{Key: "1.2.3-abcdef012345", Version: "1.2.3", SHA256: strings.Repeat("a", 64), Size: 1}
	if _, err := InstallCommand(good); err != nil {
		t.Fatalf("good spec refused: %v", err)
	}
	for name, mut := range map[string]func(*InstallSpec){
		"key with a space":  func(s *InstallSpec) { s.Key = "a b" },
		"key with a quote":  func(s *InstallSpec) { s.Key = "a'b" },
		"version with $":    func(s *InstallSpec) { s.Version = "$(id)" },
		"empty version":     func(s *InstallSpec) { s.Version = "" },
		"short sha":         func(s *InstallSpec) { s.SHA256 = "abc" },
		"sha with a letter": func(s *InstallSpec) { s.SHA256 = strings.Repeat("g", 64) },
		"no size":           func(s *InstallSpec) { s.Size = 0 },
		"negative size":     func(s *InstallSpec) { s.Size = -1 },
	} {
		s := good
		mut(&s)
		if _, err := InstallCommand(s); err == nil {
			t.Errorf("%s: accepted", name)
		}
	}
}

func TestInstallScriptQuoting(t *testing.T) {
	const prefix, suffix = "exec /bin/sh -c '", "'"
	s := string(InstallScript)
	if !strings.HasPrefix(s, prefix) || !strings.HasSuffix(s, suffix) {
		t.Fatalf("not wrapped in exec /bin/sh -c '…'")
	}
	inner := s[len(prefix) : len(s)-len(suffix)]
	if strings.ContainsAny(inner, "'!") {
		t.Errorf("inner script holds ' or !")
	}
	// Nothing outside ~/.orch: every path the script names is under $B.
	for _, p := range []string{"/tmp", "/var", "/usr", "/etc"} {
		if strings.Contains(inner, p) {
			t.Errorf("script names %s", p)
		}
	}
}

// stepReader hands out one chunk per Read and signals each Read it enters, so
// a test knows the previous chunk has been written and counted.
type stepReader struct {
	chunks  chan []byte
	reading chan struct{}
}

func (r *stepReader) Read(p []byte) (int, error) {
	r.reading <- struct{}{}
	c, ok := <-r.chunks
	if !ok {
		return 0, io.EOF
	}
	return copy(p, c), nil
}

func TestUploadReportsBytesAtEachTick(t *testing.T) {
	ticks := make(chan time.Time)
	var period time.Duration
	stopped := false
	ticker := func(d time.Duration) (<-chan time.Time, func()) {
		period = d
		return ticks, func() { stopped = true }
	}
	reports := make(chan int64)
	src := &stepReader{chunks: make(chan []byte), reading: make(chan struct{})}
	var dst bytes.Buffer
	type result struct {
		n   int64
		err error
	}
	done := make(chan result)
	go func() {
		n, err := Upload(&dst, src, ticker, func(n int64) { reports <- n })
		done <- result{n, err}
	}()

	var want int64
	<-src.reading
	ticks <- time.Time{}
	if got := <-reports; got != 0 {
		t.Fatalf("tick before any byte reported %d", got)
	}
	for _, size := range []int{100, 250, 7} {
		src.chunks <- bytes.Repeat([]byte{'x'}, size)
		want += int64(size)
		<-src.reading // the chunk is written and counted
		ticks <- time.Time{}
		if got := <-reports; got != want {
			t.Fatalf("tick after %d bytes reported %d", want, got)
		}
	}
	close(src.chunks)
	if got := <-reports; got != want {
		t.Errorf("final report %d, want %d", got, want)
	}
	r := <-done
	if r.err != nil || r.n != want || int64(dst.Len()) != want {
		t.Errorf("Upload = %d, %v; dst %d bytes; want %d", r.n, r.err, dst.Len(), want)
	}
	if period != 500*time.Millisecond {
		t.Errorf("ticker period %v, want 500ms", period)
	}
	if !stopped {
		t.Errorf("ticker not stopped")
	}
}
