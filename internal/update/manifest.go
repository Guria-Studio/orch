package update

import (
	"context"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"
)

// The desktop app learns of a newer version from a manifest, desktop.json, an
// asset of each version's own release (docs/arch/008-desktop-auto-update.md).
// Nobody signs it, so it is read strictly: an unknown schema, version or
// release page refuses the whole of it, and an archive that is not exactly the
// expected one is never downloaded.
//
// What is read here is a frozen contract: installed apps cannot be repaired
// remotely. A breaking change ships under a new file name, while desktop.json
// keeps being published (docs/RELEASING.md).

// ManifestURL is the newest release's manifest. The addresses inside a
// manifest are always its own version's, never the newest.
const ManifestURL = "https://github.com/" + Repo + "/releases/latest/download/desktop.json"

const (
	manifestSchema = 1
	// maxManifest bounds what is read of a manifest.
	maxManifest = 64 << 10
	// maxAppArchive is the largest app a manifest may name.
	maxAppArchive = 1 << 30
	// manifestTimeout bounds the request, redirects included.
	manifestTimeout = 15 * time.Second
	maxRedirects    = 5
)

// ErrNoManifest is a release that carries no manifest (HTTP 404): its app is
// not published yet, or never will be.
var ErrNoManifest = errors.New("the newest release has no desktop.json")

// StatusError is an answer to the manifest's request that is not one.
type StatusError struct{ Code int }

func (e *StatusError) Error() string {
	return fmt.Sprintf("asking GitHub for the update manifest: HTTP %d", e.Code)
}

// Manifest is what a release says about its desktop app.
type Manifest struct {
	// Version is the release tag, vN.N.N, and URL its page.
	Version string `json:"version"`
	URL     string `json:"url"`
	// Archive is the app to download; nil when the release only announces
	// itself: the manifest names none, or one this app does not understand.
	Archive *Archive `json:"archive,omitempty"`
}

// Archive is the zipped app of one release.
type Archive struct {
	URL    string `json:"url"`
	Size   int64  `json:"size"`
	SHA256 string `json:"sha256"`
}

// ParseManifest reads a desktop.json. A release whose archive is not
// understood is still returned, without it: the app can say there is a newer
// version. It does not compare the version with the running one: that is the
// caller's (Less).
func ParseManifest(b []byte) (Manifest, error) {
	var raw struct {
		Schema  int             `json:"schema"`
		Version string          `json:"version"`
		URL     string          `json:"url"`
		Archive json.RawMessage `json:"archive"`
	}
	if err := json.Unmarshal(b, &raw); err != nil {
		return Manifest{}, fmt.Errorf("reading the update manifest: %w", err)
	}
	if raw.Schema != manifestSchema {
		return Manifest{}, fmt.Errorf("update manifest: unknown schema %d", raw.Schema)
	}
	m := Manifest{Version: raw.Version, URL: raw.URL}
	if err := m.Validate(); err != nil {
		return Manifest{}, err
	}
	var a Archive
	if json.Unmarshal(raw.Archive, &a) == nil {
		m.Archive = &a
		if m.Validate() != nil {
			m.Archive = nil
		}
	}
	return m, nil
}

// Validate refuses a manifest whose version is not a release tag, or whose
// addresses are not exactly this repository's for that tag: the release page
// and the universal macOS zip.
func (m Manifest) Validate() error {
	v, ok := parseVersion(m.Version)
	// parseVersion takes "v01.+2.3": only the one spelling names a release.
	if !ok || m.Version != fmt.Sprintf("v%d.%d.%d", v[0], v[1], v[2]) {
		return fmt.Errorf("update manifest: %q is not a release version", m.Version)
	}
	releases := "https://github.com/" + Repo + "/releases/"
	if m.URL != releases+"tag/"+m.Version {
		return fmt.Errorf("update manifest: %q is not the release page of %s", m.URL, m.Version)
	}
	a := m.Archive
	if a == nil {
		return nil
	}
	if a.URL != releases+"download/"+m.Version+"/orch-desktop_"+m.Version+"_macos_universal.zip" {
		return fmt.Errorf("update manifest: %q is not the universal macOS app of %s", a.URL, m.Version)
	}
	if a.Size <= 0 || a.Size > maxAppArchive {
		return fmt.Errorf("update manifest: an app of %d bytes", a.Size)
	}
	if digest, err := hex.DecodeString(a.SHA256); err != nil || len(digest) != 32 {
		return fmt.Errorf("update manifest: %q is not a sha256", a.SHA256)
	}
	return nil
}

// manifestHost reports whether the manifest's request may be redirected to
// host: the one first asked, github.com, or GitHub's file servers.
func manifestHost(host, asked string) bool {
	return host == asked || host == "github.com" || strings.HasSuffix(host, ".githubusercontent.com")
}

// Manifest reads the manifest at address, which has to be https, as has every
// redirect from it. A 404 is ErrNoManifest.
func (c Client) Manifest(ctx context.Context, address string) (Manifest, error) {
	httpc := http.Client{}
	if c.HTTP != nil {
		httpc = *c.HTTP // a copy: the redirect rule is not the caller's
	}
	if httpc.Timeout == 0 {
		httpc.Timeout = manifestTimeout
	}
	httpc.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if len(via) >= maxRedirects {
			return errors.New("too many redirects")
		}
		if req.URL.Scheme != "https" || !manifestHost(req.URL.Host, via[0].URL.Host) {
			return fmt.Errorf("refusing a redirect to %s://%s", req.URL.Scheme, req.URL.Host)
		}
		return nil
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, address, nil)
	if err != nil {
		return Manifest{}, fmt.Errorf("building the manifest request: %w", err)
	}
	if req.URL.Scheme != "https" {
		return Manifest{}, fmt.Errorf("the update manifest is read over https only, not %q", req.URL.Scheme)
	}
	resp, err := httpc.Do(req)
	if err != nil {
		return Manifest{}, fmt.Errorf("asking GitHub for the update manifest: %w", err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode == http.StatusNotFound {
		return Manifest{}, ErrNoManifest
	}
	if resp.StatusCode != http.StatusOK {
		return Manifest{}, &StatusError{resp.StatusCode}
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxManifest+1))
	if err != nil {
		return Manifest{}, fmt.Errorf("reading the update manifest: %w", err)
	}
	if len(body) > maxManifest {
		return Manifest{}, fmt.Errorf("the update manifest is over %d bytes", maxManifest)
	}
	return ParseManifest(body)
}
