package appupdate

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"path/filepath"
	"slices"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/update"
)

// managerRig is v0.30.0 with everything around the manager faked. The fake
// stager keeps what it fetched as the real one would.
type managerRig struct {
	t     *testing.T
	store *Store
	m     *Manager

	mu                   sync.Mutex
	now                  time.Time
	checkOff, noAuto     bool
	disabled, ineligible string
	noRoom               bool
	system               string
	verifyErr, fetchErr  error
	// hold, when set, keeps a download going until it is closed or the
	// download is cancelled; deaf ignores the cancel.
	hold     chan struct{}
	deaf     bool
	percents []int
	fetched  []string
	verified []string
	spawned  []bool
	seen     []Progress
}

func newManagerRig(t *testing.T) *managerRig {
	t.Helper()
	r := &managerRig{t: t, store: testStore(filepath.Join(t.TempDir(), "updates")), now: checked, system: "26.5"}
	r.m = r.manager("v0.30.0")
	return r
}

// manager is a new process of version over the same folder.
func (r *managerRig) manager(version string) *Manager {
	lock := func() func() { r.mu.Lock(); return r.mu.Unlock }
	return &Manager{
		Store: r.store, Current: version,
		Now:        func() time.Time { defer lock()(); return r.now },
		Disabled:   func() string { return r.disabled },
		Switches:   func() (bool, bool) { defer lock()(); return r.checkOff, r.noAuto },
		Ineligible: func(context.Context) string { defer lock()(); return r.ineligible },
		NoRoom:     func(int64) bool { return r.noRoom },
		System:     func(context.Context) string { return r.system },
		Fetch: func(ctx context.Context, m update.Manifest, progress func(int)) error {
			r.mu.Lock()
			r.fetched = append(r.fetched, m.Version)
			hold, deaf, percents, err := r.hold, r.deaf, r.percents, r.fetchErr
			r.mu.Unlock()
			for _, p := range percents {
				progress(p)
			}
			if hold != nil && deaf {
				<-hold
				if ctx.Err() != nil {
					return context.Cause(ctx)
				}
			} else if hold != nil {
				select {
				case <-hold:
				case <-ctx.Done():
					return context.Cause(ctx)
				}
			}
			if err != nil {
				return err
			}
			return r.store.Update(func(s *State) { s.Ready = &ReadyUpdate{Version: m.Version, SHA256: m.Archive.SHA256} })
		},
		Kept: func() (string, string, bool) {
			ready := r.store.Read().Ready
			if ready == nil || !update.Less(version, ready.Version) {
				return "", "", false
			}
			return ready.Version, "/kept/" + ready.Version, true
		},
		Verify: func(_ context.Context, app, want, _ string) error {
			defer lock()()
			r.verified = append(r.verified, app+" "+want)
			return r.verifyErr
		},
		Discard: func() error { return r.store.Update(func(s *State) { s.Ready = nil }) },
		Spawn:   func(relaunch bool) error { r.spawned = append(r.spawned, relaunch); return nil },
		Changed: func() {
			p := r.m.Progress()
			defer lock()()
			r.seen = append(r.seen, p)
		},
	}
}

// offer is a check that read a manifest of version, with its download ended
// and its last notice told: a test may then change the Manager's fields.
func (r *managerRig) offer(version string) {
	m := releaseOf(version)
	if err := r.store.Update(func(s *State) { s.Manifest, s.CheckedAt = &m, checked }); err != nil {
		r.t.Fatal(err)
	}
	// The download is held until its job is in hand: the Manager forgets the
	// job before the last notice, so wait may return while it is being told.
	var hold chan struct{}
	r.set(func() {
		if r.hold == nil {
			hold = make(chan struct{})
			r.hold = hold
		}
	})
	r.m.Checked(context.Background(), m)
	if hold == nil { // the test holds the download itself
		r.m.wait()
		return
	}
	r.m.mu.Lock()
	j := r.m.job
	r.m.mu.Unlock()
	r.set(func() { r.hold = nil })
	close(hold)
	if j != nil {
		<-j.done
	}
}

