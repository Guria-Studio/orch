package local_test

import (
	"context"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/cli"
	"github.com/Guria-Studio/orch/internal/router"
	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/local"
)

// F7.1.T1: the Orch part of a daemon-less local host, over the portfolio of
// a copied testdata/parity-project (cli.PortfolioHandler, what the daemon
// injects). Every request goes through Orch.HTTP, as orch.http carries it.

// copyTree copies the directory src to dst.
func copyTree(t *testing.T, src, dst string) {
	t.Helper()
	err := filepath.WalkDir(src, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, path)
		if err != nil {
			return err
		}
		target := filepath.Join(dst, rel)
		if d.IsDir() {
			return os.MkdirAll(target, 0o750)
		}
		b, err := os.ReadFile(path) // #nosec G304 -- the repo's own fixture
		if err != nil {
			return err
		}
		return os.WriteFile(target, b, 0o600)
	})
	if err != nil {
		t.Fatal(err)
	}
}

// parityOrch is a local host's Orch serving a copy of the parity project.
func parityOrch(t *testing.T) workspace.Orch {
	t.Helper()
	root := filepath.Join(t.TempDir(), "parity-project")
	copyTree(t, filepath.Join("..", "..", "..", "testdata", "parity-project"), root)
	h, closeAll, err := cli.PortfolioHandler(context.Background(), []string{root}, t.Logf)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(closeAll)
	host := local.New(local.Options{Home: t.TempDir(), Portfolio: func() (http.Handler, error) { return h, nil }})
	o := host.Orch()
	if o == nil {
		t.Fatal("the local host has no Orch")
	}
	return o
}

func call(t *testing.T, o workspace.Orch, r workspace.HTTPRequest) workspace.HTTPResponse {
	t.Helper()
	resp, err := o.HTTP(context.Background(), r)
	if err != nil {
		t.Fatalf("%s %s: %v", r.Method, r.Path, err)
	}
	return resp
}

func TestOrchHTTPListsThePortfolio(t *testing.T) {
	o := parityOrch(t)
	resp := call(t, o, workspace.HTTPRequest{Method: http.MethodGet, Path: "/api/portfolio"})
	if resp.Status != http.StatusOK || !strings.Contains(string(resp.Body), `"project_id":"parity-project"`) {
		t.Errorf("/api/portfolio = %d %s; want parity-project listed", resp.Status, resp.Body)
	}
}

func TestOrchHTTPAnswersTasksAndNotModifiedForTheirETag(t *testing.T) {
	o := parityOrch(t)
	first := call(t, o, workspace.HTTPRequest{Method: http.MethodGet, Path: "/p/parity-project/api/tasks"})
	if first.Status != http.StatusOK || !strings.Contains(string(first.Body), "F2.T2") {
		t.Fatalf("/p/parity-project/api/tasks = %d %s; want its tasks", first.Status, first.Body)
	}
	if first.ETag == "" || first.NotModified {
		t.Fatalf("first GET: etag %q, notModified %v; want an ETag and the body", first.ETag, first.NotModified)
	}
	second := call(t, o, workspace.HTTPRequest{Method: http.MethodGet, Path: "/p/parity-project/api/tasks", IfNoneMatch: first.ETag})
	if !second.NotModified || second.Status != http.StatusNotModified || len(second.Body) != 0 {
		t.Errorf("second GET with the ETag = %d notModified=%v body %d bytes; want 304 with no body",
			second.Status, second.NotModified, len(second.Body))
	}
	if second.ETag != first.ETag {
		t.Errorf("second ETag %q, want %q", second.ETag, first.ETag)
	}
	stale := call(t, o, workspace.HTTPRequest{Method: http.MethodGet, Path: "/p/parity-project/api/tasks", IfNoneMatch: `"stale"`})
	if stale.NotModified || len(stale.Body) == 0 {
		t.Errorf("a GET with another ETag = notModified %v, %d bytes; want the body", stale.NotModified, len(stale.Body))
	}
}

