//go:build updatee2e

package main

// A real swap: throwaway ad-hoc signed bundles in temporary folders, real
// renames, real codesign, the helper as its own process. Nothing outside those
// folders is read or changed, and never /Applications.
//
//	go test -tags updatee2e -run UpdateE2E .

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/appupdate"
)

const (
	e2eOld = "v0.0.1"
	e2eNew = "v0.0.2"
	// e2eKill and e2eWait are read only by this test binary, run as the helper.
	e2eKill = "ORCH_E2E_KILL"
	e2eWait = "ORCH_E2E_WAIT"
)

// The old app's program is this test binary. Run from inside a bundle it is
// either the update helper or the app the helper opened again; it runs before
// TestMain and never returns.
func init() {
	exe, err := os.Executable()
	if err != nil {
		return
	}
	bundle := appupdate.Bundle(exe)
	if bundle == "" {
		return
	}
	if os.Getenv(appupdate.SwapEnv) != "1" {
		_ = os.WriteFile(filepath.Join(filepath.Dir(bundle), "started"), []byte("0.0.1"), 0o600) // #nosec G306 G703 -- the test's own marker
		os.Exit(0)
	}
	version, updateHelperDev = e2eOld, false
	// Ad-hoc bundles have no team and no notarization: codesign's own check
	// and the version are what is left.
	updateHelperVerifier = func(run commandRunner, _ string) verifier {
		return func(ctx context.Context, app, want, current string) error {
			if out, err := run(ctx, "/usr/bin/codesign", "--verify", "--deep", "--strict", app); err != nil {
				return &verifyError{Check: appupdate.CheckSignature, Err: fmt.Errorf("%w: %s", err, out)}
			}
			got, err := appupdate.BundleVersion(ctx, run, app)
			if err != nil || got != want || got == current {
				return &verifyError{Check: appupdate.CheckVersion, Err: fmt.Errorf("%q: %v", got, err)}
			}
			return nil
		}
	}
	if d, err := time.ParseDuration(os.Getenv(e2eWait)); err == nil {
		updateHelperWait = d
	}
	if step := os.Getenv(e2eKill); step != "" {
		updateHelperStop = func(s string) bool {
			if s == step {
				_ = syscall.Kill(os.Getpid(), syscall.SIGKILL)
				select {}
			}
			return false
		}
	}
	runUpdateHelperIfRequested()
	os.Exit(1) // it does not return
}

func e2eRun(t *testing.T, name string, args ...string) {
	t.Helper()
	if out, err := exec.Command(name, args...).CombinedOutput(); err != nil { // #nosec G204 -- the test's own commands
		t.Fatalf("%s %q: %v\n%s", name, args, err, out)
	}
}

func e2eWrite(t *testing.T, path string, data []byte, mode os.FileMode) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, data, mode); err != nil { // #nosec G306 G703 -- a fixture
		t.Fatal(err)
	}
}

// e2eBundle makes and ad-hoc signs an app of version around program.
func e2eBundle(t *testing.T, at, version, program string) {
	t.Helper()
	bin, err := os.ReadFile(program) // #nosec G304 -- this test binary or the one built here
	if err != nil {
		t.Fatal(err)
	}
	plist := `<?xml version="1.0" encoding="UTF-8"?>
<plist version="1.0"><dict>
<key>CFBundleExecutable</key><string>orch</string>
<key>CFBundleIdentifier</key><string>` + appupdate.AppID + `</string>
<key>CFBundlePackageType</key><string>APPL</string>
<key>CFBundleShortVersionString</key><string>` + strings.TrimPrefix(version, "v") + `</string>
<key>LSBackgroundOnly</key><true/>
</dict></plist>
`
	e2eWrite(t, filepath.Join(at, "Contents", "Info.plist"), []byte(plist), 0o644)
	e2eWrite(t, filepath.Join(at, "Contents", "MacOS", "orch"), bin, 0o755)
	e2eWrite(t, filepath.Join(at, "Contents", "Resources", "data"), []byte(version), 0o644)
	e2eRun(t, "/usr/bin/codesign", "--force", "--deep", "-s", "-", at)
}