// kept leaves a ready update on disk, as an earlier run would.
func (r *managerRig) kept(version string) {
	if err := r.store.Update(func(s *State) { s.Ready = &ReadyUpdate{Version: version, SHA256: shaOf(version)} }); err != nil {
		r.t.Fatal(err)
	}
}

func (r *managerRig) phase(want, reason string) {
	r.t.Helper()
	if got := r.m.Progress(); got.Phase != want || got.Reason != reason {
		r.t.Errorf("progress = %+v, want %s %q", got, want, reason)
	}
}

func (r *managerRig) ready(want string) {
	r.t.Helper()
	got, _ := r.m.Ready()
	if got != want {
		r.t.Errorf("ready = %q, want %q", got, want)
	}
}

func (r *managerRig) set(change func()) {
	r.mu.Lock()
	change()
	r.mu.Unlock()
}

func TestManagerDownloadsByItself(t *testing.T) {
	r := newManagerRig(t)
	r.m.Start(context.Background())
	r.offer("v0.31.0")
	r.ready("v0.31.0")
	r.phase(PhaseReady, "")
	// The same release again is not downloaded again.
	r.offer("v0.31.0")
	if len(r.fetched) != 1 {
		t.Errorf("fetched %q", r.fetched)
	}
}

func TestManagerDownloadSwitchOff(t *testing.T) {
	r := newManagerRig(t)
	r.noAuto = true
	r.m.Start(context.Background())
	r.offer("v0.31.0")
	if len(r.fetched) != 0 {
		t.Fatalf("fetched %q with the switch off", r.fetched)
	}
	r.phase(PhaseIdle, "")
	// Asked for by the person.
	r.m.Download(context.Background())
	r.m.wait()
	r.ready("v0.31.0")
}

func TestManagerCheckOffKeepsNothing(t *testing.T) {
	for name, set := range map[string]func(*managerRig){
		"the switch":   func(r *managerRig) { r.checkOff = true },
		"the variable": func(r *managerRig) { r.disabled = "env" },
	} {
		r := newManagerRig(t)
		r.kept("v0.31.0")
		set(r)
		r.m.Start(context.Background())
		r.ready("")
		if r.store.Read().Ready != nil {
			t.Errorf("%s: the update is still kept", name)
		}
		r.offer("v0.31.0")
		r.m.Download(context.Background())
		r.m.wait()
		if len(r.fetched) != 0 {
			t.Errorf("%s: fetched %q", name, r.fetched)
		}
	}
}

// A kept app is verified again before it is called ready.
func TestManagerVerifiesAKeptUpdate(t *testing.T) {
	r := newManagerRig(t)
	r.kept("v0.31.0")
	r.m.Start(context.Background())
	r.ready("v0.31.0")
	if !slices.Equal(r.verified, []string{"/kept/v0.31.0 v0.31.0"}) {
		t.Errorf("verified %q", r.verified)
	}

	r = newManagerRig(t)
	r.kept("v0.31.0")
	r.verifyErr = &VerifyError{Check: CheckSignature, Err: errors.New("x")}
	r.m.Start(context.Background())
	r.ready("")
	st := r.store.Read()
	if st.Ready != nil || st.Builds[shaOf("v0.31.0")].Refused != CheckSignature {
		t.Errorf("a refused update: %+v %+v", st.Ready, st.Builds)
	}

	// No answer: kept, not ready, and asked again at the next check.
	r = newManagerRig(t)
	r.kept("v0.31.0")
	r.verifyErr = &VerifyError{Check: CheckGatekeeper, Err: errors.New("x"), Unanswered: true}
	r.m.Start(context.Background())
	r.ready("")
	if r.store.Read().Ready == nil {
		t.Error("dropped for no answer")
	}
	r.set(func() { r.verifyErr = nil })
	r.offer("v0.31.0")
	r.ready("v0.31.0")
	if len(r.fetched) != 0 {
		t.Errorf("fetched %q", r.fetched)
	}
}

