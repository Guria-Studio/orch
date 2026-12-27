package main

import (
	"context"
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

// The new-release notice (README *Network calls*): the app reads the newest
// release's desktop.json from github.com (update.ManifestURL), about once a
// day. Nothing about the person or their projects is sent. A newer version
// shows a notice with a link to its page: nothing is downloaded or installed.
// ORCH_NO_UPDATE_CHECK and Settings > General > Updates turn it off, and a
// development build never asks. The schedule is here, not in the page: the
// window stays hidden in the tray for days.

const (
	updateFirstCheck = 30 * time.Second
	// updateWake is how often the schedule looks at the clock: a Mac that
	// slept is at most this late.
	updateWake  = 15 * time.Minute
	updateEvery = 24 * time.Hour
	// updateRetry follows a failure, and a release that has no manifest yet,
	// which is asked about updateQuietTries times in updateEvery at most.
	updateRetry      = time.Hour
	updateQuietTries = 4
	updateTimeout    = 10 * time.Second
)

// DesktopUpdate is what the window shows about a newer app.
type DesktopUpdate struct {
	// Current is the app's version.
	Current string `json:"current"`
	// Latest and URL are a newer version and its release page; "" when the
	// app is up to date, nothing was read yet, or the check is off.
	Latest string `json:"latest,omitempty"`
	URL    string `json:"url,omitempty"`
	// Off says why no check runs: "env" (ORCH_NO_UPDATE_CHECK), "setting" or
	// "dev" (a build that is not a release has nothing to compare).
	Off string `json:"off,omitempty"`
	// CheckedAt is when a release was last read (RFC 3339), and CheckFailed
	// whether the latest check failed.
	CheckedAt   string `json:"checkedAt,omitempty"`
	CheckFailed bool   `json:"checkFailed,omitempty"`
	// Pending is a newest release with no manifest yet: its app is still being
	// built, so nothing says the running one is up to date.
	Pending bool `json:"pending,omitempty"`
}

// updateState is updates/state.json: what the checks found and when.
type updateState struct {
	CheckedAt  time.Time `json:"checkedAt,omitzero"`
	TriedAt    time.Time `json:"triedAt,omitzero"`
	CheckError string    `json:"checkError,omitempty"`
	// Round counts the requests answered "no manifest".
	Round    *updateRound     `json:"round,omitempty"`
	Manifest *update.Manifest `json:"manifest,omitempty"`
}

type updateRound struct {
	Start time.Time `json:"start"`
	Tries int       `json:"tries"`
}

// due reports whether the schedule should ask at now.
func (s updateState) due(now time.Time) bool {
	if r := s.Round; r != nil && r.Tries >= updateQuietTries && lessAgo(now, r.Start, updateEvery) {
		return false
	}
	switch {
	case s.CheckError != "" || s.Round != nil:
		return !lessAgo(now, s.TriedAt, updateRetry)
	default:
		return !lessAgo(now, s.CheckedAt, updateEvery)
	}
}

// lessAgo reports whether now is less than d after since. A since in the
// future is a clock that was set back: it holds nothing off.
func lessAgo(now, since time.Time, d time.Duration) bool {
	passed := now.Sub(since)
	return passed >= 0 && passed < d
}

// updateChecker reads the manifest and keeps the answer; tests point it at an
// httptest server, a temporary folder and their own clock.
type updateChecker struct {
	client    update.Client
	url       string
	configDir func() (string, error)
	now       func() time.Time
	// dev is a build without the production tag.
	dev bool

	// asking is held for a whole request, so two never run at once.
	asking sync.Mutex
	// mu guards what follows, and is never held over the network.
	mu      sync.Mutex
	loaded  bool
	state   updateState
	saveErr error
}

var desktopUpdates = &updateChecker{
	url:       update.ManifestURL,
	configDir: func() (string, error) { return userConfigDir() },
	now:       time.Now,
	dev:       devBuild,
}

// clock is the wall clock: Round(0) drops the monotonic reading, which does
// not move while the Mac sleeps.
func (u *updateChecker) clock() time.Time { return u.now().Round(0).UTC() }

// disabled says why this process never checks, or "".
func (u *updateChecker) disabled(current string) string {
	switch {
	case os.Getenv(update.DisableEnv) != "":
		return "env"
	case u.dev || !update.IsRelease(current):
		return "dev"
	}
	return ""
}

func (u *updateChecker) statePath() (string, error) {
	dir, err := u.configDir()
	if err != nil {
		return "", fmt.Errorf("finding the config folder: %w", err)
	}
	return filepath.Join(dir, "orch", "updates", "state.json"), nil
}

// kept is the state, read from disk the first time. An unreadable file is an
// empty one.
func (u *updateChecker) kept() updateState {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.loaded {
		return u.state
	}
	u.loaded = true
	path, err := u.statePath()
	if err != nil {
		u.saveErr = err
		log.Printf("orch-desktop: update check: %v", err)
		return u.state
	}
	data, err := os.ReadFile(path) // #nosec G304 -- the app's own state file
	if errors.Is(err, fs.ErrNotExist) {
		return u.state
	}
	var s updateState
	if err == nil {
		err = json.Unmarshal(data, &s)
	}
	if err != nil {
		log.Printf("orch-desktop: update check: starting afresh: %v", err)
		return u.state
	}
	// Other programs can write the file: what it offers is checked again.
	if s.Manifest != nil && s.Manifest.Validate() != nil {
		s.Manifest = nil
	}
	u.state = s
	return u.state
}

// keep remembers s, in memory even when the disk refuses it.
func (u *updateChecker) keep(s updateState) {
	u.mu.Lock()
	defer u.mu.Unlock()
	u.state = s
	u.saveErr = func() error {
		path, err := u.statePath()
		if err != nil {
			return err
		}
		data, err := json.Marshal(s)
		if err != nil {
			return err
		}
		return writeFileAtomic(path, data)
	}()
	if u.saveErr != nil {
		log.Printf("orch-desktop: update check: saving: %v", u.saveErr)
	}
}

// ask makes one request and keeps what came of it; asking is held.
func (u *updateChecker) ask(ctx context.Context) {
	s := u.kept()
	limited, cancel := context.WithTimeout(ctx, updateTimeout)
	defer cancel()
	m, err := u.client.Manifest(limited, u.url)
	if ctx.Err() != nil {
		return // the app is closing: that is no failure
	}
	now := u.clock()
	s.TriedAt = now
	switch {
	case err == nil:
		s.Manifest, s.CheckedAt, s.CheckError, s.Round = &m, now, "", nil
	case errors.Is(err, update.ErrNoManifest):
		s.CheckError = ""
		round := updateRound{Start: now}
		if s.Round != nil && lessAgo(now, s.Round.Start, updateEvery) {
			round = *s.Round
		}
		round.Tries++
		s.Round = &round
	default:
		s.CheckError = err.Error()
		log.Printf("orch-desktop: update check: %v", err)
	}
	u.keep(s)
}

// scheduled is one wake of the schedule; off is the person's setting.
func (u *updateChecker) scheduled(ctx context.Context, current string, off bool) {
	if off || u.disabled(current) != "" {
		return
	}
	u.asking.Lock()
	defer u.asking.Unlock()
	if u.kept().due(u.clock()) {
		u.ask(ctx)
	}
}

// run is the schedule: at first and then at every tick, until ctx ends.
func (u *updateChecker) run(ctx context.Context, first, tick <-chan time.Time, current string, off func() bool) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-first:
		case <-tick:
		}
		u.scheduled(ctx, current, off())
	}
}

