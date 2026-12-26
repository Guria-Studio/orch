package local

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/project"
	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/stream"
)

// Runs starts a project's `orch run` detached (arch 002, C10 *Start*, D9,
// D15; FR-36, FR-37, FR-43).
//
// The run is `<OrchBin> run --project-root <root>`, by argv: OrchBin is the
// daemon's own versioned binary, ~/.orch/bin/<key>/orch, so an upgrade that
// flips ~/.orch/bin/current leaves the run on the version it started with
// (D9 (1)). It starts in its own session (Setsid), stdin /dev/null, stdout
// and stderr appended to ~/.orch/workspace/runs/<project-id>/<started>.log;
// the newest KeptRunLogs logs are kept. Its environment is the host's (the
// login environment on a server, hostopts.go) with ~/.orch/bin/current first
// on PATH, so what the run starts by name finds the newest orch (D9 (2)).
//
// It is never the daemon's child in any way that ends it: no context kills
// it, no pipe ties its output to the daemon, and its session is its own, so
// the daemon exiting, upgrading or crashing leaves it running. The daemon
// only reaps it (cmd.Wait in a goroutine) while both live; after that init
// does.
//
// The run lock (internal/engine/runlock.go) is what says a run is going: a
// project whose lock is held answers run.already_running {pid, started}
// from the lock file and starts nothing. One whose files name commands the
// person has not allowed is refused too (runAllowed). run.json beside the
// logs records {pid, procStart, key, root} of the last run started, for the
// version GC (C4) and run.stop (F7.2.T2).
type Runs struct {
	opts Options
	// lockWait is how long Start waits for the run to take its lock before
	// answering with the pid it started anyway; tick is how often it looks.
	lockWait, tick time.Duration

	mu sync.Mutex // one Start at a time, so two never both see the lock free
	// signalled is the run Stop last sent SIGTERM, per project (runstop.go);
	// guarded by mu.
	signalled map[stopKey]bool
	// wake gives an attach the notifier that says "the log may have grown"
	// (stream.FileTail); production polls every attachPoll, tests inject
	// their own so nothing sleeps.
	wake func(ctx context.Context) <-chan struct{}
}

// attachPoll is how often an attached run log is looked at for appends.
const attachPoll = 250 * time.Millisecond

// KeptRunLogs is how many logs a project keeps under
// ~/.orch/workspace/runs/<project-id>/: the newest, the run going on and
// the two before it.
const KeptRunLogs = 3

// RunJSON is the record beside a project's logs of the last run started.
type RunJSON struct {
	PID       int    `json:"pid"`
	ProcStart string `json:"procStart"` // project.ProcStart of PID, "" when unreadable
	Key       string `json:"key"`       // the install key the run's binary lives under
	Root      string `json:"root"`
	Started   string `json:"started"` // RFC 3339, UTC
	Log       string `json:"log"`
}

// RunJSONFile is the name of the record in a project's runs directory.
const RunJSONFile = "run.json"

// runLockWait bounds how long Start waits for the run it started to hold
// the lock: `orch run` takes it right after loading its config.
const (
	runLockWait = 5 * time.Second
	runLockTick = 10 * time.Millisecond
)

// maxRunCommandBytes caps the JSON of the commands a refusal carries: the
// person is shown all of them or the run is not started.
const maxRunCommandBytes = 64 << 10

// NewRuns is the Runs of a host built with opts.
func NewRuns(opts Options) *Runs {
	return &Runs{opts: opts, lockWait: runLockWait, tick: runLockTick}
}

// RunsDir is where a server keeps the logs of the runs it started.
func RunsDir(home string) string { return filepath.Join(home, ".orch", "workspace", "runs") }

// ErrRunAlreadyRunning is run.already_running {pid, started}.
func ErrRunAlreadyRunning(pid int, started string) error {
	text := "an orch run is already running on this project"
	if pid > 0 {
		text += " (pid " + strconv.Itoa(pid) + ")"
	}
	return workspace.NewCoded("run.already_running", text, "pid", strconv.Itoa(pid), "started", started)
}

