package daemon

import (
	"errors"
	"io/fs"
	"runtime"
	"testing"
)

// F5.3.T4: the boot id in HELLO, read through a seam fed captured outputs.

// Captured on a Debian 12 arm64 box: the file ends in a newline.
const capturedLinuxBootID = "3f1c9a52-7d4e-4b0a-9c61-2e8f5d7a1b93\n"

// Captured with `sysctl -n kern.boottime` on macOS 15 (arm64).
const capturedSysctl = "{ sec = 1765612800, usec = 482113 } Sat Dec 13 08:00:00 2025\n"

func fakeBoot(goos, file, sysctl string) bootSource {
	return bootSource{
		goos: goos,
		readFile: func(name string) ([]byte, error) {
			if name != linuxBootIDPath {
				return nil, fs.ErrNotExist
			}
			return []byte(file), nil
		},
		sysctl: func() ([]byte, error) { return []byte(sysctl), nil },
	}
}

func TestTheLinuxBootIDFileParsesToAStableID(t *testing.T) {
	src := fakeBoot("linux", capturedLinuxBootID, "")
	first, err := src.read()
	if err != nil {
		t.Fatal(err)
	}
	if first != "3f1c9a52-7d4e-4b0a-9c61-2e8f5d7a1b93" {
		t.Errorf("boot id = %q", first)
	}
	again, err := src.read()
	if err != nil || again != first {
		t.Errorf("second read = %q, %v; want %q", again, err, first)
	}
	// Upper case (never seen, but harmless) reads as the same id.
	if up, err := parseLinuxBootID([]byte("3F1C9A52-7D4E-4B0A-9C61-2E8F5D7A1B93")); err != nil || up != first {
		t.Errorf("upper case = %q, %v", up, err)
	}
}

func TestACapturedSysctlBootTimeParsesToAStableID(t *testing.T) {
	src := fakeBoot("darwin", "", capturedSysctl)
	first, err := src.read()
	if err != nil {
		t.Fatal(err)
	}
	if first != "1765612800.482113" {
		t.Errorf("boot id = %q", first)
	}
	again, err := src.read()
	if err != nil || again != first {
		t.Errorf("second read = %q, %v; want %q", again, err, first)
	}
	// Without -n, and with the local date in another timezone: the same id.
	withName := "kern.boottime: { sec = 1765612800, usec = 482113 } Sat Dec 13 03:00:00 2025\n"
	if got, err := parseBootTime([]byte(withName)); err != nil || got != first {
		t.Errorf("with the name = %q, %v; want %q", got, err, first)
	}
	// Another boot is another id; a small usec keeps its six digits.
	if got, err := parseBootTime([]byte("{ sec = 1765699200, usec = 7 } Sun Dec 14")); err != nil || got != "1765699200.000007" {
		t.Errorf("another boot = %q, %v", got, err)
	}
}

func TestABadBootIDIsAnErrorNotAnID(t *testing.T) {
	for name, src := range map[string]bootSource{
		"linux, not a uuid":    fakeBoot("linux", "hello\n", ""),
		"linux, empty":         fakeBoot("linux", "", ""),
		"darwin, no struct":    fakeBoot("darwin", "", "sysctl: unknown oid 'kern.boottime'\n"),
		"darwin, usec too big": fakeBoot("darwin", "", "{ sec = 1765612800, usec = 1000000 }"),
		"darwin, zero":         fakeBoot("darwin", "", "{ sec = 0, usec = 0 }"),
		"another os":           fakeBoot("windows", capturedLinuxBootID, capturedSysctl),
	} {
		if id, err := src.read(); err == nil {
			t.Errorf("%s: id %q, want an error", name, id)
		}
	}
	failing := bootSource{goos: "linux", readFile: func(string) ([]byte, error) { return nil, fs.ErrPermission }}
	if _, err := failing.read(); !errors.Is(err, fs.ErrPermission) {
		t.Errorf("unreadable file: %v", err)
	}
}

// The real read works on this machine (Linux or macOS) and the daemon puts
// it in its HELLO.
func TestHelloCarriesThisMachinesBootID(t *testing.T) {
	if runtime.GOOS != "linux" && runtime.GOOS != "darwin" {
		t.Skip("boot id is read on Linux and macOS only")
	}
	want, err := systemBoot.read()
	if err != nil {
		t.Fatalf("reading this machine's boot id: %v", err)
	}
	f := startDaemon(t)
	_, hello := dial(t, f.sock)
	if hello.Boot != want {
		t.Errorf("HELLO boot = %q, want %q", hello.Boot, want)
	}
}
