package main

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
	"sync"
	"testing"

	"github.com/Guria-Studio/orch/internal/appupdate"
	"github.com/Guria-Studio/orch/internal/update"
)

// appSite stands for GitHub's release downloads: it answers every host over
// TLS from this machine, so the manifests name the production addresses.
type appSite struct {
	mu     sync.Mutex
	bodies map[string][]byte // by path
	client *http.Client
	// hang stops a download after its first bytes, until it is cancelled.
	hang    bool
	started func()
}

func newAppSite(t *testing.T) *appSite {
	t.Helper()
	s := &appSite{bodies: map[string][]byte{}}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.mu.Lock()
		body, hang, started := s.bodies[r.URL.Path], s.hang, s.started
		s.mu.Unlock()
		if body == nil {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		if hang {
			_, _ = w.Write(body[:10])
			w.(http.Flusher).Flush()
			started()
			<-r.Context().Done()
			return
		}
		_, _ = w.Write(body)
	}))
	t.Cleanup(srv.Close)
	tr := srv.Client().Transport.(*http.Transport).Clone()
	tr.Proxy = nil
	tr.TLSClientConfig = &tls.Config{RootCAs: tr.TLSClientConfig.RootCAs, ServerName: "example.com", MinVersion: tls.VersionTLS12}
	tr.DialContext = func(ctx context.Context, network, _ string) (net.Conn, error) {
		return (&net.Dialer{}).DialContext(ctx, network, srv.Listener.Addr().String())
	}
	t.Cleanup(tr.CloseIdleConnections)
	s.client = &http.Client{Transport: tr}
	return s
}

