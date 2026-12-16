package local_test

import (
	"context"
	"encoding/json"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/daemon"
	"github.com/Guria-Studio/orch/internal/workspace/local"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// F7.3.T1: Orch.Init, `orch init` by argv in an admitted folder. The "orch"
// is this test binary: TestMain answers `init <dir> --project-name <name>`
// the way orch does for what the tests look at (tasks.json and
// .orchestrator/), and records its arguments next to the project.

func TestMain(m *testing.M) {
	local.RunsTestHelper() // runs_test.go's `orch run` stand-in, when asked for
	if len(os.Args) == 5 && os.Args[1] == "init" && os.Args[3] == "--project-name" {
		dir := os.Args[2]
		if err := os.MkdirAll(filepath.Join(dir, ".orchestrator"), 0o750); err != nil { // #nosec G703 -- the temp dir the test passed to this helper process
			_, _ = os.Stderr.WriteString(err.Error() + "\n") // nowhere to report a failed stderr write; the exit status says it
			os.Exit(1)
		}
		if err := os.WriteFile(filepath.Join(dir, "tasks.json"), []byte("{}\n"), 0o600); err != nil { // #nosec G703 -- the temp dir the test passed to this helper process
			_, _ = os.Stderr.WriteString(err.Error() + "\n") // nowhere to report a failed stderr write; the exit status says it
			os.Exit(1)
		}
		_ = os.WriteFile(filepath.Join(dir, ".orchestrator", "argv"), []byte(strings.Join(os.Args[1:], " ")), 0o600) // #nosec G703 -- the temp dir the test passed to this helper process
		if _, err := os.Stdout.WriteString("orch project initialized\n"); err != nil {
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// realTemp is a temp dir with symlinks resolved (macOS's /var is a link).
func realTemp(t *testing.T) string {
	t.Helper()
	d, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return d
}

func testBinary(t *testing.T) string {
	t.Helper()
	bin, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	return bin
}

func TestInitInAnAdmittedFolder(t *testing.T) {
	dir := filepath.Join(realTemp(t), "landing")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	roots := func(context.Context) ([]string, []string, error) { return nil, []string{dir}, nil }
	o := local.New(local.Options{Roots: roots, OrchBin: testBinary(t)}).Orch()

	out, err := o.Init(context.Background(), dir)
	if err != nil || !strings.Contains(out, "initialized") {
		t.Fatalf("Init = %q, %v", out, err)
	}
	for _, name := range []string{"tasks.json", ".orchestrator"} {
		if _, err := os.Stat(filepath.Join(dir, name)); err != nil {
			t.Errorf("after Init: %v", err)
		}
	}
	argv, err := os.ReadFile(filepath.Join(dir, ".orchestrator", "argv")) // #nosec G304 -- the test's own file
	if err != nil || string(argv) != "init "+dir+" --project-name landing" {
		t.Errorf("orch ran with %q, %v", argv, err)
	}
}

func TestInitRefusesWhatIsNotAdmitted(t *testing.T) {
	tmp := realTemp(t)
	added, other := filepath.Join(tmp, "added"), filepath.Join(tmp, "other")
	for _, d := range []string{added, other} {
		if err := os.MkdirAll(d, 0o750); err != nil {
			t.Fatal(err)
		}
	}
	roots := func(context.Context) ([]string, []string, error) { return nil, []string{added}, nil }
	o := local.New(local.Options{Roots: roots, OrchBin: testBinary(t)}).Orch()

	_, err := o.Init(context.Background(), other)
	if code, _ := workspace.CodeOf(err); code != "files.not_added" {
		t.Fatalf("Init of a folder nobody added = %v, want files.not_added", err)
	}
	if _, err := os.Stat(filepath.Join(other, "tasks.json")); err == nil {
		t.Error("orch ran in a folder that was not admitted")
	}

	none := local.New(local.Options{OrchBin: testBinary(t)}).Orch()
	if _, err := none.Init(context.Background(), added); err == nil {
		t.Error("a host with no roots initialised a folder")
	}

	// An orch project is not initialised twice.
	if _, err := o.Init(context.Background(), added); err != nil {
		t.Fatal(err)
	}
	_, err = o.Init(context.Background(), added)
	if err == nil || !strings.Contains(err.Error(), "already an orch project") {
		t.Errorf("Init of an orch project = %v, want already an orch project", err)
	}
}

// pipeClient connects to d over an in-memory pipe and does HELLO.
func pipeClient(t *testing.T, d *daemon.Daemon) *wire.Conn {
	t.Helper()
	server, client := net.Pipe()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); _ = d.ServeConn(ctx, server) }()
	t.Cleanup(func() { _ = client.Close(); cancel(); <-done })
	if err := client.SetDeadline(time.Now().Add(30 * time.Second)); err != nil {
		t.Fatal(err)
	}
	if _, err := wire.ReadServerHello(client); err != nil {
		t.Fatal(err)
	}
	if err := wire.WriteHello(client, wire.ClientHello{Proto: wire.ProtoV1, Client: "test"}); err != nil {
		t.Fatal(err)
	}
	if err := client.SetDeadline(time.Time{}); err != nil {
		t.Fatal(err)
	}
	c := wire.NewConn(client, wire.Client)
	t.Cleanup(func() { _ = c.Close() })
	return c
}

// portfolioOf lists the project folders' base names the fake portfolio
// serves: a folder that holds .orchestrator/.
func portfolioOf(_ context.Context, folders []string, _ func(string, ...any)) (http.Handler, func(), error) {
	var ids []string
	for _, dir := range folders {
		if fi, err := os.Stat(filepath.Join(dir, ".orchestrator")); err == nil && fi.IsDir() {
			ids = append(ids, filepath.Base(dir))
		}
	}
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/portfolio", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string][]string{"projects": ids})
	})
	return mux, func() {}, nil
}

