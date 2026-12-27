package report

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"io/fs"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"time"

	"github.com/Guria-Studio/orch/internal/telemetry"
)

// What is kept under the caller's directory, beside the names in
// internal/telemetry.
const (
	stateFile = "state.json"
	queueLock = "lock"      // held while the files are read or written
	sendLock  = "send.lock" // held while one process sends
)

const (
	maxQueued   = 20
	maxPerDay   = 20
	maxAge      = 7 * 24 * time.Hour
	day         = 24 * time.Hour
	maxAttempts = 5       // answers other than 2xx before a report is dropped
	maxFile     = 1 << 16 // no file of this package's is near it
	lockWait    = 500 * time.Millisecond
)

// Reporter queues and sends the reports of one orch.
type Reporter struct {
	Dir       string // ~/.orch
	InstallID string // telemetry.InstallID(); Flush sends nothing without one
	Version   string // the running orch's
	// Projects are the folders a queued failure happened in. They are kept
	// only to ask about them again before sending, and never sent.
	Projects []string
	// Still, when set, is asked again by Queue once it holds the queue: the
	// person may have said no since the caller asked.
	Still func() Permission
	// Every is the least time between two Flushes that send; zero is none.
	Every time.Duration
	// Timeout bounds a whole Flush; 2s when zero.
	Timeout time.Duration
	// Now and Transport are for tests; nil is the clock and the default.
	Now       func() time.Time
	Transport http.RoundTripper
}

type record struct {
	Queued   time.Time `json:"queued"`
	Attempts int       `json:"attempts"`
	Projects []string  `json:"projects,omitempty"`
	Event    event     `json:"event"`
}

type state struct {
	NotBefore time.Time `json:"notBefore"` // no sending until then
	Flushed   time.Time `json:"flushed"`   // when a Flush last tried
	Recent    []seen    `json:"recent"`    // queued in the last day
}

type seen struct {
	Key string    `json:"key"`
	At  time.Time `json:"at"`
}

func (r Reporter) now() time.Time {
	if r.Now != nil {
		return r.Now()
	}
	return time.Now()
}

func (r Reporter) path(elem ...string) string {
	return filepath.Join(append([]string{r.Dir, telemetry.DataDir}, elem...)...)
}

// Queue keeps a report of f to be sent, and says whether it did. It does not
// without permission, for an error already seen today, past the day's limit, or
// when the disk does not let it; none of those is the caller's problem.
func (r Reporter) Queue(may Permission, f Failure) bool {
	if !bool(may) || r.Dir == "" || !Usable(r.Dir) {
		return false
	}
	now := r.now()
	e, err := newEvent(f, r.Version, now)
	if err != nil {
		return false
	}
	if _, ok := e.envelope(); !ok {
		return false
	}
	if os.MkdirAll(r.path(telemetry.QueueDir), 0o700) != nil {
		return false
	}
	unlock, err := lock(r.path(queueLock), lockWait)
	if err != nil {
		return false
	}
	defer unlock()
	if r.Still != nil && !bool(r.Still()) {
		return false
	}

	st := r.state()
	// A clock set back must not hold an error off for longer than a day.
	st.Recent = slices.DeleteFunc(st.Recent, func(s seen) bool { return now.Sub(s.At).Abs() >= day })
	key := e.Fingerprint[0]
	if len(st.Recent) >= maxPerDay || slices.ContainsFunc(st.Recent, func(s seen) bool { return s.Key == key }) {
		return false
	}
	st.Recent = append(st.Recent, seen{key, now})
	if r.writeJSON(r.path(stateFile), st) != nil {
		return false
	}
	for q := r.pending(); len(q) >= maxQueued; q = q[1:] {
		_ = os.Remove(r.file(q[0]))
	}
	rec := record{Queued: now, Projects: r.Projects, Event: e}
	return r.writeJSON(r.file(rec), rec) == nil
}

func (r Reporter) file(rec record) string {
	return r.path(telemetry.QueueDir, rec.Event.EventID+".json")
}

// state reads the limits; a file that cannot be read starts them again.
func (r Reporter) state() state {
	var st state
	if readJSON(r.path(stateFile), &st) != nil {
		return state{}
	}
	return st
}

