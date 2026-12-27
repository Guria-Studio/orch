// Tests for scripts/install.sh, the curl | sh installer.
//
// The script runs for real under sh, against a fake GitHub: a `curl` on PATH
// that serves release files from a directory instead of the network, and a
// `uname` that always says linux/amd64. PATH holds nothing else but links to
// the few tools the script uses, so whether `gh` is there is up to each case.
package scripts

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/hex"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

const (
	tag   = "v9.9.9"
	asset = "orch_" + tag + "_linux_amd64.tar.gz"
)

// fakeCurl maps the two URL shapes install.sh fetches onto $FAKE_GITHUB:
// the releases list, and a release's download. Anything else, or a missing
// file, fails the way `curl -f` does on a 404.
const fakeCurl = `#!/bin/sh
out=""
url=""
while [ $# -gt 0 ]; do
  case "$1" in
    -o) out="$2"; shift 2 ;;
    -*) shift ;;
    *)  url="$1"; shift ;;
  esac
done
case "$url" in
  https://api.github.com/repos/Guria-Studio/orch/releases)
    file="$FAKE_GITHUB/releases.json" ;;
  https://github.com/Guria-Studio/orch/releases/download/*)
    file="$FAKE_GITHUB/download/${url#https://github.com/Guria-Studio/orch/releases/download/}" ;;
  *) echo "fake curl: unexpected URL $url" >&2; exit 2 ;;
esac
[ -f "$file" ] || { echo "curl: (22) The requested URL returned error: 404" >&2; exit 22; }
if [ -n "$out" ]; then cp "$file" "$out"; else cat "$file"; fi
`

const fakeUname = `#!/bin/sh
case "$1" in
  -s) echo Linux ;;
  -m) echo x86_64 ;;
esac
`

// fakeGh records its arguments and exits with $FAKE_GH_EXIT.
const fakeGh = `#!/bin/sh
echo "$@" > "$FAKE_GITHUB/gh-args"
exit "${FAKE_GH_EXIT:-0}"
`

// The tools install.sh (and the fakes) call. Missing optional ones are
// skipped: the script needs only one of sha256sum and shasum, and gzip is
// what GNU tar runs for -z.
var tools = []string{
	"awk", "cat", "cp", "grep", "gzip", "head", "install", "mkdir",
	"mktemp", "rm", "sed", "sha256sum", "shasum", "tar",
}

type env struct {
	t       *testing.T
	github  string // $FAKE_GITHUB
	bin     string // fakes; first on PATH
	tools   string // links to the real tools
	install string // INSTALL_DIR
	extra   []string
}

func newEnv(t *testing.T, skip ...string) *env {
	t.Helper()
	if runtime.GOOS == "windows" {
		t.Skip("install.sh is POSIX sh")
	}
	root := t.TempDir()
	e := &env{
		t:       t,
		github:  filepath.Join(root, "github"),
		bin:     filepath.Join(root, "bin"),
		tools:   filepath.Join(root, "tools"),
		install: filepath.Join(root, "install"),
	}
	for _, d := range []string{e.github, e.bin, e.tools} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatal(err)
		}
	}
	e.script("curl", fakeCurl)
	e.script("uname", fakeUname)
	for _, name := range tools {
		if contains(skip, name) {
			continue
		}
		path, err := exec.LookPath(name)
		if err != nil {
			continue
		}
		if err := os.Symlink(path, filepath.Join(e.tools, name)); err != nil {
			t.Fatal(err)
		}
	}
	return e
}

func contains(list []string, s string) bool {
	for _, v := range list {
		if v == s {
			return true
		}
	}
	return false
}

func (e *env) script(name, body string) {
	e.t.Helper()
	if err := os.WriteFile(filepath.Join(e.bin, name), []byte(body), 0o755); err != nil {
		e.t.Fatal(err)
	}
}

func (e *env) write(rel string, data []byte) {
	e.t.Helper()
	p := filepath.Join(e.github, rel)
	if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
		e.t.Fatal(err)
	}
	if err := os.WriteFile(p, data, 0o644); err != nil {
		e.t.Fatal(err)
	}
}

// release publishes tag's archive and, unless checksums is nil, a
// checksums.txt with that content. It returns the archive's sha256.
func (e *env) release(archive []byte, checksums func(sum string) string) string {
	e.t.Helper()
	e.write(filepath.Join("download", tag, asset), archive)
	h := sha256.Sum256(archive)
	sum := hex.EncodeToString(h[:])
	if checksums != nil {
		e.write(filepath.Join("download", tag, "checksums.txt"), []byte(checksums(sum)))
	}
	return sum
}

