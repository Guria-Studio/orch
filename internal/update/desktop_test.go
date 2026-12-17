package update

import (
	"context"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// desktopReleasesJSON mixes what the releases API lists: a release with the
// CLI archives only (the app was not packaged for it), one with a signed DMG,
// one with an unsigned DMG, a pre-release and a DMG named for another tag.
const desktopReleasesJSON = `[
 {"tag_name":"v0.32.0","html_url":"https://github.com/Guria-Studio/orch/releases/tag/v0.32.0","body":"* cli only",
  "assets":[{"name":"orch_v0.32.0_darwin_arm64.tar.gz"}]},
 {"tag_name":"v0.33.0-rc1","prerelease":true,"html_url":"x","body":"",
  "assets":[{"name":"orch-desktop_v0.33.0-rc1_macos_universal.dmg"}]},
 {"tag_name":"v0.31.0","html_url":"https://github.com/Guria-Studio/orch/releases/tag/v0.31.0","body":"* **Desktop** release by @x in https://github.com/Guria-Studio/orch/pull/900",
  "assets":[{"name":"orch_v0.31.0_darwin_arm64.tar.gz"},{"name":"orch-desktop_v0.31.0_macos_universal.dmg"}]},
 {"tag_name":"v0.30.1","html_url":"x","body":"",
  "assets":[{"name":"orch-desktop_v0.29.0_macos_universal.dmg"}]},
 {"tag_name":"v0.30.0","html_url":"https://github.com/Guria-Studio/orch/releases/tag/v0.30.0","body":"",
  "assets":[{"name":"orch-desktop_v0.30.0_macos_universal_UNSIGNED.dmg"},{"name":"orch-desktop_v0.30.0_macos_universal_UNSIGNED.dmg.sha256"}]}
]`

func desktopServer(t *testing.T, hits *atomic.Int32) *httptest.Server {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		if r.URL.Path != "/repos/Guria-Studio/orch/releases" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write([]byte(desktopReleasesJSON))
	}))
	t.Cleanup(srv.Close)
	return srv
}

// The app is offered only releases that carry its DMG for that very tag,
// signed or not: a release of the CLI alone has nothing the app could open.
func TestDesktopReleasesKeepOnlyReleasesWithTheirDMG(t *testing.T) {
	var hits atomic.Int32
	srv := desktopServer(t, &hits)
	got, err := Client{API: srv.URL}.DesktopReleases(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	var tags []string
	for _, r := range got {
		tags = append(tags, r.Tag)
	}
	if strings.Join(tags, " ") != "v0.31.0 v0.30.0" {
		t.Fatalf("tags = %v, want v0.31.0 v0.30.0", tags)
	}
	if got[0].URL != "https://github.com/Guria-Studio/orch/releases/tag/v0.31.0" {
		t.Errorf("URL = %q", got[0].URL)
	}
	if len(got[0].Highlights) != 1 || got[0].Highlights[0] != "Desktop release (#900)" {
		t.Errorf("highlights = %q", got[0].Highlights)
	}
	if !IsDesktopAsset("v0.31.0", "orch-desktop_v0.31.0_macos_universal.dmg") ||
		IsDesktopAsset("v0.31.0", "orch-desktop_v0.31.0_macos_universal.dmg.sha256") ||
		IsDesktopAsset("v0.31.0", "orch-desktop_v0.3_macos_universal.dmg") {
		t.Error("IsDesktopAsset matches the wrong names")
	}
}

// The app's check is the CLI's, with its own cache: once a day, and a CLI
// check does not stand in for it (they keep different releases).
func TestCheckDesktopReadsGitHubOnceADayInItsOwnCache(t *testing.T) {
	var hits atomic.Int32
	srv := desktopServer(t, &hits)
	c := Client{API: srv.URL}
	path := filepath.Join(t.TempDir(), "desktop-update-check.json")
	now := time.Date(2026, 12, 16, 10, 0, 0, 0, time.UTC)
	for _, at := range []time.Time{now, now.Add(time.Hour), now.Add(23 * time.Hour)} {
		got, err := CheckDesktop(context.Background(), c, path, at)
		if err != nil || len(got) != 2 {
			t.Fatalf("CheckDesktop at %v = %v, %v", at, got, err)
		}
	}
	if hits.Load() != 1 {
		t.Errorf("GitHub was asked %d times within a day, want once", hits.Load())
	}
	if _, err := CheckDesktop(context.Background(), c, path, now.Add(25*time.Hour)); err != nil {
		t.Fatal(err)
	}
	if hits.Load() != 2 {
		t.Errorf("GitHub was asked %d times after a day, want twice", hits.Load())
	}

	cli, err := CachePath()
	if err != nil {
		t.Fatal(err)
	}
	app, err := DesktopCachePath()
	if err != nil {
		t.Fatal(err)
	}
	if cli == app || filepath.Dir(cli) != filepath.Dir(app) {
		t.Errorf("DesktopCachePath = %s, want a file of its own beside %s", app, cli)
	}
}
