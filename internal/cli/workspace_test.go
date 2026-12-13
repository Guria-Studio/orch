package cli

import (
	"context"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/workspace/daemon"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// shortSocket is a socket path under os.MkdirTemp: a unix socket path has at
// most 104 bytes on macOS, and t.TempDir's are often longer. The directory
// is 0700 and this user's, as daemon.Listen wants it.
func shortSocket(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("", "orchws")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return filepath.Join(dir, "ws.sock")
}

// startDaemon serves a daemon on socket until the test ends, and checks it
// then drained without an error.
func startDaemon(t *testing.T, socket string) {
	t.Helper()
	d, err := daemon.New(daemon.Options{Socket: socket, Home: t.TempDir(), Version: "test",
		Logf: func(string, ...any) {}})
	if err != nil {
		t.Fatal(err)
	}
	ln, err := daemon.Listen(socket)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- d.ServeListener(ctx, ln) }()
	t.Cleanup(func() {
		cancel()
		if err := <-done; err != nil {
			t.Errorf("the daemon's drain: %v", err)
		}
	})
}

// firstWrite is an io.Writer that closes got on its first Write.
type firstWrite struct {
	once sync.Once
	got  chan struct{}
}

func (w *firstWrite) Write(p []byte) (int, error) {
	w.once.Do(func() { close(w.got) })
	return len(p), nil
}

func TestWorkspaceAttachEndsOnASignalAndTheDaemonGoesOn(t *testing.T) {
	socket := shortSocket(t)
	startDaemon(t, socket)

	// stdin stays open, as the ssh session's does: only the signal (ctx)
	// ends the bridge.
	in, inW := io.Pipe()
	t.Cleanup(func() { _ = inW.Close() }) // lets the copy Attach left behind end
	out := &firstWrite{got: make(chan struct{})}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	ended := make(chan error, 1)
	go func() { ended <- attachWorkspace(ctx, socket, in, out) }()

	<-out.got // the daemon's HELLO came through: the bridge is up
	cancel()
	err := <-ended
	if err == nil || !strings.Contains(err.Error(), "stopped by a signal") {
		t.Fatalf("attach after the signal: %v, want it stopped by a signal", err)
	}

	// The daemon is still there for the next attach.
	nc, err := net.Dial("unix", socket)
	if err != nil {
		t.Fatalf("the daemon is gone after attach was stopped: %v", err)
	}
	t.Cleanup(func() { _ = nc.Close() })
	if err := nc.SetDeadline(time.Now().Add(time.Minute)); err != nil { // a hang guard, not a timing assertion
		t.Fatal(err)
	}
	if _, err := wire.ReadServerHello(nc); err != nil {
		t.Fatalf("no HELLO from the daemon after attach was stopped: %v", err)
	}
}

func TestWorkspaceAttachWithNoDaemonNamesTheSocket(t *testing.T) {
	socket := shortSocket(t)
	err := attachWorkspace(context.Background(), socket, strings.NewReader(""), io.Discard)
	if err == nil {
		t.Fatal("attach with no daemon succeeded")
	}
	if want := "orch workspace attach: no orch workspace daemon on " + socket + ": "; !strings.HasPrefix(err.Error(), want) {
		t.Errorf("error %q, want it to start %q", err, want)
	}
	if strings.Contains(err.Error(), "\n") {
		t.Errorf("error %q is more than one line", err)
	}
}
