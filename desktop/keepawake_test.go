package main

import (
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"sync"
	"testing"
)

// fakeCaffeinate records what keepAwake would have started: no caffeinate
// runs in a test. done closes a pid's hold as caffeinate -w would when the
// run ends.
type fakeCaffeinate struct {
	mu      sync.Mutex
	started []int
	stopped []int
	done    map[int]chan struct{}
}

func (f *fakeCaffeinate) start(pid int) (func(), <-chan struct{}, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.started = append(f.started, pid)
	if f.done == nil {
		f.done = map[int]chan struct{}{}
	}
	ch := make(chan struct{})
	f.done[pid] = ch
	return func() {
		f.mu.Lock()
		f.stopped = append(f.stopped, pid)
		f.mu.Unlock()
	}, ch, nil
}

func (f *fakeCaffeinate) snapshot() (started, stopped []int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return slices.Clone(f.started), slices.Clone(f.stopped)
}

// The command is caffeinate's idle-sleep assertion tied to the run's pid:
// -i (idle sleep; -s would hold only on AC power) and -w (released when the
// pid exits), nothing else.
func TestCaffeinateArgv(t *testing.T) {
	if got, want := caffeinateArgv(4242), []string{"/usr/bin/caffeinate", "-i", "-w", "4242"}; !reflect.DeepEqual(got, want) {
		t.Errorf("caffeinateArgv = %q, want %q", got, want)
	}
}

// One hold per run: a pid already held is not held twice, a hold ends when
// the run does (and the pid can be held again), release stops the rest, and
// a host other than macOS never holds anything.
func TestKeepAwakeHoldsOncePerRun(t *testing.T) {
	f := &fakeCaffeinate{}
	k := &keepAwake{goos: "darwin", start: f.start}
	k.hold(7)
	k.hold(7)
	k.hold(0)
	k.hold(-1)
	if started, _ := f.snapshot(); !reflect.DeepEqual(started, []int{7}) {
		t.Fatalf("started %v, want one hold of 7", started)
	}

	close(f.done[7])
	k.wait()
	k.hold(7)
	k.hold(9)
	if started, _ := f.snapshot(); !reflect.DeepEqual(started, []int{7, 7, 9}) {
		t.Fatalf("started %v, want 7 held again after its run ended, then 9", started)
	}

	k.release()
	_, stopped := f.snapshot()
	slices.Sort(stopped)
	if !reflect.DeepEqual(stopped, []int{7, 9}) {
		t.Errorf("release stopped %v, want 7 and 9", stopped)
	}

	other := &fakeCaffeinate{}
	(&keepAwake{goos: "linux", start: other.start}).hold(7)
	if started, _ := other.snapshot(); len(started) != 0 {
		t.Errorf("linux started %v, want nothing", started)
	}
}

// The pref decides: Off holds nothing, "While a run is going" holds the
// run's pid, and turning it Off again releases what is held.
func TestKeepAwakePref(t *testing.T) {
	f := &fakeCaffeinate{}
	p := &Projects{path: filepath.Join(t.TempDir(), "desktop.json")}
	p.awake = &keepAwake{goos: "darwin", start: f.start}

	p.keepAwakeFor(11)
	if started, _ := f.snapshot(); len(started) != 0 {
		t.Fatalf("Off started %v", started)
	}
	if err := p.SetPrefs(Prefs{KeepAwake: keepAwakeRun}); err != nil {
		t.Fatal(err)
	}
	p.keepAwakeFor(11)
	if started, _ := f.snapshot(); !reflect.DeepEqual(started, []int{11}) {
		t.Fatalf("on: started %v, want 11", started)
	}
	if err := p.SetPrefs(Prefs{}); err != nil {
		t.Fatal(err)
	}
	if _, stopped := f.snapshot(); !reflect.DeepEqual(stopped, []int{11}) {
		t.Errorf("turning it off stopped %v, want 11", stopped)
	}
	if err := p.SetPrefs(Prefs{KeepAwake: "always"}); err == nil {
		t.Error(`SetPrefs(KeepAwake: "always") accepted`)
	}
}

// A run started outside the app (`orch run` in a terminal) is held too: each
// local orch project whose run lock is held gives its pid; a folder that is
// not a project, or a project with no run, gives nothing.
func TestLocalRunPIDs(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(home, ".config"))
	code := t.TempDir()
	a, b, plain := filepath.Join(code, "a"), filepath.Join(code, "b"), filepath.Join(code, "plain")
	old := filepath.Join(t.TempDir(), "app [old]") // a folder's name, not a glob
	for _, d := range []string{filepath.Join(a, ".orchestrator"), filepath.Join(b, ".orchestrator"), plain, filepath.Join(old, ".orchestrator")} {
		if err := os.MkdirAll(d, 0o750); err != nil {
			t.Fatal(err)
		}
	}
	running := map[string]int{a: 321, old: 654}
	got := localRunPIDs([]string{filepath.Join(code, "*"), old}, func(root string) int { return running[root] })
	if !reflect.DeepEqual(got, []int{321, 654}) {
		t.Errorf("localRunPIDs = %v, want [321 654]", got)
	}
}
