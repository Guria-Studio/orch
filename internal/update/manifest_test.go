package update

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
)

// What desktop/scripts/update-manifest.sh prints, byte for byte
// (TestParseManifestFromTheReleaseScript runs the script itself).
const signedManifest = `{"schema":1,"version":"v0.42.0","url":"https://github.com/Guria-Studio/orch/releases/tag/v0.42.0","archive":{"url":"https://github.com/Guria-Studio/orch/releases/download/v0.42.0/orch-desktop_v0.42.0_macos_universal.zip","size":75000000,"sha256":"0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"}}
`

const testSHA = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"

func TestParseManifest(t *testing.T) {
	m, err := ParseManifest([]byte(signedManifest))
	if err != nil {
		t.Fatal(err)
	}
	want := Archive{
		URL:    "https://github.com/Guria-Studio/orch/releases/download/v0.42.0/orch-desktop_v0.42.0_macos_universal.zip",
		Size:   75000000,
		SHA256: testSHA,
	}
	if m.Version != "v0.42.0" || m.URL != "https://github.com/Guria-Studio/orch/releases/tag/v0.42.0" || m.Archive == nil || *m.Archive != want {
		t.Errorf("manifest = %+v, archive %+v", m, m.Archive)
	}
}

// The two halves of the contract: what the release writes is what the app
// reads.
func TestParseManifestFromTheReleaseScript(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("the release script is sh")
	}
	script := filepath.Join("..", "..", "desktop", "scripts", "update-manifest.sh")
	zip := filepath.Join(t.TempDir(), "app.zip")
	content := []byte("not really an app")
	if err := os.WriteFile(zip, content, 0o600); err != nil {
		t.Fatal(err)
	}
	out, err := exec.Command("sh", script, "v0.42.0", zip).Output()
	if err != nil {
		t.Fatalf("the script failed: %v", err)
	}
	// Byte for byte, the form installed apps were written against.
	frozen := strings.NewReplacer(
		"75000000", fmt.Sprint(len(content)),
		testSHA, fmt.Sprintf("%x", sha256.Sum256(content)),
	).Replace(signedManifest)
	if string(out) != frozen {
		t.Errorf("the script prints\n%swant\n%s%s", out, frozen, frozenContract)
	}
	m, err := ParseManifest(out)
	if err != nil {
		t.Fatalf("%v\n%s", err, out)
	}
	want := Archive{
		URL:    "https://github.com/Guria-Studio/orch/releases/download/v0.42.0/orch-desktop_v0.42.0_macos_universal.zip",
		Size:   int64(len(content)),
		SHA256: fmt.Sprintf("%x", sha256.Sum256(content)),
	}
	if m.Version != "v0.42.0" || m.URL != "https://github.com/Guria-Studio/orch/releases/tag/v0.42.0" || m.Archive == nil || *m.Archive != want {
		t.Errorf("manifest = %+v, archive %+v", m, m.Archive)
	}
}

const frozenContract = `
The update manifest is a frozen contract: installed apps cannot be repaired
remotely, and they read desktop.json with these names, addresses and schema
for good. Do not change them. A breaking change ships under a new file name,
while desktop.json keeps being published for the apps that read it
(docs/RELEASING.md, "The update manifest is frozen").`

func TestManifestContractIsFrozen(t *testing.T) {
	if ManifestURL != "https://github.com/Guria-Studio/orch/releases/latest/download/desktop.json" || manifestSchema != 1 {
		t.Errorf("ManifestURL = %q, schema %d%s", ManifestURL, manifestSchema, frozenContract)
	}
	// What an installed app accepts, spelled out rather than built from the
	// code's own constants.
	m, err := ParseManifest([]byte(signedManifest))
	if err != nil || m.Archive == nil {
		t.Errorf("the published form is no longer read: %+v, %v%s", m, err, frozenContract)
	}
}

// A manifest without an archive is only announced.
func TestParseManifestWithoutArchive(t *testing.T) {
	m, err := ParseManifest([]byte(`{"schema":1,"version":"v0.42.0","url":"https://github.com/Guria-Studio/orch/releases/tag/v0.42.0"}`))
	if err != nil || m.Archive != nil || m.Version != "v0.42.0" {
		t.Errorf("manifest = %+v, %v", m, err)
	}
}

