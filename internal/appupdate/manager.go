package appupdate

import (
	"context"
	"errors"
	"log"
	"sync"
	"time"

	"github.com/Guria-Studio/orch/internal/update"
)

// The Manager joins the pieces: after each check it downloads what Policy
// allows, verifies what was kept by an earlier run, and at quit starts the
// helper. It never closes the app, and it asks for the app to be opened again
// only after Restart. The app gives it everything that touches the system.

// The phases of an update (Progress.Phase).
const (
	PhaseIdle        = "idle"
	PhaseUnavailable = "unavailable"
	PhaseDownloading = "downloading"
	PhaseVerifying   = "verifying"
	PhaseReady       = "ready"
	PhaseRestarting  = "restarting"
	PhaseError       = "error"
)

// tellEvery bounds how often the download's percent is told.
const tellEvery = 250 * time.Millisecond

// Progress is where an update stands.
type Progress struct {
	Phase   string
	Percent int
	// Version is the one downloading or ready.
	Version string
	// Reason is why it is unavailable, failed or was cancelled, and Needs the
	// macOS version wanted when the reason is CheckSystem.
	Reason, Needs string
	// System is this Mac's version, said when something Needs a newer one.
	System string
	// UpdatedTo is this version, on the first start after an update.
	UpdatedTo string
	// Failed is the last install that did not happen.
	Failed *InstallError
	// AtQuit says that quitting installs the ready update.
	AtQuit bool
}

// Manager drives the updates of one running app. Set every field before use.
type Manager struct {
	Store   *Store
	Current string
	Now     func() time.Time
	// Disabled is why this process never updates: "env", "dev" or "".
	Disabled func() string
	// Switches are the person's settings, read from memory.
	Switches func() (checkOff, downloadOff bool)
	// Ineligible is Eligibility's code for the app as installed.
	Ineligible func(ctx context.Context) string
	NoRoom     func(size int64) bool
	System     func(ctx context.Context) string
	// Fetch downloads, verifies and keeps the app of m.
	Fetch func(ctx context.Context, m update.Manifest, progress func(int)) error
	// Kept is the update an earlier run left, Verify checks it, and Discard
	// removes it.
	Kept    func() (version, app string, ok bool)
	Verify  Verifier
	Discard func() error
	// Spawn starts the helper, which installs once this process has ended.
	Spawn func(relaunch bool) error
	// Changed says Progress changed.
	Changed func()
	// Report, when set, is told of each download or verification that failed,
	// for the error reports.
	Report func(error)

	// ops makes the decisions one at a time.
	ops sync.Mutex

	// mu guards what follows and is never held while anything is waited for:
	// Ready is asked on the main thread.
	mu     sync.Mutex
	base   context.Context
	end    context.CancelFunc
	job    *job
	ready  string
	system string
	// chosen is State.InstallAtQuit, kept here for the main thread.
	chosen    string
	verifying bool
	decision  Decision
	updatedTo string
	relaunch  bool
	skip      bool
	closed    bool
	told      time.Time
}

// job is the one download under way.
type job struct {
	version string
	asked   bool
	percent int
	cancel  context.CancelCauseFunc
	done    chan struct{}
}

// life ends when Shutdown is called.
func (m *Manager) life() context.Context {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.base == nil {
		m.base, m.end = context.WithCancel(context.Background())
	}
	return m.base
}

// within is ctx, ending with Shutdown as well.
func (m *Manager) within(ctx context.Context) (context.Context, func()) {
	ctx, cancel := context.WithCancel(ctx)
	stop := context.AfterFunc(m.life(), cancel)
	return ctx, func() { stop(); cancel() }
}

// off is the code of Policy when updates are off, "" when they are on.
func (m *Manager) off() string {
	switch m.Disabled() {
	case "env":
		return OffEnv
	case "dev":
		return OffDev
	}
	if checkOff, _ := m.Switches(); checkOff {
		return OffSetting
	}
	return ""
}

// Start takes up what an earlier run left: it notes an update that happened and
// verifies the kept one. It runs once, before the first check.
func (m *Manager) Start(ctx context.Context) {
	m.ops.Lock()
	defer m.ops.Unlock()
	if m.Disabled() == "dev" {
		return
	}
	ctx, done := m.within(ctx)
	defer done()
	st := m.Store.Read()
	m.mu.Lock()
	m.chosen = st.InstallAtQuit
	m.mu.Unlock()
	updated := st.Ran != "" && update.Less(st.Ran, m.Current)
	// An install that failed is past once that version or a later one runs.
	past := st.InstallError != nil && !update.Less(m.Current, st.InstallError.Version)
	if st.Ran != m.Current || past {
		m.save(func(s *State) {
			s.Ran = m.Current
			if past {
				s.InstallError = nil
			}
		})
	}
	if updated {
		m.mu.Lock()
		m.updatedTo = m.Current
		m.mu.Unlock()
	}
	if m.off() != "" {
		m.drop()
	} else {
		m.verifyKept(ctx)
	}
	m.tell()
}

