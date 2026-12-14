package cli_test

import (
	"bufio"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/rogpeppe/go-internal/testscript"
)

// Commands for scripts that run a server until a signal stops it
// (workspace.txtar). testscript's own `exec … &` keeps a background
// command's output in a buffer nobody can read before `wait`, so a script
// would have to poll for the server to be up. startbg reads the server's
// stderr on a pipe instead and returns once a line says it is ready.
//
//	startbg NAME REGEXP PROGRAM [ARGS...]  start it; return when a stderr line matches
//	stopbg NAME TERM|INT|KILL              signal it, wait for it; its stderr becomes the script's
//	filemode PATH MODE                     Lstat's mode string, e.g. drwx------ or Srw-------
//	stoppid TERM|KILL                      stop the daemon whose HELLO the last command printed

// readyBound is how long startbg waits for the ready line before it kills
// the program: a guard against a test that hangs, not a timing assertion.
const readyBound = time.Minute

type (
	// scriptEnvKey holds, in env.Values, the names of the variables the
	// script started with: a started program gets their values as the
	// script holds them then (testscript has Getenv, not the whole list).
	scriptEnvKey struct{}
	// bgKey holds the script's own *bgProcs in env.Values.
	bgKey struct{}
)

type bgProcs struct {
	mu    sync.Mutex
	procs map[string]*bgProc
}

type bgProc struct {
	cmd    *exec.Cmd
	stdout syncBuffer
	stderr syncBuffer
	copied chan struct{} // closed when stderr reached its end
}

// syncBuffer is a strings.Builder that the copy and the script may share.
type syncBuffer struct {
	mu sync.Mutex
	b  strings.Builder
}

func (s *syncBuffer) Write(p []byte) (int, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.Write(p)
}

func (s *syncBuffer) String() string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.b.String()
}

// setUpBackground records what startbg needs in env; call it last in Setup.
func setUpBackground(env *testscript.Env) {
	names := make([]string, 0, len(env.Vars))
	for _, kv := range env.Vars {
		if k, _, ok := strings.Cut(kv, "="); ok {
			names = append(names, k)
		}
	}
	env.Values[scriptEnvKey{}] = names
	env.Values[bgKey{}] = &bgProcs{procs: map[string]*bgProc{}}
}

var backgroundCmds = map[string]func(ts *testscript.TestScript, neg bool, args []string){
	"startbg":  cmdStartBG,
	"stopbg":   cmdStopBG,
	"filemode": cmdFileMode,
	"stoppid":  cmdStopPID,
}

func cmdStartBG(ts *testscript.TestScript, neg bool, args []string) {
	if neg || len(args) < 3 {
		ts.Fatalf("usage: startbg NAME REGEXP PROGRAM [ARGS...]")
	}
	name, ready := args[0], regexp.MustCompile(args[1])
	set, _ := ts.Value(bgKey{}).(*bgProcs)
	names, _ := ts.Value(scriptEnvKey{}).([]string)
	if set == nil {
		ts.Fatalf("startbg: Setup did not call setUpBackground")
	}
	set.mu.Lock()
	_, dup := set.procs[name]
	set.mu.Unlock()
	if dup {
		ts.Fatalf("startbg: %s is already running", name)
	}
	prog, err := exec.LookPath(args[2])
	ts.Check(err)
	cmd := exec.Command(prog, args[3:]...) // #nosec G204 -- the script names the program
	cmd.Dir = ts.MkAbs(".")
	for _, k := range names {
		cmd.Env = append(cmd.Env, k+"="+ts.Getenv(k))
	}
	p := &bgProc{cmd: cmd, copied: make(chan struct{})}
	cmd.Stdout = &p.stdout
	pipe, err := cmd.StderrPipe()
	ts.Check(err)
	ts.Check(cmd.Start())
	ts.Defer(func() { // a script that fails before stopbg
		if cmd.ProcessState == nil {
			_ = cmd.Process.Kill()
			<-p.copied
			_ = cmd.Wait()
		}
	})
	guard := time.AfterFunc(readyBound, func() { _ = cmd.Process.Kill() })
	defer guard.Stop()

	r := bufio.NewReader(pipe)
	for {
		line, rerr := r.ReadString('\n')
		_, _ = p.stderr.Write([]byte(line))
		if ready.MatchString(strings.TrimRight(line, "\n")) {
			break
		}
		if rerr != nil {
			close(p.copied)
			werr := cmd.Wait()
			ts.Fatalf("startbg %s: ended before a line matched %q (%v, %v); stderr:\n%s",
				name, args[1], rerr, werr, p.stderr.String())
		}
	}
	go func() {
		defer close(p.copied)
		_, _ = io.Copy(&p.stderr, r) // ends when the program closes stderr
	}()
	set.mu.Lock()
	set.procs[name] = p
	set.mu.Unlock()
}

