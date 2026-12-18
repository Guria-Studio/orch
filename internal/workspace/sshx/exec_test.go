package sshx

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"os/exec"
	"os/signal"
	"syscall"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/workspace/daemon"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// TestMain is the test binary re-exec pattern of the daemon package: the
// exec dialer runs this binary as `orch workspace attach --stdio`, and the
// attach starts it again as `orch workspace serve` (daemon.StartServe), so
// with those arguments it does what orch would.
func TestMain(m *testing.M) {
	switch {
	case len(os.Args) == 4 && os.Args[1] == "workspace" && os.Args[2] == "attach" && os.Args[3] == "--stdio":
		os.Exit(childAttach())
	case len(os.Args) == 3 && os.Args[1] == "workspace" && os.Args[2] == "serve":
		os.Exit(childServe())
	}
	os.Exit(m.Run())
}

func childAttach() int {
	home, err := os.UserHomeDir()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, syscall.SIGHUP, os.Interrupt)
	defer stop()
	if err := daemon.AttachOrStart(ctx, daemon.SocketPath(home), daemon.TokenPath(home), daemon.StartServe(home), os.Stdin, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

func childServe() int {
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGTERM, os.Interrupt)
	defer stop()
	lg := log.New(os.Stderr, "orch workspace: ", log.LstdFlags)
	if err := daemon.Serve(ctx, daemon.Options{Version: "v0.0.0-test", Logf: lg.Printf}); err != nil {
		lg.Print(err)
		return 1
	}
	return 0
}

// shortHome is a fresh home whose socket path fits sun_path (104 bytes on
// macOS), which t.TempDir's often does not.
func shortHome(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "sxh")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

// stopDaemon ends, at cleanup, the detached daemon pid and waits until it is
// gone, so the home is not removed under it. It is not this process's child
// (the attach started it in a session of its own), so it is watched, not
// reaped.
func stopDaemon(t *testing.T, pid int) {
	t.Helper()
	t.Cleanup(func() {
		if err := syscall.Kill(pid, syscall.SIGTERM); err != nil {
			if !errors.Is(err, syscall.ESRCH) {
				t.Errorf("stop the daemon %d: %v", pid, err)
			}
			return
		}
		tick := time.NewTicker(10 * time.Millisecond)
		defer tick.Stop()
		deadline, cancel := context.WithTimeout(context.Background(), testTimeout)
		defer cancel()
		for syscall.Kill(pid, 0) == nil {
			select {
			case <-tick.C:
			case <-deadline.Done():
				t.Errorf("the daemon %d did not exit after SIGTERM", pid)
				_ = syscall.Kill(pid, syscall.SIGKILL)
				return
			}
		}
	})
}

func TestExecDialerReachesADaemonAndExchangesHello(t *testing.T) {
	home := shortHome(t)
	t.Setenv("HOME", home) // the attach and the daemon it starts inherit it
	t.Setenv("SHELL", "/bin/sh")
	t.Setenv("HISTFILE", "")

	d := NewExecDialer(ExecOptions{})
	rwc, err := d.Dial(ctxT(t), "local")
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	t.Cleanup(func() { _ = rwc.Close() })

	type helloOrErr struct {
		h   wire.ServerHello
		err error
	}
	got := make(chan helloOrErr, 1)
	go func() {
		h, err := wire.ReadServerHello(rwc)
		got <- helloOrErr{h, err}
	}()
	r := await(t, got, "the daemon's HELLO through the attach")
	if r.err != nil {
		t.Fatalf("server HELLO: %v; the attach's stderr:\n%s", r.err, rwc.(*Proc).Stderr())
	}
	stopDaemon(t, r.h.PID)
	if r.h.Home != home || r.h.PID == 0 || r.h.PID == os.Getpid() {
		t.Errorf("HELLO = %+v, want a daemon of its own on %s", r.h, home)
	}
	if err := wire.WriteHello(rwc, wire.ClientHello{Proto: wire.ProtoV1, Client: "test"}); err != nil {
		t.Fatalf("client HELLO: %v", err)
	}

	c := wire.NewConn(rwc, wire.Client)
	t.Cleanup(func() { _ = c.Close() })
	if err := c.Call(ctxT(t), wire.MethodHostInfo, nil, nil); err != nil {
		t.Errorf("host.info after the HELLOs: %v", err)
	}
}

func TestExecDialerReportsAnAttachThatExits(t *testing.T) {
	// `false` exits 1 at once without a byte on stdout.
	path, err := exec.LookPath("false")
	if err != nil {
		t.Skip("no false on PATH")
	}
	d := NewExecDialer(ExecOptions{Path: path})
	if rwc, err := d.Dial(ctxT(t), "local"); err == nil {
		_ = rwc.Close()
		t.Fatal("Dial succeeded")
	}
}