// pending is the queue, oldest first. It removes everything else there is in
// the folder: what expired, failed too often, or is not a report of ours.
func (r Reporter) pending() []record {
	entries, err := os.ReadDir(r.path(telemetry.QueueDir))
	if err != nil {
		return nil
	}
	now := r.now()
	var out []record
	for _, entry := range entries {
		var rec record
		file := r.path(telemetry.QueueDir, entry.Name())
		age := time.Duration(0)
		err := readJSON(file, &rec)
		if err == nil {
			age = now.Sub(rec.Queued)
		}
		if err != nil || !rec.Event.valid() || file != r.file(rec) || rec.Attempts >= maxAttempts ||
			age > maxAge || age < -day {
			_ = os.Remove(file)
			continue
		}
		out = append(out, rec)
	}
	slices.SortStableFunc(out, func(a, b record) int { return a.Queued.Compare(b.Queued) })
	return out
}

func readJSON(file string, v any) error {
	info, err := os.Lstat(file)
	if err != nil {
		return err
	}
	if !info.Mode().IsRegular() || info.Size() > maxFile {
		return errors.New("not a file of ours")
	}
	b, err := os.ReadFile(file) // #nosec G304 -- a file of this package's folder
	if err != nil {
		return err
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return err
	}
	if _, err := d.Token(); err != io.EOF {
		return errors.New("more than one value")
	}
	return nil
}

func (r Reporter) writeJSON(file string, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return err
	}
	return writeFile(file, b)
}

// writeFile writes file whole or not at all, mode 0600. A temporary one left
// behind in the queue is removed by pending.
func writeFile(file string, b []byte) error {
	f, err := os.CreateTemp(filepath.Dir(file), "*.tmp") // 0600
	if err != nil {
		return err
	}
	_, err = f.Write(b)
	if err = errors.Join(err, f.Close()); err == nil {
		err = os.Rename(f.Name(), file)
	}
	if err != nil {
		_ = os.Remove(f.Name())
	}
	return err
}

// LastSent is the exact bytes of the last report that left this computer.
func LastSent(dir string) ([]byte, error) {
	return os.ReadFile(filepath.Join(dir, telemetry.DataDir, telemetry.LastSentFile)) // #nosec G304 -- fixed names under the caller's folder
}

// Usable reports whether the data folder under dir is one to work in. A link is
// not: what is written there, and deleted, would be somewhere else.
func Usable(dir string) bool {
	info, err := os.Lstat(filepath.Join(dir, telemetry.DataDir))
	return errors.Is(err, fs.ErrNotExist) || err == nil && info.IsDir()
}

// InstallID is the install number, made only if may still says so with the
// queue held, so that a no given meanwhile does not bring one back.
func InstallID(dir string, may func() Permission) (string, bool) {
	unlock, err := lock(filepath.Join(dir, telemetry.DataDir, queueLock), lockWait)
	if err != nil {
		return "", false
	}
	defer unlock()
	if !may() {
		return "", false
	}
	id, err := telemetry.InstallID()
	return id, err == nil
}

// Remove deletes the named files and folders under dir while no report is being
// queued. It deletes nothing through a data folder that is a link.
func Remove(dir string, names ...string) error {
	if dir == "" {
		return nil
	}
	usable := Usable(dir)
	// Without the lock it still deletes: turning reports off comes first.
	if usable {
		if unlock, err := lock(filepath.Join(dir, telemetry.DataDir, queueLock), lockWait); err == nil {
			defer unlock()
		}
	}
	var errs []error
	for _, name := range names {
		if !usable && name != telemetry.DataDir && strings.HasPrefix(name, telemetry.DataDir) {
			continue
		}
		errs = append(errs, os.RemoveAll(filepath.Join(dir, name)))
	}
	return errors.Join(errs...)
}

// Delete removes everything this package keeps under dir: the queue, the last
// report sent, the limits and the crash files. also names other files under dir
// that go with them.
func Delete(dir string, also ...string) error {
	// The data folder last: the lock is in it.
	return Remove(dir, append(also, telemetry.DataDir)...)
}
