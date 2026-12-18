package main

import (
	"context"
	"encoding/base64"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// termEvents keeps every "terminal" event the service emits.
type termEvents struct {
	mu     sync.Mutex
	events []TerminalEvent
	signal chan struct{} // cap 1: an event arrived
}

func newTermEvents() *termEvents { return &termEvents{signal: make(chan struct{}, 1)} }

func (r *termEvents) emit(name string, data any) {
	if name != "terminal" {
		return
	}
	r.mu.Lock()
	r.events = append(r.events, data.(TerminalEvent))
	r.mu.Unlock()
	select {
	case r.signal <- struct{}{}:
	default:
	}
}

// until waits for what terminal id printed (decoded) to satisfy ok, or for
// its exit event when exit is set, failing the test past serversTimeout.
func (r *termEvents) until(t *testing.T, id, what string, ok func(out string) bool) (string, TerminalEvent) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), serversTimeout)
	defer cancel()
	for {
		var out strings.Builder
		var exit TerminalEvent
		r.mu.Lock()
		for _, e := range r.events {
			if e.ID != id {
				continue
			}
			b, _ := base64.StdEncoding.DecodeString(e.Data)
			out.Write(b)
			if e.Exit {
				exit = e
			}
		}
		r.mu.Unlock()
		if ok(out.String()) {
			return out.String(), exit
		}
		select {
		case <-r.signal:
		case <-ctx.Done():
			t.Fatalf("timed out waiting for %s; output of %s: %q", what, id, out.String())
		}
	}
}

// A home terminal on a connected server, end to end: Servers.Connect over the
// pipe dialer to an in-process daemon, OpenHome, Attach, then what is typed
// comes back as terminal events under the qualified id, the shell starts in
// the server's home, and Close ends it with an exit event.
func TestHomeTerminalOnAServer(t *testing.T) {
	p, _ := serversEnv(t)
	d := pipeDialer(t)
	s, sev := startServers(t, p, d, serversOptions{})
	info, err := s.Add("devbox", "Dev")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Connect(info.ID); err != nil {
		t.Fatal(err)
	}
	sev.until(t, info.ID, "connected", stateIs("connected"))
	home, _ := d.Home("devbox")

	tev := newTermEvents()
	terms := &Terminals{projects: p, servers: s, emit: tev.emit}
	t.Cleanup(func() { _ = terms.ServiceShutdown() })

	id, err := terms.OpenHome(info.ID, 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(id, info.ID+":") || len(id) == len(info.ID)+1 {
		t.Fatalf("OpenHome id = %q, want %s:<id>", id, info.ID)
	}
	if err := terms.Attach(id, 0); err != nil {
		t.Fatal(err)
	}
	if err := terms.Resize(id, 100, 30); err != nil {
		t.Errorf("Resize: %v", err)
	}
	if err := terms.Write(id, "echo R:$((40+2))\n"); err != nil {
		t.Fatal(err)
	}
	tev.until(t, id, "R:42", func(out string) bool { return strings.Contains(out, "R:42") })

	if err := terms.Write(id, "echo P:$(pwd)\n"); err != nil {
		t.Fatal(err)
	}
	want := []string{"P:" + home}
	if real, err := filepath.EvalSymlinks(home); err == nil {
		want = append(want, "P:"+real)
	}
	tev.until(t, id, "the home directory", func(out string) bool {
		for _, w := range want {
			if strings.Contains(out, w+"\n") || strings.Contains(out, w+"\r") {
				return true
			}
		}
		return false
	})

	if err := terms.Close(id); err != nil {
		t.Fatal(err)
	}
	_, exit := tev.until(t, id, "the exit event", func(string) bool {
		tev.mu.Lock()
		defer tev.mu.Unlock()
		for _, e := range tev.events {
			if e.ID == id && e.Exit {
				return true
			}
		}
		return false
	})
	if exit.Code == nil || exit.Reason == "" {
		t.Errorf("exit event = %+v, want a code and a reason", exit)
	}
}

// Ids and servers the router cannot place are refused with the coded
// errors, and local ids still reach this Mac's host.
func TestTerminalsRefuseUnknownTargets(t *testing.T) {
	p, _ := serversEnv(t)
	s, _ := startServers(t, p, nil, serversOptions{})
	terms := &Terminals{projects: p, servers: s}
	t.Cleanup(func() { _ = terms.ServiceShutdown() })

	if _, err := terms.OpenHome("deadbeef", 80, 24); err == nil {
		t.Error("OpenHome on an unknown server was accepted")
	}
	if err := terms.Write("deadbeef:t1", "x"); err == nil {
		t.Error("Write to an id on an unknown server was accepted")
	}
	if err := terms.Attach("", 0); err == nil {
		t.Error("Attach of an empty id was accepted")
	}
	if err := terms.Close("t404"); err != nil {
		t.Errorf("Close of a local id that is gone = %v, want nil", err)
	}
}
