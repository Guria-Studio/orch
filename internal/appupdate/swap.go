package appupdate

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"
)

// The install: the helper's swap, the lock that keeps a running app from being
// swapped, and what a start clears (docs/arch/008-desktop-auto-update.md, D6
// to D8).
//
// The one change to the installed path is Exchange, a single step of the file
// system, so a whole app is there before it, after it and whenever the helper
// stops. Everything else happens beside the app or in the updates folder.

// The helper's environment: nothing else of it decides anything, and no path.
const (
	SwapEnv         = "ORCH_DESKTOP_SWAP"
	SwapPIDEnv      = "ORCH_DESKTOP_SWAP_PID"
	SwapRelaunchEnv = "ORCH_DESKTOP_SWAP_RELAUNCH"
)

// ReopenedArg is given to an app Start opens again, which then opens no other:
// a bundle whose version is not its program's would otherwise loop.
const ReopenedArg = "--orch-reopened"

const (
	// runningLock is held shared by every running app, and exclusive by the
	// helper around the exchange.
	runningLock = "running.lock"
	// copyPrefix names the helper's copy beside the app.
	copyPrefix = ".orch-update-"
	swapLog    = "swap.log"
	maxSwapLog = 256 << 10
	openTool   = "/usr/bin/open"
	dittoTool  = "/usr/bin/ditto"
	// parentWait is how long the helper waits for the app to end.
	parentWait = 5 * time.Minute
	// copySpare is left free beyond the app's own size for a full copy.
	copySpare = 100 << 20
	// dittoTimeout bounds the copy.
	dittoTimeout = 5 * time.Minute
)

// The steps of a swap, after each of which Swapper.Stop may end it.
const (
	StepWaited        = "waited"
	StepLocked        = "locked"
	StepCopied        = "copied"
	StepSynced        = "synced"
	StepVerified      = "verified"
	StepSelfChecked   = "self-checked"
	StepRunningLocked = "running-locked"
	StepExchanged     = "exchanged"
	StepRemovedOld    = "removed-old"
	StepRemovedStaged = "removed-staged"
	StepForgotten     = "forgotten"
)

// SwapSteps is every step, in order.
var SwapSteps = []string{
	StepWaited, StepLocked, StepCopied, StepSynced, StepVerified, StepSelfChecked,
	StepRunningLocked, StepExchanged, StepRemovedOld, StepRemovedStaged, StepForgotten,
}

// Swapper installs the ready update over Target.
type Swapper struct {
	Store *Store
	// Target is the bundle the helper itself runs from, and Current the
	// helper's own version.
	Target, Current string
	// ParentEnded reports whether the app that started the helper is gone.
	ParentEnded func() bool
	// Wait bounds the wait for it; zero is five minutes.
	Wait time.Duration
	// Run runs plutil, ditto, open and the new version's self-check.
	Run Runner
	// Clone and Exchange are the file system's clonefile and renamex_np.
	Clone, Exchange func(a, b string) error
	// Verify checks the copy that will be exchanged.
	Verify Verifier
	// Eligible is why the bundle cannot be replaced, "" when it can.
	Eligible func(bundle string) string
	Free     func(path string) (uint64, error)
	// Now counts the days without an answer; nil is time.Now.
	Now func() time.Time
	// Stop ends the helper after a step, as a kill would; tests only.
	Stop func(step string) bool

	stopped bool
}

// NewSwapper is a Swapper over the system's own calls. The caller sets Verify
// and ParentEnded.
func NewSwapper(store *Store, target, current string, run Runner) *Swapper {
	return &Swapper{
		Store: store, Target: target, Current: current, Run: run,
		Clone: cloneTree, Exchange: swap, Free: FreeBytes,
		Eligible: func(bundle string) string {
			return Eligibility(Facts{}.Look(filepath.Join(bundle, "Contents", "MacOS", "orch")))
		},
	}
}

func (s *Swapper) stop(step string) bool {
	s.stopped = s.stopped || s.Stop != nil && s.Stop(step)
	return s.stopped
}

// copyPath is where the copy of version goes: beside the app, so that the
// exchange stays on one volume, and named for this user, whose it is.
func (s *Swapper) copyPath(version string) string {
	return filepath.Join(filepath.Dir(s.Target), copyPrefix+version+"-"+strconv.Itoa(getuid())+".app")
}

