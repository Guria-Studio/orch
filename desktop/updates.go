package main

import (
	"context"
	"os"
	"time"

	"github.com/Guria-Studio/orch/internal/update"
)

// The new-release notice (README *Network calls*): one unauthenticated read
// of GitHub's releases API (api.github.com/repos/Guria-Studio/orch/releases)
// at most once a day, cached in ~/.orch/desktop-update-check.json, the CLI's
// conventions (internal/update). Nothing about the person or their projects
// is sent. A newer release that carries the app's DMG shows a notice with a
// link to its page: nothing is downloaded or installed. ORCH_NO_UPDATE_CHECK
// and Settings > General > Updates turn it off, and a dev build never
// asks.

// DesktopUpdate is what the window shows about a newer app.
type DesktopUpdate struct {
	// Current is the app's version.
	Current string `json:"current"`
	// Latest and URL are the newest release that carries the app and its
	// page; "" when the app is up to date, offline, or the check is off.
	Latest string `json:"latest,omitempty"`
	URL    string `json:"url,omitempty"`
	// Off says why no check ran: "env" (ORCH_NO_UPDATE_CHECK), "setting" or
	// "dev" (a build that is not a release has nothing to compare).
	Off string `json:"off,omitempty"`
}

// updateChecker reads the releases; tests point it at an httptest server.
type updateChecker struct {
	client    update.Client
	cachePath func() (string, error)
	now       func() time.Time
}

var desktopUpdates = &updateChecker{cachePath: update.DesktopCachePath, now: time.Now}

// check is the notice for an app at current; off is the person's setting.
// A failed check (offline, GitHub refusing) shows nothing.
func (u *updateChecker) check(ctx context.Context, current string, off bool) DesktopUpdate {
	out := DesktopUpdate{Current: current}
	switch {
	case os.Getenv(update.DisableEnv) != "":
		out.Off = "env"
		return out
	case off:
		out.Off = "setting"
		return out
	case !update.IsRelease(current):
		out.Off = "dev"
		return out
	}
	path, err := u.cachePath()
	if err != nil {
		return out
	}
	releases, _ := update.CheckDesktop(ctx, u.client, path, u.now())
	if newer := update.Newer(releases, current); len(newer) > 0 {
		out.Latest, out.URL = newer[0].Tag, newer[0].URL
	}
	return out
}

// CheckForUpdate is bound: whether a newer app is out (DesktopUpdate).
func (p *Projects) CheckForUpdate() DesktopUpdate {
	ctx, cancel := context.WithTimeout(callCtx(), 10*time.Second)
	defer cancel()
	return desktopUpdates.check(ctx, version, p.Prefs().UpdateCheckOff)
}

// CheckForUpdateNow is bound: Settings' Check now, which asks even when the
// daily check is off (the person pressed it). The answer is cached as the
// daily one is, so pressing it again within the day asks GitHub nothing.
func (p *Projects) CheckForUpdateNow() DesktopUpdate {
	ctx, cancel := context.WithTimeout(callCtx(), 10*time.Second)
	defer cancel()
	return desktopUpdates.check(ctx, version, false)
}
