package main

import (
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"sync"

	"github.com/Guria-Studio/orch/internal/cli"
	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/workspace/local"
)

// Keep the Mac awake while an `orch run` goes (Settings > Command line,
// Prefs.KeepAwake). macOS only: `caffeinate -i -w <pid>` holds an assertion
// against idle sleep until the run's process exits, so the hold ends with
// the run even if the app is not looking.
//
// -i, not -s: -s "is valid only when system is running on AC power"
// (caffeinate(8)), so on battery it would hold nothing; -i holds on both.
// Neither keeps a closed MacBook awake without an external display: that is
// clamshell sleep, out of reach of an assertion, and out of scope here.
//
// A run is held when the app starts it (StartRun), when StartRun finds one
// already going, and when the watch loop sees a local project's run lock
// held (a run started with `orch run` in a terminal). Turning the setting
// Off, or quitting the app, releases every hold.

// keepAwakeRun is Prefs.KeepAwake's one value besides "" (Off).
const keepAwakeRun = "run"

// keepAwake holds one caffeinate per run pid.
type keepAwake struct {
	goos string
	// start runs the hold for pid: stop ends it, done closes when it ended
	// by itself (the run exited). Tests fake it.
	start func(pid int) (stop func(), done <-chan struct{}, err error)

	mu   sync.Mutex
	held map[int]func()
	wg   sync.WaitGroup
}

func newKeepAwake() *keepAwake { return &keepAwake{goos: runtime.GOOS, start: caffeinate} }

// caffeinateArgv is the command a hold runs: by its absolute path, so a
// caffeinate earlier on PATH is never the one run.
func caffeinateArgv(pid int) []string {
	return []string{"/usr/bin/caffeinate", "-i", "-w", strconv.Itoa(pid)}
}

// caffeinate starts the real hold for pid.
func caffeinate(pid int) (func(), <-chan struct{}, error) {
	argv := caffeinateArgv(pid)
	cmd := exec.Command(argv[0], argv[1:]...) // #nosec G204 -- a fixed binary and a pid
	if err := cmd.Start(); err != nil {
		return nil, nil, err
	}
	done := make(chan struct{})
	go func() { _ = cmd.Wait(); close(done) }()
	return func() { _ = cmd.Process.Kill() }, done, nil
}

// hold keeps the Mac awake until pid exits; a pid already held, a pid that
// is not one, and a host that is not macOS start nothing.
func (k *keepAwake) hold(pid int) {
	if k == nil || pid <= 0 || k.goos != "darwin" {
		return
	}
	k.mu.Lock()
	defer k.mu.Unlock()
	if _, ok := k.held[pid]; ok {
		return
	}
	stop, done, err := k.start(pid)
	if err != nil {
		return
	}
	if k.held == nil {
		k.held = map[int]func(){}
	}
	k.held[pid] = stop
	k.wg.Add(1)
	go func() {
		defer k.wg.Done()
		<-done
		k.mu.Lock()
		delete(k.held, pid)
		k.mu.Unlock()
	}()
}

// release ends every hold.
func (k *keepAwake) release() {
	if k == nil {
		return
	}
	k.mu.Lock()
	held := k.held
	k.held = nil
	k.mu.Unlock()
	for _, stop := range held {
		stop()
	}
}

// wait returns once every hold that ended by itself has been forgotten
// (tests).
func (k *keepAwake) wait() { k.wg.Wait() }

// keepAwakeFor holds pid when the person asked for it.
func (p *Projects) keepAwakeFor(pid int) {
	if p.Prefs().KeepAwake == keepAwakeRun {
		p.awake.hold(pid)
	}
}

// watchLocalRuns holds every local project's run that is going (one tick of
// the watch loop); Off, it looks at nothing.
func (p *Projects) watchLocalRuns() {
	if p.awake == nil || p.awake.goos != "darwin" || p.Prefs().KeepAwake != keepAwakeRun {
		return
	}
	p.mu.RLock()
	paths := slices.Clone(p.settings.Projects)
	p.mu.RUnlock()
	for _, pid := range localRunPIDs(paths, runPID) {
		p.awake.hold(pid)
	}
}

// localRunPIDs is the pid of each run going in the orch projects that the
// folders (paths or globs, as Settings.Projects keeps them) name.
func localRunPIDs(paths []string, pidOf func(root string) int) []int {
	var out []int
	for _, pattern := range paths {
		roots, err := cli.PortfolioFolders(expandHome(pattern))
		if err != nil {
			continue
		}
		for _, root := range roots {
			if fi, err := os.Stat(filepath.Join(root, ".orchestrator")); err != nil || !fi.IsDir() {
				continue
			}
			if pid := pidOf(root); pid > 0 && !slices.Contains(out, pid) {
				out = append(out, pid)
			}
		}
	}
	return out
}

// runPID is the pid of the run going in the project at root, or 0.
func runPID(root string) int {
	paths, err := config.ResolvePaths(root, "", "")
	if err != nil {
		return 0
	}
	return local.RunLockPID(paths.StateDir())
}