// answer is the notice for an app at current, from what is kept: no request.
func (u *updateChecker) answer(current string, off bool) DesktopUpdate {
	out := DesktopUpdate{Current: current}
	why := u.disabled(current)
	if why != "env" && off {
		out.Off = "setting"
	} else {
		out.Off = why
	}
	if why != "" {
		return out
	}
	s := u.kept()
	if !s.CheckedAt.IsZero() {
		out.CheckedAt = s.CheckedAt.UTC().Format(time.RFC3339)
	}
	u.mu.Lock()
	out.CheckFailed = s.CheckError != "" || u.saveErr != nil
	u.mu.Unlock()
	out.Pending = !off && s.Round != nil && s.CheckError == ""
	if m := s.Manifest; !off && m != nil && update.Less(current, m.Version) {
		out.Latest, out.URL = m.Version, m.URL
	}
	return out
}

// checkNow asks whatever the schedule says, and answers with the result.
func (u *updateChecker) checkNow(ctx context.Context, current string) DesktopUpdate {
	if u.disabled(current) == "" {
		u.asking.Lock()
		defer u.asking.Unlock()
		u.ask(ctx)
	}
	return u.answer(current, false)
}

// CheckForUpdate is bound: whether a newer app is out (DesktopUpdate), as the
// last check left it.
func (p *Projects) CheckForUpdate() DesktopUpdate {
	return desktopUpdates.answer(version, p.Prefs().UpdateCheckOff)
}

// CheckForUpdateNow is bound: Settings' Check now, which asks even when the
// daily check is off (the person pressed it).
func (p *Projects) CheckForUpdateNow() DesktopUpdate {
	return desktopUpdates.checkNow(callCtx(), version)
}
