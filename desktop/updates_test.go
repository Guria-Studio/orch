package main

import (
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/appupdate"
	"github.com/Guria-Studio/orch/internal/update"
)

// releaseSite stands for the newest release's desktop.json, over TLS as
// GitHub serves it, with a clock the test moves.
type releaseSite struct {
	mu      sync.Mutex
	status  int
	version string
	hits    int
	clock   time.Time
	dir     string
	url     string
	client  update.Client
}

func newReleaseSite(t *testing.T) *releaseSite {
	t.Helper()
	t.Setenv(update.DisableEnv, "")
	s := &releaseSite{status: http.StatusOK, version: "v0.31.0", clock: time.Date(2026, 12, 16, 9, 0, 0, 0, time.UTC), dir: t.TempDir()}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.hits++
		w.WriteHeader(s.status)
		_, _ = fmt.Fprintf(w, `{"schema":1,"version":%q,"url":%q}`, s.version, releasePage(s.version))
	}))
	t.Cleanup(srv.Close)
	s.url, s.client = srv.URL, update.Client{HTTP: srv.Client()}
	return s
}

func releasePage(v string) string {
	return "https://github.com/Guria-Studio/orch/releases/tag/" + v
}

// checker is a new checker over the site's state folder: making another is
// restarting the app.
func (s *releaseSite) checker() *updateChecker {
	return &updateChecker{
		client:    s.client,
		url:       s.url,
		configDir: func() (string, error) { return s.dir, nil },
		now: func() time.Time {
			s.mu.Lock()
			defer s.mu.Unlock()
			return s.clock
		},
	}
}

func (s *releaseSite) set(status int, version string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.status, s.version = status, version
}

func (s *releaseSite) advance(d time.Duration) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.clock = s.clock.Add(d)
}

func (s *releaseSite) asked() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.hits
}

// after moves the clock by d, lets the schedule wake and says how many
// requests have been made in all.
func (s *releaseSite) after(u *updateChecker, d time.Duration) int {
	s.advance(d)
	u.scheduled(context.Background(), "v0.30.0", false)
	return s.asked()
}

func wantAsked(t *testing.T, when string, got, want int) {
	t.Helper()
	if got != want {
		t.Errorf("%s: %d requests, want %d", when, got, want)
	}
}

func TestUpdateCheckNamesTheNewerApp(t *testing.T) {
	s := newReleaseSite(t)
	u := s.checker()
	s.after(u, 0)
	got := u.answer("v0.30.0", false)
	want := DesktopUpdate{Current: "v0.30.0", Latest: "v0.31.0", URL: releasePage("v0.31.0"), CheckedAt: "2026-12-16T09:00:00Z"}
	if got != want {
		t.Errorf("answer = %+v, want %+v", got, want)
	}
	// Reading what is kept asks nothing, a restarted app included.
	if again := s.checker().answer("v0.30.0", false); again != want || s.asked() != 1 {
		t.Errorf("after a restart: %+v (%d requests)", again, s.asked())
	}
	if _, err := os.Stat(filepath.Join(s.dir, "orch", "updates", "state.json")); err != nil {
		t.Error(err)
	}
}

// The schedule runs by itself: the first check, then one a day later, with no
// call from the page, and it ends with the app.
func TestUpdateScheduleRunsFromGo(t *testing.T) {
	s := newReleaseSite(t)
	u := s.checker()
	ctx, stop := context.WithCancel(context.Background())
	first, tick, done := make(chan time.Time), make(chan time.Time), make(chan struct{})
	go func() {
		defer close(done)
		u.run(ctx, first, tick, "v0.30.0", func() bool { return false })
	}()
	// A send is taken once the wake before it is dealt with.
	first <- time.Time{}
	tick <- time.Time{}
	tick <- time.Time{}
	wantAsked(t, "at the start", s.asked(), 1)
	s.advance(25 * time.Hour)
	tick <- time.Time{}
	tick <- time.Time{}
	wantAsked(t, "25 hours later", s.asked(), 2)
	stop()
	<-done
}

