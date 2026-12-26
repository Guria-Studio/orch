package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/Guria-Studio/orch/internal/cli"
	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/daemon"
)

// orchPipe is one in-process daemon serving the real operator portfolio
// (cli.PortfolioHandler) on a temp HOME, reached over net.Pipe: every stream
// it hands out is kept, so the test cuts the link itself. No port is opened.
type orchPipe struct {
	d      *daemon.Daemon
	home   string
	ctx    context.Context
	wg     sync.WaitGroup
	dialed chan io.ReadWriteCloser
}

func newOrchPipe(t *testing.T) *orchPipe {
	t.Helper()
	home := t.TempDir()
	d, err := daemon.New(daemon.Options{Home: home, Version: "v0.0.0-test", Portfolio: cli.PortfolioHandler, Logf: t.Logf})
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	p := &orchPipe{d: d, home: home, ctx: ctx, dialed: make(chan io.ReadWriteCloser, 16)}
	t.Cleanup(func() {
		cancel()
		p.wg.Wait()
		if err := d.Close(); err != nil {
			t.Errorf("daemon Close: %v", err)
		}
	})
	return p
}

func (p *orchPipe) Dial(ctx context.Context, _ string) (io.ReadWriteCloser, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	client, server := net.Pipe()
	p.wg.Add(1)
	go func() {
		defer p.wg.Done()
		_ = p.d.ServeConn(p.ctx, server) // a cut link ends it with an error: expected
	}()
	p.dialed <- client
	return client, nil
}

// cut closes the oldest stream not cut yet, as a dropped network does.
func (p *orchPipe) cut(t *testing.T) {
	t.Helper()
	select {
	case rwc := <-p.dialed:
		if err := rwc.Close(); err != nil {
			t.Fatal(err)
		}
	default:
		t.Fatal("no connection to cut")
	}
}

// wireLog keeps every answer orch.http carried.
type wireLog struct {
	mu   sync.Mutex
	seen []workspace.HTTPResponse
}

func (l *wireLog) record(_ string, resp workspace.HTTPResponse) {
	l.mu.Lock()
	l.seen = append(l.seen, resp)
	l.mu.Unlock()
}

func (l *wireLog) last(t *testing.T) workspace.HTTPResponse {
	t.Helper()
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.seen) == 0 {
		t.Fatal("orch.http carried nothing")
	}
	return l.seen[len(l.seen)-1]
}

func (l *wireLog) count() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.seen)
}

// bridgeEnv is a connected server whose daemon serves a copy of
// testdata/parity-project (synced with folders.sync), and the window's
// asset handler with the bridge mounted. The link never reconnects by
// itself (manual clock): a cut stays cut.
type bridgeEnv struct {
	s      *Servers
	ev     *serverEvents
	pipe   *orchPipe
	b      *bridge
	wire   *wireLog
	h      http.Handler
	sid    string
	projID string
}

