// Package appupdate is the desktop app's self-update without its window: the
// state file, the download, what is kept, the checks an app must pass, whether
// this app can replace itself and when to download
// (docs/arch/008-desktop-auto-update.md). It is here, not in desktop/, so that
// `go test ./...` runs its tests; desktop/update*.go joins it to the app.
package appupdate

import (
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"sync"
	"time"

	"github.com/Guria-Studio/orch/internal/update"
)

// State is updates/state.json.
type State struct {
	CheckedAt  time.Time `json:"checkedAt,omitzero"`
	TriedAt    time.Time `json:"triedAt,omitzero"`
	CheckError string    `json:"checkError,omitempty"`
	// Round counts the requests answered "no manifest".
	Round    *Round           `json:"round,omitempty"`
	Manifest *update.Manifest `json:"manifest,omitempty"`
	// Staging is the wails-update-* folder beside the app that this app saw
	// appear under its own download: the only one it may ever delete.
	Staging string       `json:"staging,omitempty"`
	Ready   *ReadyUpdate `json:"ready,omitempty"`
	// InstallAtQuit is the version the person said to install at quit, which
	// counts when nothing installs by itself (the download switch off).
	InstallAtQuit string `json:"installAtQuit,omitempty"`
	// InstallError is why the ready update was not installed, for Settings.
	InstallError *InstallError `json:"installError,omitempty"`
	// Ran is the version of the app that last started, to say once that it
	// was updated.
	Ran string `json:"ran,omitempty"`
	// Builds is what came of each archive, by its sha256.
	Builds map[string]Build `json:"builds,omitempty"`
}

// Round is one day's requests answered "no manifest".
type Round struct {
	Start time.Time `json:"start"`
	Tries int       `json:"tries"`
}

// ReadyUpdate is the verified app waiting in updates/<version>.
type ReadyUpdate struct {
	Version string `json:"version"`
	SHA256  string `json:"sha256"`
}

// InstallError is an install that did not happen.
type InstallError struct {
	Version string `json:"version"`
	// Reason is install, disk, a check or an eligibility code.
	Reason string    `json:"reason"`
	At     time.Time `json:"at"`
	// Needs is the macOS version wanted, for CheckSystem.
	Needs string `json:"needs,omitempty"`
}

// Build is the history of one archive.
type Build struct {
	NetworkFailures int `json:"networkFailures,omitempty"`
	// RetryAfter is when an automatic try may follow a network failure.
	RetryAfter time.Time `json:"retryAfter,omitzero"`
	// Refused is the check that refused it; final.
	Refused string `json:"refused,omitempty"`
	// NeedsSystem is the oldest macOS it runs on, when this one is older: no
	// ban, Policy compares it with the system's.
	NeedsSystem string `json:"needsSystem,omitempty"`
	// Unanswered is the check that gave no answer last time: tried again at
	// the next daily check, UnansweredTries times at most.
	Unanswered      string `json:"unanswered,omitempty"`
	UnansweredTries int    `json:"unansweredTries,omitempty"`
	Cancelled       bool   `json:"cancelled,omitempty"`
	InstallFailures int    `json:"installFailures,omitempty"`
	// InstallUnanswered counts the days on which installing it got no answer
	// (a tool or the new version killed or over its time), the last one
	// counted at InstallUnansweredAt. No ban: the person asking starts again.
	InstallUnanswered   int       `json:"installUnanswered,omitempty"`
	InstallUnansweredAt time.Time `json:"installUnansweredAt,omitzero"`
	// SelfCheckSilent says the last of them was the new version not answering.
	SelfCheckSilent bool `json:"selfCheckSilent,omitempty"`
}

// Store is the one way to state.json: every writer changes it through Update,
// so none writes back what another has changed since it read. A file lock
// does the same between two processes.
type Store struct {
	// Dir is the updates folder; nothing is made in it until something is
	// written.
	Dir func() (string, error)
	// Write replaces a file atomically.
	Write func(path string, data []byte) error

	mu sync.Mutex
	// unsaved holds the state while the disk refuses it.
	unsaved *State
	err     error
}

const stateFile = "state.json"

// Read is the state as it stands. An unreadable file is an empty state.
func (s *Store) Read() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.read()
}

// Err is why the last Update could not be saved, nil when it was.
func (s *Store) Err() error {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.err
}

// Update changes the state with fn and saves it. When the disk refuses it,
// the change is kept in memory and the error returned.
func (s *Store) Update(fn func(*State)) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	var unlock func()
	dir, err := s.Dir()
	if err == nil {
		err = PrivateDir(dir)
	}
	if err == nil {
		unlock, err = lockFile(filepath.Join(dir, "state.lock"), true)
	}
	if unlock != nil {
		defer unlock()
	}
	st := s.read()
	fn(&st)
	if err == nil {
		var data []byte
		if data, err = json.Marshal(st); err == nil {
			err = s.Write(filepath.Join(dir, stateFile), data)
		}
	}
	s.err, s.unsaved = err, nil
	if err != nil {
		s.unsaved = &st
		return fmt.Errorf("saving the update state: %w", err)
	}
	return nil
}

// read returns a copy the caller may change; s.mu is held.
func (s *Store) read() State {
	var data []byte
	var err error
	if s.unsaved != nil {
		data, err = json.Marshal(s.unsaved)
	} else {
		var dir string
		if dir, err = s.Dir(); err == nil {
			data, err = os.ReadFile(filepath.Join(dir, stateFile)) // #nosec G304 -- the app's own state file
		}
	}
	var st State
	if err == nil {
		err = json.Unmarshal(data, &st)
	}
	if err != nil {
		if !errors.Is(err, fs.ErrNotExist) {
			log.Printf("appupdate: starting afresh: %v", err)
		}
		return State{}
	}
	// Other programs can write the file: what it offers is checked again.
	if st.Manifest != nil && st.Manifest.Validate() != nil {
		st.Manifest = nil
	}
	if st.Ready != nil && !canonical(st.Ready.Version) {
		st.Ready = nil
	}
	return st
}

// canonical reports whether v is a release tag in its one spelling, which is
// also what makes it safe as a folder's name.
func canonical(v string) bool {
	return releaseName.MatchString(v) && update.IsRelease(v)
}

// PrivateDir makes dir, or takes the one there, readable by this user only. A
// link or a file in its place is refused.
func PrivateDir(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	info, err := os.Lstat(dir)
	if err != nil {
		return err
	}
	if !info.IsDir() {
		return fmt.Errorf("%s is not a folder", dir)
	}
	return os.Chmod(dir, 0o700) // #nosec G302 -- a folder needs its x bit
}
