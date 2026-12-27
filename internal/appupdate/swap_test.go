package appupdate

import (
	"context"
	"errors"
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

// bundle writes a throwaway app: its Info.plist is just the version, which the
// fake plutil reads, and its files name the version they belong to.
func bundle(t *testing.T, at, version string) string {
	t.Helper()
	for name, body := range map[string]string{
		"Contents/Info.plist":  version,
		"Contents/MacOS/orch":  "program " + version,
		"Contents/Resources/x": "resources " + version,
	} {
		mkdir(t, filepath.Dir(filepath.Join(at, name)))
		if err := os.WriteFile(filepath.Join(at, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	return at
}

// complete is the version of the app at dir when every file of it is there and
// of one version, "" when it is not a whole app.
func complete(dir string) string {
	v, err := os.ReadFile(filepath.Join(dir, "Contents/Info.plist"))
	if err != nil {
		return ""
	}
	for name, prefix := range map[string]string{"Contents/MacOS/orch": "program ", "Contents/Resources/x": "resources "} {
		if b, err := os.ReadFile(filepath.Join(dir, name)); err != nil || string(b) != prefix+string(v) {
			return ""
		}
	}
	return string(v)
}

func copyDir(from, to string) error { return os.CopyFS(to, os.DirFS(from)) }

// swapRig is an installed v0.30.0 with v0.31.0 ready, and the helper's seams
// faked.
type swapRig struct {
	t      *testing.T
	root   string
	target string
	s      *Swapper
	// calls is what was done, in order.
	calls    []string
	verified []string
	opened   [][]string

	cloneErr, dittoErr, exchangeErr, verifyErr error
	ended                                      bool
	// selfSays and selfErr are the new program's answer to the self-check;
	// selfHangs makes it give none. ran is the program that was asked.
	selfSays  string
	selfErr   error
	selfHangs bool
	ran       []string
}

const sha = "aa"

func newSwapRig(t *testing.T) *swapRig {
	t.Helper()
	r := &swapRig{t: t, root: t.TempDir(), ended: true, selfSays: "v0.31.0\n"}
	r.target = bundle(t, filepath.Join(r.root, "Applications", AppName), "0.30.0")
	store := testStore(filepath.Join(r.root, "updates"))
	bundle(t, filepath.Join(r.root, "updates", "v0.31.0", AppName), "0.31.0")
	if err := store.Update(func(s *State) { s.Ready = &ReadyUpdate{Version: "v0.31.0", SHA256: sha} }); err != nil {
		t.Fatal(err)
	}
	r.s = &Swapper{
		Store: store, Target: r.target, Current: "v0.30.0",
		ParentEnded: func() bool { return r.ended },
		Wait:        50 * time.Millisecond,
		Run: func(ctx context.Context, name string, args ...string) ([]byte, error) {
			switch filepath.Base(name) {
			case "plutil":
				if args[1] == "CFBundleExecutable" {
					return []byte("orch\n"), nil
				}
				return os.ReadFile(args[len(args)-1])
			case "orch":
				r.calls = append(r.calls, "self-check")
				r.ran = append(r.ran, name+" "+strings.Join(args, " "))
				if r.selfHangs {
					<-ctx.Done()
					return nil, ctx.Err()
				}
				return []byte(r.selfSays), r.selfErr
			case "ditto":
				r.calls = append(r.calls, "ditto")
				if r.dittoErr != nil {
					return nil, r.dittoErr
				}
				return nil, copyDir(args[0], args[1])
			case "open":
				r.calls = append(r.calls, "open")
				r.opened = append(r.opened, args)
				return nil, nil
			}
			return nil, errors.New("unexpected tool " + name)
		},
		Clone: func(from, to string) error {
			r.calls = append(r.calls, "clone")
			if r.cloneErr != nil {
				return r.cloneErr
			}
			return copyDir(from, to)
		},
		Exchange: func(a, b string) error {
			r.calls = append(r.calls, "exchange")
			if r.exchangeErr != nil {
				return r.exchangeErr
			}
			// Stands for renamex_np: the real one is one step.
			tmp := a + ".x"
			return errors.Join(os.Rename(a, tmp), os.Rename(b, a), os.Rename(tmp, b))
		},
		Verify: func(_ context.Context, app, want, current string) error {
			r.calls = append(r.calls, "verify")
			r.verified = append(r.verified, app+" "+want+" "+current)
			return r.verifyErr
		},
		Eligible: func(string) string { return "" },
		Free:     func(string) (uint64, error) { return 1 << 40, nil },
	}
	return r
}

// leftovers lists the helper's copies beside the app.
func (r *swapRig) leftovers() []string {
	m, _ := filepath.Glob(filepath.Join(r.root, "Applications", ".orch-update-*"))
	return m
}

func (r *swapRig) installed(want string) {
	r.t.Helper()
	if got := complete(r.target); got != want {
		r.t.Errorf("the installed app is %q, want %q", got, want)
	}
}

// untouched is an outcome that changed nothing: the old app, the ready update
// and no copy beside it.
func (r *swapRig) untouched(failures int, reason string) {
	r.t.Helper()
	r.installed("0.30.0")
	if l := r.leftovers(); len(l) != 0 {
		r.t.Errorf("left %v", l)
	}
	st := r.s.Store.Read()
	if st.Ready == nil || !exists(filepath.Join(r.root, "updates", "v0.31.0", AppName)) {
		r.t.Error("the ready update is gone")
	}
	if got := st.Builds[sha]; got.InstallFailures != failures || got.Refused != "" {
		r.t.Errorf("build = %+v, want %d install failures and no ban", got, failures)
	}
	got := ""
	if st.InstallError != nil {
		got = st.InstallError.Reason
	}
	if got != reason {
		r.t.Errorf("the person is told %q, want %q", got, reason)
	}
	if slices.Contains(r.calls, "exchange") && r.exchangeErr == nil {
		r.t.Error("exchanged")
	}
}

func TestSwapReplaces(t *testing.T) {
	for _, relaunch := range []bool{false, true} {
		r := newSwapRig(t)
		if err := r.s.Swap(context.Background(), relaunch); err != nil {
			t.Fatal(err)
		}
		r.installed("0.31.0")
		if l := r.leftovers(); len(l) != 0 {
			t.Errorf("left %v", l)
		}
		st := r.s.Store.Read()
		if st.Ready != nil || st.InstallError != nil || exists(filepath.Join(r.root, "updates", "v0.31.0")) {
			t.Errorf("after the swap: %+v", st)
		}
		// What was verified is the copy beside the app, which is what is
		// exchanged, and nothing comes between but the lock.
		copied := filepath.Join(r.root, "Applications", ".orch-update-v0.31.0-")
		if len(r.verified) != 1 || !strings.HasPrefix(r.verified[0], copied) || !strings.HasSuffix(r.verified[0], " v0.31.0 v0.30.0") {
			t.Errorf("verified %q", r.verified)
		}
		want := []string{"clone", "verify", "self-check", "exchange"}
		if relaunch {
			want = append(want, "open")
		}
		if !slices.Equal(r.calls, want) {
			t.Errorf("did %q, want %q", r.calls, want)
		}
		// The program asked is the verified copy's own.
		if len(r.ran) != 1 || !strings.HasPrefix(r.ran[0], copied) || !strings.HasSuffix(r.ran[0], "/Contents/MacOS/orch --self-check") {
			t.Errorf("self-checked %q", r.ran)
		}
		if relaunch && (len(r.opened) != 1 || !slices.Equal(r.opened[0], []string{"-n", r.target})) {
			t.Errorf("opened %q", r.opened)
		}
	}
}

func TestSwapCopiesWithDittoWithoutClones(t *testing.T) {
	r := newSwapRig(t)
	r.cloneErr = errors.New("not supported")
	if err := r.s.Swap(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	r.installed("0.31.0")
	if !slices.Contains(r.calls, "ditto") {
		t.Errorf("did %q", r.calls)
	}
}

func TestSwapChangesNothing(t *testing.T) {
	boom := errors.New("boom")
	cases := map[string]struct {
		set      func(*testing.T, *swapRig)
		failures int
		reason   string
	}{
		"a refused copy": {set: func(_ *testing.T, r *swapRig) {
			r.verifyErr = &VerifyError{Check: CheckSignature, Err: boom}
		}, failures: 1, reason: "signature"},
		"a check with no answer": {set: func(_ *testing.T, r *swapRig) {
			r.verifyErr = &VerifyError{Check: CheckGatekeeper, Err: boom, Unanswered: true}
		}, reason: "gatekeeper"},
		"the parent stays": {set: func(_ *testing.T, r *swapRig) { r.ended = false }},
		"an app is running": {set: func(t *testing.T, r *swapRig) {
			release, err := RunningLock(filepath.Join(r.root, "updates"))
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(release)
		}},
		"a download or another helper": {set: func(t *testing.T, r *swapRig) {
			release, err := (&Keep{Store: r.s.Store}).Lock()
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(release)
		}},
		"the copy fails": {set: func(_ *testing.T, r *swapRig) { r.cloneErr, r.dittoErr = boom, boom }, failures: 1, reason: "install"},
		"no room to copy": {set: func(_ *testing.T, r *swapRig) {
			r.cloneErr = boom
			r.s.Free = func(string) (uint64, error) { return 1 << 10, nil }
		}, reason: "disk"},
		"the exchange fails": {set: func(_ *testing.T, r *swapRig) { r.exchangeErr = boom }, failures: 1, reason: "install"},
		"cannot replace itself": {set: func(_ *testing.T, r *swapRig) {
			r.s.Eligible = func(string) string { return NotWritable }
		}, reason: "not-writable"},
		"the new version does not load": {set: func(_ *testing.T, r *swapRig) { r.selfErr = exit(134) }, failures: 1, reason: "self-check"},
		"the new version says another":  {set: func(_ *testing.T, r *swapRig) { r.selfSays = "v0.30.0\n" }, failures: 1, reason: "self-check"},
		"the new version says nothing":  {set: func(_ *testing.T, r *swapRig) { r.selfSays = "" }, failures: 1, reason: "self-check"},
		"the new version never answers": {set: func(t *testing.T, r *swapRig) {
			was := selfCheckTimeout
			selfCheckTimeout = 50 * time.Millisecond
			t.Cleanup(func() { selfCheckTimeout = was })
			r.selfHangs = true
		}, reason: "self-check"},
		"the self-check is killed":       {set: func(_ *testing.T, r *swapRig) { r.selfErr = exit(-1) }, reason: "self-check"},
		"the copy is killed":             {set: func(_ *testing.T, r *swapRig) { r.cloneErr, r.dittoErr = boom, exit(-1) }, reason: "install"},
		"the copy takes too long":        {set: func(_ *testing.T, r *swapRig) { r.cloneErr, r.dittoErr = boom, context.DeadlineExceeded }, reason: "install"},
		"the app was replaced meanwhile": {set: func(_ *testing.T, r *swapRig) { r.s.Current = "v0.29.0" }, reason: "version"},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			r := newSwapRig(t)
			c.set(t, r)
			err := r.s.Swap(context.Background(), false)
			if err == nil {
				t.Error("no word of why nothing was installed")
			}
			r.untouched(c.failures, c.reason)
		})
	}
}

// No answer bans nothing. It is counted once a day, and after three the
// update is let go until the person asks for it.
func TestSwapNoAnswerBansNothing(t *testing.T) {
	r := newSwapRig(t)
	now := checked
	r.s.Now = func() time.Time { return now }
	r.selfErr = exit(-1)
	try := func(want int) {
		t.Helper()
		if err := r.s.Swap(context.Background(), false); err == nil {
			t.Error("no word of why nothing was installed")
		}
		if b := r.s.Store.Read().Builds[sha]; b.InstallUnanswered != want || b.InstallFailures != 0 || b.Refused != "" {
			t.Errorf("build = %+v, want %d without an answer", b, want)
		}
	}
	try(1)
	now = now.Add(time.Hour) // another quit the same day
	try(1)
	now = now.Add(24 * time.Hour)
	try(2)
	now = now.Add(24 * time.Hour)
	try(3)
	st := r.s.Store.Read()
	if st.Ready != nil || exists(filepath.Join(r.root, "updates", "v0.31.0")) {
		t.Error("still kept after three days without an answer")
	}
	// Given up: it is said that it did not answer, not that replacing failed.
	if st.InstallError == nil || st.InstallError.Reason != "no-answer" {
		t.Errorf("told %+v", st.InstallError)
	}
	if got := decide(nil, release("v0.31.0", sha), st, now); got.Action != ActionNone || got.Reason != "no-answer" {
		t.Errorf("by itself: %+v", got)
	}
	if got := decide(func(p *Policy) { p.Asked = true }, release("v0.31.0", sha), st, now); got.Action != ActionDownload {
		t.Errorf("asked by the person: %+v", got)
	}
}

// Whatever happens after the app ended, the person who pressed Restart now
// gets an app back; while it has not ended, nothing is opened.
func TestSwapRelaunchesAfterAFailure(t *testing.T) {
	r := newSwapRig(t)
	r.verifyErr = &VerifyError{Check: CheckSignature, Err: errors.New("x")}
	if err := r.s.Swap(context.Background(), true); err == nil {
		t.Error("no error")
	}
	if len(r.opened) != 1 {
		t.Errorf("opened %q", r.opened)
	}
	r = newSwapRig(t)
	r.ended = false
	_ = r.s.Swap(context.Background(), true)
	if len(r.opened) != 0 {
		t.Errorf("the parent runs, yet opened %q", r.opened)
	}
}

func TestSwapTwoFailuresDiscard(t *testing.T) {
	r := newSwapRig(t)
	r.exchangeErr = errors.New("x")
	_ = r.s.Swap(context.Background(), false)
	r.untouched(1, "install")
	_ = r.s.Swap(context.Background(), false)
	r.installed("0.30.0")
	st := r.s.Store.Read()
	if st.Ready != nil || exists(filepath.Join(r.root, "updates", "v0.31.0")) {
		t.Error("still kept after two failures")
	}
	if st.InstallError == nil || st.InstallError.Reason != ReasonInstall || st.InstallError.Version != "v0.31.0" {
		t.Errorf("told %+v", st.InstallError)
	}
	if got := decide(nil, release("v0.31.0", sha), st, checked); got.Action != ActionNone {
		t.Errorf("downloaded again: %+v", got)
	}
}

// A kill or a power cut after any step: a whole app is at the path, and the
// next start clears what was left.
func TestSwapStoppedAfterEachStep(t *testing.T) {
	if len(SwapSteps) < 8 {
		t.Fatalf("steps: %q", SwapSteps)
	}
	for _, step := range SwapSteps {
		t.Run(step, func(t *testing.T) {
			r := newSwapRig(t)
			reached := false
			r.s.Stop = func(s string) bool {
				reached = reached || s == step
				return s == step
			}
			_ = r.s.Swap(context.Background(), true)
			if !reached {
				t.Fatal("the step was never reached")
			}
			if len(r.opened) != 0 {
				t.Error("a stopped helper opened the app")
			}
			after := slices.Index(SwapSteps, step) >= slices.Index(SwapSteps, StepExchanged)
			want := "0.30.0"
			if after {
				want = "0.31.0"
			}
			r.installed(want)

			// The next start of whichever app is there.
			keep := &Keep{Store: r.s.Store, Beside: filepath.Dir(r.target), Current: "v" + want}
			if err := CleanStart(keep, r.target); err != nil {
				t.Fatal(err)
			}
			r.installed(want)
			if l := r.leftovers(); len(l) != 0 {
				t.Errorf("left %v", l)
			}
			st := r.s.Store.Read()
			if after && (st.Ready != nil || exists(filepath.Join(r.root, "updates", "v0.31.0"))) {
				t.Errorf("the installed update is still kept: %+v", st.Ready)
			}
			if !after && st.Ready == nil {
				t.Error("the update not installed yet was dropped")
			}
		})
	}
}

// A partial copy, as a kill in the middle of ditto leaves, is replaced, never
// exchanged as it is.
func TestSwapRedoesAPartialCopy(t *testing.T) {
	r := newSwapRig(t)
	mkdir(t, filepath.Join(r.s.copyPath("v0.31.0"), "Contents"))
	if err := r.s.Swap(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	r.installed("0.31.0")
}

// What a library prints on the way does not hide the version.
func TestSwapSelfCheckReadsTheVersionAmongOtherLines(t *testing.T) {
	r := newSwapRig(t)
	r.selfSays = "objc: a warning\nv0.31.0\n"
	if err := r.s.Swap(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	r.installed("0.31.0")
}

// The app may change between the first look and the exchange: it is looked at
// again under the running lock.
func TestSwapLooksAgainUnderTheRunningLock(t *testing.T) {
	r := newSwapRig(t)
	r.s.Verify = func(context.Context, string, string, string) error {
		bundle(t, r.target, "0.32.0") // installed by hand meanwhile
		return nil
	}
	if err := r.s.Swap(context.Background(), false); err == nil {
		t.Error("no word of why nothing was installed")
	}
	r.installed("0.32.0")
	if slices.Contains(r.calls, "exchange") || len(r.leftovers()) != 0 {
		t.Errorf("did %q, left %v", r.calls, r.leftovers())
	}
}

// A copy that cannot be written to the disk is not checked, let alone
// exchanged.
func TestSwapSyncsTheCopyFirst(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root reads any file")
	}
	r := newSwapRig(t)
	r.s.Clone = func(from, to string) error {
		if err := copyDir(from, to); err != nil {
			return err
		}
		return os.Chmod(filepath.Join(to, "Contents", "Resources", "x"), 0)
	}
	if err := r.s.Swap(context.Background(), false); err == nil {
		t.Error("no word of why nothing was installed")
	}
	if len(r.verified) != 0 {
		t.Errorf("verified %q", r.verified)
	}
	r.untouched(1, ReasonInstall)
}

// A check the closing Mac cut short says nothing about the new version.
func TestSwapSelfCheckCancelledIsNoFailure(t *testing.T) {
	r := newSwapRig(t)
	ctx, cancel := context.WithCancel(context.Background())
	r.s.Verify = func(context.Context, string, string, string) error { cancel(); return nil }
	r.selfErr = errors.New("killed")
	if err := r.s.Swap(ctx, false); !errors.Is(err, context.Canceled) {
		t.Errorf("Swap = %v", err)
	}
	r.untouched(0, "")
}

// A version this Mac is too old for is let go, without counting against it,
// and Settings can say which macOS it needs.
func TestSwapDropsAnUpdateTheSystemIsTooOldFor(t *testing.T) {
	r := newSwapRig(t)
	r.verifyErr = &VerifyError{Check: CheckSystem, Needs: "14.0", Err: errors.New("too old")}
	if err := r.s.Swap(context.Background(), false); err == nil {
		t.Error("no error")
	}
	r.installed("0.30.0")
	st := r.s.Store.Read()
	if st.Ready != nil || exists(filepath.Join(r.root, "updates", "v0.31.0")) {
		t.Error("an update that cannot be installed here is still kept")
	}
	if b := st.Builds[sha]; b.NeedsSystem != "14.0" || b.InstallFailures != 0 || b.Refused != "" {
		t.Errorf("build = %+v", b)
	}
	if st.InstallError == nil || st.InstallError.Reason != CheckSystem || st.InstallError.Needs != "14.0" {
		t.Errorf("told %+v", st.InstallError)
	}
}

// An app that runs from a helper's copy removes no copy: it would remove
// itself.
func TestCleanStartFromACopyRemovesNothing(t *testing.T) {
	r := newSwapRig(t)
	self := bundle(t, r.s.copyPath("v0.31.0"), "0.31.0")
	keep := &Keep{Store: r.s.Store, Beside: filepath.Dir(self), Current: "v0.31.0"}
	if err := CleanStart(keep, self); err != nil {
		t.Fatal(err)
	}
	if got := complete(self); got != "0.31.0" {
		t.Errorf("the running app is %q", got)
	}
}

func TestCleanStart(t *testing.T) {
	r := newSwapRig(t)
	keep := &Keep{Store: r.s.Store, Beside: filepath.Dir(r.target), Current: "v0.30.0"}
	old := bundle(t, r.s.copyPath("v0.31.0"), "0.31.0")
	other := bundle(t, filepath.Join(r.root, "Applications", "Other.app"), "1.0.0")

	// A helper at work: its copy is not touched.
	unlock, err := keep.Lock()
	if err != nil {
		t.Fatal(err)
	}
	if err := CleanStart(keep, r.target); err != nil || !exists(old) {
		t.Errorf("under a helper: %v, copy there %v", err, exists(old))
	}
	unlock()

	// Another macOS user's copy is theirs.
	func() {
		defer func(f func() int) { getuid = f }(getuid)
		getuid = func() int { return os.Getuid() + 1 }
		if err := CleanStart(keep, r.target); err != nil || !exists(old) {
			t.Errorf("another user's copy: %v, there %v", err, exists(old))
		}
	}()

	if err := CleanStart(keep, r.target); err != nil || exists(old) || !exists(other) {
		t.Errorf("%v, copy there %v, other app there %v", err, exists(old), exists(other))
	}
}

// An app another user installed could be exchanged by an admin, but the old
// one could not be removed: not eligible.
func TestLocationAnotherUsersApp(t *testing.T) {
	_, exe := app(t)
	defer func(f func() int) { getuid = f }(getuid)
	getuid = func() int { return os.Getuid() + 1 }
	if got := Eligibility(Facts{}.Look(exe)); got != NotWritable {
		t.Errorf("Eligibility = %q", got)
	}
}

func TestStartHoldsTheRunningLock(t *testing.T) {
	r := newSwapRig(t)
	dir := filepath.Join(r.root, "updates")
	release, again := Start(context.Background(), r.s.Store, r.target, "v0.30.0", false, r.s.Run)
	if again {
		t.Fatal("reopened the same version")
	}
	if _, err := lockFile(filepath.Join(dir, runningLock), false); !errors.Is(err, ErrBusy) {
		t.Errorf("a helper takes the lock of a running app: %v", err)
	}
	// Two apps of one user hold it at once.
	second, err := RunningLock(dir)
	if err != nil {
		t.Fatal(err)
	}
	second()
	release()
	free, err := lockFile(filepath.Join(dir, runningLock), false)
	if err != nil {
		t.Fatal(err)
	}
	free()
}

// An app that waited for the lock while it was being replaced opens the new
// one, once.
func TestStartReopensASwappedApp(t *testing.T) {
	r := newSwapRig(t)
	release, again := Start(context.Background(), r.s.Store, r.target, "v0.29.0", false, r.s.Run)
	release()
	if !again || len(r.opened) != 1 || !slices.Equal(r.opened[0], []string{"-n", r.target, "--args", ReopenedArg}) {
		t.Errorf("again %v, opened %q", again, r.opened)
	}
	// A bundle whose version never matches its program does not loop.
	release, again = Start(context.Background(), r.s.Store, r.target, "v0.29.0", true, r.s.Run)
	release()
	if again || len(r.opened) != 1 {
		t.Errorf("reopened again: %v %q", again, r.opened)
	}
}

func TestStartWaitsForTheExchange(t *testing.T) {
	r := newSwapRig(t)
	unlock, err := lockFile(filepath.Join(r.root, "updates", runningLock), false)
	if err != nil {
		t.Fatal(err)
	}
	done := make(chan struct{})
	go func() {
		release, _ := Start(context.Background(), r.s.Store, r.target, "v0.30.0", false, r.s.Run)
		release()
		close(done)
	}()
	select {
	case <-done:
		t.Fatal("started during an exchange")
	case <-time.After(100 * time.Millisecond):
	}
	unlock()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("never started")
	}
}

func TestParentEnded(t *testing.T) {
	cmd := exec.Command("/bin/sleep", "60")
	if err := cmd.Start(); err != nil {
		t.Skip(err)
	}
	ended := ParentEnded(cmd.Process.Pid)
	if ended() {
		t.Error("a running process has ended")
	}
	_ = cmd.Process.Kill()
	_ = cmd.Wait()
	if !ended() {
		t.Error("a process that is gone runs")
	}
	// This test's own parent is running.
	if ParentEnded(os.Getppid())() {
		t.Error("the parent has ended")
	}
}

// The helper's environment names the app it waits for; without one it does
// nothing.
func TestSwapRequest(t *testing.T) {
	env := func(pid, relaunch string) func(string) string {
		return func(k string) string { return map[string]string{SwapPIDEnv: pid, SwapRelaunchEnv: relaunch}[k] }
	}
	if pid, relaunch, err := SwapRequest(env("4242", "1")); err != nil || pid != 4242 || !relaunch {
		t.Errorf("%d %v %v", pid, relaunch, err)
	}
	if _, relaunch, err := SwapRequest(env("4242", "")); err != nil || relaunch {
		t.Errorf("relaunch %v, %v", relaunch, err)
	}
	for _, pid := range []string{"", "x", "0", "1", "-5"} {
		if _, _, err := SwapRequest(env(pid, "1")); err == nil {
			t.Errorf("pid %q passed", pid)
		}
	}
}

func TestSwapLogIsBounded(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "updates")
	path := filepath.Join(dir, "swap.log")
	write := func(s string) {
		f, err := OpenSwapLog(dir)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := f.Write([]byte(s)); err != nil {
			t.Fatal(err)
		}
		_ = f.Close()
	}
	size := func() int64 {
		info, err := os.Stat(path)
		if err != nil {
			t.Fatal(err)
		}
		return info.Size()
	}
	write("a")
	write("b")
	if size() != 2 {
		t.Errorf("not appended: %d", size())
	}
	write(strings.Repeat("x", 300<<10))
	write("c")
	if size() != 1 {
		t.Errorf("grew to %d", size())
	}
}

// The helper writes in the updates folder and beside the app, nowhere else:
// no settings are read or made.
func TestSwapWritesOnlyItsOwn(t *testing.T) {
	r := newSwapRig(t)
	if err := r.s.Swap(context.Background(), false); err != nil {
		t.Fatal(err)
	}
	r.installed("0.31.0")
	err := filepath.WalkDir(r.root, func(p string, _ fs.DirEntry, err error) error {
		rel, _ := filepath.Rel(r.root, p)
		rel = filepath.ToSlash(rel)
		if rel != "." && rel != "updates" && rel != "Applications" &&
			!strings.HasPrefix(rel, "updates/") && !strings.HasPrefix(rel, "Applications/"+AppName) {
			t.Errorf("made %s", rel)
		}
		return err
	})
	if err != nil {
		t.Fatal(err)
	}
}

// The desktop module's main() has no test that runs here: its order is read.
// The helper comes before anything that opens a window, a service or the
// settings, and the running lock right after the askpass hook.
// selfChecked, main's first call, is the contract's answer and nothing else.
func TestDesktopAnswersTheSelfCheck(t *testing.T) {
	f, err := parser.ParseFile(token.NewFileSet(), "../../desktop/updateswap.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var calls []string
	for _, d := range f.Decls {
		if fn, ok := d.(*ast.FuncDecl); ok && fn.Name.Name == "selfChecked" {
			if len(fn.Body.List) != 1 {
				t.Errorf("selfChecked has %d statements", len(fn.Body.List))
			}
			ast.Inspect(fn.Body, func(n ast.Node) bool {
				if c, ok := n.(*ast.CallExpr); ok {
					if s, ok := c.Fun.(*ast.SelectorExpr); ok {
						calls = append(calls, s.Sel.Name)
					}
				}
				return true
			})
		}
	}
	if !slices.Equal(calls, []string{"AnswerSelfCheck"}) {
		t.Errorf("selfChecked calls %q", calls)
	}
}

func TestMainStartsWithTheHelper(t *testing.T) {
	f, err := parser.ParseFile(token.NewFileSet(), "../../desktop/main.go", nil, 0)
	if err != nil {
		t.Fatal(err)
	}
	var first []string
	for _, d := range f.Decls {
		if fn, ok := d.(*ast.FuncDecl); ok && fn.Name.Name == "main" {
			for _, s := range fn.Body.List[:min(4, len(fn.Body.List))] {
				ast.Inspect(s, func(n ast.Node) bool {
					if c, ok := n.(*ast.CallExpr); ok {
						if id, ok := c.Fun.(*ast.Ident); ok {
							first = append(first, id.Name)
						}
					}
					return true
				})
			}
		}
	}
	// The self-check comes before everything: the helper that asks has its own
	// variables set, which a new app must not act on.
	want := []string{"selfChecked", "runUpdateHelperIfRequested", "runAskpassIfRequested", "holdUpdateLock"}
	if !slices.Equal(first, want) {
		t.Errorf("main() starts with %q, want %q", first, want)
	}
}