// e2eNewProgram writes the version it is beside its bundle and ends.
func e2eNewProgram(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	src := filepath.Join(dir, "main.go")
	e2eWrite(t, src, []byte(`package main

import (
	"fmt"
	"os"
	"path/filepath"
)

func main() {
	for _, a := range os.Args[1:] {
		if a == "--self-check" {
			fmt.Println("v0.0.2")
			return
		}
	}
	exe, _ := os.Executable()
	beside := filepath.Dir(filepath.Dir(filepath.Dir(filepath.Dir(exe))))
	_ = os.WriteFile(filepath.Join(beside, "started"), []byte("0.0.2"), 0o600)
}
`), 0o600)
	bin := filepath.Join(dir, "new")
	e2eRun(t, "go", "build", "-o", bin, src)
	return bin
}

// e2eRig is v0.0.1 installed in apps with v0.0.2 ready, under its own home.
type e2eRig struct {
	t                  *testing.T
	home, apps, target string
	updates, staged    string
	store              *appupdate.Store
}

func newE2ERig(t *testing.T, apps, newProgram string) *e2eRig {
	t.Helper()
	// Short and free of links: the helper resolves its own path.
	home, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HOME", home)
	if apps == "" {
		apps = filepath.Join(home, "Apps")
	}
	config, err := os.UserConfigDir()
	if err != nil {
		t.Fatal(err)
	}
	r := &e2eRig{t: t, home: home, apps: apps, target: filepath.Join(apps, appupdate.AppName),
		updates: filepath.Join(config, "orch", "updates")}
	r.staged = filepath.Join(r.updates, e2eNew, appupdate.AppName)
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	e2eBundle(t, r.target, e2eOld, self)
	e2eBundle(t, r.staged, e2eNew, newProgram)
	r.store = &appupdate.Store{Dir: func() (string, error) { return r.updates, nil }, Write: writeFileAtomic}
	if err := r.store.Update(func(s *updateState) {
		s.Ready = &appupdate.ReadyUpdate{Version: e2eNew, SHA256: "aa"}
	}); err != nil {
		t.Fatal(err)
	}
	return r
}

// gonePID is the pid of a process that has ended.
func gonePID(t *testing.T) int {
	t.Helper()
	cmd := exec.Command("/usr/bin/true")
	if err := cmd.Run(); err != nil {
		t.Fatal(err)
	}
	return cmd.Process.Pid
}

// helper runs the installed app as its own update helper and waits for it.
func (r *e2eRig) helper(pid int, relaunch bool, env ...string) error {
	r.t.Helper()
	cmd := exec.Command(filepath.Join(r.target, "Contents", "MacOS", "orch")) // #nosec G204 -- the fixture
	again := "0"
	if relaunch {
		again = "1"
	}
	cmd.Env = append(append(os.Environ(), "HOME="+r.home,
		appupdate.SwapEnv+"=1",
		fmt.Sprintf("%s=%d", appupdate.SwapPIDEnv, pid),
		appupdate.SwapRelaunchEnv+"="+again), env...)
	out, err := cmd.CombinedOutput()
	if len(out) > 0 {
		r.t.Logf("helper: %s", out)
	}
	if log, readErr := os.ReadFile(filepath.Join(r.updates, "swap.log")); readErr == nil {
		r.t.Logf("swap.log:\n%s", log)
	}
	return err
}

// installed checks that a complete, signed app of version is at the path.
func (r *e2eRig) installed(version string) {
	r.t.Helper()
	e2eRun(r.t, "/usr/bin/codesign", "--verify", "--deep", "--strict", r.target)
	got, err := appupdate.BundleVersion(context.Background(), runTool, r.target)
	if err != nil || got != version {
		r.t.Errorf("installed %q (%v), want %s", got, err, version)
	}
}