// Checked takes a manifest just read: a release that is gone is let go, and a
// newer one downloaded when Policy allows.
func (m *Manager) Checked(ctx context.Context, manifest update.Manifest) {
	m.ops.Lock()
	defer m.ops.Unlock()
	ctx, done := m.within(ctx)
	defer done()
	// The maintainer withdrew what is newer than the manifest's version.
	ready := m.Store.Read().Ready
	m.mu.Lock()
	gone := m.job != nil && update.Less(manifest.Version, m.job.version)
	m.mu.Unlock()
	if gone || ready != nil && update.Less(manifest.Version, ready.Version) {
		m.drop()
	}
	m.decide(ctx, manifest, false)
}

// Download is the person asking for the release already known.
func (m *Manager) Download(ctx context.Context) {
	m.ops.Lock()
	defer m.ops.Unlock()
	ctx, done := m.within(ctx)
	defer done()
	if manifest := m.Store.Read().Manifest; manifest != nil {
		m.decide(ctx, *manifest, true)
	}
}

// Reconsider follows a change of the settings.
func (m *Manager) Reconsider(ctx context.Context) {
	m.ops.Lock()
	defer m.ops.Unlock()
	ctx, done := m.within(ctx)
	defer done()
	switch m.off() {
	case OffDev:
		return
	case "":
	default:
		m.drop()
		m.tell()
		return
	}
	if _, downloadOff := m.Switches(); downloadOff {
		m.stop(context.Canceled, true)
	}
	if manifest := m.Store.Read().Manifest; manifest != nil {
		m.decide(ctx, *manifest, false)
	}
	m.tell()
}

// decide does what Policy says about manifest; ops is held.
func (m *Manager) decide(ctx context.Context, manifest update.Manifest, asked bool) {
	m.mu.Lock()
	busy := m.job != nil || m.closed
	m.mu.Unlock()
	if busy {
		return
	}
	checkOff, downloadOff := m.Switches()
	p := Policy{Current: m.Current, Now: m.Now, AutoOff: downloadOff, Asked: asked, Ineligible: m.off()}
	st := m.Store.Read()
	newer := manifest.Archive != nil && update.Less(m.Current, manifest.Version)
	// The tools are asked only when there is something to download.
	if p.Ineligible == "" && !checkOff && newer {
		p.Ineligible = m.Ineligible(ctx)
		if p.Ineligible == "" {
			p.NoRoom = m.NoRoom(manifest.Archive.Size)
		}
		if st.Builds[manifest.Archive.SHA256].NeedsSystem != "" {
			p.System = m.thisSystem(ctx)
		}
	}
	if ctx.Err() != nil {
		return
	}
	d := p.Decide(manifest, st)
	m.mu.Lock()
	m.decision = d
	m.mu.Unlock()
	switch {
	case d.Discard:
		m.drop()
	case d.Action == ActionDownload:
		m.begin(manifest, asked)
	case st.Ready != nil && newer && st.Ready.Version == manifest.Version:
		m.verifyKept(ctx)
	}
	m.tell()
}

// begin starts the download of manifest.
func (m *Manager) begin(manifest update.Manifest, asked bool) {
	// The person asking starts the counts of tries without an answer again.
	if sha := manifest.Archive.SHA256; asked && m.Store.Read().Builds[sha] != (Build{}) {
		m.save(func(s *State) {
			b := s.Builds[sha]
			b.Unanswered, b.UnansweredTries, b.RetryAfter = "", 0, time.Time{}
			b.InstallUnanswered, b.InstallUnansweredAt, b.SelfCheckSilent = 0, time.Time{}, false
			b.InstallFailures = 0
			if b == (Build{}) {
				delete(s.Builds, sha)
				return
			}
			s.Builds[sha] = b
		})
	}
	ctx, cancel := context.WithCancelCause(m.life())
	j := &job{version: manifest.Version, asked: asked, cancel: cancel, done: make(chan struct{})}
	m.mu.Lock()
	m.job = j
	m.mu.Unlock()
	go func() {
		defer close(j.done)
		defer cancel(nil)
		err := m.Fetch(ctx, manifest, func(percent int) { m.percent(j, percent) })
		m.finish(j, manifest, err)
	}()
}

func (m *Manager) percent(j *job, percent int) {
	m.mu.Lock()
	// The last one turns downloading into verifying: told at once.
	tell := percent >= 100 && j.percent < 100 || m.Now().Sub(m.told) >= tellEvery
	j.percent = percent
	m.mu.Unlock()
	if tell {
		m.tell()
	}
}

