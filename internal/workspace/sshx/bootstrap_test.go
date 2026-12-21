package sshx

import (
	"bytes"
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/workspace"
)

// probeEnv is a temp HOME and a PATH that holds only what a test put in it:
// the fake uname, and the real gunzip / sha tool when the test asks.
type probeEnv struct {
	home, bin string
	osName    string
	arch      string
}

func newProbeEnv(t *testing.T, osName, arch string) *probeEnv {
	t.Helper()
	e := &probeEnv{home: t.TempDir(), bin: t.TempDir(), osName: osName, arch: arch}
	src, err := os.ReadFile(filepath.Join("testdata", "fakebin", "uname"))
	if err != nil {
		t.Fatal(err)
	}
	// Copied with 0755 rather than run in place, so a checkout that lost the
	// executable bit still works.
	if err := os.WriteFile(filepath.Join(e.bin, "uname"), src, 0o755); err != nil {
		t.Fatal(err)
	}
	return e
}

// link puts the host's tool name on the env's PATH, or skips the test.
func (e *probeEnv) link(t *testing.T, name string) string {
	t.Helper()
	p, err := exec.LookPath(name)
	if err != nil {
		t.Skipf("%s is not installed here", name)
	}
	dst := filepath.Join(e.bin, name)
	if err := os.Symlink(p, dst); err != nil {
		t.Fatal(err)
	}
	return dst
}

// installStub puts an executable at ~/.orch/bin/<key>/orch that prints its
// pid and arguments.
func (e *probeEnv) installStub(t *testing.T, key string) {
	t.Helper()
	dir := filepath.Join(e.home, ".orch", "bin", key)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	stub := "#!/bin/sh\nprintf 'STUB %s %s\\n' \"$$\" \"$*\"\n"
	if err := os.WriteFile(filepath.Join(dir, "orch"), []byte(stub), 0o755); err != nil {
		t.Fatal(err)
	}
}

type runResult struct {
	stdout, stderr string
	status         int
	pid            int
}

// run executes the probe+attach command for key the way the server's shell
// would get it: as the one argument of `sh -c`.
func (e *probeEnv) run(t *testing.T, key string) runResult {
	t.Helper()
	cmd, err := ProbeAttachCommand(key)
	if err != nil {
		t.Fatal(err)
	}
	c := exec.Command("/bin/sh", "-c", cmd.String())
	c.Env = []string{
		"HOME=" + e.home,
		"PATH=" + e.bin,
		"FAKE_UNAME_S=" + e.osName,
		"FAKE_UNAME_M=" + e.arch,
	}
	c.Dir = e.home
	var out, errb bytes.Buffer
	c.Stdout, c.Stderr = &out, &errb
	err = c.Run()
	status := 0
	var ee *exec.ExitError
	if errors.As(err, &ee) {
		status = ee.ExitCode()
	} else if err != nil {
		t.Fatal(err)
	}
	return runResult{out.String(), errb.String(), status, c.Process.Pid}
}

// snapshot lists every path under root with its mode and size.
func snapshot(t *testing.T, root string) string {
	t.Helper()
	var b strings.Builder
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		rel, _ := filepath.Rel(root, p)
		b.WriteString(rel + " " + info.Mode().String() + " " + strconv.FormatInt(info.Size(), 10) + "\n")
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	return b.String()
}

func TestProbeAttachExecsTheInstalledKey(t *testing.T) {
	e := newProbeEnv(t, "Linux", "x86_64")
	e.installStub(t, testKey)
	r := e.run(t, testKey)
	if r.status != 0 {
		t.Fatalf("status %d, stderr %q", r.status, r.stderr)
	}
	want := "STUB " + strconv.Itoa(r.pid) + " workspace attach --stdio\n"
	if r.stdout != want {
		t.Errorf("stdout %q, want %q (same pid: the command execs, it does not fork)", r.stdout, want)
	}
	if strings.Contains(r.stdout, "ORCH-PROBE") {
		t.Error("an installed key still printed the probe line")
	}
}