func goreleaserChecksums(sum string) string {
	return "0000000000000000000000000000000000000000000000000000000000000000  orch_" + tag + "_darwin_arm64.tar.gz\n" +
		sum + "  " + asset + "\n"
}

// archive is a release tarball whose orch prints its version.
func archive(t *testing.T) []byte {
	t.Helper()
	var buf bytes.Buffer
	gz := gzip.NewWriter(&buf)
	tw := tar.NewWriter(gz)
	body := []byte("#!/bin/sh\necho \"orch " + tag + "\"\n")
	if err := tw.WriteHeader(&tar.Header{Name: "orch", Mode: 0o755, Size: int64(len(body)), Typeflag: tar.TypeReg}); err != nil {
		t.Fatal(err)
	}
	if _, err := tw.Write(body); err != nil {
		t.Fatal(err)
	}
	if err := tw.Close(); err != nil {
		t.Fatal(err)
	}
	if err := gz.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// run executes install.sh with args under sh and returns its combined output
// and whether it exited zero.
func (e *env) run(args ...string) (string, bool) {
	e.t.Helper()
	sh, err := exec.LookPath("sh")
	if err != nil {
		e.t.Skip("no sh")
	}
	cmd := exec.Command(sh, append([]string{"install.sh"}, args...)...)
	cmd.Env = append([]string{
		"PATH=" + e.bin + string(os.PathListSeparator) + e.tools,
		"HOME=" + e.t.TempDir(),
		"INSTALL_DIR=" + e.install,
		"FAKE_GITHUB=" + e.github,
		"TMPDIR=" + e.t.TempDir(),
	}, e.extra...)
	out, err := cmd.CombinedOutput()
	if err != nil {
		if _, ok := err.(*exec.ExitError); !ok {
			e.t.Fatalf("running install.sh: %v", err)
		}
		return string(out), false
	}
	return string(out), true
}

func (e *env) installed() bool {
	_, err := os.Stat(filepath.Join(e.install, "orch"))
	return err == nil
}

func TestInstallVerifiesAndInstalls(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.release(archive(t), goreleaserChecksums)
	out, ok := e.run(tag)
	if !ok {
		t.Fatalf("install failed:\n%s", out)
	}
	if !e.installed() || !strings.Contains(out, "Installed: orch "+tag) {
		t.Fatalf("orch not installed or not run:\n%s", out)
	}
}

func TestInstallLatestPicksTheNewestGoRelease(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.release(archive(t), goreleaserChecksums)
	e.write("releases.json", []byte(`[{"assets":[{"browser_download_url":"https://github.com/Guria-Studio/orch/releases/download/`+tag+`/`+asset+`"}]}]`))
	out, ok := e.run()
	if !ok || !e.installed() {
		t.Fatalf("install of latest failed:\n%s", out)
	}
}

// "latest" asks GitHub's API, and not getting an answer is not the same as
// there being no release: the first is often the hourly limit, and naming a
// version gets past it.
func TestInstallLatestSaysWhyItCouldNotPickARelease(t *testing.T) {
	t.Parallel()
	t.Run("the API request fails", func(t *testing.T) {
		t.Parallel()
		e := newEnv(t) // no releases.json: the fake curl fails like a 403
		out, ok := e.run()
		for _, want := range []string{"could not ask GitHub", "60 requests an hour", "sh -s -- vX.Y.Z"} {
			if !strings.Contains(out, want) {
				t.Errorf("output does not say %q:\n%s", want, out)
			}
		}
		if ok || e.installed() || strings.Contains(out, "no release has") {
			t.Errorf("want only the failure to ask, got ok=%v:\n%s", ok, out)
		}
	})
	t.Run("GitHub answers with no asset for this platform", func(t *testing.T) {
		t.Parallel()
		e := newEnv(t)
		e.write("releases.json", []byte(`[{"assets":[]}]`))
		out, ok := e.run()
		if ok || !strings.Contains(out, "no release has an orch binary for linux/amd64") || strings.Contains(out, "could not ask") {
			t.Errorf("want the no-release message, got ok=%v:\n%s", ok, out)
		}
	})
}

// The three ways a download can go unverified each stop the install before
// anything reaches INSTALL_DIR.
func TestInstallRefusesAnUnverifiedArchive(t *testing.T) {
	t.Parallel()
	cases := []struct {
		name      string
		checksums func(sum string) string
		want      string
	}{
		{"no checksums.txt", nil, "could not download checksums.txt"},
		{"archive not listed", func(string) string {
			return "0000000000000000000000000000000000000000000000000000000000000000  orch_" + tag + "_darwin_arm64.tar.gz\n"
		}, "is not listed in " + tag + "'s checksums.txt"},
		{"hash mismatch", func(string) string {
			return "1111111111111111111111111111111111111111111111111111111111111111  " + asset + "\n"
		}, "checksum mismatch for " + asset},
		// The archive's name must match exactly, not as a suffix.
		{"only a longer name listed", func(sum string) string {
			return sum + "  x" + asset + "\n"
		}, "is not listed"},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			t.Parallel()
			e := newEnv(t)
			e.release(archive(t), c.checksums)
			out, ok := e.run(tag)
			if ok {
				t.Fatalf("install succeeded, want a failure:\n%s", out)
			}
			if !strings.Contains(out, c.want) {
				t.Errorf("output does not say %q:\n%s", c.want, out)
			}
			if e.installed() {
				t.Error("an unverified orch was installed")
			}
		})
	}
}