// finish records what came of the download.
func (m *Manager) finish(j *job, manifest update.Manifest, err error) {
	m.mu.Lock()
	closed := m.closed
	m.mu.Unlock()
	// The app closing says nothing about the build.
	if closed {
		m.mu.Lock()
		m.job = nil
		m.mu.Unlock()
		return
	}
	sha := manifest.Archive.SHA256
	// A rename or a permission the disk refused says why too.
	if err != nil && Reason(err) == "" && DiskError(err) {
		err = failure(ReasonDisk, err)
	}
	if err != nil {
		m.report(err)
	}
	if err == nil || Reason(err) != "" {
		m.save(func(s *State) { Record(s, sha, err, m.Now()) })
	}
	ready := ""
	if r := m.Store.Read().Ready; err == nil && r != nil && r.Version == j.version && r.SHA256 == sha {
		ready = r.Version
		m.save(func(s *State) {
			if s.InstallError != nil && update.Less(s.InstallError.Version, ready) {
				s.InstallError = nil
			}
		})
	}
	var d Decision
	if reason := Reason(err); reason != "" {
		d = Decision{Action: ActionNone, Reason: reason}
		var v *VerifyError
		if errors.As(err, &v) {
			d.Needs = v.Needs
		}
		log.Printf("appupdate: %s: %v", j.version, err)
	}
	// Pressing for the download is saying to install it.
	if ready != "" && j.asked {
		m.choose(ready)
	}
	m.mu.Lock()
	m.job, m.decision = nil, d
	if ready != "" {
		m.ready = ready
	}
	m.mu.Unlock()
	m.tell()
}

// verifyKept checks the update an earlier run left before calling it ready;
// ops is held.
func (m *Manager) verifyKept(ctx context.Context) {
	version, app, ok := m.Kept()
	m.mu.Lock()
	done := ok && m.ready == version
	if !done {
		m.ready, m.verifying = "", ok
	}
	m.mu.Unlock()
	if !ok || done {
		return
	}
	m.tell()
	err := m.Verify(ctx, app, version, m.Current)
	m.mu.Lock()
	m.verifying = false
	if err == nil && ctx.Err() == nil {
		m.ready = version
	}
	m.mu.Unlock()
	if err != nil && ctx.Err() == nil {
		m.report(err)
	}
	var v *VerifyError
	switch {
	case err == nil || ctx.Err() != nil:
	case errors.As(err, &v) && !v.Unanswered:
		log.Printf("appupdate: the kept %s: %v", version, err)
		if r := m.Store.Read().Ready; r != nil {
			m.save(func(s *State) { Record(s, r.SHA256, err, m.Now()) })
		}
		m.mu.Lock()
		m.decision = Decision{Action: ActionNone, Reason: v.Check, Needs: v.Needs}
		m.mu.Unlock()
		m.drop()
	default: // no answer: kept, and asked again at the next check
		log.Printf("appupdate: the kept %s: %v", version, err)
	}
}

// drop cancels the download and removes what is kept; ops is held.
func (m *Manager) drop() {
	m.stop(context.Canceled, false)
	if m.Store.Read().InstallAtQuit != "" {
		m.choose("")
	}
	m.mu.Lock()
	m.ready = ""
	m.mu.Unlock()
	if err := m.Discard(); err != nil {
		log.Printf("appupdate: discarding the update: %v", err)
	}
}

// stop cancels the download for cause and waits for it; with automatic only
// one that nobody asked for.
func (m *Manager) stop(cause error, automatic bool) {
	m.mu.Lock()
	j := m.job
	m.mu.Unlock()
	if j == nil || automatic && j.asked {
		return
	}
	j.cancel(cause)
	<-j.done
}

// Cancel is the person's: the build is not downloaded by itself again.
func (m *Manager) Cancel() {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.job != nil {
		m.job.cancel(ErrCancelled)
	}
}

// wait ends with the download under way.
func (m *Manager) wait() {
	m.mu.Lock()
	j := m.job
	m.mu.Unlock()
	if j != nil {
		<-j.done
	}
}

// Ready is the verified version that quitting would install. It only reads
// memory.
func (m *Manager) Ready() (version string, ok bool) {
	m.mu.Lock()
	version = m.ready
	m.mu.Unlock()
	if version == "" || m.off() != "" {
		return "", false
	}
	return version, true
}

// AtQuit is the ready version that quitting installs: with the download
// switch off, only one the person chose. It only reads memory.
func (m *Manager) AtQuit() (version string, ok bool) {
	version, ok = m.Ready()
	if !ok {
		return "", false
	}
	_, downloadOff := m.Switches()
	m.mu.Lock()
	defer m.mu.Unlock()
	if downloadOff && m.chosen != version {
		return "", false
	}
	return version, true
}

