package daemon

import (
	"context"
	"encoding/json"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// F5.3.T5: the version GC of ~/.orch/bin.

// Install keys A..D, oldest first; D is the daemon's own and current's
// target, so C is the previous one.
const (
	keyA = "0.30.0-aaaaaaaaaaaa"
	keyB = "0.31.0-bbbbbbbbbbbb"
	keyC = "0.32.0-cccccccccccc"
	keyD = "0.33.0-dddddddddddd"
)

// binFixture makes home/.orch/bin with keys A..D (each with an orch file),
// installed an hour apart oldest first, and current -> D. It returns bin.
func binFixture(t *testing.T, home string) string {
	t.Helper()
	bin := filepath.Join(home, ".orch", "bin")
	base := time.Now().Add(-10 * time.Hour)
	for i, k := range []string{keyA, keyB, keyC, keyD} {
		dir := filepath.Join(bin, k)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "orch"), []byte("#!/bin/sh\n"), 0o755); err != nil {
			t.Fatal(err)
		}
		at := base.Add(time.Duration(i) * time.Hour)
		for _, p := range []string{filepath.Join(dir, "orch"), dir} {
			if err := os.Chtimes(p, at, at); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := os.Symlink(keyD, filepath.Join(bin, currentLink)); err != nil {
		t.Fatal(err)
	}
	return bin
}

// entries is the sorted names in dir.
func entries(t *testing.T, dir string) []string {
	t.Helper()
	des, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, de := range des {
		names = append(names, de.Name())
	}
	sort.Strings(names)
	return names
}

func noProcess() ([]string, error) { return nil, nil }

func collect(t *testing.T, bin string, exes func() ([]string, error)) {
	t.Helper()
	if err := collectVersions(bin, keyD, exes, t.Logf); err != nil {
		t.Fatalf("collectVersions: %v", err)
	}
}

func TestGCKeepsOwnPreviousAndCurrent(t *testing.T) {
	bin := binFixture(t, t.TempDir())
	collect(t, bin, noProcess)
	if got, want := entries(t, bin), []string{keyC, keyD, currentLink}; !reflect.DeepEqual(got, want) {
		t.Fatalf("bin holds %v, want %v", got, want)
	}
	if target, err := os.Readlink(filepath.Join(bin, currentLink)); err != nil || target != keyD {
		t.Fatalf("current -> %q (%v), want %s", target, err, keyD)
	}
}

// The daemon's build is the key it runs from (cli: sshx.InstalledKey of its
// executable), which need not be current's target nor the newest install: an
// older desktop connecting after a newer one flipped current. Its own key
// survives even when no process is seen running from it.
func TestGCKeepsOwnWhenItIsNeitherCurrentNorNewest(t *testing.T) {
	bin := binFixture(t, t.TempDir())
	if err := collectVersions(bin, keyB, noProcess, t.Logf); err != nil {
		t.Fatalf("collectVersions: %v", err)
	}
	// B its own, D current's target and the newest other one.
	if got, want := entries(t, bin), []string{keyB, keyD, currentLink}; !reflect.DeepEqual(got, want) {
		t.Fatalf("bin holds %v, want %v", got, want)
	}
}

func TestGCKeepsAVersionInUse(t *testing.T) {
	bin := binFixture(t, t.TempDir())
	running := func() ([]string, error) {
		return []string{"/usr/bin/zsh", filepath.Join(bin, keyA, "orch")}, nil
	}
	collect(t, bin, running)
	if got, want := entries(t, bin), []string{keyA, keyC, keyD, currentLink}; !reflect.DeepEqual(got, want) {
		t.Fatalf("bin holds %v, want %v", got, want)
	}
}

func TestGCKeepsVersionInUseThroughResolvedPath(t *testing.T) {
	// The kernel reports resolved paths: a home reached through a link
	// (macOS's /var -> /private/var) must still match.
	real := t.TempDir()
	link := filepath.Join(t.TempDir(), "home")
	if err := os.Symlink(real, link); err != nil {
		t.Fatal(err)
	}
	binFixture(t, real)
	bin := filepath.Join(link, ".orch", "bin")
	resolved, err := filepath.EvalSymlinks(filepath.Join(real, ".orch", "bin", keyB, "orch"))
	if err != nil {
		t.Fatal(err)
	}
	// bin itself is reached through a link in its path, not as a link:
	// Lstat of bin is the real directory, so the GC runs.
	collect(t, bin, func() ([]string, error) { return []string{resolved}, nil })
	if got, want := entries(t, bin), []string{keyB, keyC, keyD, currentLink}; !reflect.DeepEqual(got, want) {
		t.Fatalf("bin holds %v, want %v", got, want)
	}
}

func TestGCRemovesStrayInstallDirs(t *testing.T) {
	bin := binFixture(t, t.TempDir())
	stray := filepath.Join(bin, ".install.x1")
	if err := os.MkdirAll(filepath.Join(stray, "sub"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(stray, "orch"), []byte("half"), 0o700); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-2 * installGrace)
	for _, p := range []string{filepath.Join(stray, "sub"), filepath.Join(stray, "orch"), stray} {
		if err := os.Chtimes(p, old, old); err != nil {
			t.Fatal(err)
		}
	}
	// The install's own temporary link is not ours to judge.
	if err := os.Symlink(keyD, filepath.Join(bin, ".current.123")); err != nil {
		t.Fatal(err)
	}
	collect(t, bin, noProcess)
	if _, err := os.Lstat(stray); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf(".install.x1 is still there (%v)", err)
	}
	if _, err := os.Lstat(filepath.Join(bin, ".current.123")); err != nil {
		t.Fatalf(".current.123 was removed: %v", err)
	}
}

