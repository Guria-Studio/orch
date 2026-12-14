package main

import (
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/workspace/sshx"
)

func digestOf(s string) string {
	h := sha256.Sum256([]byte(s))
	return hex.EncodeToString(h[:])
}

// writeBundle writes the four .gz files (their bytes are prefix+name) and a
// SHA256SUMS of those bytes into dir, and returns each name's digest.
func writeBundle(t *testing.T, dir, prefix string) map[string]string {
	t.Helper()
	digests := map[string]string{}
	var sums strings.Builder
	for _, p := range serverPlatforms {
		name := serverBinName(p.OS, p.Arch)
		body := prefix + name
		if err := os.WriteFile(filepath.Join(dir, name+".gz"), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
		digests[name] = digestOf(body)
		sums.WriteString(digests[name] + "  " + name + "\n")
	}
	if err := os.WriteFile(filepath.Join(dir, serverSumsName), []byte(sums.String()), 0o644); err != nil {
		t.Fatal(err)
	}
	return digests
}

func wantCode(t *testing.T, err error, code string) {
	t.Helper()
	if got, _ := codeOf(err); got != code {
		t.Fatalf("error = %v (code %q), want %s", err, got, code)
	}
}

func TestServerBinariesEveryPlatform(t *testing.T) {
	dir := t.TempDir()
	digests := writeBundle(t, dir, "binary of ")
	sb, err := openServerBinaries([]string{filepath.Join(dir, "nope"), dir}, "v1.2.3")
	if err != nil {
		t.Fatal(err)
	}
	keyRE := regexp.MustCompile(`^v1\.2\.3-[0-9a-f]{12}$`)
	seen := map[string]bool{}
	for _, p := range serverPlatforms {
		b, err := sb.For(p.OS, p.Arch)
		if err != nil {
			t.Fatalf("%s/%s: %v", p.OS, p.Arch, err)
		}
		name := serverBinName(p.OS, p.Arch)
		if want := "v1.2.3-" + digests[name][:12]; b.Key != want || !keyRE.MatchString(b.Key) {
			t.Errorf("%s key = %q, want %q", name, b.Key, want)
		}
		if err := sshx.ValidInstallKey(b.Key); err != nil {
			t.Error(err)
		}
		seen[b.Key] = true
		r, err := b.Open()
		if err != nil {
			t.Fatal(err)
		}
		got, _ := io.ReadAll(r)
		r.Close()
		if string(got) != "binary of "+name {
			t.Errorf("%s reader gave %q", name, got)
		}
	}
	if len(seen) != 4 {
		t.Errorf("four platforms gave %d distinct keys", len(seen))
	}
}

func TestServerBinariesMissing(t *testing.T) {
	dir := t.TempDir()
	writeBundle(t, dir, "x ")
	sb, err := openServerBinaries([]string{dir}, "v1")
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(dir, "orch_linux_arm64.gz")); err != nil {
		t.Fatal(err)
	}
	_, err = sb.For("linux", "arm64")
	wantCode(t, err, "remote.no_server_binary")
	if _, err := sb.For("linux", "amd64"); err != nil {
		t.Errorf("the other platform: %v", err)
	}
	_, err = sb.For("windows", "amd64")
	wantCode(t, err, "remote.no_server_binary")

	if err := os.Remove(filepath.Join(dir, serverSumsName)); err != nil {
		t.Fatal(err)
	}
	_, err = openServerBinaries([]string{dir, filepath.Join(dir, "x")}, "v1")
	wantCode(t, err, "remote.no_server_binary")
}

func TestServerBinariesRefuseBadSums(t *testing.T) {
	dir := t.TempDir()
	digests := writeBundle(t, dir, "x ")
	var lines []string
	for _, p := range serverPlatforms {
		n := serverBinName(p.OS, p.Arch)
		lines = append(lines, digests[n]+"  "+n+"\n")
	}
	good := strings.Join(lines, "")
	d := digests["orch_linux_amd64"]
	cases := map[string]string{
		"unknown name": good + d + "  orch_windows_amd64\n",
		"missing line": lines[0] + lines[1],
		"repeated":     good + d + "  orch_linux_amd64\n",
		"short digest": strings.Replace(good, d, d[:40], 1),
		"not hex":      strings.Replace(good, d, strings.Repeat("z", 64), 1),
		"no name":      d + "\n",
		"empty":        "",
	}
	for name, text := range cases {
		if err := os.WriteFile(filepath.Join(dir, serverSumsName), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
		_, err := openServerBinaries([]string{dir}, "v1")
		if code, _ := codeOf(err); code != "remote.checksum" {
			t.Errorf("%s: err = %v, want remote.checksum", name, err)
		}
	}
	// sha256sum's binary-mode '*' and CRLF are fine.
	crlf := strings.ReplaceAll(strings.ReplaceAll(good, "  ", " *"), "\n", "\r\n")
	if err := os.WriteFile(filepath.Join(dir, serverSumsName), []byte(crlf), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := openServerBinaries([]string{dir}, "v1"); err != nil {
		t.Errorf("binary-mode CRLF sums: %v", err)
	}
}

// A version "dev" is every unstamped build's version; the digest is what
// keeps two of them apart.
func TestInstallKeyDevIsDistinctPerBinary(t *testing.T) {
	a, b := t.TempDir(), t.TempDir()
	writeBundle(t, a, "build one ")
	writeBundle(t, b, "build two ")
	sa, err := openServerBinaries([]string{a}, "dev")
	if err != nil {
		t.Fatal(err)
	}
	sb, err := openServerBinaries([]string{b}, "dev")
	if err != nil {
		t.Fatal(err)
	}
	ka, err := sa.For("linux", "amd64")
	if err != nil {
		t.Fatal(err)
	}
	kb, err := sb.For("linux", "amd64")
	if err != nil {
		t.Fatal(err)
	}
	if ka.Key == kb.Key || !strings.HasPrefix(ka.Key, "dev-") || !strings.HasPrefix(kb.Key, "dev-") {
		t.Errorf("dev keys %q and %q must differ", ka.Key, kb.Key)
	}
}

func TestInstallKeyStaysValid(t *testing.T) {
	sum := strings.Repeat("ab", 32)
	for _, ver := range []string{"", "v0.30.0-12-gdeadbee", "feat/x y;$(id)", strings.Repeat("v", 200)} {
		k := installKey(ver, sum)
		if err := sshx.ValidInstallKey(k); err != nil || !strings.HasSuffix(k, "-"+sum[:12]) {
			t.Errorf("installKey(%q) = %q (%v)", ver, k, err)
		}
	}
}

func TestServerDirs(t *testing.T) {
	macos := filepath.Join("x", "orch.app", "Contents", "MacOS")
	got := serverDirs(macos)
	if len(got) != 2 || filepath.Clean(got[0]) != filepath.Join("x", "orch.app", "Contents", "Resources", "server") ||
		got[1] != filepath.Join(macos, "server") {
		t.Errorf("serverDirs = %v", got)
	}
}