// errNotAProject answers run.start on an admitted folder that is not an
// orch project. The page only offers Run on projects, so it is a protocol
// error (already translated), not a code of its own.
func errNotAProject(root string) error {
	return workspace.NewCoded("remote.protocol", root+" is not an orch project (no .orchestrator/)", "detail", "not an orch project")
}

// runAllowed is nil when root's own files name nothing for the run to
// execute (RunCommands), or when ctx carries the hash of exactly what they
// name (workspace.WithTrustedRun): the commands the person was shown and
// allowed. Otherwise it is run.untrusted_commands {folder, hash, commands},
// commands being the JSON of the list, for the caller to show and ask; or, for
// a list that cannot be read or shown whole, run.commands_unknown {folder,
// detail}, which no hash lifts. Every run.start goes through here, whoever
// asks for it: the page or a client of the daemon. It cannot see a run that
// something else they serve starts by itself; TestOnlyOneWayToStartARun, in
// desktop/, looks for one.
//
// The run reads the config again when it starts, and `orch acp run` once more
// for each task it does: what changes after this look is not covered.
func runAllowed(ctx context.Context, root string) error {
	unknown := func(detail string) error {
		return workspace.NewCoded("run.commands_unknown",
			"nothing was started: the commands a run of "+root+" would execute are unknown: "+detail,
			"folder", root, "detail", detail)
	}
	commands, err := RunCommands(root)
	if err != nil {
		return unknown(strings.TrimPrefix(err.Error(), "run commands: "))
	}
	hash := workspace.RunCommandsHash(commands)
	list, err := json.Marshal(commands)
	switch {
	case err != nil:
		return unknown(err.Error())
	case len(commands) == 0:
		return nil
	case len(list) > maxRunCommandBytes:
		return unknown(fmt.Sprintf("their list is over %d KiB", maxRunCommandBytes>>10))
	case hash == workspace.TrustedRun(ctx):
		return nil
	}
	return workspace.NewCoded("run.untrusted_commands",
		"nothing was started: a run of "+root+" executes commands from the project's files that were not allowed",
		"folder", root, "hash", hash, "commands", string(list))
}

// Start starts root's run, detached. root must be admitted (Admit), hold
// .orchestrator/, and name no command that ctx does not carry as allowed
// (runAllowed).
func (r *Runs) Start(ctx context.Context, root string) (workspace.RunState, error) {
	return r.StartWith(ctx, root, workspace.RunOptions{})
}

// errRunOptionsUnsupported is run.options_unsupported.
func errRunOptionsUnsupported() error {
	return workspace.NewCoded("run.options_unsupported",
		"nothing was started: this orch is too old to start a run with options: upgrade it")
}

// runArgs is the argv after `orch`.
func runArgs(root string, opts workspace.RunOptions) []string {
	args := []string{"run", "--project-root", root}
	if opts.Small {
		args = append(args, "--small")
	}
	if opts.StopAfterS > 0 {
		args = append(args, "--stop-after", strconv.Itoa(opts.StopAfterS)+"s")
	}
	return args
}

// refusedOptions reports that the run whose log this is ended on a flag its
// orch does not have.
func refusedOptions(logPath string) bool {
	b, err := os.ReadFile(logPath) // #nosec G304 -- the log this package just made
	return err == nil && (strings.Contains(string(b), "unknown flag: --small") ||
		strings.Contains(string(b), "unknown flag: --stop-after"))
}

