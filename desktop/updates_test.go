package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/update"
)

const appReleases = `[
 {"tag_name":"v0.32.0","html_url":"https://github.com/Guria-Studio/orch/releases/tag/v0.32.0",
  "assets":[{"name":"orch_v0.32.0_darwin_arm64.tar.gz"}]},
 {"tag_name":"v0.31.0","html_url":"https://github.com/Guria-Studio/orch/releases/tag/v0.31.0",
  "assets":[{"name":"orch-desktop_v0.31.0_macos_universal_UNSIGNED.dmg"}]},
 {"tag_name":"v0.30.0","html_url":"https://github.com/Guria-Studio/orch/releases/tag/v0.30.0",
  "assets":[{"name":"orch-desktop_v0.30.0_macos_universal.dmg"}]}
]`

func updateServer(t *testing.T, status int) (*updateChecker, *atomic.Int32) {
	t.Helper()
	var hits atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		hits.Add(1)
		w.WriteHeader(status)
		_, _ = w.Write([]byte(appReleases))
	}))
	t.Cleanup(srv.Close)
	path := filepath.Join(t.TempDir(), "desktop-update-check.json")
	now := time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC)
	return &updateChecker{
		client:    update.Client{API: srv.URL},
		cachePath: func() (string, error) { return path, nil },
		now:       func() time.Time { return now },
	}, &hits
}

// An older app hears of the newest release that carries the app (a CLI-only
// release does not count), with its page to download it from; GitHub is
// asked once a day.
func TestUpdateCheckNamesTheNewerApp(t *testing.T) {
	t.Setenv(update.DisableEnv, "")
	u, hits := updateServer(t, http.StatusOK)
	got := u.check(context.Background(), "v0.30.0", false)
	if got.Latest != "v0.31.0" || got.URL != "https://github.com/Guria-Studio/orch/releases/tag/v0.31.0" || got.Current != "v0.30.0" || got.Off != "" {
		t.Errorf("check = %+v, want v0.31.0 offered", got)
	}
	if got := u.check(context.Background(), "v0.31.0", false); got.Latest != "" {
		t.Errorf("an app on the newest release was offered %+v", got)
	}
	if hits.Load() != 1 {
		t.Errorf("GitHub was asked %d times, want once (cached for the day)", hits.Load())
	}
}

// Offline or refused, the check says nothing: no notice, no error.
func TestUpdateCheckOfflineIsQuiet(t *testing.T) {
	t.Setenv(update.DisableEnv, "")
	u, _ := updateServer(t, http.StatusBadGateway)
	if got := u.check(context.Background(), "v0.30.0", false); got.Latest != "" || got.Off != "" {
		t.Errorf("check = %+v, want nothing to show", got)
	}
}

// ORCH_NO_UPDATE_CHECK, the setting and a dev build each keep the app off
// the network, and say why.
func TestUpdateCheckOff(t *testing.T) {
	u, hits := updateServer(t, http.StatusOK)
	t.Setenv(update.DisableEnv, "1")
	if got := u.check(context.Background(), "v0.30.0", false); got.Off != "env" || got.Latest != "" {
		t.Errorf("with %s=1: %+v", update.DisableEnv, got)
	}
	t.Setenv(update.DisableEnv, "")
	if got := u.check(context.Background(), "v0.30.0", true); got.Off != "setting" {
		t.Errorf("with the setting off: %+v", got)
	}
	if got := u.check(context.Background(), "dev", false); got.Off != "dev" {
		t.Errorf("a dev build: %+v", got)
	}
	if hits.Load() != 0 {
		t.Errorf("GitHub was asked %d times, want never", hits.Load())
	}
}

// The setting is a preference like the others: saved in desktop.json and
// kept by SetPrefs.
func TestUpdateCheckOffPref(t *testing.T) {
	t.Setenv(update.DisableEnv, "")
	p := &Projects{path: filepath.Join(t.TempDir(), "desktop.json")}
	if err := p.SetPrefs(Prefs{UpdateCheckOff: true}); err != nil {
		t.Fatal(err)
	}
	s, err := loadSettings(p.path)
	if err != nil || !s.Prefs.UpdateCheckOff {
		t.Errorf("saved prefs = %+v, %v", s.Prefs, err)
	}
	if got := p.CheckForUpdate(); got.Off != "setting" {
		t.Errorf("CheckForUpdate = %+v, want off by the setting", got)
	}
}

// Settings > Updates' Check now asks even with the daily check off: the
// person pressed it. ORCH_NO_UPDATE_CHECK and a dev build still ask nothing.
func TestCheckForUpdateNowIgnoresTheSetting(t *testing.T) {
	t.Setenv(update.DisableEnv, "")
	u, hits := updateServer(t, http.StatusOK)
	defer func(d *updateChecker, v string) { desktopUpdates, version = d, v }(desktopUpdates, version)
	desktopUpdates, version = u, "v0.30.0"
	p := &Projects{path: filepath.Join(t.TempDir(), "desktop.json")}
	if err := p.SetPrefs(Prefs{UpdateCheckOff: true}); err != nil {
		t.Fatal(err)
	}
	if got := p.CheckForUpdateNow(); got.Off != "" || got.Latest != "v0.31.0" || hits.Load() != 1 {
		t.Errorf("CheckForUpdateNow = %+v (%d asks), want v0.31.0 offered", got, hits.Load())
	}
	t.Setenv(update.DisableEnv, "1")
	if got := p.CheckForUpdateNow(); got.Off != "env" {
		t.Errorf("with %s: %+v, want off", update.DisableEnv, got)
	}
}
