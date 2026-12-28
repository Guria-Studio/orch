package cli

import (
	"net"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/telemetry"
	"github.com/Guria-Studio/orch/internal/workspace/daemon"
)

// A daemon that hangs is waited for no longer than asked, and is no
// permission: the file's own does not stand while a connected computer may
// have said no.
func TestADaemonThatHangsIsNoPermission(t *testing.T) {
	home, err := os.MkdirTemp("/tmp", "oh") // short enough for the socket
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(home) })
	t.Setenv("HOME", home)
	token := daemon.TokenPath(home)
	if err := os.MkdirAll(filepath.Dir(token), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(token, []byte("t"), 0o600); err != nil {
		t.Fatal(err)
	}
	ln, err := net.Listen("unix", daemon.SocketPath(home)) // nothing ever answers
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ln.Close() })

	c := telemetry.Conditions{
		Choice:      telemetry.Choice{NoticeVersion: telemetry.NoticeVersion},
		Destination: "https://key@collector.example/1", Release: true,
	}
	start := time.Now()
	got := withConnected(c, 100*time.Millisecond)
	if took := time.Since(start); took > 400*time.Millisecond {
		t.Errorf("took %v", took)
	}
	// Its own reason: the notice was seen, and is not asked for again.
	if _, why := telemetry.MaySend(got); why != telemetry.ReasonConnectedSilent || got.Text(why) == "" {
		t.Errorf("reason %q", why)
	}
}

// No daemon is no hang: the file decides.
func TestNoDaemonLeavesTheFileToDecide(t *testing.T) {
	t.Setenv("HOME", t.TempDir())
	c := telemetry.Conditions{
		Choice:      telemetry.Choice{NoticeVersion: telemetry.NoticeVersion},
		Destination: "https://key@collector.example/1", Release: true,
	}
	if may, why := telemetry.MaySend(withConnected(c, time.Second)); !may {
		t.Errorf("may not: %q", why)
	}
}
