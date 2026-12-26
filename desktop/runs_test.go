package main

import (
	"context"
	"encoding/base64"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"syscall"
	"testing"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/engine"
	"github.com/Guria-Studio/orch/internal/workspace"
)

// orchHost is a local host whose Orch records the root each call got and
// answers a known state.
type orchHost struct {
	fakeHost
	calls []string
	sink  func(workspace.OutChunk)
}

func (h *orchHost) Orch() workspace.Orch { return h }

func (h *orchHost) HTTP(context.Context, workspace.HTTPRequest) (workspace.HTTPResponse, error) {
	return workspace.HTTPResponse{}, nil
}
func (h *orchHost) Init(_ context.Context, root string) (string, error) {
	h.calls = append(h.calls, "init "+root)
	return "initialized", nil
}
func (h *orchHost) RecipeModels(context.Context) (workspace.RecipeModels, error) {
	return workspace.RecipeModels{}, nil
}
func (h *orchHost) InitWithRecipe(_ context.Context, root string, _ workspace.RecipeOptions) (string, error) {
	h.calls = append(h.calls, "init "+root)
	return "initialized", nil
}
func (h *orchHost) RunStart(_ context.Context, root string) (workspace.RunState, error) {
	h.calls = append(h.calls, "start "+root)
	return workspace.RunState{Running: true, PID: 42}, nil
}
func (h *orchHost) RunStartWith(ctx context.Context, root string, opts workspace.RunOptions) (workspace.RunState, error) {
	if opts != (workspace.RunOptions{}) {
		h.calls = append(h.calls, fmt.Sprintf("options %+v", opts))
	}
	return h.RunStart(ctx, root)
}
func (h *orchHost) RunStop(_ context.Context, root string, now bool) (workspace.RunState, error) {
	h.calls = append(h.calls, "stop "+root)
	return workspace.RunState{Running: !now}, nil
}
func (h *orchHost) RunAttach(_ context.Context, root string, from int64, sink func(workspace.OutChunk)) (func(), error) {
	h.calls = append(h.calls, "attach "+root)
	h.sink = sink
	return func() {}, nil
}

// wantRunCode fails unless err is the coded error code.
func wantRunCode(t *testing.T, err error, code string) {
	t.Helper()
	if got, _ := codeOf(err); got != code {
		t.Fatalf("error = %v (code %q), want %s", err, got, code)
	}
}

// A local root goes to this Mac's host, with the root as it is.
func TestRunMethodsRouteALocalRoot(t *testing.T) {
	host := &orchHost{}
	p := &Projects{router: newRouter(host, nil)}
	var events []RunOutputEvent
	p.emit = func(name string, data any) {
		if name == "run-output" {
			events = append(events, data.(RunOutputEvent))
		}
	}
	root := t.TempDir()

	st, err := p.StartRun(root, workspace.RunOptions{})
	if err != nil || !st.Running || st.PID != 42 {
		t.Fatalf("StartRun = %+v, %v", st, err)
	}
	if st, err = p.StopRun(root, true); err != nil || st.Running {
		t.Fatalf("StopRun = %+v, %v", st, err)
	}
	if err := p.AttachRunOutput(root, 7); err != nil {
		t.Fatal(err)
	}
	host.sink(workspace.OutChunk{Offset: 7, Data: []byte("hi"), Gap: 3})
	if len(events) != 1 || events[0].Root != root || events[0].Offset != 7 || events[0].Gap != 3 ||
		events[0].Data != base64.StdEncoding.EncodeToString([]byte("hi")) {
		t.Fatalf("run-output events = %+v", events)
	}
	want := []string{"start " + root, "stop " + root, "attach " + root}
	if len(host.calls) != 3 || host.calls[0] != want[0] || host.calls[1] != want[1] || host.calls[2] != want[2] {
		t.Fatalf("local host calls = %v, want %v", host.calls, want)
	}
}

// The run the daemon starts is this test binary again, argv "orch run
// --project-root <root>": it prints a line, takes the project's real run lock
// and blocks until it is signalled. Nothing sleeps: the test waits on the
// events of the log and, after a stop, on a blocking flock of the lock the
// helper held.
const runHelperLine = "helper output\n"

func init() {
	if len(os.Args) == 4 && os.Args[1] == "run" && os.Args[2] == "--project-root" {
		os.Exit(runHelper(os.Args[3]))
	}
}