func TestManagerInstallsAtQuit(t *testing.T) {
	start := func() *managerRig {
		r := newManagerRig(t)
		r.m.Start(context.Background())
		r.offer("v0.31.0")
		return r
	}
	r := start()
	r.m.Quit(false)
	if !slices.Equal(r.spawned, []bool{false}) {
		t.Errorf("spawned %v: a plain quit never reopens", r.spawned)
	}

	for name, before := range map[string]func(*managerRig) (ending bool){
		"without installing": func(r *managerRig) bool { r.m.Skip(); return false },
		"logout or shutdown": func(*managerRig) bool { return true },
		"check switched off": func(r *managerRig) bool { r.checkOff = true; return false },
	} {
		r := start()
		r.m.Quit(before(r))
		if len(r.spawned) != 0 {
			t.Errorf("%s: spawned %v", name, r.spawned)
		}
	}

	// Nothing ready, nothing started.
	r = newManagerRig(t)
	r.m.Start(context.Background())
	r.m.Quit(false)
	if len(r.spawned) != 0 {
		t.Errorf("spawned %v with nothing ready", r.spawned)
	}
	if err := r.m.Restart(); err == nil {
		t.Error("Restart with nothing ready")
	}
}

// Only what the person chose reopens the app.
func TestManagerRestart(t *testing.T) {
	r := newManagerRig(t)
	r.m.Start(context.Background())
	r.offer("v0.31.0")
	if err := r.m.Restart(); err != nil {
		t.Fatal(err)
	}
	r.phase(PhaseRestarting, "")
	r.m.Quit(false)
	if !slices.Equal(r.spawned, []bool{true}) {
		t.Errorf("spawned %v", r.spawned)
	}
}

func TestManagerWithdrawnRelease(t *testing.T) {
	r := newManagerRig(t)
	r.m.Start(context.Background())
	r.offer("v0.32.0")
	r.offer("v0.31.0")
	r.ready("v0.31.0")
	if !slices.Equal(r.fetched, []string{"v0.32.0", "v0.31.0"}) {
		t.Errorf("fetched %q", r.fetched)
	}
	r.offer("v0.30.0") // nothing newer at all
	r.ready("")
	if r.store.Read().Ready != nil {
		t.Error("a withdrawn update is still kept")
	}

	// And one still downloading.
	r = newManagerRig(t)
	r.m.Start(context.Background())
	r.hold = make(chan struct{})
	m := releaseOf("v0.32.0")
	r.m.Checked(context.Background(), m)
	r.phase(PhaseDownloading, "")
	r.set(func() { r.hold = nil })
	r.offer("v0.31.0")
	r.ready("v0.31.0")
	if b := r.store.Read().Builds[shaOf("v0.32.0")]; b.Cancelled {
		t.Error("a withdrawn release is not the person's cancel")
	}
}

func TestManagerCancel(t *testing.T) {
	r := newManagerRig(t)
	r.m.Start(context.Background())
	r.hold = make(chan struct{})
	m := releaseOf("v0.31.0")
	if err := r.store.Update(func(s *State) { s.Manifest = &m }); err != nil {
		t.Fatal(err)
	}
	r.m.Checked(context.Background(), m)
	r.m.Cancel()
	r.m.wait()
	r.phase(PhaseIdle, ReasonCancelled)
	if !r.store.Read().Builds[shaOf("v0.31.0")].Cancelled {
		t.Fatal("the cancel was not recorded")
	}
	r.set(func() { r.hold = nil })
	r.offer("v0.31.0")
	if len(r.fetched) != 1 {
		t.Errorf("a cancelled build was fetched again: %q", r.fetched)
	}
	r.m.Download(context.Background())
	r.m.wait()
	r.ready("v0.31.0")
}

// Turning a switch off cancels; turning it on again takes up the release
// already known.
func TestManagerSwitches(t *testing.T) {
	for name, off := range map[string]func(*managerRig){
		"download off": func(r *managerRig) { r.noAuto = true },
		"check off":    func(r *managerRig) { r.checkOff = true },
	} {
		r := newManagerRig(t)
		r.m.Start(context.Background())
		r.hold = make(chan struct{})
		m := releaseOf("v0.31.0")
		if err := r.store.Update(func(s *State) { s.Manifest = &m }); err != nil {
			t.Fatal(err)
		}
		r.m.Checked(context.Background(), m)
		r.set(func() { off(r) })
		r.m.Reconsider(context.Background())
		r.m.wait()
		r.ready("")
		if r.store.Read().Builds[shaOf("v0.31.0")].Cancelled {
			t.Errorf("%s: recorded as the person's cancel", name)
		}
		r.set(func() { r.hold, r.noAuto, r.checkOff = nil, false, false })
		r.m.Reconsider(context.Background())
		r.m.wait()
		r.ready("v0.31.0")
	}
}

