package daemon

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
)

// The kernel's boot id goes in the daemon's HELLO, so a client tells "the
// server restarted" (a new boot id) from "the daemon restarted" (the same
// boot id, a new pid and start) (arch 002, C4 *Lifetime*, FR-20).

const (
	// linuxBootIDPath is the kernel's random id of this boot.
	linuxBootIDPath = "/proc/sys/kernel/random/boot_id"
	// sysctlPath is macOS's sysctl; a daemon started detached may have no
	// /usr/sbin on its PATH, so it is named in full.
	sysctlPath = "/usr/sbin/sysctl"
)

// bootSource reads the boot id; its reads are seams, so tests feed it
// captured outputs.
type bootSource struct {
	goos     string
	readFile func(name string) ([]byte, error)
	// sysctl is the output of `sysctl -n kern.boottime`.
	sysctl func() ([]byte, error)
}

// systemBoot reads this machine's boot id.
var systemBoot = bootSource{
	goos:     runtime.GOOS,
	readFile: os.ReadFile,
	sysctl: func() ([]byte, error) {
		return exec.Command(sysctlPath, "-n", "kern.boottime").Output() // #nosec G204 -- fixed argv
	},
}

// read is the boot id: the Linux kernel's boot_id, or macOS's boot time as
// "<sec>.<usec>". Both stay the same until the machine boots again.
func (s bootSource) read() (string, error) {
	switch s.goos {
	case "linux":
		b, err := s.readFile(linuxBootIDPath)
		if err != nil {
			return "", fmt.Errorf("boot id: %w", err)
		}
		return parseLinuxBootID(b)
	case "darwin":
		out, err := s.sysctl()
		if err != nil {
			return "", fmt.Errorf("boot id: sysctl kern.boottime: %w", err)
		}
		return parseBootTime(out)
	default:
		return "", fmt.Errorf("boot id: not known on %s", s.goos)
	}
}

var linuxBootID = regexp.MustCompile(`^[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}$`)

// parseLinuxBootID is the UUID in /proc/sys/kernel/random/boot_id, lower
// case, without its newline.
func parseLinuxBootID(b []byte) (string, error) {
	id := strings.ToLower(strings.TrimSpace(string(b)))
	if !linuxBootID.MatchString(id) {
		return "", fmt.Errorf("boot id: %q is not a UUID", id)
	}
	return id, nil
}

// bootTime matches what `sysctl kern.boottime` prints on macOS, with or
// without -n: "{ sec = 1765612800, usec = 123456 } Sat Dec 13 08:00:00 2025".
var bootTime = regexp.MustCompile(`\{\s*sec\s*=\s*(\d+),\s*usec\s*=\s*(\d+)\s*\}`)

// parseBootTime is macOS's boot time as "<sec>.<usec>" (usec six digits).
// Only the struct is read: the date after it is local time, which a
// timezone change would move.
func parseBootTime(out []byte) (string, error) {
	m := bootTime.FindSubmatch(out)
	if m == nil {
		return "", fmt.Errorf("boot id: no boot time in %q", strings.TrimSpace(string(out)))
	}
	sec, err := strconv.ParseUint(string(m[1]), 10, 64)
	if err != nil {
		return "", fmt.Errorf("boot id: sec: %w", err)
	}
	usec, err := strconv.ParseUint(string(m[2]), 10, 32)
	if err != nil || usec >= 1_000_000 {
		return "", errors.Join(fmt.Errorf("boot id: usec %s out of range", m[2]), err)
	}
	if sec == 0 {
		return "", errors.New("boot id: boot time is zero")
	}
	return fmt.Sprintf("%d.%06d", sec, usec), nil
}