// StartWith is Start with options.
func (r *Runs) StartWith(ctx context.Context, root string, opts workspace.RunOptions) (workspace.RunState, error) {
	if opts.StopAfterS < 0 {
		return workspace.RunState{}, workspace.NewCoded("remote.protocol", "run.start: stop_after_s is negative", "detail", "stop_after_s")
	}
	rt, err := Admit(ctx, r.opts.Roots, root)
	if err != nil {
		return workspace.RunState{}, err
	}
	fi, err := rt.Stat(".orchestrator")
	_ = rt.Close()
	if err != nil || !fi.IsDir() {
		return workspace.RunState{}, errNotAProject(root)
	}
	bin := r.opts.orchBin()
	if bin == "" || r.opts.Home == "" {
		return workspace.RunState{}, workspace.NewCoded("remote.protocol", "run.start: this host has no orch to run", "detail", "no orch binary")
	}
	// Where the run will put its state: the same resolution `orch run
	// --project-root <root>` makes, so the lock looked at is the one it takes.
	paths, err := config.ResolvePaths(root, "", "")
	if err != nil {
		return workspace.RunState{}, workspace.NewCoded("remote.protocol", "run.start: "+err.Error(), "detail", "paths")
	}
	if !safeName(paths.ID) {
		return workspace.RunState{}, workspace.NewCoded("remote.protocol", "run.start: project id "+strconv.Quote(paths.ID)+" cannot name a folder", "detail", "project id")
	}
	stateDir := paths.StateDir()

	r.mu.Lock()
	defer r.mu.Unlock()
	if project.RunLockHeld(stateDir) {
		pid, started := project.ReadRunLock(stateDir)
		return workspace.RunState{}, ErrRunAlreadyRunning(pid, started)
	}
	if err := runAllowed(ctx, root); err != nil {
		return workspace.RunState{}, err
	}

	dir := filepath.Join(RunsDir(r.opts.Home), paths.ID)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return workspace.RunState{}, fmt.Errorf("run.start: %w", err)
	}
	now := r.now().UTC()
	logPath := filepath.Join(dir, now.Format("20060102T150405.000000000Z")+".log")
	logf, err := os.OpenFile(logPath, os.O_CREATE|os.O_WRONLY|os.O_APPEND, 0o600) // #nosec G304 -- under ~/.orch/workspace/runs, a checked id and a timestamp
	if err != nil {
		return workspace.RunState{}, fmt.Errorf("run.start: %w", err)
	}

	// Argv, never a shell; no context: cancelling the request must not kill
	// the run.
	cmd := exec.Command(bin, runArgs(root, opts)...) // #nosec G204 -- the host's own orch binary, by argv
	cmd.Args[0] = "orch"
	cmd.Dir = root
	cmd.Env = r.env()
	cmd.Stdin = nil // /dev/null
	cmd.Stdout = logf
	cmd.Stderr = logf
	cmd.SysProcAttr = &syscall.SysProcAttr{Setsid: true}
	err = cmd.Start()
	_ = logf.Close() // the run has its own descriptor now
	if err != nil {
		return workspace.RunState{}, fmt.Errorf("run.start: start %s: %w", bin, err)
	}
	pid := cmd.Process.Pid
	exited := make(chan struct{})
	go func() {
		_ = cmd.Wait() // reaps it while the daemon lives; ends nothing
		close(exited)
	}()

	rec := RunJSON{
		PID:       pid,
		ProcStart: project.ProcStart(pid),
		Key:       installKey(r.opts.Home, bin),
		Root:      root,
		Started:   now.Format(time.RFC3339),
		Log:       logPath,
	}
	if err := writeRunJSON(dir, rec); err != nil {
		// The run is going; its record only feeds the GC and run.stop,
		// which also read the lock.
		fmt.Fprintf(os.Stderr, "run.start: %v\n", err)
	}
	rotateRunLogs(dir, KeptRunLogs)

	state := workspace.RunState{Running: true, PID: pid, Started: rec.Started, Log: logPath}
	if !r.waitLocked(stateDir, pid, exited) {
		if opts != (workspace.RunOptions{}) && refusedOptions(logPath) {
			return workspace.RunState{}, errRunOptionsUnsupported()
		}
		state.Running = false
		state.Error = "the run exited before it started; its log says why"
	}
	return state, nil
}