// InstallAtQuit is the person saying whether quitting installs the ready
// version, with the download switch off.
func (m *Manager) InstallAtQuit(on bool) {
	version, ok := m.Ready()
	if !ok || !on {
		version = ""
	}
	m.choose(version)
	m.tell()
}

func (m *Manager) choose(version string) {
	m.save(func(s *State) { s.InstallAtQuit = version })
	m.mu.Lock()
	m.chosen = version
	m.mu.Unlock()
}

// Restart marks that the person chose to install now and have the app opened
// again. The caller then quits.
func (m *Manager) Restart() error {
	if _, ok := m.Ready(); !ok {
		return errors.New("no update is ready to install")
	}
	m.mu.Lock()
	m.relaunch, m.skip = true, false
	m.mu.Unlock()
	m.tell()
	return nil
}

// Skip is Quit without installing.
func (m *Manager) Skip() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.skip = true
}

// Shutdown cancels the download and waits for it, for limit at most: nothing
// holds a quit, a logout or a shutdown for longer.
func (m *Manager) Shutdown(limit time.Duration) {
	m.life()
	m.mu.Lock()
	m.closed = true
	j := m.job
	end := m.end
	m.mu.Unlock()
	end()
	if j == nil {
		return
	}
	select {
	case <-j.done:
	case <-time.After(limit):
	}
}

// Quit starts the helper for a ready update as the app ends. sessionEnding is
// a logout, restart or shutdown of the computer: nothing is started then, and
// the update waits for the next quit.
func (m *Manager) Quit(sessionEnding bool) {
	m.mu.Lock()
	skip, relaunch := m.skip, m.relaunch
	m.mu.Unlock()
	_, ok := m.AtQuit()
	// Restart now is the person's choice whatever the switch.
	if relaunch {
		_, ok = m.Ready()
	}
	if !ok || skip || sessionEnding {
		return
	}
	if err := m.Spawn(relaunch); err != nil {
		log.Printf("appupdate: %v", err)
	}
}

// Progress is where the update stands.
func (m *Manager) Progress() Progress {
	p := m.progress()
	if p.Needs != "" || p.Failed != nil && p.Failed.Needs != "" {
		p.System = m.thisSystem(context.Background())
	}
	return p
}

// systemLimit is how long sw_vers, which only reads a file, gets to answer.
const systemLimit = 5 * time.Second

// thisSystem is the macOS version, kept for the life of the process once it
// answers. It is asked outside mu, which the main thread takes.
func (m *Manager) thisSystem(ctx context.Context) string {
	m.mu.Lock()
	v := m.system
	m.mu.Unlock()
	if v != "" {
		return v
	}
	ctx, cancel := context.WithTimeout(ctx, systemLimit)
	defer cancel()
	if v = m.System(ctx); v != "" {
		m.mu.Lock()
		m.system = v
		m.mu.Unlock()
	}
	return v
}

func (m *Manager) progress() Progress {
	st := m.Store.Read()
	_, atQuit := m.AtQuit()
	m.mu.Lock()
	defer m.mu.Unlock()
	p := Progress{Phase: PhaseIdle, UpdatedTo: m.updatedTo, Failed: st.InstallError}
	switch {
	case m.relaunch:
		p.Phase, p.Version = PhaseRestarting, m.ready
	case m.job != nil:
		p.Phase, p.Version, p.Percent = PhaseDownloading, m.job.version, m.job.percent
		if p.Percent >= 100 {
			p.Phase = PhaseVerifying
		}
	case m.verifying:
		p.Phase = PhaseVerifying
	case m.ready != "":
		p.Phase, p.Version, p.AtQuit = PhaseReady, m.ready, atQuit
	default:
		switch r := m.decision.Reason; r {
		case "", OffEnv, OffSetting, OffDev:
		case NotBundle, OnDMG, Translocated, NotWritable, NoSwapVolume, Unsigned:
			p.Phase, p.Reason = PhaseUnavailable, r
		case ReasonCancelled:
			p.Reason = r
		default:
			p.Phase, p.Reason, p.Needs = PhaseError, r, m.decision.Needs
		}
	}
	return p
}

func (m *Manager) tell() {
	m.mu.Lock()
	m.told = m.Now()
	closed := m.closed
	m.mu.Unlock()
	if !closed {
		m.Changed()
	}
}

func (m *Manager) report(err error) {
	if m.Report != nil {
		m.Report(err)
	}
}

func (m *Manager) save(change func(*State)) {
	if err := m.Store.Update(change); err != nil {
		log.Printf("appupdate: %v", err)
	}
}
