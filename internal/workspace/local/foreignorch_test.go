package local_test

import (
	"context"
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/daemon"
	"github.com/Guria-Studio/orch/internal/workspace/local"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// F7.2.T6: an orch of another version on the server's PATH is reported.

// fakeOrch writes an executable `orch` into a fresh dir and returns the dir.
func fakeOrch(t *testing.T, body string) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "orch"), []byte("#!/bin/sh\n"+body+"\n"), 0o700); err != nil { // #nosec G306 -- a test fixture that must run
		t.Fatal(err)
	}
	return dir
}

func probe(t *testing.T, pathDir string, timeout time.Duration) *workspace.Notice {
	t.Helper()
	home := t.TempDir() // the login shell finds no profile of the developer's
	return local.ForeignOrch(context.Background(), local.ForeignOrchOptions{
		Home:    home,
		Version: "v0.30.0",
		Shell:   "/bin/sh",
		Environ: []string{"HOME=" + home, "PATH=" + pathDir + ":/usr/bin:/bin"},
		Timeout: timeout,
	})
}

func TestForeignOrchOfAnotherVersionIsReported(t *testing.T) {
	dir := fakeOrch(t, `echo "orch version v0.12.0"`)
	n := probe(t, dir, 5*time.Second)
	if n == nil {
		t.Fatal("no notice")
	}
	if n.Code != "remote.foreign_orch" || n.Params["version"] != "v0.12.0" {
		t.Fatalf("notice = %+v", n)
	}
	if filepath.Base(n.Params["path"]) != "orch" || filepath.Base(filepath.Dir(n.Params["path"])) != filepath.Base(dir) {
		t.Fatalf("path = %q, want the orch in %s", n.Params["path"], dir)
	}
}

func TestForeignOrchOfTheSameVersionIsNotReported(t *testing.T) {
	dir := fakeOrch(t, `echo "orch version v0.30.0"`)
	if n := probe(t, dir, 5*time.Second); n != nil {
		t.Fatalf("notice = %+v", n)
	}
}

func TestNoOrchOnPathIsNotReported(t *testing.T) {
	if n := probe(t, t.TempDir(), 5*time.Second); n != nil {
		t.Fatalf("notice = %+v", n)
	}
}

func TestForeignOrchThatHangsIsNotReported(t *testing.T) {
	dir := fakeOrch(t, `exec sleep 30`)
	start := time.Now()
	if n := probe(t, dir, 300*time.Millisecond); n != nil {
		t.Fatalf("notice = %+v", n)
	}
	if d := time.Since(start); d > 10*time.Second {
		t.Fatalf("probe took %v", d)
	}
}

func TestOrchUnderTheInstallDirIsNotForeign(t *testing.T) {
	home := t.TempDir()
	bin := filepath.Join(home, ".orch", "bin", "abc")
	if err := os.MkdirAll(bin, 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(bin, "orch"), []byte("#!/bin/sh\necho v0.1.0\n"), 0o700); err != nil { // #nosec G306 -- a test fixture that must run
		t.Fatal(err)
	}
	n := local.ForeignOrch(context.Background(), local.ForeignOrchOptions{
		Home: home, Version: "v0.30.0", Shell: "/bin/sh",
		Environ: []string{"HOME=" + home, "PATH=" + bin + ":/usr/bin:/bin"},
	})
	if n != nil {
		t.Fatalf("notice = %+v", n)
	}
}

func TestHostInfoCarriesTheForeignOrchNotice(t *testing.T) {
	want := &workspace.Notice{Code: "remote.foreign_orch", Params: map[string]string{"path": "/tmp/x/orch", "version": "v0.12.0"}}
	home := t.TempDir()
	d, err := daemon.New(daemon.Options{
		Home: home, Version: "v0.30.0", Logf: t.Logf,
		Foreign: func(context.Context) *workspace.Notice { return want },
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	srv, cli := net.Pipe()
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { defer close(done); _ = d.ServeConn(ctx, srv) }()
	t.Cleanup(func() { cancel(); _ = cli.Close(); <-done })

	_ = cli.SetDeadline(time.Now().Add(10 * time.Second))
	if _, err := wire.ReadServerHello(cli); err != nil {
		t.Fatal(err)
	}
	if err := wire.WriteHello(cli, wire.ClientHello{Proto: wire.ProtoV1, Client: "test"}); err != nil {
		t.Fatal(err)
	}
	_ = cli.SetDeadline(time.Time{})
	c := wire.NewConn(cli, wire.Client)
	var info workspace.HostInfo
	cctx, ccancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer ccancel()
	if err := c.Call(cctx, wire.MethodHostInfo, nil, &info); err != nil {
		t.Fatal(err)
	}
	found := false
	for _, n := range info.Notices {
		if n.Code == want.Code && n.Params["path"] == "/tmp/x/orch" && n.Params["version"] == "v0.12.0" {
			found = true
		}
	}
	if !found {
		t.Fatalf("notices = %+v", info.Notices)
	}
}