func TestInstallAcceptsABinaryModeChecksumLine(t *testing.T) {
	t.Parallel()
	e := newEnv(t)
	e.release(archive(t), func(sum string) string { return sum + " *" + asset + "\n" })
	if out, ok := e.run(tag); !ok || !e.installed() {
		t.Fatalf("install failed:\n%s", out)
	}
}

// macOS before sha256sum shipped has only shasum.
func TestInstallFallsBackToShasum(t *testing.T) {
	t.Parallel()
	if _, err := exec.LookPath("shasum"); err != nil {
		t.Skip("no shasum here")
	}
	e := newEnv(t, "sha256sum")
	e.release(archive(t), goreleaserChecksums)
	if out, ok := e.run(tag); !ok || !e.installed() {
		t.Fatalf("install with shasum only failed:\n%s", out)
	}
}

func TestInstallAttestationIsOptIn(t *testing.T) {
	t.Parallel()
	t.Run("without gh it fails up front", func(t *testing.T) {
		t.Parallel()
		e := newEnv(t)
		e.release(archive(t), goreleaserChecksums)
		e.extra = []string{"ORCH_VERIFY_ATTESTATION=1"}
		out, ok := e.run(tag)
		if ok || !strings.Contains(out, "needs the GitHub CLI") || e.installed() {
			t.Fatalf("want a failure naming gh, got ok=%v:\n%s", ok, out)
		}
	})
	t.Run("a failed verification stops the install", func(t *testing.T) {
		t.Parallel()
		e := newEnv(t)
		e.script("gh", fakeGh)
		e.release(archive(t), goreleaserChecksums)
		e.extra = []string{"ORCH_VERIFY_ATTESTATION=1", "FAKE_GH_EXIT=1"}
		out, ok := e.run(tag)
		if ok || !strings.Contains(out, "build provenance verification failed") || e.installed() {
			t.Fatalf("want a provenance failure, got ok=%v:\n%s", ok, out)
		}
	})
	t.Run("a passing verification installs", func(t *testing.T) {
		t.Parallel()
		e := newEnv(t)
		e.script("gh", fakeGh)
		e.release(archive(t), goreleaserChecksums)
		e.extra = []string{"ORCH_VERIFY_ATTESTATION=1"}
		out, ok := e.run(tag)
		if !ok || !e.installed() {
			t.Fatalf("install failed:\n%s", out)
		}
		args, err := os.ReadFile(filepath.Join(e.github, "gh-args"))
		if err != nil {
			t.Fatal(err)
		}
		got := strings.TrimSpace(string(args))
		if !strings.HasPrefix(got, "attestation verify ") || !strings.HasSuffix(got, asset+" --repo Guria-Studio/orch") {
			t.Errorf("gh called as %q", got)
		}
	})
	t.Run("off by default, gh is not called", func(t *testing.T) {
		t.Parallel()
		e := newEnv(t)
		e.script("gh", fakeGh)
		e.release(archive(t), goreleaserChecksums)
		if out, ok := e.run(tag); !ok {
			t.Fatalf("install failed:\n%s", out)
		}
		if _, err := os.Stat(filepath.Join(e.github, "gh-args")); err == nil {
			t.Error("gh ran without ORCH_VERIFY_ATTESTATION=1")
		}
	})
}