// waitLocked waits until the run holds its lock (true), the run exits
// (false), or lockWait passes (true: it was started and has not failed).
//
// It reads the pid the run writes into the lock file once it holds the
// flock: that says the holder is this run and not another. It takes no flock
// itself (project.RunLockHeld): a run that finds the lock taken for an
// instant asks for it again before it refuses to start
// (engine.AcquireRunLock), and probing every tick would only make it wait.
func (r *Runs) waitLocked(stateDir string, pid int, exited <-chan struct{}) bool {
	holds := func() bool { p, _ := project.ReadRunLock(stateDir); return p == pid }
	deadline := time.NewTimer(r.lockWait)
	defer deadline.Stop()
	tick := time.NewTicker(r.tick)
	defer tick.Stop()
	for {
		if holds() {
			return true
		}
		select {
		case <-exited:
			return false
		case <-deadline.C:
			return true
		case <-tick.C:
		}
	}
}

func (r *Runs) now() time.Time {
	if r.opts.Clock != nil {
		return r.opts.Clock()
	}
	return time.Now()
}

// env is the host's environment with ~/.orch/bin/current first on PATH and
// no ORCH_PROJECT_ROOT or ORCH_PROJECT_ID: the run's project is its
// --project-root, as the lock looked at assumed.
func (r *Runs) env() []string {
	env := r.opts.Env
	if env == nil {
		env = os.Environ()
	}
	path := ""
	out := make([]string, 0, len(env)+1)
	for _, kv := range env {
		switch {
		case strings.HasPrefix(kv, "PATH="):
			path = strings.TrimPrefix(kv, "PATH=")
		case strings.HasPrefix(kv, "ORCH_PROJECT_ROOT="), strings.HasPrefix(kv, "ORCH_PROJECT_ID="):
		default:
			out = append(out, kv)
		}
	}
	return append(out, "PATH="+MergePath(CurrentDir(r.opts.Home), path))
}

// installKey is the <key> of bin when it is ~/.orch/bin/<key>/orch, else "".
func installKey(home, bin string) string {
	rel, err := filepath.Rel(filepath.Join(home, ".orch", "bin"), filepath.Clean(bin))
	if err != nil {
		return ""
	}
	key, rest, ok := strings.Cut(rel, string(filepath.Separator))
	if !ok || rest != "orch" || !safeName(key) || key == "current" {
		return ""
	}
	return key
}

// safeName is a single path element that names a folder.
func safeName(s string) bool {
	return s != "" && s != "." && s != ".." && !strings.ContainsRune(s, filepath.Separator)
}

// RunLockPID is the pid of the `orch run` holding the run lock of the project
// whose state is in stateDir, or 0 when no run holds it (or it wrote no pid).
func RunLockPID(stateDir string) int {
	if !project.RunLockHeld(stateDir) {
		return 0
	}
	pid, _ := project.ReadRunLock(stateDir)
	return pid
}

// writeRunJSON replaces dir/run.json with rec, atomically.
func writeRunJSON(dir string, rec RunJSON) error {
	b, err := json.MarshalIndent(rec, "", "  ")
	if err != nil {
		return err
	}
	tmp, err := os.CreateTemp(dir, ".run.json.*")
	if err != nil {
		return err
	}
	name := tmp.Name()
	if _, err := tmp.Write(append(b, '\n')); err != nil {
		_ = tmp.Close()
		_ = os.Remove(name)
		return err
	}
	if err := tmp.Close(); err != nil {
		_ = os.Remove(name)
		return err
	}
	if err := os.Rename(name, filepath.Join(dir, RunJSONFile)); err != nil {
		_ = os.Remove(name)
		return err
	}
	return nil
}