func newBridgeEnv(t *testing.T) *bridgeEnv {
	t.Helper()
	p, _ := serversEnv(t)
	pipe := newOrchPipe(t)
	dir := filepath.Join(pipe.home, "parity-project")
	src, err := filepath.Abs(filepath.Join("..", "testdata", "parity-project"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.CopyFS(dir, os.DirFS(src)); err != nil {
		t.Fatal(err)
	}
	s, ev := startServers(t, p, pipe, serversOptions{clock: manualClock{}})
	info, err := s.Add("devbox", "Dev")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Connect(info.ID); err != nil {
		t.Fatal(err)
	}
	ev.until(t, info.ID, "connected", stateIs("connected"))
	if _, err := s.AddFolder(info.ID, dir); err != nil {
		t.Fatalf("AddFolder: %v", err)
	}
	b := newBridge(s)
	wl := &wireLog{}
	b.wire = wl.record
	env := &bridgeEnv{s: s, ev: ev, pipe: pipe, b: b, wire: wl, sid: info.ID,
		h: assets(http.NotFoundHandler(), http.NotFoundHandler(), b)}

	rec := env.do(http.MethodGet, "/api/portfolio", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /r/%s/api/portfolio = %d %s", env.sid, rec.Code, rec.Body)
	}
	var pf struct {
		Projects []struct {
			ID string `json:"project_id"`
		} `json:"projects"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &pf); err != nil {
		t.Fatalf("portfolio body: %v: %s", err, rec.Body)
	}
	if len(pf.Projects) != 1 || pf.Projects[0].ID == "" {
		t.Fatalf("portfolio = %s, want the parity project", rec.Body)
	}
	env.projID = pf.Projects[0].ID
	return env
}

// do sends a request for /r/<sid><path> through the window's handler.
func (e *bridgeEnv) do(method, path string, body []byte) *httptest.ResponseRecorder {
	var r io.Reader
	if body != nil {
		r = bytes.NewReader(body)
	}
	rec := httptest.NewRecorder()
	e.h.ServeHTTP(rec, httptest.NewRequest(method, "/r/"+e.sid+path, r))
	return rec
}

// cut drops the link and waits until the service sees it down.
func (e *bridgeEnv) cut(t *testing.T) {
	t.Helper()
	e.pipe.cut(t)
	e.ev.until(t, e.sid, "reconnecting", stateIs("reconnecting"))
}

func wantBridgeCode(t *testing.T, rec *httptest.ResponseRecorder, status int, code string) {
	t.Helper()
	var got codedBody
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("status %d body %q: %v", rec.Code, rec.Body, err)
	}
	if rec.Code != status || got.Code != code {
		t.Fatalf("= %d %+v, want %d %s", rec.Code, got, status, code)
	}
}

// The portfolio and a project's tasks answer through the bridge, served by
// the server's daemon from the project it synced.
func TestBridgeServesPortfolioAndProject(t *testing.T) {
	env := newBridgeEnv(t)
	rec := env.do(http.MethodGet, "/p/"+env.projID+"/api/tasks", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET tasks = %d %s", rec.Code, rec.Body)
	}
	if !strings.Contains(rec.Body.String(), "F2.T2") {
		t.Errorf("tasks body does not list the parity project's tasks: %.300s", rec.Body)
	}
	if rec.Header().Get("ETag") == "" {
		t.Error("the answer carries no ETag")
	}
}

// A server's project can be in a folder of any name: the bridge carries the
// path as the page escaped it, so what a "%", a "?" or a "#" of the id means is
// not read again on the server.
func TestBridgeServesAProjectInAFolderOfAnyName(t *testing.T) {
	env := newBridgeEnv(t)
	for _, name := range []string{"mi app", "100%", "50%20off", "what?", "R&D", "{x}"} {
		dir := filepath.Join(env.pipe.home, name)
		copyProject(t, dir)
		if _, err := env.s.AddFolder(env.sid, dir); err != nil {
			t.Fatalf("AddFolder(%q): %v", name, err)
		}
		var tasks struct {
			ID string `json:"project_id"`
		}
		path := "/p/" + url.PathEscape(name) + "/api/tasks?x=1"
		rec := env.do(http.MethodGet, path, nil)
		if err := json.Unmarshal(rec.Body.Bytes(), &tasks); err != nil || rec.Code != http.StatusOK || tasks.ID != name {
			t.Errorf("GET %s = %d %.200s; want the tasks of %q", path, rec.Code, rec.Body, name)
		}
	}
}

// A second identical GET is sent with the ETag of the body kept, comes back
// NotModified with no body on the wire, and the page gets the same body.
func TestBridgeSecondGetIsNotModified(t *testing.T) {
	env := newBridgeEnv(t)
	path := "/p/" + env.projID + "/api/tasks"
	first := env.do(http.MethodGet, path, nil)
	if first.Code != http.StatusOK || env.wire.last(t).NotModified {
		t.Fatalf("first GET = %d, notModified %v", first.Code, env.wire.last(t).NotModified)
	}
	second := env.do(http.MethodGet, path, nil)
	carried := env.wire.last(t)
	if !carried.NotModified || len(carried.Body) != 0 {
		t.Fatalf("second GET carried status %d, notModified %v, %d body bytes; want NotModified with no body",
			carried.Status, carried.NotModified, len(carried.Body))
	}
	if second.Code != http.StatusOK || !bytes.Equal(second.Body.Bytes(), first.Body.Bytes()) {
		t.Errorf("second GET = %d (%d bytes), want the first body (%d bytes)", second.Code, second.Body.Len(), first.Body.Len())
	}
}

// With the link cut, a GET answers the body kept, marked X-Orch-Offline;
// a POST, and a GET of a URL never fetched, answer 503 remote.offline.
func TestBridgeOfflineServesTheCache(t *testing.T) {
	env := newBridgeEnv(t)
	path := "/p/" + env.projID + "/api/tasks"
	online := env.do(http.MethodGet, path, nil)
	if online.Code != http.StatusOK {
		t.Fatalf("GET = %d %s", online.Code, online.Body)
	}
	env.cut(t)
	before := env.wire.count()

	rec := env.do(http.MethodGet, path, nil)
	if rec.Code != http.StatusOK || !bytes.Equal(rec.Body.Bytes(), online.Body.Bytes()) {
		t.Fatalf("offline GET = %d (%d bytes), want the kept body", rec.Code, rec.Body.Len())
	}
	if rec.Header().Get(offlineHeader) == "" {
		t.Error("offline GET has no X-Orch-Offline")
	}
	wantBridgeCode(t, env.do(http.MethodPost, "/p/"+env.projID+"/api/task/F2.T3/note", []byte(`{"note":"x"}`)),
		http.StatusServiceUnavailable, "remote.offline")
	wantBridgeCode(t, env.do(http.MethodGet, "/api/never-fetched", nil), http.StatusServiceUnavailable, "remote.offline")
	if env.wire.count() != before {
		t.Error("orch.http carried something while the link was cut")
	}
}

// A request body over 8 MiB is refused with remote.too_large before
// anything is sent.
func TestBridgeRefusesABodyOver8MiB(t *testing.T) {
	env := newBridgeEnv(t)
	before := env.wire.count()
	body := bytes.Repeat([]byte("x"), 9<<20)
	wantBridgeCode(t, env.do(http.MethodPost, "/p/"+env.projID+"/api/task/F2.T3/note", body),
		http.StatusRequestEntityTooLarge, "remote.too_large")
	if env.wire.count() != before {
		t.Error("orch.http carried the refused request")
	}
}

// Past 200 GET URLs the least recently used one's body is dropped.
func TestBridgeCacheEvictsPast200Entries(t *testing.T) {
	env := newBridgeEnv(t)
	for i := range bridgeCacheEntries + 1 {
		if rec := env.do(http.MethodGet, fmt.Sprintf("/api/portfolio?n=%d", i), nil); rec.Code != http.StatusOK {
			t.Fatalf("GET %d = %d %s", i, rec.Code, rec.Body)
		}
	}
	env.b.mu.Lock()
	c := env.b.caches[env.sid]
	n := c.len()
	_, firstKept := c.byURL["/api/portfolio?n=0"]
	_, lastKept := c.byURL[fmt.Sprintf("/api/portfolio?n=%d", bridgeCacheEntries)]
	env.b.mu.Unlock()
	if n != bridgeCacheEntries || firstKept || !lastKept {
		t.Errorf("cache holds %d (first kept %v, last kept %v), want %d without the first", n, firstKept, lastKept, bridgeCacheEntries)
	}
}

// The byte cap evicts the least recently used bodies too, and a body over
// it on its own is not kept.
func TestBodyCacheByteCap(t *testing.T) {
	c := newBodyCache(10, 100)
	for i := range 3 {
		c.put(&cachedBody{url: fmt.Sprint(i), body: make([]byte, 40)})
	}
	if c.len() != 2 || c.get("0") != nil || c.bytes != 80 {
		t.Errorf("after 3 x 40 bytes under a 100-byte cap: %d entries, %d bytes, first kept %v", c.len(), c.bytes, c.get("0") != nil)
	}
	c.put(&cachedBody{url: "big", body: make([]byte, 101)})
	if c.get("big") != nil || c.len() != 2 {
		t.Errorf("a body over the cap was kept (%d entries)", c.len())
	}
}

// Paths that are not a server's dashboard are refused as bad targets.
func TestBridgePathsOutsideTheDashboard(t *testing.T) {
	b := &bridge{orch: func(string) (workspace.Orch, bool, error) {
		t.Fatal("no call expected")
		return nil, false, nil
	}}
	for _, p := range []string{"/r/", "/r/XYZ/api/portfolio", "/r/ab12cd34", "/r/ab12cd34/assets/x.js"} {
		rec := httptest.NewRecorder()
		b.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, p, nil))
		wantBridgeCode(t, rec, http.StatusNotFound, "remote.bad_target")
	}
}