func runHelper(root string) int {
	fmt.Print(runHelperLine)
	paths, err := config.ResolvePaths(root, "", "")
	if err != nil {
		fmt.Println("helper:", err)
		return 2
	}
	lock, err := engine.AcquireRunLock(paths.StateDir())
	if err != nil {
		fmt.Println("helper:", err)
		return 3
	}
	_ = lock // held until the process ends
	select {}
}

// lockFree returns once the run holding root's lock is gone.
func lockFree(t *testing.T, root string) {
	t.Helper()
	paths, err := config.ResolvePaths(root, "", "")
	if err != nil {
		t.Fatal(err)
	}
	f, err := os.Open(filepath.Join(paths.StateDir(), engine.RunLockFile))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = f.Close() }()
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil { // blocks until the run is gone
		t.Fatal(err)
	}
	_ = syscall.Flock(int(f.Fd()), syscall.LOCK_UN)
}

// A qualified root goes to its server over run.*: start answers running with
// a pid, a second start run.already_running, the attach emits the log as
// run-output events, and stop ends the run, after which a stop answers
// run.not_running. The local host is not asked.
func TestRunMethodsRunOnAServer(t *testing.T) {
	p, s, _, id := searchServers(t)
	dir := t.TempDir()
	if err := os.MkdirAll(filepath.Join(dir, ".orchestrator"), 0o750); err != nil {
		t.Fatal(err)
	}
	root, err := s.AddFolder(id, dir)
	if err != nil {
		t.Fatal(err)
	}
	host := &orchHost{}
	p.router = newRouter(host, s)
	events := make(chan RunOutputEvent, 64)
	p.emit = func(name string, data any) {
		if ev, ok := data.(RunOutputEvent); ok && name == "run-output" {
			events <- ev
		}
	}

	st, err := p.StartRun(root, workspace.RunOptions{})
	if err != nil || !st.Running || st.PID <= 0 {
		t.Fatalf("StartRun = %+v, %v", st, err)
	}
	pid := st.PID // a failed StopRun leaves st.PID 0, and kill(0) is this process group
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })

	_, err = p.StartRun(root, workspace.RunOptions{})
	wantRunCode(t, err, "run.already_running")

	if err := p.AttachRunOutput(root, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { p.attaches.swap(root, func() {}) })
	var got []byte
	for !strings.Contains(string(got), runHelperLine) {
		ev := <-events
		if ev.Root != root {
			t.Fatalf("run-output for %q, want %q", ev.Root, root)
		}
		data, err := base64.StdEncoding.DecodeString(ev.Data)
		if err != nil {
			t.Fatal(err)
		}
		if ev.Offset != int64(len(got)) || ev.Gap != 0 {
			t.Fatalf("event at offset %d gap %d, want offset %d and no gap", ev.Offset, ev.Gap, len(got))
		}
		got = append(got, data...)
	}

	if st, err = p.StopRun(root, false); err != nil || st.PID <= 0 {
		t.Fatalf("StopRun = %+v, %v", st, err)
	}
	lockFree(t, dir)
	_, err = p.StopRun(root, false)
	wantRunCode(t, err, "run.not_running")
	if len(host.calls) != 0 {
		t.Fatalf("the local host got %v for a remote root", host.calls)
	}
}