// ReadRunJSON is dir's run.json.
func ReadRunJSON(dir string) (RunJSON, error) {
	var rec RunJSON
	b, err := os.ReadFile(filepath.Join(dir, RunJSONFile)) // #nosec G304 -- under ~/.orch/workspace/runs
	if err != nil {
		return rec, err
	}
	err = json.Unmarshal(b, &rec)
	return rec, err
}

// Attach tails the newest log of root's run (C10 *Output*, FR-37): the last
// 1 MiB of it from `from` on (a gap marks what was skipped), then every
// append, as sink calls in order from one goroutine, until the returned
// detach runs. detach waits out a sink call in progress; after it returns
// sink is never called again. The log is the one that is newest when Attach
// runs; the run's events are not here, they come through the bridge.
func (r *Runs) Attach(ctx context.Context, root string, from int64, sink func(workspace.OutChunk)) (func(), error) {
	rt, err := Admit(ctx, r.opts.Roots, root)
	if err != nil {
		return nil, err
	}
	fi, err := rt.Stat(".orchestrator")
	_ = rt.Close()
	if err != nil || !fi.IsDir() {
		return nil, errNotAProject(root)
	}
	if r.opts.Home == "" {
		return nil, workspace.NewCoded("remote.protocol", "run.attach: this host keeps no run logs", "detail", "no home")
	}
	paths, err := config.ResolvePaths(root, "", "")
	if err != nil {
		return nil, workspace.NewCoded("remote.protocol", "run.attach: "+err.Error(), "detail", "paths")
	}
	if !safeName(paths.ID) {
		return nil, workspace.NewCoded("remote.protocol", "run.attach: project id "+strconv.Quote(paths.ID)+" cannot name a folder", "detail", "project id")
	}
	log, ok := newestRunLog(filepath.Join(RunsDir(r.opts.Home), paths.ID))
	if !ok {
		return nil, workspace.NewCoded("remote.protocol", "run.attach: no run has output here yet", "detail", "no run log")
	}

	tctx, cancel := context.WithCancel(context.Background()) // not the request's: the tail outlives it
	wake := r.wakeFor(tctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		_ = stream.FileTail(tctx, log, from, wake, func(c stream.TailChunk) {
			sink(workspace.OutChunk{Offset: c.Offset, Data: c.Data, Gap: c.Gap})
		})
	}()
	return func() { cancel(); <-done }, nil
}

func (r *Runs) wakeFor(ctx context.Context) <-chan struct{} {
	if r.wake != nil {
		return r.wake(ctx)
	}
	ch := make(chan struct{}, 1)
	go func() {
		t := time.NewTicker(attachPoll)
		defer t.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case <-t.C:
				select {
				case ch <- struct{}{}:
				default:
				}
			}
		}
	}()
	return ch
}

// newestRunLog is the path of the newest .log in dir; names are UTC
// timestamps, so name order is start order.
func newestRunLog(dir string) (string, bool) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return "", false
	}
	newest := ""
	for _, e := range entries {
		if e.Type().IsRegular() && strings.HasSuffix(e.Name(), ".log") && e.Name() > newest {
			newest = e.Name()
		}
	}
	if newest == "" {
		return "", false
	}
	return filepath.Join(dir, newest), true
}

// rotateRunLogs deletes all but the newest keep logs of dir. Their names
// are UTC timestamps, so name order is start order.
func rotateRunLogs(dir string, keep int) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	var logs []string
	for _, e := range entries {
		if e.Type().IsRegular() && strings.HasSuffix(e.Name(), ".log") {
			logs = append(logs, e.Name())
		}
	}
	slices.Sort(logs)
	for len(logs) > keep {
		if err := os.Remove(filepath.Join(dir, logs[0])); err != nil && !errors.Is(err, fs.ErrNotExist) {
			fmt.Fprintf(os.Stderr, "run logs: %v\n", err)
		}
		logs = logs[1:]
	}
}