// Another Mac may be half-way through an install while this daemon collects:
// what it writes is the only sign, since no process runs from the directory
// (#819).
func TestGCKeepsAnInstallInProgress(t *testing.T) {
	fresh, old := time.Now(), time.Now().Add(-2*installGrace)
	for _, tc := range []struct {
		name      string
		dir, file time.Time // when each was last written; a zero file: none yet
		kept      bool
	}{
		{"just created, nothing uploaded yet", fresh, time.Time{}, true},
		{"a slow upload into an old directory", old, fresh, true},
		{"nothing written for a long time", old, old, false},
		{"empty and old", old, time.Time{}, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			bin := binFixture(t, t.TempDir())
			dir := filepath.Join(bin, ".install.x1")
			if err := os.Mkdir(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			if !tc.file.IsZero() {
				in := filepath.Join(dir, "orch.in")
				if err := os.WriteFile(in, []byte("half"), 0o600); err != nil {
					t.Fatal(err)
				}
				if err := os.Chtimes(in, tc.file, tc.file); err != nil {
					t.Fatal(err)
				}
			}
			if err := os.Chtimes(dir, tc.dir, tc.dir); err != nil {
				t.Fatal(err)
			}
			collect(t, bin, noProcess)
			_, err := os.Lstat(dir)
			if tc.kept && err != nil {
				t.Fatalf("the install in progress was removed: %v", err)
			}
			if !tc.kept && !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("the stray install is still there (%v)", err)
			}
			// The versions are collected all the same.
			if _, err := os.Lstat(filepath.Join(bin, keyA)); !errors.Is(err, fs.ErrNotExist) {
				t.Fatalf("an old version was kept (%v)", err)
			}
		})
	}
}

// An install directory that cannot be listed may be in progress, however old
// it looks: it is kept. It is empty, so a GC that got it wrong would manage to
// remove it.
func TestGCKeepsAnInstallItCannotList(t *testing.T) {
	if os.Getuid() == 0 {
		t.Skip("root lists a directory whatever its mode")
	}
	bin := binFixture(t, t.TempDir())
	dir := filepath.Join(bin, ".install.x1")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-2 * installGrace)
	if err := os.Chtimes(dir, old, old); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) }) // #nosec G302 -- a directory, for the temp dir's cleanup
	collect(t, bin, noProcess)
	if _, err := os.Lstat(dir); err != nil {
		t.Fatalf("an install that cannot be listed was removed: %v", err)
	}
	// The versions are collected all the same.
	if _, err := os.Lstat(filepath.Join(bin, keyA)); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("an old version was kept (%v)", err)
	}
}