// An answer, newer or not, is today's check.
func TestUpdateCheckIsOnceADay(t *testing.T) {
	for _, version := range []string{"v0.31.0", "v0.30.0", "v0.29.0"} {
		s := newReleaseSite(t)
		s.set(http.StatusOK, version)
		u := s.checker()
		wantAsked(t, version+" first", s.after(u, 0), 1)
		wantAsked(t, version+" 23h59 later", s.after(u, 24*time.Hour-time.Minute), 1)
		u = s.checker()
		wantAsked(t, version+" after a restart", s.after(u, 0), 1)
		wantAsked(t, version+" a day later", s.after(u, time.Minute), 2)
		if got := u.answer("v0.30.0", false); got.CheckFailed || (version != "v0.31.0" && got.Latest != "") {
			t.Errorf("%s: answer = %+v", version, got)
		}
	}
}

// A 404 is the app not published yet: no failure, asked again in an hour, at
// most four times in the day, however often the app is reopened.
func TestUpdateCheckNotPublishedYet(t *testing.T) {
	s := newReleaseSite(t)
	s.set(http.StatusNotFound, "")
	u := s.checker()
	wantAsked(t, "first", s.after(u, 0), 1)
	wantAsked(t, "59 minutes later", s.after(u, 59*time.Minute), 1)
	wantAsked(t, "an hour later", s.after(u, time.Minute), 2)
	u = s.checker()
	wantAsked(t, "third, after a restart", s.after(u, time.Hour), 3)
	wantAsked(t, "fourth", s.after(u, time.Hour), 4)
	wantAsked(t, "the round is spent", s.after(u, time.Hour), 4)
	u = s.checker()
	wantAsked(t, "spent, after a restart", s.after(u, 0), 4)
	wantAsked(t, "23 hours after the first", s.after(u, 19*time.Hour), 4)
	wantAsked(t, "a new round", s.after(u, time.Hour), 5)
	wantAsked(t, "its second", s.after(u, time.Hour), 6)
	if got := u.answer("v0.30.0", false); got != (DesktopUpdate{Current: "v0.30.0", Pending: true}) {
		t.Errorf("answer = %+v, want pending and no failure", got)
	}
}

// Check now against a release without its manifest says so, not "up to date",
// also after an earlier check read one; reading one ends it.
func TestCheckForUpdateNowNotPublishedYet(t *testing.T) {
	s := newReleaseSite(t)
	s.set(http.StatusOK, "v0.30.0")
	u := s.checker()
	s.after(u, 0)
	s.set(http.StatusNotFound, "")
	got := u.checkNow(context.Background(), "v0.30.0")
	if !got.Pending || got.CheckedAt == "" || got.CheckFailed {
		t.Errorf("Check now = %+v, want pending", got)
	}
	if again := s.checker().answer("v0.30.0", false); !again.Pending {
		t.Errorf("after a restart: %+v", again)
	}
	s.set(http.StatusOK, "v0.31.0")
	if got := u.checkNow(context.Background(), "v0.30.0"); got.Pending || got.Latest != "v0.31.0" {
		t.Errorf("once published: %+v", got)
	}
}

// A 404 keeps the release already known; a release withdrawn (an older
// manifest) is no longer offered.
func TestUpdateCheckKeepsAndWithdraws(t *testing.T) {
	s := newReleaseSite(t)
	u := s.checker()
	s.after(u, 0)
	s.set(http.StatusNotFound, "")
	s.after(u, 24*time.Hour)
	if got := u.answer("v0.30.0", false); got.Latest != "v0.31.0" || got.CheckFailed || got.CheckedAt != "2026-12-16T09:00:00Z" {
		t.Errorf("after a 404: %+v", got)
	}
	s.set(http.StatusOK, "v0.29.0")
	s.after(u, time.Hour)
	if got := u.answer("v0.30.0", false); got.Latest != "" || got.URL != "" {
		t.Errorf("after an older manifest: %+v", got)
	}
}

