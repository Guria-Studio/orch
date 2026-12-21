package daemon

import (
	"encoding/binary"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"testing"
	"time"
)

// #819: run.start sets a run's argv[0] to "orch", which is all
// `ps -o comm` shows on macOS, so the GC saw no path for the run and
// deleted the version it runs from. The real executable path must be read
// whatever argv[0] says.
func TestGCKeepsVersionOfProcessWithBareArgv0(t *testing.T) {
	bin := binFixture(t, t.TempDir())
	exe := filepath.Join(bin, keyA, "orch")
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	copyFile(t, self, exe)
	// Back to A's install time, so A stays the oldest key and is not kept
	// as the previous one.
	old := time.Now().Add(-10 * time.Hour)
	for _, p := range []string{exe, filepath.Dir(exe)} {
		if err := os.Chtimes(p, old, old); err != nil {
			t.Fatal(err)
		}
	}
	cmd := exec.Command(exe) // #nosec G204 -- a copy of this test binary in a temp dir
	cmd.Args[0] = "orch"     // as local.Runs.Start does
	cmd.Env = append(os.Environ(), idleChildEnv+"=1")
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	exited := make(chan struct{})
	go func() {
		_ = cmd.Wait() // reaped at cleanup, or early if it failed to stay up
		close(exited)
	}()
	t.Cleanup(func() {
		_ = cmd.Process.Kill()
		<-exited
	})

	collect(t, bin, runningExes)
	select {
	case <-exited:
		t.Fatalf("the process ended before the GC looked (%v): the test proves nothing", cmd.ProcessState)
	default:
	}
	if got, want := entries(t, bin), []string{keyA, keyC, keyD, currentLink}; !reflect.DeepEqual(got, want) {
		t.Fatalf("bin holds %v, want %v: the GC removed the version a running process uses", got, want)
	}
}

func TestParseProcArgs2(t *testing.T) {
	argc := make([]byte, 4)
	binary.LittleEndian.PutUint32(argc, 3)
	path := "/Users/u/.orch/bin/" + keyA + "/orch"
	buf := append(argc, []byte(path+"\x00\x00\x00\x00orch\x00run\x00--project-root\x00")...)
	if got, ok := parseProcArgs2(buf); !ok || got != path {
		t.Fatalf("parseProcArgs2 = %q, %v; want %q", got, ok, path)
	}
	for _, bad := range [][]byte{nil, {1, 0}, argc, append(argc, 0, 'o', 'r', 'c', 'h', 0), append(argc, "/no/terminator"...)} {
		if got, ok := parseProcArgs2(bad); ok {
			t.Errorf("parseProcArgs2(%q) = %q, want no path", bad, got)
		}
	}
}

func copyFile(t *testing.T, from, to string) {
	t.Helper()
	src, err := os.Open(from) // #nosec G304 -- this test binary
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = src.Close() }()
	dst, err := os.OpenFile(to, os.O_CREATE|os.O_TRUNC|os.O_WRONLY, 0o755) // #nosec G302 G304 -- an executable in a temp dir
	if err != nil {
		t.Fatal(err)
	}
	if _, err := io.Copy(dst, src); err != nil {
		_ = dst.Close()
		t.Fatal(err)
	}
	if err := dst.Close(); err != nil {
		t.Fatal(err)
	}
}