func TestParseManifestRefuses(t *testing.T) {
	// with is signedManifest with old replaced.
	with := func(old, new string) string {
		if !strings.Contains(signedManifest, old) {
			t.Fatalf("the manifest has no %q", old)
		}
		return strings.Replace(signedManifest, old, new, 1)
	}
	const page = `"url":"https://github.com/Guria-Studio/orch/releases/tag/v0.42.0"`
	const zip = `https://github.com/Guria-Studio/orch/releases/download/v0.42.0/orch-desktop_v0.42.0_macos_universal.zip`
	for name, body := range map[string]string{
		"not json":                `<html>`,
		"empty":                   ``,
		"null":                    `null`,
		"trailing data":           signedManifest + `{}`,
		"no schema":               with(`"schema":1,`, ``),
		"unknown schema":          with(`"schema":1`, `"schema":2`),
		"schema as text":          with(`"schema":1`, `"schema":"1"`),
		"no version":              with(`"version":"v0.42.0",`, ``),
		"suffixed version":        with(`"version":"v0.42.0"`, `"version":"v0.42.0-rc1"`),
		"padded version":          strings.ReplaceAll(signedManifest, "v0.42.0", "v0.042.0"),
		"signed number":           strings.ReplaceAll(signedManifest, "v0.42.0", "v0.+42.0"),
		"no page":                 with(page, `"url":""`),
		"page elsewhere":          with(page, `"url":"https://example.com/releases/tag/v0.42.0"`),
		"page of another version": with(page, `"url":"https://github.com/Guria-Studio/orch/releases/tag/v0.41.0"`),
	} {
		if m, err := ParseManifest([]byte(body)); err == nil {
			t.Errorf("%s: accepted as %+v", name, m)
		}
	}
}

// A newer release whose archive is not understood is still announced, with
// its page, and offers nothing to download: a later release may describe its
// download in a way this app does not know.
func TestParseManifestAnnouncesWithAnUnknownArchive(t *testing.T) {
	with := func(old, new string) string {
		if !strings.Contains(signedManifest, old) {
			t.Fatalf("the manifest has no %q", old)
		}
		return strings.Replace(signedManifest, old, new, 1)
	}
	const zip = `https://github.com/Guria-Studio/orch/releases/download/v0.42.0/orch-desktop_v0.42.0_macos_universal.zip`
	for name, body := range map[string]string{
		"archive elsewhere":        with(zip, strings.Replace(zip, "Guria-Studio", "someone", 1)),
		"archive over http":        with(zip, strings.Replace(zip, "https:", "http:", 1)),
		"archive of another tag":   with(zip, strings.Replace(zip, "download/v0.42.0/", "download/v0.41.0/", 1)),
		"archive through latest":   with(zip, strings.Replace(zip, "download/v0.42.0/", "latest/download/", 1)),
		"archive with a path walk": with(zip, strings.Replace(zip, "download/v0.42.0/", "download/v0.42.0/../v0.1.0/", 1)),
		"another architecture":     with(zip, strings.Replace(zip, "universal", "arm64", 1)),
		"another system":           with(zip, strings.Replace(zip, "macos", "linux", 1)),
		"a disk image":             with(zip, strings.Replace(zip, ".zip", ".dmg", 1)),
		"archive with a query":     with(zip, zip+"?x=1"),
		"archive as text":          with(`"archive":{`, `"archive":"x","other":{`),
		"empty archive":            with(`"archive":{`, `"archive":{},"other":{`),
		"no size":                  with(`"size":75000000,`, ``),
		"size zero":                with(`75000000`, `0`),
		"negative size":            with(`75000000`, `-1`),
		"size above 1 GiB":         with(`75000000`, `1073741825`),
		"fractional size":          with(`75000000`, `75000000.5`),
		"size as text":             with(`75000000`, `"75000000"`),
		"no sha256":                with(`,"sha256":"`+testSHA+`"`, ``),
		"short sha256":             with(testSHA, testSHA[1:]),
		"long sha256":              with(testSHA, testSHA+"0"),
		"sha256 not hex":           with(testSHA, "g"+testSHA[1:]),
	} {
		m, err := ParseManifest([]byte(body))
		if err != nil || m.Version != "v0.42.0" || m.URL != "https://github.com/Guria-Studio/orch/releases/tag/v0.42.0" {
			t.Errorf("%s: %+v, %v; want the version announced", name, m, err)
		}
		if m.Archive != nil {
			t.Errorf("%s: offers to download %+v", name, *m.Archive)
		}
	}
}

