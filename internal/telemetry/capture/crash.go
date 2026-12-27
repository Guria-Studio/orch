package capture

import (
	"bytes"
	"encoding/json"
	"io"
	"os"
	"path/filepath"
	"runtime/debug"
	"strings"
	"syscall"
	"time"

	"github.com/Guria-Studio/orch/internal/telemetry"
	"github.com/Guria-Studio/orch/internal/telemetry/report"
)

// A crash file is one process's: a line of JSON about it, then what the runtime
// writes when it dies. The process holds a lock on it for as long as it lives,
// which is how another tells whether it may be read. It holds paths, so it is
// never sent: it becomes a report or is deleted.
const (
	crashExt = ".crash"
	newExt   = ".new" // not locked yet, or left by a process that died first
	maxCrash = 1 << 20
	// unanswered is how long a server's crash is good for: it waits that long
	// for the person's answer, which its daemon learns only after it starts.
	unanswered = 24 * time.Hour
)

type header struct {
	Component report.Component `json:"component,omitempty"`
	Version   string           `json:"version,omitempty"`
	Projects  []project        `json:"projects"`
}

type crashFile struct{ f *os.File }

// openCrash makes this process's crash file and hands it to the runtime, nil
// when the disk does not let it. The runtime keeps a duplicate that programs
// started from here do not inherit, and still writes the crash to stderr.
func openCrash(dir string, h header) *crashFile {
	if !report.Usable(dir) {
		return nil
	}
	dir = filepath.Join(dir, telemetry.DataDir, telemetry.CrashDir)
	if os.MkdirAll(dir, 0o700) != nil {
		return nil
	}
	f, err := os.CreateTemp(dir, "*"+newExt) // 0600
	if err != nil {
		return nil
	}
	c := &crashFile{f}
	name := strings.TrimSuffix(f.Name(), newExt) + crashExt
	if flock(f) != nil || !c.add(h) || os.Rename(f.Name(), name) != nil || debug.SetCrashOutput(f, debug.CrashOptions{}) != nil {
		_ = os.Remove(f.Name())
		_ = os.Remove(name)
		_ = f.Close()
		return nil
	}
	return c
}

func (c *crashFile) add(h header) bool {
	if c == nil {
		return false
	}
	line, err := json.Marshal(h)
	if err != nil {
		return false
	}
	_, err = c.f.Write(append(line, '\n'))
	return err == nil
}

// close is the end of a process that did not crash.
func (c *crashFile) close() {
	if c == nil {
		return
	}
	_ = debug.SetCrashOutput(nil, debug.CrashOptions{})
	// The name it has now; if reports were turned off it is gone already.
	_ = os.Remove(strings.TrimSuffix(c.f.Name(), newExt) + crashExt)
	_ = c.f.Close()
}

func flock(f *os.File) error {
	return syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB) // #nosec G115 -- a file descriptor fits an int
}

// collect reads what processes that are gone left, queues the crashes that may
// be reported, and deletes every file it read, whatever came of it.
func (p *process) collect() {
	if !report.Usable(p.dir) {
		return
	}
	dir := filepath.Join(p.dir, telemetry.DataDir, telemetry.CrashDir)
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	for _, entry := range entries {
		p.collectFile(filepath.Join(dir, entry.Name()))
	}
}

func (p *process) collectFile(name string) {
	// Not through a link, and not waiting on a pipe.
	f, err := os.OpenFile(name, os.O_RDONLY|syscall.O_NOFOLLOW|syscall.O_NONBLOCK, 0) // #nosec G304 -- a file of the crash folder
	if err != nil {
		_ = os.Remove(name)
		return
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil || flock(f) != nil { // its process is alive
		return
	}
	// Just made, and about to be locked.
	if strings.HasSuffix(name, newExt) && time.Since(info.ModTime()) < time.Minute {
		return
	}
	keep := false
	defer func() {
		if !keep {
			_ = os.Remove(name)
		}
	}()
	// One that others could write may say anything.
	if !strings.HasSuffix(name, crashExt) || !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 {
		return
	}
	data, err := io.ReadAll(io.LimitReader(f, maxCrash))
	if err != nil {
		return
	}
	var about header
	for len(data) > 0 && data[0] == '{' {
		line, rest, _ := bytes.Cut(data, []byte("\n"))
		var h header
		if json.Unmarshal(line, &h) != nil {
			return
		}
		if h.Version != "" {
			about.Component, about.Version = h.Component, h.Version
		}
		about.Projects = append(about.Projects, h.Projects...)
		data = rest
	}
	// A dump asked for with a signal is no crash.
	data = append([]byte("\n"), data...)
	if !bytes.Contains(data, []byte("\npanic: ")) && !bytes.Contains(data, []byte("\nfatal error: ")) {
		return
	}
	// A server's crash is a day's, whatever the answer.
	if about.Component == report.Server && time.Since(info.ModTime()) >= unanswered {
		return
	}
	if _, reason := p.conditions(about.Projects); reason == telemetry.ReasonNoNotice || reason == telemetry.ReasonConnectedSilent {
		// Whoever reads it: another command of a server must not delete what
		// its daemon is waiting to hear about.
		keep = about.Component == report.Server
		return
	}
	kind, stack := report.ParseCrash(data)
	p.queue(about.Version, about.Projects, report.Failure{Component: about.Component, Kind: kind, Stack: stack})
}