// release publishes version's app, holding marker, and gives its manifest.
func (s *appSite) release(t *testing.T, version, marker string) update.Manifest {
	t.Helper()
	var buf bytes.Buffer
	w := zip.NewWriter(&buf)
	for name, body := range map[string]string{
		"orch.app/Contents/Info.plist": "<plist version=\"1.0\"><dict><key>CFBundleExecutable</key><string>orch</string></dict></plist>",
		"orch.app/Contents/MacOS/orch": marker,
	} {
		h := &zip.FileHeader{Name: name, Method: zip.Deflate}
		h.SetMode(fs.FileMode(0o755))
		f, err := w.CreateHeader(h)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = io.WriteString(f, body)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	path := "/Guria-Studio/orch/releases/download/" + version + "/orch-desktop_" + version + "_macos_universal.zip"
	sum := sha256.Sum256(buf.Bytes())
	s.mu.Lock()
	s.bodies[path] = buf.Bytes()
	s.mu.Unlock()
	return update.Manifest{
		Version: version,
		URL:     releasePage(version),
		Archive: &update.Archive{URL: "https://github.com" + path, Size: int64(buf.Len()), SHA256: hex.EncodeToString(sum[:])},
	}
}

// testStager stages over temporary folders; pkg/updater's folder is beside the
// test binary, which go test builds in a temporary one.
func testStager(t *testing.T, s *appSite) (*stager, string) {
	t.Helper()
	config := t.TempDir()
	u := &updateChecker{configDir: func() (string, error) { return config, nil }}
	st := &stager{
		store: u.store(), current: "v0.30.0", client: s.client,
		verify: func(context.Context, string, string, string) error { return nil },
		run: func(context.Context, string, ...string) ([]byte, error) {
			return nil, errors.New("no tool runs here")
		},
	}
	return st, filepath.Join(config, "orch", "updates")
}

// left lists what a download left on the way: beside the app and in updates.
func left(t *testing.T, updates string) []string {
	t.Helper()
	beside, err := besideApp()
	if err != nil {
		t.Fatal(err)
	}
	a, err := filepath.Glob(filepath.Join(beside, "wails-update-*"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := filepath.Glob(filepath.Join(updates, "partial-*"))
	if err != nil {
		t.Fatal(err)
	}
	return append(a, b...)
}

func staged(t *testing.T, st *stager, version, marker string) {
	t.Helper()
	got, app, ok := st.Ready()
	if !ok || got != version {
		t.Fatalf("Ready = %q %v, want %s", got, ok, version)
	}
	b, err := os.ReadFile(filepath.Join(app, "Contents", "MacOS", "orch")) // #nosec G304 -- the test's own
	if err != nil || string(b) != marker {
		t.Fatalf("the kept app holds %q, %v", b, err)
	}
}

func TestStageGoodArchive(t *testing.T) {
	s := newAppSite(t)
	st, updates := testStager(t, s)
	m := s.release(t, "v0.31.0", "one")
	var percent int
	if err := st.Fetch(context.Background(), m, func(p int) { percent = p }); err != nil {
		t.Fatal(err)
	}
	staged(t, st, "v0.31.0", "one")
	if _, app, _ := st.Ready(); app != filepath.Join(updates, "v0.31.0", "orch.app") {
		t.Errorf("kept at %s", app)
	}
	if got := left(t, updates); len(got) != 0 || percent != 100 {
		t.Errorf("left %v, progress %d", got, percent)
	}
	// The version already kept is not downloaded again.
	s.mu.Lock()
	clear(s.bodies)
	s.mu.Unlock()
	if err := st.Fetch(context.Background(), m, nil); err != nil {
		t.Errorf("fetched again: %v", err)
	}
}

func TestStageRefusesAndKeepsNothing(t *testing.T) {
	s := newAppSite(t)
	digest := s.release(t, "v0.31.0", "one")
	a := *digest.Archive
	a.SHA256 = hex.EncodeToString(make([]byte, 32))
	digest.Archive = &a
	longer := s.release(t, "v0.32.0", "one")
	short := *longer.Archive
	short.Size--
	longer.Archive = &short
	for name, m := range map[string]update.Manifest{"a wrong digest": digest, "a longer body": longer} {
		st, updates := testStager(t, s)
		err := st.Fetch(context.Background(), m, nil)
		if appupdate.Reason(err) != "checksum" {
			t.Errorf("%s: %v", name, err)
		}
		if _, _, ok := st.Ready(); ok || len(left(t, updates)) != 0 {
			t.Errorf("%s: left %v", name, left(t, updates))
		}
	}
	st, updates := testStager(t, s)
	st.verify = func(context.Context, string, string, string) error {
		return &verifyError{Check: "gatekeeper", Err: errors.New("rejected")}
	}
	err := st.Fetch(context.Background(), s.release(t, "v0.31.0", "one"), nil)
	if appupdate.Reason(err) != "gatekeeper" {
		t.Errorf("a refusal of the verifier: %v", err)
	}
	if _, _, ok := st.Ready(); ok || len(left(t, updates)) != 0 {
		t.Errorf("a refused app was kept: %v", left(t, updates))
	}
}

func TestStageCancelledLeavesNothing(t *testing.T) {
	s := newAppSite(t)
	st, updates := testStager(t, s)
	m := s.release(t, "v0.31.0", "one")
	ctx, cancel := context.WithCancelCause(context.Background())
	s.mu.Lock()
	s.hang, s.started = true, func() { cancel(appupdate.ErrCancelled) }
	s.mu.Unlock()
	if err := st.Fetch(ctx, m, nil); !errors.Is(err, appupdate.ErrCancelled) {
		t.Errorf("cancelled: %v", err)
	}
	if _, _, ok := st.Ready(); ok || len(left(t, updates)) != 0 || st.store.Read().Staging != "" {
		t.Errorf("left %v", left(t, updates))
	}
	// Cancelled while it is being verified.
	s.mu.Lock()
	s.hang = false
	s.mu.Unlock()
	ctx, cancel = context.WithCancelCause(context.Background())
	st.verify = func(context.Context, string, string, string) error {
		cancel(appupdate.ErrCancelled)
		return nil
	}
	if err := st.Fetch(ctx, m, nil); !errors.Is(err, appupdate.ErrCancelled) {
		t.Errorf("cancelled in the verifier: %v", err)
	}
	if _, _, ok := st.Ready(); ok || len(left(t, updates)) != 0 {
		t.Errorf("left %v", left(t, updates))
	}
}

func TestStageNewerReplacesOnlyOnceVerified(t *testing.T) {
	s := newAppSite(t)
	st, updates := testStager(t, s)
	if err := st.Fetch(context.Background(), s.release(t, "v0.31.0", "one"), nil); err != nil {
		t.Fatal(err)
	}
	newer := s.release(t, "v0.32.0", "two")
	verify := st.verify
	st.verify = func(context.Context, string, string, string) error {
		return &verifyError{Check: "team", Err: errors.New("another team")}
	}
	if err := st.Fetch(context.Background(), newer, nil); err == nil {
		t.Fatal("a failing second was kept")
	}
	staged(t, st, "v0.31.0", "one")
	st.verify = verify
	if err := st.Fetch(context.Background(), newer, nil); err != nil {
		t.Fatal(err)
	}
	staged(t, st, "v0.32.0", "two")
	if _, err := os.Stat(filepath.Join(updates, "v0.31.0")); !os.IsNotExist(err) {
		t.Error("the replaced version is still there")
	}
}

func TestStageNoRoomStartsNothing(t *testing.T) {
	s := newAppSite(t)
	st, updates := testStager(t, s)
	st.free = func(string) (uint64, error) { return 799 << 20, nil }
	m := s.release(t, "v0.31.0", "one")
	s.mu.Lock()
	clear(s.bodies) // a request would answer 404, a network failure
	s.mu.Unlock()
	if err := st.Fetch(context.Background(), m, nil); appupdate.Reason(err) != "disk" {
		t.Errorf("under 800 MB: %v", err)
	}
	if len(left(t, updates)) != 0 {
		t.Errorf("left %v", left(t, updates))
	}
}

// A second download while one runs gets nowhere and disturbs nothing.
func TestStageSecondDownloadIsBusy(t *testing.T) {
	s := newAppSite(t)
	st, _ := testStager(t, s)
	m := s.release(t, "v0.31.0", "one")
	var second error
	st.verify = func(ctx context.Context, _, _, _ string) error {
		other := *st
		second = other.Fetch(ctx, m, nil)
		return other.cleanStale()
	}
	if err := st.Fetch(context.Background(), m, nil); err != nil {
		t.Fatal(err)
	}
	if !errors.Is(second, appupdate.ErrBusy) {
		t.Errorf("the second download: %v", second)
	}
	staged(t, st, "v0.31.0", "one")
}

func TestStageCleanStale(t *testing.T) {
	s := newAppSite(t)
	st, _ := testStager(t, s)
	beside, err := besideApp()
	if err != nil {
		t.Fatal(err)
	}
	ours, theirs := filepath.Join(beside, "wails-update-ours"), filepath.Join(beside, "wails-update-x")
	for _, dir := range []string{ours, theirs} {
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.RemoveAll(dir) })
	}
	if err := st.store.Update(func(u *updateState) { u.Staging = ours }); err != nil {
		t.Fatal(err)
	}
	if err := st.cleanStale(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(ours); !os.IsNotExist(err) {
		t.Error("the recorded folder stays")
	}
	if _, err := os.Stat(theirs); err != nil {
		t.Errorf("another app's folder was removed: %v", err)
	}
}

func TestStageDevBuildTouchesNothing(t *testing.T) {
	s := newAppSite(t)
	st, updates := testStager(t, s)
	st.dev = true
	if err := st.Fetch(context.Background(), s.release(t, "v0.31.0", "one"), nil); err != nil {
		t.Fatal(err)
	}
	if err := st.cleanStale(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(updates); !os.IsNotExist(err) {
		t.Errorf("a dev build made %s", updates)
	}
}