// An installed key that current does not point at (another app's install
// came after it, or this app went back a version) gets current again before
// the attach: the orch a server terminal runs (current first on PATH,
// ORCH_BIN) is the app's version, not whichever was installed last.
func TestProbeAttachRepointsCurrentAtTheInstalledKey(t *testing.T) {
	e := newProbeEnv(t, "Linux", "x86_64")
	for _, tool := range []string{"ln", "mv", "readlink", "rm"} {
		e.link(t, tool)
	}
	e.installStub(t, testKey)
	e.installStub(t, "v0.30.0-other")
	bin := filepath.Join(e.home, ".orch", "bin")
	if err := os.Symlink("v0.30.0-other", filepath.Join(bin, "current")); err != nil {
		t.Fatal(err)
	}
	r := e.run(t, testKey)
	if r.status != 0 {
		t.Fatalf("status %d, stderr %q", r.status, r.stderr)
	}
	if want := "STUB " + strconv.Itoa(r.pid) + " workspace attach --stdio\n"; r.stdout != want {
		t.Errorf("stdout %q, want %q: nothing may precede the attach on stdout", r.stdout, want)
	}
	if got, err := os.Readlink(filepath.Join(bin, "current")); err != nil || got != testKey {
		t.Errorf("current -> %q (%v), want %q", got, err, testKey)
	}
	entries, _ := os.ReadDir(bin)
	for _, en := range entries {
		if strings.HasPrefix(en.Name(), ".current.") {
			t.Errorf("left %s behind", en.Name())
		}
	}
}

// Without ln or mv on PATH the repoint is skipped and the attach still runs.
func TestProbeAttachRunsWhenCurrentCannotMove(t *testing.T) {
	e := newProbeEnv(t, "Linux", "x86_64")
	e.installStub(t, testKey)
	r := e.run(t, testKey)
	if want := "STUB " + strconv.Itoa(r.pid) + " workspace attach --stdio\n"; r.status != 0 || r.stdout != want {
		t.Fatalf("status %d, stdout %q, stderr %q", r.status, r.stdout, r.stderr)
	}
}

func TestProbeAttachIgnoresAnotherKey(t *testing.T) {
	e := newProbeEnv(t, "Linux", "x86_64")
	e.installStub(t, "v0.30.0-other")
	r := e.run(t, testKey)
	if r.status != ProbeExit || !strings.HasPrefix(r.stdout, "ORCH-PROBE ") {
		t.Fatalf("status %d, stdout %q: want the probe for a key that is not installed", r.status, r.stdout)
	}
}

func TestProbeWithoutKeyPrintsLineAndExits3(t *testing.T) {
	e := newProbeEnv(t, "Linux", "x86_64")
	e.link(t, "gunzip")
	r := e.run(t, testKey)
	if r.status != ProbeExit {
		t.Fatalf("status %d, want %d (stdout %q, stderr %q)", r.status, ProbeExit, r.stdout, r.stderr)
	}
	if r.stdout != "ORCH-PROBE Linux x86_64 gz \n" {
		t.Errorf("stdout %q", r.stdout)
	}
	p, err := ParseProbe([]byte(r.stdout))
	if err != nil {
		t.Fatal(err)
	}
	if p != (Probe{OS: "Linux", Arch: "x86_64", Gzip: true}) {
		t.Errorf("probe %+v", p)
	}
}

func TestProbeReportsTheShaTool(t *testing.T) {
	e := newProbeEnv(t, "Darwin", "arm64")
	var tool string
	if _, err := exec.LookPath("sha256sum"); err == nil {
		tool = e.link(t, "sha256sum")
	} else {
		tool = e.link(t, "shasum")
	}
	r := e.run(t, testKey)
	p, err := ParseProbe([]byte(r.stdout))
	if err != nil {
		t.Fatalf("%v (stdout %q)", err, r.stdout)
	}
	if p.ShaTool != tool {
		t.Errorf("sha tool %q, want %q", p.ShaTool, tool)
	}
}

func TestProbeWithoutGunzipHasNoGz(t *testing.T) {
	e := newProbeEnv(t, "Linux", "aarch64")
	r := e.run(t, testKey)
	if r.status != ProbeExit {
		t.Fatalf("status %d (stderr %q)", r.status, r.stderr)
	}
	if r.stdout != "ORCH-PROBE Linux aarch64  \n" {
		t.Errorf("stdout %q", r.stdout)
	}
	p, err := ParseProbe([]byte(r.stdout))
	if err != nil {
		t.Fatal(err)
	}
	if p.Gzip || p.ShaTool != "" {
		t.Errorf("probe %+v: want no gz and no sha tool", p)
	}
}

