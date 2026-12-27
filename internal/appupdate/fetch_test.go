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
		if !e.mode.IsDir() {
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

func TestInspect(t *testing.T) {
	plist := entry{"orch.app/Contents/Info.plist", 0o644}
	dir := entry{"orch.app/", fs.ModeDir | 0o755}
	if err := Inspect(zipOf(t, dir, plist, entry{"orch.app/Contents/MacOS/orch", 0o755}), 20); err != nil {
		t.Fatalf("a plain app: %v", err)
	}
	for name, extra := range map[string]entry{
		"leaves by ..":      {"orch.app/../../x", 0o644},
		"absolute":          {"/etc/x", 0o644},
		"a backslash":       {`orch.app\..\x`, 0o644},
		"beside the app":    {"x", 0o644},
		"a second top":      {"__MACOSX/x", 0o644},
		"a link":            {"orch.app/l", fs.ModeSymlink | 0o755},
		"a pipe":            {"orch.app/p", fs.ModeNamedPipe | 0o644},
		"a name twice":      {"orch.app/contents/info.PLIST", 0o644},
		"a closed folder":   {"orch.app/d/", fs.ModeDir | 0o500},
		"an unreadable one": {"orch.app/f", 0o200},
		"over the limit":    {"orch.app/big", 0o644},
	} {
		limit := int64(100)
		if name == "over the limit" {
			limit = 15
		}
		if err := Inspect(zipOf(t, plist, extra), limit); Reason(err) != ReasonChecksum {
			t.Errorf("%s: %v", name, err)
		}
	}
	if err := Inspect(zipOf(t, entry{"orch.app/x", 0o644}), 100); err == nil {
		t.Error("an archive with no app passed")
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
