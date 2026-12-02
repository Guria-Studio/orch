package main

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"
)

// A terminal is a login shell in one of the added folders: what it prints
// comes back as events, what is typed goes in; any other folder is refused.
func TestTerminal(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(os.Getenv("HOME"), ".config"))
	t.Setenv("SHELL", "/bin/sh")
	dir := t.TempDir()
	p := newProjects(Settings{})
	defer func() { _ = p.ServiceShutdown() }()
	if err := p.Add(dir); err != nil {
		t.Fatal(err)
	}

	var mu sync.Mutex
	var out strings.Builder
	exited := make(chan struct{}, 1)
	terms := &Terminals{projects: p, emit: func(_ string, data any) {
		e := data.(TerminalEvent)
		if e.Exit {
			exited <- struct{}{}
			return
		}
		b, _ := base64.StdEncoding.DecodeString(e.Data)
		mu.Lock()
		out.Write(b)
		mu.Unlock()
	}}
	defer func() { _ = terms.ServiceShutdown() }()

	if _, err := terms.Open(t.TempDir(), 80, 24); err == nil {
		t.Error("Open in a folder that was not added was accepted")
	}

	id, err := terms.Open(dir, 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	if err := terms.Resize(id, 100, 30); err != nil {
		t.Errorf("Resize: %v", err)
	}
	if err := terms.Write(id, "echo in-$(basename \"$PWD\")-$((40+2))\n"); err != nil {
		t.Fatal(err)
	}
	want := "in-" + filepath.Base(dir) + "-42"
	deadline := time.Now().Add(10 * time.Second)
	for {
		mu.Lock()
		got := out.String()
		mu.Unlock()
		if strings.Contains(got, want) {
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("output never had %q; got %q", want, got)
		}
		time.Sleep(20 * time.Millisecond)
	}

	if err := terms.Write(id, "exit\n"); err != nil {
		t.Fatal(err)
	}
	select {
	case <-exited:
	case <-time.After(10 * time.Second):
		t.Fatal("no exit event after exit")
	}
	if err := terms.Write(id, "x"); err == nil {
		t.Error("Write to a closed terminal was accepted")
	}
}