func TestOrchHTTPAdmitsAnOperatorWriteAndRefusesAForgedOrigin(t *testing.T) {
	o := parityOrch(t)
	note := func(header map[string]string) workspace.HTTPResponse {
		return call(t, o, workspace.HTTPRequest{
			Method: http.MethodPost, Path: "/p/parity-project/api/task/F2.T3/note",
			Header: header, Body: []byte(`{"note":"use the v2 API"}`),
		})
	}
	ok := note(map[string]string{"Content-Type": "application/json"})
	if ok.Status != http.StatusOK {
		t.Errorf("a note with the loopback stamping = %d %s, want 200", ok.Status, ok.Body)
	}
	forged := note(map[string]string{"Content-Type": "application/json", "Origin": "https://evil.example"})
	if forged.Status != http.StatusForbidden {
		t.Errorf("a note with a forged Origin = %d %s, want 403", forged.Status, forged.Body)
	}
	// The stamping wins over what the caller says its Host is.
	// Another page on this machine is loopback too, and is still refused; the
	// desktop window (wails://localhost, Vite's port in dev) is let in.
	for _, origin := range []string{"http://localhost:3000", "http://127.0.0.1:5173", "http://localhost", "null"} {
		if got := note(map[string]string{"Content-Type": "application/json", "Origin": origin}); got.Status != http.StatusForbidden {
			t.Errorf("a note from %s = %d %s, want 403", origin, got.Status, got.Body)
		}
	}
	for _, origin := range []string{"wails://localhost", "wails://localhost:9245"} {
		if got := note(map[string]string{"Content-Type": "application/json", "Origin": origin}); got.Status != http.StatusOK {
			t.Errorf("a note from the desktop window (%s) = %d %s, want 200", origin, got.Status, got.Body)
		}
	}
	host := note(map[string]string{"Content-Type": "application/json", "Host": "evil.example"})
	if host.Status != http.StatusOK {
		t.Errorf("a note naming another Host = %d %s, want 200 (Host is stamped)", host.Status, host.Body)
	}
}

func TestOrchHTTPRefusesABodyPastTheCap(t *testing.T) {
	o := parityOrch(t)
	_, err := o.HTTP(context.Background(), workspace.HTTPRequest{
		Method: http.MethodPost, Path: "/p/parity-project/api/task/F2.T3/note",
		Body: make([]byte, workspace.MaxHTTPBody+1),
	})
	if code, params := workspace.CodeOf(err); code != "remote.too_large" || params["cap"] == "" {
		t.Errorf("a body past 8 MiB = %v (%v), want remote.too_large {cap}", err, params)
	}
}

func TestOrchHTTPWithNoPortfolioAnswers503(t *testing.T) {
	o := local.New(local.Options{Home: t.TempDir()}).Orch()
	resp := call(t, o, workspace.HTTPRequest{Method: http.MethodGet, Path: "/api/portfolio"})
	if resp.Status != http.StatusServiceUnavailable {
		t.Errorf("no portfolio: /api/portfolio = %d, want 503", resp.Status)
	}
	if _, err := o.RunStart(context.Background(), "/x"); err == nil {
		t.Error("RunStart answered before F7.2")
	} else if code, _ := workspace.CodeOf(err); code != "remote.protocol" {
		t.Errorf("RunStart = %v, want remote.protocol", err)
	}
}

// A server's dashboard looks programs up where the host's runs would (the
// login environment), not in the daemon's own.
func TestOrchHTTPCarriesTheHostsEnvironment(t *testing.T) {
	var got []string
	handler := http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) { got = router.EnvFrom(r.Context()) })
	env := []string{"PATH=/login/bin"}
	host := local.New(local.Options{Home: t.TempDir(), Env: env, Portfolio: func() (http.Handler, error) { return handler, nil }})
	if _, err := host.Orch().HTTP(context.Background(), workspace.HTTPRequest{Path: "/api/preflight"}); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(got, env) {
		t.Errorf("environment = %v, want %v", got, env)
	}
}