func TestGCRemovesKeyLinkWithoutTouchingTarget(t *testing.T) {
	bin := binFixture(t, t.TempDir())
	outside := t.TempDir()
	victim := filepath.Join(outside, "keep-me")
	if err := os.WriteFile(victim, []byte("precious"), 0o600); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(bin, "0.29.0-eeeeeeeeeeee")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	// A link inside a doomed key, pointing outside, is not followed either.
	if err := os.Symlink(outside, filepath.Join(bin, keyA, "escape")); err != nil {
		t.Fatal(err)
	}
	collect(t, bin, noProcess)
	if _, err := os.Lstat(link); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("the key-named link is still there (%v)", err)
	}
	if b, err := os.ReadFile(victim); err != nil || string(b) != "precious" {
		t.Fatalf("the link's target was touched: %q, %v", b, err)
	}
	if got, want := entries(t, bin), []string{keyC, keyD, currentLink}; !reflect.DeepEqual(got, want) {
		t.Fatalf("bin holds %v, want %v", got, want)
	}
}

func TestGCNeverDeletesCurrentTarget(t *testing.T) {
	bin := binFixture(t, t.TempDir())
	// current points at A (an old install flipped back by hand): A stays,
	// though it is neither the daemon's own nor the previous one.
	if err := os.Remove(filepath.Join(bin, currentLink)); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(bin, keyA), filepath.Join(bin, currentLink)); err != nil {
		t.Fatal(err)
	}
	collect(t, bin, noProcess)
	if got, want := entries(t, bin), []string{keyA, keyC, keyD, currentLink}; !reflect.DeepEqual(got, want) {
		t.Fatalf("bin holds %v, want %v", got, want)
	}
}

func TestGCDeletesNothingWhenProcessLookupFails(t *testing.T) {
	bin := binFixture(t, t.TempDir())
	err := collectVersions(bin, keyD, func() ([]string, error) { return nil, errors.New("no ps") }, t.Logf)
	if err == nil {
		t.Fatal("collectVersions succeeded with no process list")
	}
	if got, want := entries(t, bin), []string{keyA, keyB, keyC, keyD, currentLink}; !reflect.DeepEqual(got, want) {
		t.Fatalf("bin holds %v, want %v", got, want)
	}
}

func TestGCRefusesBinThatIsALink(t *testing.T) {
	home := t.TempDir()
	elsewhere := binFixture(t, t.TempDir())
	if err := os.MkdirAll(filepath.Join(home, ".orch"), 0o700); err != nil {
		t.Fatal(err)
	}
	bin := filepath.Join(home, ".orch", "bin")
	if err := os.Symlink(elsewhere, bin); err != nil {
		t.Fatal(err)
	}
	if err := collectVersions(bin, keyD, noProcess, t.Logf); err == nil {
		t.Fatal("collectVersions went through a linked ~/.orch/bin")
	}
	if got := entries(t, elsewhere); len(got) != 5 {
		t.Fatalf("the link's target lost entries: %v", got)
	}
}

func TestGCNoBinIsNothingToDo(t *testing.T) {
	if err := collectVersions(filepath.Join(t.TempDir(), "nope"), keyD, noProcess, t.Logf); err != nil {
		t.Fatal(err)
	}
}