// Swap waits for the app to end and installs the ready update. An error says
// why nothing was installed. With relaunch the app is opened at the end,
// whichever it is by then, but never while the parent still runs.
func (s *Swapper) Swap(ctx context.Context, relaunch bool) error {
	s.stopped = false
	if s.Target == "" {
		return errors.New("the helper does not run from an app")
	}
	if !s.await(ctx) {
		return errors.New("the app did not end; nothing was changed")
	}
	if s.stop(StepWaited) {
		return nil
	}
	err := s.install(ctx)
	if relaunch && !s.stopped {
		if out, openErr := s.Run(ctx, openTool, "-n", s.Target); openErr != nil {
			log.Printf("appupdate: opening %s: %v: %s", s.Target, openErr, out)
		}
	}
	return err
}

func (s *Swapper) await(ctx context.Context) bool {
	wait := s.Wait
	if wait <= 0 {
		wait = parentWait
	}
	until := time.Now().Add(wait)
	for !s.ParentEnded() {
		if time.Now().After(until) || ctx.Err() != nil {
			return false
		}
		time.Sleep(20 * time.Millisecond)
	}
	return true
}

func (s *Swapper) install(ctx context.Context) error {
	keep := &Keep{Store: s.Store, Beside: filepath.Dir(s.Target), Current: s.Current}
	// The lock of the updates folder, for the whole install: no other helper,
	// download or clean-up touches the staged app or the copy meanwhile.
	unlock, err := keep.Lock()
	if err != nil {
		return err
	}
	defer unlock()
	if s.stop(StepLocked) {
		return nil
	}
	version, staged, ok := keep.Ready()
	if !ok {
		return nil
	}
	ready := *s.Store.Read().Ready
	// kept tells the person and keeps the update; failed also counts it.
	kept := func(reason string, err error) error {
		s.tell(ready, reason, false)
		return &InstallFailure{Reason: reason, Err: err}
	}
	failed := func(reason string, err error) error {
		s.tell(ready, reason, true)
		return &InstallFailure{Reason: reason, Err: err, Counted: true}
	}
	// unanswered is a failure that says nothing sure about the new version.
	unanswered := func(reason string, err error) error {
		s.noAnswer(ready, reason)
		return &InstallFailure{Reason: reason, Err: err, noAnswer: true}
	}
	if why := s.Eligible(s.Target); why != "" {
		return kept(why, errors.New("this app cannot replace itself"))
	}
	if err := s.ours(ctx); err != nil {
		return kept(CheckVersion, err)
	}

	next := s.copyPath(version)
	// What an earlier, stopped helper left is not to be trusted.
	if err := os.RemoveAll(next); err != nil {
		return failed(ReasonInstall, err)
	}
	exchanged := false
	defer func() {
		if !exchanged && !s.stopped {
			if err := os.RemoveAll(next); err != nil {
				log.Printf("appupdate: removing %s: %v", next, err)
			}
		}
	}()
	if err := s.Clone(staged, next); err != nil {
		log.Printf("appupdate: no clone, copying: %v", err)
		if err := os.RemoveAll(next); err != nil {
			return failed(ReasonInstall, err)
		}
		if err := s.room(staged); err != nil {
			return kept(ReasonDisk, err)
		}
		limited, cancel := context.WithTimeout(ctx, dittoTimeout)
		out, err := s.Run(limited, dittoTool, staged, next)
		late := limited.Err()
		cancel()
		if cause := context.Cause(ctx); err != nil && cause != nil {
			return cause
		}
		if err != nil {
			err = fmt.Errorf("ditto: %w: %s", errors.Join(err, late), out)
			if silent(err) {
				return unanswered(ReasonInstall, err)
			}
			return failed(ReasonInstall, err)
		}
	}
	if s.stop(StepCopied) {
		return nil
	}
	// On disk before it takes the app's place: a power cut must not leave a
	// name pointing at files never written.
	if err := syncTree(next); err != nil {
		return failed(ReasonInstall, err)
	}
	if s.stop(StepSynced) {
		return nil
	}
	if err := s.Verify(ctx, next, version, s.Current); err != nil {
		var v *VerifyError
		switch {
		case !errors.As(err, &v):
			return err
		case v.Unanswered:
			return kept(v.Check, err)
		case v.Check == CheckSystem:
			s.tooOld(ready, v.Needs)
			return fmt.Errorf("not installed: %w", err)
		}
		return failed(v.Check, err)
	}
	if s.stop(StepVerified) {
		return nil
	}
	// Only what Verify passed is run.
	if err := selfCheck(ctx, s.Run, next, version); err != nil {
		if cause := context.Cause(ctx); cause != nil {
			return cause
		}
		if silent(err) {
			return unanswered(ReasonSelfCheck, err)
		}
		return failed(ReasonSelfCheck, err)
	}
	if s.stop(StepSelfChecked) {
		return nil
	}

	dir, err := s.Store.Dir()
	if err != nil {
		return err
	}
	release, err := lockFile(filepath.Join(dir, runningLock), false)
	if err != nil {
		return fmt.Errorf("an app is running, the update waits: %w", err)
	}
	defer release()
	if s.stop(StepRunningLocked) {
		return nil
	}
	if err := s.ours(ctx); err != nil {
		return kept(CheckVersion, err)
	}
	if err := s.Exchange(next, s.Target); err != nil {
		return failed(ReasonInstall, fmt.Errorf("%w: %w", ErrExchange, err))
	}
	exchanged = true
	if s.stop(StepExchanged) {
		return nil
	}
	syncDir(filepath.Dir(s.Target))
	release()

	// next now holds the old app.
	if err := os.RemoveAll(next); err != nil {
		log.Printf("appupdate: removing the old app, the next start will: %v", err)
	}
	if s.stop(StepRemovedOld) {
		return nil
	}
	if err := os.RemoveAll(filepath.Dir(staged)); err != nil {
		log.Printf("appupdate: removing the installed update: %v", err)
	}
	if s.stop(StepRemovedStaged) {
		return nil
	}
	keep.save(func(st *State) {
		st.Ready, st.InstallError, st.InstallAtQuit = nil, nil, ""
		delete(st.Builds, ready.SHA256)
	})
	s.stop(StepForgotten)
	return nil
}