func TestManagerSaysWhyNot(t *testing.T) {
	for name, c := range map[string]struct {
		set           func(*managerRig)
		phase, reason string
	}{
		"not eligible": {func(r *managerRig) { r.ineligible = NotWritable }, PhaseUnavailable, NotWritable},
		"no room":      {func(r *managerRig) { r.noRoom = true }, PhaseError, ReasonDisk},
		"no network":   {func(r *managerRig) { r.fetchErr = failure(ReasonNetwork, errors.New("x")) }, PhaseError, ReasonNetwork},
		"not signed":   {func(r *managerRig) { r.fetchErr = &VerifyError{Check: CheckSignature, Err: errors.New("x")} }, PhaseError, CheckSignature},
		"macOS too old": {func(r *managerRig) {
			r.fetchErr = &VerifyError{Check: CheckSystem, Needs: "27.0", Err: errors.New("x")}
		}, PhaseError, CheckSystem},
	} {
		r := newManagerRig(t)
		c.set(r)
		r.m.Start(context.Background())
		r.offer("v0.31.0")
		if got := r.m.Progress(); got.Phase != c.phase || got.Reason != c.reason {
			t.Errorf("%s: %+v, want %s %q", name, got, c.phase, c.reason)
		}
		if c.reason == CheckSystem {
			r.set(func() { r.fetchErr = nil })
			r.offer("v0.31.0")
			if got := r.m.Progress(); got.Needs != "27.0" || len(r.fetched) != 1 {
				t.Errorf("%s: %+v, fetched %q", name, got, r.fetched)
			}
		}
	}
}

// The next start says once that it was updated, or why it was not.
func TestManagerNextStart(t *testing.T) {
	r := newManagerRig(t)
	r.m.Start(context.Background())
	if got := r.m.Progress().UpdatedTo; got != "" {
		t.Errorf("a first run: updated to %q", got)
	}
	failed := &InstallError{Version: "v0.31.0", Reason: ReasonSelfCheck}
	if err := r.store.Update(func(s *State) { s.InstallError = failed }); err != nil {
		t.Fatal(err)
	}
	again := r.manager("v0.30.0")
	again.Start(context.Background())
	if got := again.Progress(); got.UpdatedTo != "" || got.Failed == nil || *got.Failed != *failed {
		t.Errorf("after a failed install: %+v", got)
	}

	newer := r.manager("v0.31.0")
	newer.Start(context.Background())
	if got := newer.Progress(); got.UpdatedTo != "v0.31.0" || got.Failed != nil {
		t.Errorf("after the install: %+v", got)
	}
	once := r.manager("v0.31.0")
	once.Start(context.Background())
	if got := once.Progress().UpdatedTo; got != "" {
		t.Errorf("said twice: %q", got)
	}
}

// Quitting never waits long for a download, even one that does not stop.
func TestManagerShutdownIsBounded(t *testing.T) {
	r := newManagerRig(t)
	r.m.Start(context.Background())
	release := make(chan struct{})
	defer r.m.wait() // runs after the close
	defer close(release)
	r.hold, r.deaf = release, true
	r.m.Checked(context.Background(), releaseOf("v0.31.0"))
	done := make(chan struct{})
	go func() { r.m.Shutdown(50 * time.Millisecond); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Shutdown waited for a download that does not stop")
	}
}

// releaseOf is a whole manifest of version: one the state file gives back.
func releaseOf(version string) update.Manifest {
	const base = "https://github.com/Guria-Studio/orch/releases/"
	return update.Manifest{Version: version, URL: base + "tag/" + version, Archive: &update.Archive{
		URL: base + "download/" + version + "/orch-desktop_" + version + "_macos_universal.zip", Size: 1, SHA256: shaOf(version)}}
}

