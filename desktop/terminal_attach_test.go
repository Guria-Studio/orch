package main

import (
	"context"
	"encoding/base64"
	"errors"
	"reflect"
	"strings"
	"sync"
	"testing"

	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/local"
)

// fakeHost is a workspace host whose terminals open, fail to attach and close
// as a test says, recording every Close.
type fakeHost struct {
	attachErr, closeErr error
	sink                func(workspace.TermChunk)

	mu     sync.Mutex
	closed []string
}

func (h *fakeHost) Info(context.Context) (workspace.HostInfo, error) { return workspace.HostInfo{}, nil }
func (h *fakeHost) Files() workspace.Files                           { return nil }
func (h *fakeHost) Git() workspace.Git                               { return nil }
func (h *fakeHost) Search() workspace.Search                         { return nil }
func (h *fakeHost) Terminals() workspace.Terminals                   { return h }
func (h *fakeHost) Orch() workspace.Orch                             { return nil }
func (h *fakeHost) Agents() workspace.Agents                         { return nil }

func (h *fakeHost) Open(context.Context, string, []string, workspace.Size) (string, error) {
	return "t1", nil
}
func (h *fakeHost) Write(context.Context, string, []byte) error          { return nil }
func (h *fakeHost) Resize(context.Context, string, workspace.Size) error { return nil }
func (h *fakeHost) Close(_ context.Context, id string) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.closed = append(h.closed, id)
	return h.closeErr
}
func (h *fakeHost) Attach(_ context.Context, _ string, _ int64, sink func(workspace.TermChunk)) (func(), error) {
	h.sink = sink
	return func() {}, h.attachErr
}

func (h *fakeHost) closes() []string {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]string(nil), h.closed...)
}

// A terminal the host cannot attach is not reported as opened: Open returns
// the attach error, hangs the session up, and forgets it once that worked (or
// it was already gone).
func TestTerminalAttachFailureIsAnError(t *testing.T) {
	for _, closeErr := range []error{nil, local.ErrNoTerminal} {
		p, dir := addedFolder(t, nil)
		host := &fakeHost{attachErr: errors.New("boom"), closeErr: closeErr}
		terms := &Terminals{projects: p, host: host}

		id, err := terms.Open(dir, 80, 24)
		if err == nil || !strings.Contains(err.Error(), "attaching terminal t1") || !strings.Contains(err.Error(), "boom") {
			t.Fatalf("Open = %q, %v; want the attach error", id, err)
		}
		if got := host.closes(); !reflect.DeepEqual(got, []string{"t1"}) {
			t.Errorf("closed %v; want t1 hung up", got)
		}
		if err := terms.ServiceShutdown(); err != nil {
			t.Fatal(err)
		}
		if got := host.closes(); len(got) != 1 {
			t.Errorf("shutdown closed it again (%v): it should be forgotten", got)
		}
	}
}

// If hanging up the unattached session fails too, both errors are returned
// and the window keeps the id, so ServiceShutdown tries again.
func TestTerminalAttachFailureKeepsWhatCouldNotClose(t *testing.T) {
	p, dir := addedFolder(t, nil)
	host := &fakeHost{attachErr: errors.New("boom"), closeErr: errors.New("stuck")}
	terms := &Terminals{projects: p, host: host}

	if _, err := terms.Open(dir, 80, 24); err == nil || !strings.Contains(err.Error(), "boom") || !strings.Contains(err.Error(), "closing terminal t1: stuck") {
		t.Fatalf("Open = %v; want the attach and the close errors", err)
	}
	host.closeErr = nil
	if err := terms.ServiceShutdown(); err != nil {
		t.Fatal(err)
	}
	if got := host.closes(); !reflect.DeepEqual(got, []string{"t1", "t1"}) {
		t.Errorf("closed %v; want t1 retried at shutdown", got)
	}
}

// A chunk that reports a gap reaches the page, with or without data, before
// the exit.
func TestTerminalGapReachesThePage(t *testing.T) {
	p, dir := addedFolder(t, nil)
	host := &fakeHost{}
	var events []TerminalEvent
	terms := &Terminals{projects: p, host: host, emit: func(_ string, data any) { events = append(events, data.(TerminalEvent)) }}
	if _, err := terms.Open(dir, 80, 24); err != nil {
		t.Fatal(err)
	}
	host.sink(workspace.TermChunk{Offset: 9, Gap: 4, Data: []byte("hi")})
	host.sink(workspace.TermChunk{Offset: 11, Gap: 3, Exit: &workspace.TermExit{Reason: "exited"}})
	want := []TerminalEvent{
		{ID: "t1", Data: base64.StdEncoding.EncodeToString([]byte("hi")), Gap: 4},
		{ID: "t1", Gap: 3},
		{ID: "t1", Exit: true},
	}
	if !reflect.DeepEqual(events, want) {
		t.Errorf("events = %+v; want %+v", events, want)
	}
}