func TestUpdateCheckFailureIsReported(t *testing.T) {
	s := newReleaseSite(t)
	u := s.checker()
	s.after(u, 0)
	s.set(http.StatusBadGateway, "v0.31.0")
	wantAsked(t, "a day later", s.after(u, 24*time.Hour), 2)
	for _, got := range []DesktopUpdate{u.answer("v0.30.0", false), s.checker().answer("v0.30.0", false)} {
		if !got.CheckFailed || got.Latest != "v0.31.0" || got.CheckedAt != "2026-12-16T09:00:00Z" {
			t.Errorf("answer = %+v, want the failure and the known release", got)
		}
	}
	wantAsked(t, "59 minutes later", s.after(u, 59*time.Minute), 2)
	wantAsked(t, "an hour later", s.after(u, time.Minute), 3)
	s.set(http.StatusOK, "v0.31.0")
	s.after(u, time.Hour)
	if got := u.answer("v0.30.0", false); got.CheckFailed {
		t.Errorf("after it worked: %+v", got)
	}
}

// What cannot be saved is reported, and does not make the app ask more often.
func TestUpdateCheckCannotSave(t *testing.T) {
	s := newReleaseSite(t)
	blocked := filepath.Join(s.dir, "file")
	if err := os.WriteFile(blocked, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	s.dir = blocked // a folder cannot be made inside a file
	u := s.checker()
	wantAsked(t, "first", s.after(u, 0), 1)
	wantAsked(t, "a wake later", s.after(u, 15*time.Minute), 1)
	if got := u.answer("v0.30.0", false); !got.CheckFailed || got.Latest != "v0.31.0" {
		t.Errorf("answer = %+v", got)
	}
}

// ORCH_NO_UPDATE_CHECK and a development build ask nothing and make nothing;
// the setting stops the schedule.
func TestUpdateCheckOff(t *testing.T) {
	s := newReleaseSite(t)
	off := func(name, current, why string, u *updateChecker, setting bool) {
		t.Helper()
		u.scheduled(context.Background(), current, setting)
		if got := u.answer(current, setting); got != (DesktopUpdate{Current: current, Off: why}) {
			t.Errorf("%s: %+v", name, got)
		}
	}
	t.Setenv(update.DisableEnv, "1")
	off("the variable", "v0.30.0", "env", s.checker(), false)
	if got := s.checker().checkNow(context.Background(), "v0.30.0"); got.Off != "env" {
		t.Errorf("Check now with the variable: %+v", got)
	}
	t.Setenv(update.DisableEnv, "")
	off("the setting", "v0.30.0", "setting", s.checker(), true)
	for _, v := range []string{"dev", "v0.30.0-3-gabc1234"} {
		off(v, v, "dev", s.checker(), false)
		if got := s.checker().checkNow(context.Background(), v); got.Off != "dev" {
			t.Errorf("Check now on %s: %+v", v, got)
		}
	}
	untagged := s.checker()
	untagged.dev = true
	off("a build without the production tag", "v0.30.0", "dev", untagged, false)
	wantAsked(t, "all of them", s.asked(), 0)
	if _, err := os.Stat(filepath.Join(s.dir, "orch")); !os.IsNotExist(err) {
		t.Errorf("the updates folder was made: %v", err)
	}
}

// updatesFor is the bound service of a v0.30.0 over checker's folder.
func updatesFor(t *testing.T, checker *updateChecker) *Updates {
	t.Helper()
	p := &Projects{path: filepath.Join(t.TempDir(), "desktop.json")}
	chat := newChatService()
	return newUpdates(checker, "v0.30.0", p, &Terminals{projects: p}, chat, newTunnels(newBrowser(p)), newDrafts(filepath.Join(t.TempDir(), "drafts.json"), time.Now))
}

// The setting is a preference like the others, and Status reads it.
func TestUpdateCheckOffPref(t *testing.T) {
	t.Setenv(update.DisableEnv, "")
	u := updatesFor(t, newReleaseSite(t).checker())
	saved := 0
	u.projects.prefsSaved = func() { saved++ }
	if err := u.projects.SetPrefs(Prefs{UpdateCheckOff: true}); err != nil {
		t.Fatal(err)
	}
	s, err := loadSettings(u.projects.path)
	if err != nil || !s.Prefs.UpdateCheckOff || saved != 1 {
		t.Errorf("saved prefs = %+v, %v, told %d times", s.Prefs, err, saved)
	}
	if got := u.Status(); got.Off != "setting" || got.Phase != appupdate.PhaseIdle {
		t.Errorf("Status = %+v, want off by the setting", got)
	}
}

// Settings' Check now asks even with the daily check off.
func TestCheckNowIgnoresTheSetting(t *testing.T) {
	t.Setenv(update.DisableEnv, "")
	s := newReleaseSite(t)
	u := updatesFor(t, s.checker())
	if err := u.projects.SetPrefs(Prefs{UpdateCheckOff: true}); err != nil {
		t.Fatal(err)
	}
	if got := u.CheckNow(); got.Off != "" || got.Latest != "v0.31.0" || s.asked() != 1 {
		t.Errorf("CheckNow = %+v (%d requests)", got, s.asked())
	}
	// The history is still said with the setting off, the release is not.
	if got := u.Status(); got.Off != "setting" || got.Latest != "" || got.CheckedAt == "" {
		t.Errorf("Status = %+v", got)
	}
}

// Every manifest read is handed on; a release with none is not.
func TestManifestIsHandedOn(t *testing.T) {
	t.Setenv(update.DisableEnv, "")
	s := newReleaseSite(t)
	checker := s.checker()
	var got []string
	checker.after = func(_ context.Context, m update.Manifest) { got = append(got, m.Version) }
	checker.checkNow(context.Background(), "v0.30.0")
	if !slices.Equal(got, []string{"v0.31.0"}) {
		t.Errorf("handed on %q", got)
	}
}

// Impact and the quit question count the server sessions from memory.
func TestUpdateImpact(t *testing.T) {
	u := updatesFor(t, newReleaseSite(t).checker())
	u.projects.settings.Servers = []SavedServer{{ID: "0a1b2c3d", Target: "me@box", Name: "box"}}
	u.projects.settings.RemoteTabs = []RemoteTab{{Server: "0a1b2c3d", Session: "1"}, {Server: "0a1b2c3d", Session: "2"}}
	u.terminals.open = map[string]struct{}{"t1": {}, "0a1b2c3d:t2": {}}
	got := u.Impact()
	if got.Terminals != 1 || got.Unsaved != 0 || !slices.Equal(got.Servers, []ServerImpact{{Name: "box", Sessions: 2}}) {
		t.Errorf("Impact = %+v", got)
	}
	if q := u.atQuit(); q != nil {
		t.Errorf("asked about an update that is not ready: %+v", q)
	}
}

// Restart now quits without the quit question, so what would be lost is told
// from the Go side's own record of the drafts.
func TestUpdateImpactNamesWhatWouldBeLost(t *testing.T) {
	u := updatesFor(t, newReleaseSite(t).checker())
	u.drafts.reported = map[draftKey]draftReport{
		{"/w", "kept.go"}: {kept: true},
		{"/w", "lost.go"}: {},
	}
	got := u.Impact()
	if got.Unsaved != 2 || !slices.Equal(got.Lost, []UnsavedFile{{Root: "/w", Path: "lost.go"}}) {
		t.Errorf("Impact = %+v", got)
	}
}