func cmdStopBG(ts *testscript.TestScript, neg bool, args []string) {
	if len(args) != 2 {
		ts.Fatalf("usage: stopbg NAME TERM|INT|KILL")
	}
	sig, ok := map[string]os.Signal{"TERM": syscall.SIGTERM, "INT": os.Interrupt, "KILL": os.Kill}[args[1]]
	if !ok {
		ts.Fatalf("stopbg: unknown signal %s", args[1])
	}
	set, _ := ts.Value(bgKey{}).(*bgProcs)
	if set == nil {
		ts.Fatalf("stopbg: Setup did not call setUpBackground")
	}
	set.mu.Lock()
	p := set.procs[args[0]]
	delete(set.procs, args[0])
	set.mu.Unlock()
	if p == nil {
		ts.Fatalf("stopbg: nothing started as %s", args[0])
	}
	ts.Check(p.cmd.Process.Signal(sig))
	<-p.copied // read to the end before Wait closes the pipe
	err := p.cmd.Wait()
	_, _ = fmt.Fprint(ts.Stdout(), p.stdout.String())
	_, _ = fmt.Fprint(ts.Stderr(), p.stderr.String())
	var exit *exec.ExitError
	switch {
	case err != nil && !errors.As(err, &exit):
		ts.Fatalf("stopbg %s: %v", args[0], err)
	case err != nil && !neg:
		ts.Fatalf("stopbg %s: %v", args[0], err)
	case err == nil && neg:
		ts.Fatalf("stopbg %s: exited 0, want a failure", args[0])
	}
}

// helloPID is the daemon's pid in a HELLO frame on stdout.
var helloPID = regexp.MustCompile(`"pid":([0-9]+)`)

// cmdStopPID stops the daemon whose HELLO the last command printed (one
// `orch workspace attach --stdio` started detached, so not the script's to
// wait for): it sends the signal, then watches until the process is gone,
// so the script's $WORK is not removed under it. The watch is bounded by
// readyBound, a hang guard, not a timing assertion.
func cmdStopPID(ts *testscript.TestScript, neg bool, args []string) {
	if neg || len(args) != 1 {
		ts.Fatalf("usage: stoppid TERM|KILL")
	}
	sig, ok := map[string]syscall.Signal{"TERM": syscall.SIGTERM, "KILL": syscall.SIGKILL}[args[0]]
	if !ok {
		ts.Fatalf("stoppid: unknown signal %s", args[0])
	}
	m := helloPID.FindStringSubmatch(ts.ReadFile("stdout"))
	if m == nil {
		ts.Fatalf("stoppid: no HELLO with a pid on the last command's stdout")
	}
	pid, err := strconv.Atoi(m[1])
	ts.Check(err)
	if pid <= 1 || pid == os.Getpid() {
		ts.Fatalf("stoppid: refusing pid %d", pid)
	}
	ts.Check(syscall.Kill(pid, sig))
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	bound := time.After(readyBound)
	for syscall.Kill(pid, 0) == nil {
		select {
		case <-tick.C:
		case <-bound:
			_ = syscall.Kill(pid, syscall.SIGKILL)
			ts.Fatalf("stoppid: %d still runs %s after %s", pid, readyBound, args[0])
		}
	}
}

func cmdFileMode(ts *testscript.TestScript, neg bool, args []string) {
	if neg || len(args) != 2 {
		ts.Fatalf("usage: filemode PATH MODE")
	}
	fi, err := os.Lstat(ts.MkAbs(args[0]))
	ts.Check(err)
	if got := fi.Mode().String(); got != args[1] {
		ts.Fatalf("%s: mode %s, want %s", args[0], got, args[1])
	}
}