// A kept manifest is checked whole, archive included: nothing but what
// ParseManifest lets through is ever offered for download.
func TestManifestValidateRefusesABadArchive(t *testing.T) {
	m, err := ParseManifest([]byte(signedManifest))
	if err != nil {
		t.Fatal(err)
	}
	bad := *m.Archive
	bad.URL = "https://example.com/app.zip"
	m.Archive = &bad
	if m.Validate() == nil {
		t.Error("accepted an archive elsewhere")
	}
}

func manifestServer(t *testing.T, h http.HandlerFunc) (Client, string) {
	t.Helper()
	srv := httptest.NewTLSServer(h)
	t.Cleanup(srv.Close)
	return Client{HTTP: srv.Client()}, srv.URL
}

func TestClientManifestFollowsRedirects(t *testing.T) {
	c, url := manifestServer(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/latest" {
			http.Redirect(w, r, "/asset", http.StatusFound)
			return
		}
		_, _ = io.WriteString(w, signedManifest)
	})
	m, err := c.Manifest(context.Background(), url+"/latest")
	if err != nil || m.Version != "v0.42.0" {
		t.Errorf("manifest = %+v, %v", m, err)
	}
}

func TestClientManifestNotPublished(t *testing.T) {
	c, url := manifestServer(t, http.NotFound)
	if _, err := c.Manifest(context.Background(), url); !errors.Is(err, ErrNoManifest) {
		t.Errorf("error = %v, want ErrNoManifest", err)
	}
}

func TestClientManifestFails(t *testing.T) {
	other := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, signedManifest)
	}))
	t.Cleanup(other.Close)
	plain := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = io.WriteString(w, signedManifest)
	}))
	t.Cleanup(plain.Close)
	for name, h := range map[string]http.HandlerFunc{
		"server error": func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusBadGateway) },
		"refused":      func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusForbidden) },
		"too large": func(w http.ResponseWriter, _ *http.Request) {
			_, _ = io.WriteString(w, signedManifest+strings.Repeat(" ", 64<<10))
		},
		"invalid":             func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, `{"schema":2}`) },
		"redirect elsewhere":  func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, other.URL, http.StatusFound) },
		"redirect to http":    func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, plain.URL, http.StatusFound) },
		"redirects in circle": func(w http.ResponseWriter, r *http.Request) { http.Redirect(w, r, "/again", http.StatusFound) },
	} {
		c, url := manifestServer(t, h)
		m, err := c.Manifest(context.Background(), url)
		if err == nil || errors.Is(err, ErrNoManifest) {
			t.Errorf("%s: manifest = %+v, error = %v; want a failure", name, m, err)
		}
	}
	c, _ := manifestServer(t, http.NotFound)
	if _, err := c.Manifest(context.Background(), plain.URL); err == nil {
		t.Error("an http address was read")
	}
}

// GitHub serves release assets from githubusercontent.com.
func TestRedirectHosts(t *testing.T) {
	for host, want := range map[string]bool{
		"github.com":                           true,
		"objects.githubusercontent.com":        true,
		"release-assets.githubusercontent.com": true,
		"example.com":                          false,
		"githubusercontent.com.example.com":    false,
		"evilgithubusercontent.com":            false,
		"github.com.example.com":               false,
		"github.com:8443":                      false,
	} {
		if got := manifestHost(host, "github.com"); got != want {
			t.Errorf("manifestHost(%q) = %v, want %v", host, got, want)
		}
	}
}
