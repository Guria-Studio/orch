package appupdate

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"crypto/tls"
	"encoding/hex"
	"errors"
	"io"
	"io/fs"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/update"
)

// localClient serves h as github.com and every other host, over TLS: the
// production addresses, and no connection ever leaves the machine.
func localClient(t *testing.T, h http.HandlerFunc) *http.Client {
	t.Helper()
	srv := httptest.NewTLSServer(h)
	t.Cleanup(srv.Close)
	tr := srv.Client().Transport.(*http.Transport).Clone()
	tr.Proxy = nil
	tr.TLSClientConfig = &tls.Config{RootCAs: tr.TLSClientConfig.RootCAs, ServerName: "example.com", MinVersion: tls.VersionTLS12}
	tr.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, srv.Listener.Addr().String())
	}
	t.Cleanup(tr.CloseIdleConnections)
	return &http.Client{Transport: tr}
}

func archiveOf(body []byte) update.Archive {
	sum := sha256.Sum256(body)
	return update.Archive{
		URL:  downloads + "v0.31.0/orch-desktop_v0.31.0_macos_universal.zip",
		Size: int64(len(body)), SHA256: hex.EncodeToString(sum[:]),
	}
}

func TestDownload(t *testing.T) {
	body := bytes.Repeat([]byte("orch"), 100_000)
	serve := func(b []byte) http.HandlerFunc {
		return func(w http.ResponseWriter, r *http.Request) {
			if r.Host == "github.com" {
				http.Redirect(w, r, "https://objects.githubusercontent.com/x", http.StatusFound)
				return
			}
			w.(http.Flusher).Flush() // no Content-Length: the count must hold by itself
			_, _ = w.Write(b)
		}
	}
	other := append([]byte(nil), body...)
	other[0] = 'x'
	for name, c := range map[string]struct {
		h      http.HandlerFunc
		reason string
	}{
		"good":        {serve(body), ""},
		"wrong bytes": {serve(other), ReasonChecksum},
		"longer":      {serve(append(body, 'x')), ReasonChecksum},
		"cut short":   {serve(body[:100]), ReasonNetwork},
		"not there": {func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(http.StatusNotFound)
		}, ReasonNetwork},
		"elsewhere": {func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "https://example.org/x", http.StatusFound)
		}, ReasonNetwork},
		"plain http": {func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "http://objects.githubusercontent.com/x", http.StatusFound)
		}, ReasonNetwork},
	} {
		dst := filepath.Join(t.TempDir(), "orch.zip")
		var last int64
		err := Download(context.Background(), localClient(t, c.h), archiveOf(body), dst, func(n, _ int64) { last = n })
		if got := Reason(err); got != c.reason || (err != nil) != (c.reason != "") {
			t.Errorf("%s: %v, want reason %q", name, err, c.reason)
		}
		if info, statErr := os.Stat(dst); statErr == nil && info.Size() > int64(len(body)) {
			t.Errorf("%s: wrote %d bytes, over the manifest's", name, info.Size())
		}
		if err == nil && last != int64(len(body)) {
			t.Errorf("%s: progress ended at %d", name, last)
		}
	}
	a := archiveOf(body)
	a.URL = "https://example.org/app.zip"
	err := Download(context.Background(), localClient(t, serve(body)), a, filepath.Join(t.TempDir(), "z"), func(int64, int64) {})
	if Reason(err) != ReasonChecksum {
		t.Errorf("an address outside the project: %v", err)
	}
}

func TestDownloadCancelAndStall(t *testing.T) {
	body := bytes.Repeat([]byte("orch"), 100_000)
	hang := func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(body[:100])
		w.(http.Flusher).Flush()
		<-r.Context().Done()
	}
	ctx, cancel := context.WithCancelCause(context.Background())
	err := Download(ctx, localClient(t, hang), archiveOf(body), filepath.Join(t.TempDir(), "z"), func(int64, int64) { cancel(ErrCancelled) })
	if !errors.Is(err, ErrCancelled) || Reason(err) != ReasonCancelled {
		t.Errorf("cancelled: %v", err)
	}
	ctx2, stop := context.WithCancel(context.Background())
	err = Download(ctx2, localClient(t, hang), archiveOf(body), filepath.Join(t.TempDir(), "z"), func(int64, int64) { stop() })
	if !errors.Is(err, context.Canceled) || Reason(err) != "" {
		t.Errorf("the app closing is no failure of the build: %v", err)
	}
	defer func(d time.Duration) { stall = d }(stall)
	stall = 200 * time.Millisecond
	err = Download(context.Background(), localClient(t, hang), archiveOf(body), filepath.Join(t.TempDir(), "z"), func(int64, int64) {})
	if Reason(err) != ReasonNetwork {
		t.Errorf("a stalled download: %v", err)
	}
}

type entry struct {
	name string
	mode fs.FileMode
	body string
}

// plistNaming is an Info.plist whose program is exe.
func plistNaming(exe string) entry {
	return entry{name: "orch.app/Contents/Info.plist", mode: 0o644, body: `<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0"><dict>
	<key>NSAppTransportSecurity</key><dict><key>CFBundleExecutable</key><string>other</string></dict>
	<key>CFBundleExecutable</key>
	<string>` + exe + `</string>
</dict></plist>`}
}