func shaOf(version string) string {
	sum := sha256.Sum256([]byte(version))
	return hex.EncodeToString(sum[:])
}

// Progress is told at most four times a second.
func TestManagerProgressIsThrottled(t *testing.T) {
	r := newManagerRig(t)
	r.m.Start(context.Background())
	for p := 1; p <= 100; p++ {
		r.percents = append(r.percents, p)
	}
	r.hold = make(chan struct{})
	r.m.Checked(context.Background(), releaseOf("v0.31.0"))
	close(r.hold)
	r.m.wait()
	downloading := 0
	for _, p := range r.seen {
		if p.Phase == PhaseDownloading || p.Phase == PhaseVerifying {
			downloading++
		}
	}
	// The clock stands still: the start and the last percent.
	if downloading > 2 {
		t.Errorf("told %s times while downloading", strconv.Itoa(downloading))
	}
	if last := r.seen[len(r.seen)-1]; last.Phase != PhaseReady {
		t.Errorf("the last word is %+v", last)
	}
}

// Off means nothing is downloaded and nothing installs by itself, even with a
// version already downloaded, unless the person says to.
func TestManagerSwitchOffInstallsOnlyWhenChosen(t *testing.T) {
	r := newManagerRig(t)
	r.m.Start(context.Background())
	r.offer("v0.31.0")
	r.set(func() { r.noAuto = true })
	r.m.Reconsider(context.Background())
	r.ready("v0.31.0") // still there to see, and to restart into
	if v, ok := r.m.AtQuit(); ok || r.m.Progress().AtQuit {
		t.Errorf("%q installs at quit with the switch off", v)
	}
	r.m.Quit(false)
	if len(r.spawned) != 0 {
		t.Fatalf("spawned %v", r.spawned)
	}
	r.m.InstallAtQuit(true)
	if v, _ := r.m.AtQuit(); v != "v0.31.0" || !r.m.Progress().AtQuit {
		t.Errorf("AtQuit = %q after choosing it", v)
	}
	// The choice outlives the app: a logout does not install.
	next := r.manager("v0.30.0")
	next.Start(context.Background())
	next.Quit(false)
	if !slices.Equal(r.spawned, []bool{false}) {
		t.Errorf("spawned %v", r.spawned)
	}
	next.InstallAtQuit(false)
	next.Quit(false)
	if len(r.spawned) != 1 {
		t.Errorf("spawned %v after unchoosing", r.spawned)
	}
}

// Restart now is a choice of its own, and so is pressing for the download.
func TestManagerSwitchOffChoices(t *testing.T) {
	r := newManagerRig(t)
	r.noAuto = true
	r.kept("v0.31.0")
	r.m.Start(context.Background())
	if err := r.m.Restart(); err != nil {
		t.Fatal(err)
	}
	r.m.Quit(false)
	if !slices.Equal(r.spawned, []bool{true}) {
		t.Errorf("Restart now: spawned %v", r.spawned)
	}

	r = newManagerRig(t)
	r.noAuto = true
	r.m.Start(context.Background())
	r.offer("v0.31.0")
	r.m.Download(context.Background())
	r.m.wait()
	if v, _ := r.m.AtQuit(); v != "v0.31.0" {
		t.Errorf("asked for, yet AtQuit = %q", v)
	}
}

// A disk that refuses is not asked to take the archive again the same day, and
// the person asking starts the count again.
func TestManagerRecordsADiskFailure(t *testing.T) {
	r := newManagerRig(t)
	r.m.Start(context.Background())
	r.fetchErr = &fs.PathError{Op: "rename", Path: "x", Err: fs.ErrPermission}
	r.offer("v0.31.0")
	r.offer("v0.31.0")
	if len(r.fetched) != 1 {
		t.Fatalf("fetched %q", r.fetched)
	}
	sha := shaOf("v0.31.0")
	if b := r.store.Read().Builds[sha]; b.Unanswered != ReasonDisk || b.UnansweredTries != 1 {
		t.Errorf("build = %+v", b)
	}
	if err := r.store.Update(func(s *State) {
		s.Builds[sha] = Build{Unanswered: ReasonDisk, UnansweredTries: 3, InstallUnanswered: 3}
	}); err != nil {
		t.Fatal(err)
	}
	r.set(func() { r.fetchErr = errors.New("x") })
	r.m.Download(context.Background())
	r.m.wait()
	if b := r.store.Read().Builds[sha]; b != (Build{}) {
		t.Errorf("after the person asked: %+v", b)
	}
}