// Loopback: a client syncs a folder, asks the daemon to initialise it, and
// the project shows in /api/portfolio, which the daemon reopened.
func TestOrchInitThroughADaemonReopensThePortfolio(t *testing.T) {
	home := realTemp(t)
	t.Setenv("HOME", home)
	t.Setenv("SHELL", "/bin/sh")
	dir := filepath.Join(realTemp(t), "landing")
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	d, err := daemon.New(daemon.Options{Home: home, Version: "v0.0.0-test", Portfolio: portfolioOf, Logf: t.Logf,
		Foreign: func(context.Context) *workspace.Notice { return nil }})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	c := pipeClient(t, d)
	ctx, cancel := context.WithTimeout(context.Background(), time.Minute)
	defer cancel()

	if err := c.Call(ctx, wire.MethodFoldersSync, map[string]any{"client": "mac-a", "folders": []string{dir}}, nil); err != nil {
		t.Fatalf("folders.sync: %v", err)
	}
	list := func() string {
		var resp workspace.HTTPResponse
		if err := c.Call(ctx, wire.MethodOrchHTTP, workspace.HTTPRequest{Method: http.MethodGet, Path: "/api/portfolio"}, &resp); err != nil {
			t.Fatalf("orch.http: %v", err)
		}
		return string(resp.Body)
	}
	if body := list(); strings.Contains(body, "landing") {
		t.Fatalf("before init /api/portfolio = %s", body)
	}

	var res struct {
		Output string `json:"output"`
	}
	if err := c.Call(ctx, wire.MethodOrchInit, map[string]any{"root": dir}, &res); err != nil {
		t.Fatalf("orch.init: %v", err)
	}
	if !strings.Contains(res.Output, "initialized") {
		t.Errorf("orch.init output = %q", res.Output)
	}
	if body := list(); !strings.Contains(body, `"landing"`) {
		t.Errorf("after init /api/portfolio = %s; want landing", body)
	}

	// A folder nobody synced is refused on the server.
	err = c.Call(ctx, wire.MethodOrchInit, map[string]any{"root": filepath.Join(home, "elsewhere")}, nil)
	if code, _ := workspace.CodeOf(err); code != "files.not_added" {
		t.Errorf("orch.init of an unsynced folder = %v, want files.not_added", err)
	}
}