// A server has orch.init: InitOrch runs the orch of the server, which here is
// this test binary playing it (fakeServerOrch). A server without the method
// answers remote.protocol: internal/workspace/remote's TestInitOnAServer.
func TestInitOrchOnAServer(t *testing.T) {
	p, s, _, id := searchServers(t)
	root, err := s.AddFolder(id, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	p.router = newRouter(&orchHost{}, s)
	out, err := p.InitOrch(root)
	if err != nil || !strings.Contains(out, "fake orch: init") {
		t.Errorf("InitOrch = %q, %v; want the server's orch init", out, err)
	}
}

// A server id nobody saved is refused, and so is a folder that is not one
// the person added on a known server; nothing reaches any host.
func TestRunMethodsRefuseAnUnknownServer(t *testing.T) {
	p, s, _, id := searchServers(t)
	host := &orchHost{}
	p.router = newRouter(host, s)

	unknown := workspace.QualifyRoot("0badc0de", "/srv/app")
	_, err := p.StartRun(unknown, workspace.RunOptions{})
	if err == nil {
		t.Fatal("StartRun on an unknown server answered")
	}
	if code, _ := codeOf(err); code != "files.not_added" && code != "remote.bad_target" {
		t.Fatalf("StartRun error = %v (code %q)", err, code)
	}
	if _, err = p.StopRun(unknown, false); err == nil {
		t.Fatal("StopRun on an unknown server answered")
	}
	if err = p.AttachRunOutput(unknown, 0); err == nil {
		t.Fatal("AttachRunOutput on an unknown server answered")
	}
	if _, err = p.InitOrch(unknown); err == nil {
		t.Fatal("InitOrch on an unknown server answered")
	}
	// A known server, a folder nobody added there.
	_, err = p.StartRun(workspace.QualifyRoot(id, "/srv/other"), workspace.RunOptions{})
	wantRunCode(t, err, "files.not_added")
	if len(host.calls) != 0 {
		t.Fatalf("a host got %v for a refused root", host.calls)
	}
}

// A folder on this Mac runs as a server's does: the window's local host
// starts `orch run` detached, the attach emits its log as run-output events,
// and stop ends it. This is what the run panel of a local project calls. The
// orch is the app's (orchBin: the bundled build, else PATH's), resolved when
// the run starts, not when main builds the host.
func TestRunMethodsRunALocalProject(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	exe, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	// No bundle; PATH's orch is this test binary, whose runHelper plays
	// `orch run --project-root <root>`.
	defer func(f func() *orchResolver, c string) { appOrch, orchCommand = f, c }(appOrch, orchCommand)
	orchCommand = "orch"
	resolver := testResolver(t, "", exe)
	resolves := 0
	lookPath := resolver.lookPath
	resolver.lookPath = func(name string) (string, error) { resolves++; return lookPath(name) }
	appOrch = func() *orchResolver { return resolver }

	root := t.TempDir()
	copyProject(t, root)
	p := newProjects(Settings{Projects: []string{root}})
	t.Cleanup(func() { _ = p.ServiceShutdown() })
	p.router = newRouter(newLocalHost(p), nil)
	if resolves != 0 {
		t.Fatalf("building the local host resolved the orch %d times, want none", resolves)
	}
	events := make(chan RunOutputEvent, 64)
	p.emit = func(name string, data any) {
		if ev, ok := data.(RunOutputEvent); ok && name == "run-output" {
			events <- ev
		}
	}

	// Keep awake on: the run started, and the one StartRun finds going, are
	// held (a fake caffeinate).
	awake := &fakeCaffeinate{}
	p.path = filepath.Join(t.TempDir(), "desktop.json")
	p.awake = &keepAwake{goos: "darwin", start: awake.start}
	if err := p.SetPrefs(Prefs{KeepAwake: keepAwakeRun}); err != nil {
		t.Fatal(err)
	}

	// The project's own files name a command: the first start is refused with
	// it, holds nothing awake, and only allowing it lets the run go.
	hash := runAsks(t, p, root, `["desktop-fake-agent"]`)
	if started, _ := awake.snapshot(); len(started) != 0 {
		t.Errorf("kept awake for %v after a refused start, want nothing", started)
	}
	if err := p.TrustRunCommands(root, hash); err != nil {
		t.Fatal(err)
	}

	st, err := p.StartRun(root, workspace.RunOptions{})
	if err != nil || !st.Running || st.PID <= 0 {
		t.Fatalf("StartRun = %+v, %v", st, err)
	}
	pid := st.PID // as in TestRunMethodsRunOnAServer
	t.Cleanup(func() { _ = syscall.Kill(pid, syscall.SIGKILL) })
	if resolves == 0 {
		t.Error("StartRun did not resolve the app's orch")
	}
	if started, _ := awake.snapshot(); !slices.Equal(started, []int{st.PID}) {
		t.Errorf("kept awake for %v, want the run's pid %d", started, st.PID)
	}
	p.awake.release()
	_, err = p.StartRun(root, workspace.RunOptions{})
	wantRunCode(t, err, "run.already_running")
	if started, _ := awake.snapshot(); !slices.Equal(started, []int{st.PID, st.PID}) {
		t.Errorf("kept awake for %v, want the run found going held again", started)
	}

	if err := p.AttachRunOutput(root, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { p.attaches.swap(root, func() {}) })
	var got []byte
	for !strings.Contains(string(got), runHelperLine) {
		ev := <-events
		if ev.Root != root {
			t.Fatalf("run-output for %q, want %q", ev.Root, root)
		}
		data, err := base64.StdEncoding.DecodeString(ev.Data)
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, data...)
	}

	if st, err = p.StopRun(root, false); err != nil || st.PID <= 0 {
		t.Fatalf("StopRun = %+v, %v", st, err)
	}
	lockFree(t, root)
	_, err = p.StopRun(root, false)
	wantRunCode(t, err, "run.not_running")
}