// InstallFailure is why a version was not installed.
type InstallFailure struct {
	Reason string
	Err    error
	// Counted is a failure that counts against the build. The others are this
	// computer's situation, or said nothing sure.
	Counted  bool
	noAnswer bool
}

func (f *InstallFailure) Error() string {
	if f.noAnswer {
		return "not installed (" + f.Reason + ", no answer): " + f.Err.Error()
	}
	return "not installed (" + f.Reason + "): " + f.Err.Error()
}

func (f *InstallFailure) Unwrap() error { return f.Err }

// ErrExchange is the two apps not changing places.
var ErrExchange = errors.New("exchanging the apps")

// ours checks that the app at Target is still the one this helper is.
func (s *Swapper) ours(ctx context.Context) error {
	got, err := BundleVersion(ctx, s.Run, s.Target)
	if err != nil {
		return err
	}
	if got != s.Current {
		return fmt.Errorf("the installed app is %s, not %s", got, s.Current)
	}
	return nil
}

// room refuses a full copy that would not fit beside the app.
func (s *Swapper) room(staged string) error {
	var size int64
	err := filepath.WalkDir(staged, func(_ string, d fs.DirEntry, err error) error {
		if err != nil || !d.Type().IsRegular() {
			return err
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		size += info.Size()
		return nil
	})
	if err != nil {
		return err
	}
	free, err := s.Free(filepath.Dir(s.Target))
	if err != nil {
		return err
	}
	if need := uint64(size) + copySpare; free < need { // #nosec G115 -- a sum of file sizes
		return fmt.Errorf("%d MB free, the copy needs %d", free>>20, need>>20)
	}
	return nil
}

// tell records why the ready update was not installed, for Settings. A counted
// failure is one of the two after which it is given up.
func (s *Swapper) tell(ready ReadyUpdate, reason string, counted bool) {
	discard := false
	err := s.Store.Update(func(st *State) {
		if counted {
			b := st.Builds[ready.SHA256]
			b.InstallFailures++
			if st.Builds == nil {
				st.Builds = map[string]Build{}
			}
			st.Builds[ready.SHA256] = b
			if discard = b.InstallFailures >= maxInstallFailures; discard {
				reason, st.Ready = ReasonInstall, nil
			}
		}
		st.InstallError = &InstallError{Version: ready.Version, Reason: reason, At: time.Now().UTC()}
	})
	if err != nil {
		log.Printf("appupdate: %v", err)
		return
	}
	if discard {
		s.remove(ready)
	}
}

// silent says that what was run gave no answer: it was killed, by a signal or
// the time it had, or left something holding its output.
func silent(err error) bool {
	var ran interface {
		error
		ExitCode() int
	}
	return errors.Is(err, context.DeadlineExceeded) || errors.Is(err, exec.ErrWaitDelay) ||
		errors.As(err, &ran) && ran.ExitCode() < 0
}

// noAnswer records an install that got none, once a day. After maxUnanswered
// days the update is let go; the person can ask for it again.
func (s *Swapper) noAnswer(ready ReadyUpdate, reason string) {
	now := time.Now
	if s.Now != nil {
		now = s.Now
	}
	given := false
	err := s.Store.Update(func(st *State) {
		b := st.Builds[ready.SHA256]
		if at := now().UTC(); b.InstallUnansweredAt.IsZero() || at.Sub(b.InstallUnansweredAt).Abs() >= retryEvery {
			b.InstallUnanswered++
			b.InstallUnansweredAt = at
		}
		b.SelfCheckSilent = reason == ReasonSelfCheck
		if st.Builds == nil {
			st.Builds = map[string]Build{}
		}
		st.Builds[ready.SHA256] = b
		if given = b.InstallUnanswered >= maxUnanswered; given {
			st.Ready = nil
			if b.SelfCheckSilent {
				reason = ReasonNoAnswer
			}
		}
		st.InstallError = &InstallError{Version: ready.Version, Reason: reason, At: now().UTC()}
	})
	if err != nil {
		log.Printf("appupdate: %v", err)
		return
	}
	if given {
		s.remove(ready)
	}
}

// remove deletes the folder of an update that is not kept any longer.
func (s *Swapper) remove(ready ReadyUpdate) {
	dir, err := s.Store.Dir()
	if err == nil {
		err = os.RemoveAll(filepath.Join(dir, ready.Version))
	}
	if err != nil {
		log.Printf("appupdate: discarding the update: %v", err)
	}
}

// tooOld lets go of an update this system cannot run, without counting it
// against the build: Policy asks for it again once the system is new enough.
func (s *Swapper) tooOld(ready ReadyUpdate, needs string) {
	err := s.Store.Update(func(st *State) {
		b := st.Builds[ready.SHA256]
		b.NeedsSystem = needs
		if st.Builds == nil {
			st.Builds = map[string]Build{}
		}
		st.Builds[ready.SHA256] = b
		st.Ready = nil
		st.InstallError = &InstallError{Version: ready.Version, Reason: CheckSystem, Needs: needs, At: time.Now().UTC()}
	})
	if err != nil {
		log.Printf("appupdate: %v", err)
		return
	}
	s.remove(ready)
}

// syncTree writes the files of dir, and its folders' names, to the disk. It
// opens nothing outside dir, whatever becomes of it meanwhile.
func syncTree(dir string) error {
	root, err := os.OpenRoot(dir)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	return fs.WalkDir(root.FS(), ".", func(path string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() && !d.Type().IsRegular() {
			return err
		}
		f, err := root.Open(path)
		if err != nil {
			return err
		}
		defer func() { _ = f.Close() }()
		// Not every file system can write a folder's names.
		if err := f.Sync(); err != nil && !d.IsDir() {
			return err
		}
		return nil
	})
}

// syncDir writes a folder's names to the disk. Not every file system can.
func syncDir(dir string) {
	f, err := os.Open(dir) // #nosec G304 -- beside the app or in the updates folder
	if err != nil {
		return
	}
	defer func() { _ = f.Close() }()
	if err := f.Sync(); err != nil {
		log.Printf("appupdate: syncing %s: %v", dir, err)
	}
}

// RunningLock is what every running app holds for its life, shared. It waits
// while a helper exchanges the app.
func RunningLock(dir string) (func(), error) {
	if err := PrivateDir(dir); err != nil {
		return nil, err
	}
	return lockShared(filepath.Join(dir, runningLock))
}

// Start is what a release app does as it starts, before anything else: it
// takes the running lock, which release gives up, and clears what an install
// left. again says that bundle was replaced while this process was starting,
// that the new app was opened and that this one must end.
func Start(ctx context.Context, store *Store, bundle, current string, reopened bool, run Runner) (release func(), again bool) {
	release = func() {}
	dir, err := store.Dir()
	if err == nil {
		var held func()
		if held, err = RunningLock(dir); err == nil {
			release = held
		}
	}
	if err != nil {
		log.Printf("appupdate: no running lock: %v", err)
	}
	if bundle == "" {
		return release, false
	}
	if !reopened {
		got, err := BundleVersion(ctx, run, bundle)
		if err == nil && got != "v"+strings.TrimPrefix(current, "v") {
			out, err := run(ctx, openTool, "-n", bundle, "--args", ReopenedArg)
			if err == nil {
				return release, true
			}
			log.Printf("appupdate: opening the new app: %v: %s", err, out)
		}
	}
	keep := &Keep{Store: store, Beside: filepath.Dir(bundle), Current: current}
	if err := CleanStart(keep, bundle); err != nil {
		log.Printf("appupdate: clearing what an install left: %v", err)
	}
	return release, false
}

// CleanStart removes the copies a stopped helper left beside bundle, and what
// Keep.Clean does. It does nothing while a helper or a download works.
func CleanStart(k *Keep, bundle string) error {
	dir, err := k.Store.Dir()
	if err != nil {
		return err
	}
	_, err = os.Lstat(dir)
	kept := !errors.Is(err, fs.ErrNotExist)
	if kept {
		unlock, err := k.Lock()
		if errors.Is(err, ErrBusy) {
			return nil
		}
		if err != nil {
			return err
		}
		defer unlock()
	}
	err = removeCopies(bundle)
	if kept {
		err = errors.Join(err, k.CleanLocked())
	}
	return err
}

// removeCopies removes this user's copies beside bundle, never bundle itself.
func removeCopies(bundle string) error {
	if strings.HasPrefix(filepath.Base(bundle), copyPrefix) {
		return nil
	}
	beside := filepath.Dir(bundle)
	entries, err := os.ReadDir(beside)
	if err != nil {
		return err
	}
	var errs []error
	for _, e := range entries {
		if n := e.Name(); !strings.HasPrefix(n, copyPrefix) || !strings.HasSuffix(n, ".app") {
			continue
		}
		info, err := e.Info()
		if err != nil || !info.IsDir() || !owned(info) {
			continue
		}
		errs = append(errs, os.RemoveAll(filepath.Join(beside, e.Name())))
	}
	return errors.Join(errs...)
}

// SwapRequest reads the helper's environment.
func SwapRequest(getenv func(string) string) (pid int, relaunch bool, err error) {
	pid, err = strconv.Atoi(getenv(SwapPIDEnv))
	if err != nil || pid <= 1 {
		return 0, false, fmt.Errorf("%s=%q names no app", SwapPIDEnv, getenv(SwapPIDEnv))
	}
	return pid, getenv(SwapRelaunchEnv) == "1", nil
}

// ParentEnded reports when the process pid, which started this one, is gone.
// A pid reused since only makes the wait longer, up to its bound.
func ParentEnded(pid int) func() bool {
	child := os.Getppid() == pid
	return func() bool { return child && os.Getppid() != pid || processGone(pid) }
}

// OpenSwapLog opens updates/swap.log, starting it again when it has grown.
func OpenSwapLog(dir string) (io.WriteCloser, error) {
	if err := PrivateDir(dir); err != nil {
		return nil, err
	}
	path := filepath.Join(dir, swapLog)
	flags := os.O_CREATE | os.O_WRONLY | os.O_APPEND
	if info, err := os.Lstat(path); err == nil && info.Size() > maxSwapLog {
		flags |= os.O_TRUNC
	}
	return os.OpenFile(path, flags, 0o600) // #nosec G304 -- the app's own log
}