func TestProcExesReadsFixtureTree(t *testing.T) {
	proc := t.TempDir()
	mk := func(pid, exe string) {
		dir := filepath.Join(proc, pid)
		if err := os.MkdirAll(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		if exe != "" {
			if err := os.Symlink(exe, filepath.Join(dir, "exe")); err != nil {
				t.Fatal(err)
			}
		}
	}
	mk("1", "/home/u/.orch/bin/"+keyA+"/orch")
	mk("22", "/home/u/.orch/bin/"+keyB+"/orch (deleted)")
	mk("333", "")                  // a kernel thread: no exe
	mk("self", "/usr/bin/whatever") // not a pid
	got, err := procExes(proc, os.Getuid())
	if err != nil {
		t.Fatal(err)
	}
	sort.Strings(got)
	want := []string{"/home/u/.orch/bin/" + keyA + "/orch", "/home/u/.orch/bin/" + keyB + "/orch"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("procExes = %v, want %v", got, want)
	}
	if got, err := procExes(proc, os.Getuid()+1); err != nil || len(got) != 0 {
		t.Fatalf("another uid's processes counted: %v, %v", got, err)
	}
}

func TestParsePSFixture(t *testing.T) {
	out := []byte("    1 /sbin/launchd\n" +
		"  402 /Users/u/.orch/bin/" + keyA + "/orch\n" +
		"  555 /Applications/My App.app/Contents/MacOS/My App\n" +
		"  600 (kernel_task)\n" +
		"  601 zsh\n" +
		"garbage\n")
	got := psProcs(out)
	want := []psProc{
		{1, "/sbin/launchd"},
		{402, "/Users/u/.orch/bin/" + keyA + "/orch"},
		{555, "/Applications/My App.app/Contents/MacOS/My App"},
		{600, "(kernel_task)"},
		{601, "zsh"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("psProcs = %v, want %v", got, want)
	}
}

func TestRunningExesFindsThisProcess(t *testing.T) {
	paths, err := runningExes()
	if err != nil {
		t.Fatal(err)
	}
	if len(paths) == 0 {
		t.Fatal("runningExes listed no process")
	}
}

// waitGC waits for the daemon's version GC to finish.
func waitGC(t *testing.T, d *Daemon) {
	t.Helper()
	deadline := time.After(testTimeout)
	for {
		if done := d.gc.finished(); done != nil {
			select {
			case <-done:
				return
			case <-deadline:
				t.Fatal("the version GC did not finish")
			}
		}
		select {
		case <-deadline:
			t.Fatal("the version GC never started")
		case <-time.After(5 * time.Millisecond):
		}
	}
}

func TestMismatchedClientTriggersNoGC(t *testing.T) {
	f := startDaemon(t, withBuild(keyD), func(d *Daemon) { d.gc.exes = noProcess })
	bin := binFixture(t, f.home)
	old := dialBuild(t, f.sock, "0.20.0-ffffffffffff")
	ctx, cancel := context.WithTimeout(context.Background(), testTimeout)
	defer cancel()
	var list json.RawMessage
	// Answered once the handshake was handled: the trigger, if any, ran.
	if err := old.Call(ctx, wire.MethodSessionsList, struct{}{}, &list); err != nil {
		t.Fatal(err)
	}
	if f.d.gc.finished() != nil {
		t.Fatal("a client of another build started the version GC")
	}
	if got, want := entries(t, bin), []string{keyA, keyB, keyC, keyD, currentLink}; !reflect.DeepEqual(got, want) {
		t.Fatalf("bin holds %v, want %v", got, want)
	}

	// A client of the daemon's own build does start it.
	dialBuild(t, f.sock, keyD)
	waitGC(t, f.d)
	if got, want := entries(t, bin), []string{keyC, keyD, currentLink}; !reflect.DeepEqual(got, want) {
		t.Fatalf("after a matching client bin holds %v, want %v", got, want)
	}
}

func TestDaemonWithoutBuildNeverCollects(t *testing.T) {
	f := startDaemon(t, func(d *Daemon) { d.gc.exes = noProcess })
	bin := binFixture(t, f.home)
	c := dialBuild(t, f.sock, "")
	ctx, cancel := context.WithTimeout(context.Background(), testTimeout)
	defer cancel()
	var list json.RawMessage
	if err := c.Call(ctx, wire.MethodSessionsList, struct{}{}, &list); err != nil {
		t.Fatal(err)
	}
	if f.d.gc.finished() != nil {
		t.Fatal("a daemon with no install key started the version GC")
	}
	if got := entries(t, bin); len(got) != 5 {
		t.Fatalf("bin holds %v", got)
	}
}