func (r *e2eRig) noLeftovers() {
	r.t.Helper()
	if m, _ := filepath.Glob(filepath.Join(r.apps, ".orch-*")); len(m) != 0 {
		r.t.Errorf("left beside the app: %v", m)
	}
}

// unchanged is an install that did not happen: the old app, the ready one
// kept, and reason told.
func (r *e2eRig) unchanged(reason string) {
	r.t.Helper()
	r.installed(e2eOld)
	r.noLeftovers()
	st := r.store.Read()
	if st.Ready == nil {
		r.t.Error("the ready update is gone")
	}
	got := ""
	if st.InstallError != nil {
		got = st.InstallError.Reason
	}
	if got != reason {
		r.t.Errorf("told %q, want %q", got, reason)
	}
}

func (r *e2eRig) swapped() {
	r.t.Helper()
	r.installed(e2eNew)
	r.noLeftovers()
	if st := r.store.Read(); st.Ready != nil || st.InstallError != nil {
		r.t.Errorf("state after the swap: %+v %+v", st.Ready, st.InstallError)
	}
	if _, err := os.Lstat(filepath.Join(r.updates, e2eNew)); !errors.Is(err, os.ErrNotExist) {
		r.t.Errorf("the staged app is still there: %v", err)
	}
}

// started waits for the app the helper opened to say which it is.
func (r *e2eRig) started(want string) {
	r.t.Helper()
	marker := filepath.Join(r.apps, "started")
	for until := time.Now().Add(time.Minute); time.Now().Before(until); time.Sleep(200 * time.Millisecond) {
		if b, err := os.ReadFile(marker); err == nil && len(b) > 0 { // #nosec G304 -- the fixture's marker
			if string(b) != want {
				r.t.Errorf("opened %s, want %s", b, want)
			}
			return
		}
	}
	r.t.Error("the app was not opened")
}

