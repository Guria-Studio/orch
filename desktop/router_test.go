package main

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/remote"
)

// A plain path routes to the local host unchanged; a qualified root to its
// server's client with the server's own path; an unknown server, a server
// that is not connected and a root that breaks the form are refused, each
// with a code the page translates.
func TestRouterParseRoot(t *testing.T) {
	p, _ := serversEnv(t)
	d := pipeDialer(t)
	s, ev := startServers(t, p, d, serversOptions{})
	local := &fakeHost{}
	r := newRouter(local, s)

	dir := t.TempDir()
	h, path, err := r.parseRoot(dir)
	if err != nil || h != workspace.Host(local) || path != dir {
		t.Errorf("parseRoot(%s) = %v, %q, %v; want the local host and the path", dir, h, path, err)
	}

	info, err := s.Add("devbox", "Dev")
	if err != nil {
		t.Fatal(err)
	}
	root := workspace.QualifyRoot(info.ID, "/srv/app")
	_, _, err = r.parseRoot(root)
	if code, params := codeOf(err); code != "remote.offline" || params["server"] != "Dev" || params["state"] != "offline" || params["since"] == "" {
		t.Errorf("parseRoot of a server not connected = %v (%q %v), want remote.offline {server, state, since}", err, code, params)
	}

	if err := s.Connect(info.ID); err != nil {
		t.Fatal(err)
	}
	ev.until(t, info.ID, "connected", stateIs("connected"))
	h, path, err = r.parseRoot(root)
	if err != nil || path != "/srv/app" {
		t.Fatalf("parseRoot(%s) = %v, %q, %v", root, h, path, err)
	}
	c, ok := h.(*remote.Client)
	if !ok || c.Server() != info.ID {
		t.Fatalf("parseRoot(%s) host = %T, want the client of %s", root, h, info.ID)
	}
	// The client answers: it is the live connection to devbox's daemon.
	hi, err := c.Info(context.Background())
	if home, _ := d.Home("devbox"); err != nil || hi.Home != home {
		t.Errorf("routed client Info = %+v, %v; want home %s", hi, err, home)
	}

	unknown := workspace.QualifyRoot("ffffffff", "/srv/app")
	for _, bad := range []string{unknown, "remote://devbox/srv", "relative/path", "", filepath.Join(dir, "..", "x") + "\x00"} {
		_, _, err := r.parseRoot(bad)
		if code, params := codeOf(err); code != "remote.bad_target" || params["target"] != bad {
			t.Errorf("parseRoot(%q) = %v, want remote.bad_target {target}", bad, err)
		}
	}
}

// A terminal or chat id carries its server as <server-id>:<id>; a plain id
// is local; an unknown server id is refused.
func TestRouterParseID(t *testing.T) {
	p, _ := serversEnv(t)
	d := pipeDialer(t)
	s, ev := startServers(t, p, d, serversOptions{})
	local := &fakeHost{}
	r := newRouter(local, s)

	for _, id := range []string{"t1", "t12", "abc:def", "ab12cd3:x", "AB12CD34:x"} {
		h, plain, err := r.parseID(id)
		if err != nil || h != workspace.Host(local) || plain != id {
			t.Errorf("parseID(%q) = %v, %q, %v; want local and the id", id, h, plain, err)
		}
	}

	info, err := s.Add("devbox", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Connect(info.ID); err != nil {
		t.Fatal(err)
	}
	ev.until(t, info.ID, "connected", stateIs("connected"))
	id := qualifyID(info.ID, "0a1b2c3d4e5f")
	if id != info.ID+":0a1b2c3d4e5f" {
		t.Errorf("qualifyID = %q", id)
	}
	h, plain, err := r.parseID(id)
	if c, ok := h.(*remote.Client); err != nil || !ok || c.Server() != info.ID || plain != "0a1b2c3d4e5f" {
		t.Errorf("parseID(%q) = %T, %q, %v; want the client of %s and the server's id", id, h, plain, err, info.ID)
	}

	for _, bad := range []string{"ffffffff:t1", info.ID + ":", ""} {
		_, _, err := r.parseID(bad)
		if code, params := codeOf(err); code != "remote.bad_target" || params["target"] != bad {
			t.Errorf("parseID(%q) = %v, want remote.bad_target {target}", bad, err)
		}
	}
}