func TestProbePlatformAccepted(t *testing.T) {
	for _, tc := range []struct{ os, arch, goos, goarch string }{
		{"Linux", "x86_64", "linux", "amd64"},
		{"Darwin", "arm64", "darwin", "arm64"},
	} {
		t.Run(tc.os+"_"+tc.arch, func(t *testing.T) {
			e := newProbeEnv(t, tc.os, tc.arch)
			r := e.run(t, testKey)
			p, err := ParseProbe([]byte(r.stdout))
			if err != nil {
				t.Fatalf("%v (stdout %q)", err, r.stdout)
			}
			goos, goarch, err := p.Platform()
			if err != nil {
				t.Fatal(err)
			}
			if goos != tc.goos || goarch != tc.goarch {
				t.Errorf("platform %s/%s, want %s/%s", goos, goarch, tc.goos, tc.goarch)
			}
		})
	}
}

func TestProbePlatformRefused(t *testing.T) {
	for _, tc := range []struct{ os, arch string }{
		{"FreeBSD", "amd64"},
		{"Linux", "armv7l"},
	} {
		t.Run(tc.os+"_"+tc.arch, func(t *testing.T) {
			e := newProbeEnv(t, tc.os, tc.arch)
			before := snapshot(t, e.home)
			r := e.run(t, testKey)
			p, err := ParseProbe([]byte(r.stdout))
			if err != nil {
				t.Fatalf("%v (stdout %q)", err, r.stdout)
			}
			_, _, err = p.Platform()
			var c *workspace.Coded
			if !errors.As(err, &c) || c.Code != "remote.unsupported_platform" {
				t.Fatalf("err %v, want remote.unsupported_platform", err)
			}
			if c.Params["os"] != tc.os || c.Params["arch"] != tc.arch {
				t.Errorf("params %v", c.Params)
			}
			if after := snapshot(t, e.home); after != before {
				t.Errorf("HOME changed:\nbefore\n%s\nafter\n%s", before, after)
			}
		})
	}
}

func TestParseProbe(t *testing.T) {
	p, err := ParseProbe([]byte("Welcome to devbox\r\nORCH-PROBE Darwin arm64 gz /usr/bin/shasum\r\n"))
	if err != nil {
		t.Fatal(err)
	}
	if p != (Probe{OS: "Darwin", Arch: "arm64", Gzip: true, ShaTool: "/usr/bin/shasum"}) {
		t.Errorf("probe %+v", p)
	}
	for _, bad := range []string{
		"",
		"hello\n",
		"ORCH-PROBE Linux\n",
		"ORCH-PROBE  x86_64 gz \n",
		"ORCH-PROBE Linux x86_64 zip \n",
	} {
		_, err := ParseProbe([]byte(bad))
		var c *workspace.Coded
		if !errors.As(err, &c) || c.Code != "remote.protocol" {
			t.Errorf("ParseProbe(%q) = %v, want remote.protocol", bad, err)
		}
	}
}

func TestUnsupportedPlatformParamsAreCleaned(t *testing.T) {
	_, _, err := Probe{OS: "Evil\x1b[31m" + strings.Repeat("x", 200), Arch: "z80"}.Platform()
	var c *workspace.Coded
	if !errors.As(err, &c) {
		t.Fatal(err)
	}
	if strings.ContainsRune(c.Params["os"], 0x1b) || len(c.Params["os"]) > maxProbeField {
		t.Errorf("os param %q not cleaned", c.Params["os"])
	}
}

func TestProbeAttachCommandHoldsOnlyTheKey(t *testing.T) {
	cmd, err := ProbeAttachCommand(testKey)
	if err != nil {
		t.Fatal(err)
	}
	want := strings.ReplaceAll(string(ProbeAttachScript), KeyPlaceholder, testKey)
	if cmd.String() != want {
		t.Errorf("command %q", cmd.String())
	}
	if _, err := ProbeAttachCommand("x'; rm -rf ~"); err == nil {
		t.Error("a key with shell metacharacters was accepted")
	}
	// The outer single quotes hold for every login shell only if the script
	// inside has no quote of its own and no history `!`.
	inner := strings.TrimSuffix(strings.TrimPrefix(string(ProbeAttachScript), "exec /bin/sh -c '"), "'")
	if strings.ContainsAny(inner, "'!") {
		t.Errorf("the inner script holds a ' or !: %q", inner)
	}
}