func TestUpdateE2E(t *testing.T) {
	newer := e2eNewProgram(t)

	t.Run("swap", func(t *testing.T) {
		r := newE2ERig(t, "", newer)
		if err := r.helper(gonePID(t), false); err != nil {
			t.Fatal(err)
		}
		r.swapped()
		// The helper reads no settings and makes none.
		if _, err := os.Lstat(filepath.Join(filepath.Dir(r.updates), "desktop.json")); !errors.Is(err, os.ErrNotExist) {
			t.Errorf("desktop.json: %v", err)
		}
	})

	t.Run("relaunch", func(t *testing.T) {
		r := newE2ERig(t, "", newer)
		if err := r.helper(gonePID(t), true); err != nil {
			t.Fatal(err)
		}
		r.swapped()
		r.started("0.0.2")
	})

	t.Run("parent alive", func(t *testing.T) {
		r := newE2ERig(t, "", newer)
		_ = r.helper(os.Getpid(), true, e2eWait+"=2s")
		r.unchanged("")
		if _, err := os.Lstat(filepath.Join(r.apps, "started")); err == nil {
			t.Error("opened an app beside the running one")
		}
	})

	t.Run("lock held", func(t *testing.T) {
		r := newE2ERig(t, "", newer)
		release, err := appupdate.RunningLock(r.updates)
		if err != nil {
			t.Fatal(err)
		}
		defer release()
		_ = r.helper(gonePID(t), false)
		r.unchanged("")
	})

	t.Run("changed after signing", func(t *testing.T) {
		r := newE2ERig(t, "", newer)
		e2eWrite(t, filepath.Join(r.staged, "Contents", "Resources", "data"), []byte("changed"), 0o644)
		_ = r.helper(gonePID(t), true)
		r.unchanged(appupdate.CheckSignature)
		r.started("0.0.1")
	})

	// Signed and whole, yet it cannot run: the old app stays.
	t.Run("does not run", func(t *testing.T) {
		r := newE2ERig(t, "", "/usr/bin/false")
		_ = r.helper(gonePID(t), false)
		r.unchanged(appupdate.ReasonSelfCheck)
	})

	t.Run("read-only folder", func(t *testing.T) {
		r := newE2ERig(t, "", newer)
		if err := os.Chmod(r.apps, 0o500); err != nil { // #nosec G302 -- a test folder
			t.Fatal(err)
		}
		defer func() { _ = os.Chmod(r.apps, 0o700) }() // #nosec G302
		_ = r.helper(gonePID(t), false)
		r.unchanged(appupdate.NotWritable)
	})

	for _, fs := range []string{"APFS", "HFS+"} {
		t.Run("another volume "+fs, func(t *testing.T) {
			dir := t.TempDir()
			image, mount := filepath.Join(dir, "disk.dmg"), filepath.Join(dir, "mnt")
			e2eRun(t, "/usr/bin/hdiutil", "create", "-size", "500m", "-fs", fs, "-volname", "orch-e2e", image)
			if err := os.Mkdir(mount, 0o750); err != nil {
				t.Fatal(err)
			}
			e2eRun(t, "/usr/bin/hdiutil", "attach", image, "-nobrowse", "-mountpoint", mount)
			t.Cleanup(func() { e2eRun(t, "/usr/bin/hdiutil", "detach", mount, "-force") })
			mount, err := filepath.EvalSymlinks(mount)
			if err != nil {
				t.Fatal(err)
			}
			r := newE2ERig(t, filepath.Join(mount, "Apps"), newer)
			_ = r.helper(gonePID(t), false)
			// HFS+ may not exchange folders: then it is not eligible, and
			// nothing is half done.
			st := r.store.Read()
			if fs == "HFS+" && st.InstallError != nil {
				r.unchanged(appupdate.NoSwapVolume)
				return
			}
			r.swapped()
		})
	}

	for _, step := range appupdate.SwapSteps {
		t.Run("killed after "+step, func(t *testing.T) {
			r := newE2ERig(t, "", newer)
			err := r.helper(gonePID(t), false, e2eKill+"="+step)
			var exit *exec.ExitError
			if !errors.As(err, &exit) || exit.Sys().(syscall.WaitStatus).Signal() != syscall.SIGKILL {
				t.Fatalf("the helper was not killed: %v", err)
			}
			got, err := appupdate.BundleVersion(context.Background(), runTool, r.target)
			if err != nil {
				t.Fatal(err)
			}
			r.installed(got)
			// The next start of whichever app is there.
			keep := &appupdate.Keep{Store: r.store, Beside: r.apps, Current: got}
			if err := appupdate.CleanStart(keep, r.target); err != nil {
				t.Fatal(err)
			}
			r.installed(got)
			r.noLeftovers()
		})
	}
}

// The requirement an update is held to is one csreq reads, and an ad-hoc app
// does not meet it, nor pass the production checks.
func TestUpdateE2ERequirement(t *testing.T) {
	requirement := appupdate.Requirement("ABCDE12345")
	cmd := exec.Command("/usr/bin/csreq", "-r-", "-t")
	cmd.Stdin = strings.NewReader(requirement)
	if out, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("csreq: %v\n%s", err, out)
	}
	self, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	app := filepath.Join(t.TempDir(), appupdate.AppName)
	e2eBundle(t, app, e2eNew, self)
	if err := exec.Command("/usr/bin/codesign", "--verify", "-R="+requirement, app).Run(); err == nil { // #nosec G204
		t.Error("an ad-hoc app meets the requirement")
	}
	err = newVerifier(runTool, app)(context.Background(), app, e2eNew, e2eOld)
	var refused *verifyError
	if !errors.As(err, &refused) {
		t.Errorf("the production checks let an ad-hoc app through: %v", err)
	}
}
