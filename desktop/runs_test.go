package main

import (
	"context"
	"encoding/base64"
	"testing"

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
func (h *orchHost) RunStart(_ context.Context, root string) (workspace.RunState, error) {
	h.calls = append(h.calls, "start "+root)
	return workspace.RunState{Running: true, PID: 42}, nil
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

	st, err := p.StartRun(root)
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

// A qualified root goes to its server's client, which answers remote.protocol
// until F7.3; the local host is not asked.
func TestRunMethodsRouteAQualifiedRootToItsServer(t *testing.T) {
	p, s, _, id := searchServers(t)
	dir := t.TempDir()
	root, err := s.AddFolder(id, dir)
	if err != nil {
		t.Fatal(err)
	}
	host := &orchHost{}
	p.router = newRouter(host, s)

	_, err = p.StartRun(root)
	wantRunCode(t, err, "remote.protocol")
	_, err = p.StopRun(root, false)
	wantRunCode(t, err, "remote.protocol")
	wantRunCode(t, p.AttachRunOutput(root, 0), "remote.protocol")
	_, err = p.InitOrch(root)
	wantRunCode(t, err, "remote.protocol")
	if len(host.calls) != 0 {
		t.Fatalf("the local host got %v for a remote root", host.calls)
	}
}

// A server id nobody saved is refused, and so is a folder that is not one
// the person added on a known server; nothing reaches any host.
func TestRunMethodsRefuseAnUnknownServer(t *testing.T) {
	p, s, _, id := searchServers(t)
	host := &orchHost{}
	p.router = newRouter(host, s)

	unknown := workspace.QualifyRoot("0badc0de", "/srv/app")
	_, err := p.StartRun(unknown)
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
	_, err = p.StartRun(workspace.QualifyRoot(id, "/srv/other"))
	wantRunCode(t, err, "files.not_added")
	if len(host.calls) != 0 {
		t.Fatalf("a host got %v for a refused root", host.calls)
	}
}