func zipOf(t *testing.T, entries ...entry) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "a.zip")
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for _, e := range entries {
		h := &zip.FileHeader{Name: e.name}
		h.SetMode(e.mode)
		f, err := w.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		switch {
		case e.mode.IsDir():
		case e.body != "":
			_, _ = io.WriteString(f, e.body)
		default:
			_, _ = io.WriteString(f, "0123456789")
		}
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, buf.Bytes(), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// The signature does not cover an AppleDouble file, so the app would fail its
// own check after unpacking: such an archive is refused at once.
func TestInspectRefusesAppleDoubleFiles(t *testing.T) {
	for _, name := range []string{"orch.app/Contents/._Info.plist", "orch.app/._Contents", "orch.app/__MACOSX/x"} {
		archive := zipOf(t, plistNaming("orch"), entry{name: "orch.app/Contents/MacOS/orch", mode: 0o755}, entry{name: name, mode: 0o644})
		if err := Inspect(archive, 10_000); Reason(err) != ReasonChecksum {
			t.Errorf("%s: Inspect = %v, want it refused", name, err)
		}
	}
}

// Every refusal here is one installed apps make: a release they would refuse
// reaches none of them. Inspect may not loosen without a plan for installed
// versions (docs/RELEASING.md).
func TestInspect(t *testing.T) {
	plist := plistNaming("orch")
	program := entry{name: "orch.app/Contents/MacOS/orch", mode: 0o755}
	dir := entry{name: "orch.app/", mode: fs.ModeDir | 0o755}
	const room = 10_000
	if err := Inspect(zipOf(t, dir, plist, program), room); err != nil {
		t.Fatalf("a plain app: %v", err)
	}
	for name, extra := range map[string]entry{
		"leaves by ..":      {name: "orch.app/../../x", mode: 0o644},
		"absolute":          {name: "/etc/x", mode: 0o644},
		"a backslash":       {name: `orch.app\..\x`, mode: 0o644},
		"beside the app":    {name: "x", mode: 0o644},
		"a second top":      {name: "__MACOSX/x", mode: 0o644},
		"a link":            {name: "orch.app/l", mode: fs.ModeSymlink | 0o755},
		"a pipe":            {name: "orch.app/p", mode: fs.ModeNamedPipe | 0o644},
		"a name twice":      {name: "orch.app/contents/info.PLIST", mode: 0o644},
		"a closed folder":   {name: "orch.app/d/", mode: fs.ModeDir | 0o500},
		"an unreadable one": {name: "orch.app/f", mode: 0o200},
		"group-writable":    {name: "orch.app/g", mode: 0o664},
		"world-writable":    {name: "orch.app/w", mode: 0o646},
		"an open folder":    {name: "orch.app/o/", mode: fs.ModeDir | 0o777},
		"over the limit":    {name: "orch.app/big", mode: 0o644, body: strings.Repeat("x", room)},
	} {
		if err := Inspect(zipOf(t, plist, program, extra), room); Reason(err) != ReasonChecksum {
			t.Errorf("%s: %v", name, err)
		}
	}
	for name, entries := range map[string][]entry{
		"no app":                    {{name: "orch.app/x", mode: 0o644}},
		"no program":                {plist},
		"a program that cannot run": {plist, {name: program.name, mode: 0o644}},
		"only others may run it":    {plist, {name: program.name, mode: 0o455}},
		"no modes":                  {plist, {name: program.name}},
		"names another":             {plistNaming("gone"), program},
		"names a path":              {plistNaming("../MacOS/orch"), program},
		"a plist that names none":   {{name: plist.name, mode: 0o644, body: "<plist><dict></dict></plist>"}, program},
		"a plist that is not XML":   {{name: plist.name, mode: 0o644, body: "bplist00"}, program},
	} {
		if err := Inspect(zipOf(t, entries...), room); Reason(err) != ReasonChecksum {
			t.Errorf("%s: %v", name, err)
		}
	}
}

func TestSpaceAsked(t *testing.T) {
	const mib = int64(1) << 20
	if got := NeedBytes(10 * mib); got != 800*mib {
		t.Errorf("a small app needs %d", got)
	}
	if got := NeedBytes(100 * mib); got != 900*mib {
		t.Errorf("a large app needs %d", got)
	}
	// Two copies of the archive and the unpacked app fit in what was asked.
	for _, size := range []int64{mib, 75 * mib, 300 * mib} {
		if 2*size+Unpacked(size) > NeedBytes(size) {
			t.Errorf("size %d may take more than was asked free", size)
		}
	}
}

// roundTrip is a client's transport as a func.
type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// A redirect off GitHub, or off TLS, is never asked, even when what waits
// there would be the very bytes of the manifest.
func TestDownloadRefusesARedirect(t *testing.T) {
	body := []byte("orch")
	for _, to := range []string{"https://example.org/x", "http://objects.githubusercontent.com/x", "https://githubusercontent.com.example.org/x"} {
		var asked []string
		client := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
			asked = append(asked, r.URL.String())
			resp := &http.Response{StatusCode: http.StatusOK, Header: http.Header{}, Request: r, Body: io.NopCloser(bytes.NewReader(body))}
			if len(asked) == 1 {
				resp.StatusCode = http.StatusFound
				resp.Header.Set("Location", to)
			}
			return resp, nil
		})}
		err := Download(context.Background(), client, archiveOf(body), filepath.Join(t.TempDir(), "z"), func(int64, int64) {})
		if Reason(err) != ReasonNetwork || len(asked) != 1 {
			t.Errorf("to %s: %v, asked %q", to, err, asked)
		}
	}
}