// With a version that needs a newer macOS, what this Mac has is said too,
// asked of the system once.
func TestManagerSaysThisSystem(t *testing.T) {
	r := newManagerRig(t)
	asked := 0
	r.m.System = func(context.Context) string { asked++; return "14.5" }
	r.m.Start(context.Background())
	if got := r.m.Progress().System; got != "" || asked != 0 {
		t.Errorf("with nothing needing it: %q, asked %d times", got, asked)
	}
	r.fetchErr = &VerifyError{Check: CheckSystem, Needs: "15.0", Err: errors.New("x")}
	r.offer("v0.31.0")
	for range 2 {
		if p := r.m.Progress(); p.Needs != "15.0" || p.System != "14.5" {
			t.Errorf("progress = %+v", p)
		}
	}
	if asked != 1 {
		t.Errorf("asked %d times", asked)
	}
}

// The person asking starts the count of failed installs again, so that what
// they press does something.
func TestManagerPressingAfterTwoFailedInstalls(t *testing.T) {
	r := newManagerRig(t)
	if err := r.m.Store.Update(func(st *State) {
		st.Builds = map[string]Build{shaOf("v0.31.0"): {InstallFailures: 2}}
	}); err != nil {
		t.Fatal(err)
	}
	r.m.Start(context.Background())
	r.offer("v0.31.0")
	if len(r.fetched) != 0 {
		t.Fatalf("fetched %q by itself", r.fetched)
	}
	r.m.Download(context.Background())
	r.m.wait()
	r.ready("v0.31.0")
	if got := r.m.Store.Read().Builds[shaOf("v0.31.0")].InstallFailures; got != 0 {
		t.Errorf("failures = %d", got)
	}
}

// Ready is asked on the main thread: a sw_vers that hangs holds no lock it
// waits for.
func TestManagerReadyWhileTheSystemIsAsked(t *testing.T) {
	r := newManagerRig(t)
	r.system = "" // not answered yet, so nothing is kept
	r.m.Start(context.Background())
	r.fetchErr = &VerifyError{Check: CheckSystem, Needs: "15.0", Err: errors.New("x")}
	r.offer("v0.31.0")
	asked, release := make(chan struct{}), make(chan struct{})
	r.m.System = func(context.Context) string { close(asked); <-release; return "14.5" }
	progress := make(chan Progress)
	go func() { progress <- r.m.Progress() }()
	select {
	case <-asked:
	case <-time.After(5 * time.Second):
		t.Fatal("the system was not asked")
	}
	ready := make(chan struct{})
	go func() { r.m.Ready(); close(ready) }()
	select {
	case <-ready:
	case <-time.After(2 * time.Second):
		t.Error("Ready waited for sw_vers")
	}
	close(release)
	if got := (<-progress).System; got != "14.5" {
		t.Errorf("system = %q", got)
	}
}

// The question has a short limit, and an answer that never came is asked
// again.
func TestManagerAsksTheSystemWithALimit(t *testing.T) {
	r := newManagerRig(t)
	r.system = "" // not answered yet, so nothing is kept
	r.m.Start(context.Background())
	r.fetchErr = &VerifyError{Check: CheckSystem, Needs: "15.0", Err: errors.New("x")}
	r.offer("v0.31.0")
	var left time.Duration
	r.m.System = func(ctx context.Context) string {
		if end, ok := ctx.Deadline(); ok {
			left = time.Until(end)
		}
		return ""
	}
	r.m.Progress()
	if left <= 0 || left > 10*time.Second {
		t.Errorf("limit = %s", left)
	}
	r.m.System = func(context.Context) string { return "14.5" }
	if got := r.m.Progress().System; got != "14.5" {
		t.Errorf("system = %q", got)
	}
}
