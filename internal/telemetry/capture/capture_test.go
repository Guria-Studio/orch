package capture

import (
	"bufio"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/telemetry"
	"github.com/Guria-Studio/orch/internal/telemetry/choice"
	"github.com/Guria-Studio/orch/internal/telemetry/report"
)

var poison = []string{"jdoe", "acme", "hunter2", "ghp_abcdefghijklmnopqrstuvwxyz012345", "example.com", "/Users/", "/home/"}

func secret() string { return strings.Join(poison, " ") }

//go:noinline
func boomInGoroutine() { panic(secret()) }

//go:noinline
func boomElsewhere() { panic(secret()) }

//go:noinline
func boomInHandler() { panic(secret()) }

// permit lets a test binary report, to dsn, as a release built with it would.
func permit(dsn string) {
	Current = func(release, off bool, err error) telemetry.Conditions {
		c := choice.Current(release, off, err)
		c.Testing, c.Destination = false, dsn
		return c
	}
}

// The test binary doubles as the orch that crashes.
func TestMain(m *testing.M) {
	mode := os.Getenv("CAPTURE_TEST_CHILD")
	if mode == "" {
		os.Exit(m.Run())
	}
	permit(os.Getenv("CAPTURE_TEST_DSN"))
	Start(Options{Version: os.Getenv("CAPTURE_TEST_VERSION"), Component: childComponent(), Root: os.Getenv("CAPTURE_TEST_ROOT")})
	switch mode {
	case "goroutine":
		go boomInGoroutine()
	case "elsewhere":
		go boomElsewhere()
	case "inherit":
		child := exec.Command("sleep", "30")
		if err := child.Start(); err != nil {
			os.Exit(3)
		}
		_ = os.WriteFile(os.Getenv("CAPTURE_TEST_PID"), []byte(strconv.Itoa(child.Process.Pid)), 0o600)
		boomInGoroutine()
	case "wait":
		_, _ = os.Stdout.WriteString("ready\n")
		_, _ = io.ReadAll(os.Stdin)
		os.Exit(0)
	}
	time.Sleep(time.Minute)
}

func childComponent() report.Component {
	if os.Getenv("CAPTURE_TEST_SERVER") != "" {
		return report.Server
	}
	return report.CLI
}

type rig struct {
	t            *testing.T
	home, root   string
	dsn, version string
	mu           sync.Mutex
	bodies       []string
}

func newRig(t *testing.T) *rig {
	t.Helper()
	r := &rig{t: t, home: t.TempDir(), root: filepath.Join(t.TempDir(), "acme-secret-project"), version: "v1.2.3"}
	t.Setenv("HOME", r.home)
	for _, k := range []string{"CI", "DO_NOT_TRACK"} {
		t.Setenv(k, "")
		if err := os.Unsetenv(k); err != nil {
			t.Fatal(err)
		}
	}
	srv := httptest.NewTLSServer(http.HandlerFunc(func(_ http.ResponseWriter, req *http.Request) {
		b, _ := io.ReadAll(req.Body)
		r.mu.Lock()
		defer r.mu.Unlock()
		r.bodies = append(r.bodies, string(b))
	}))
	t.Cleanup(srv.Close)
	r.dsn = strings.Replace(srv.URL, "://", "://k@", 1) + "/1"
	Transport = srv.Client().Transport
	permit(r.dsn)
	t.Cleanup(func() { End(false); sending.Wait(); Transport, Current = nil, choice.Current })
	r.write(filepath.Join(r.home, ".orch", "telemetry.json"), `{"noticeVersion":1}`)
	r.write(filepath.Join(r.root, "README"), "")
	return r
}

func (r *rig) write(file, body string) {
	r.t.Helper()
	if err := os.MkdirAll(filepath.Dir(file), 0o700); err != nil {
		r.t.Fatal(err)
	}
	if err := os.WriteFile(file, []byte(body), 0o600); err != nil {
		r.t.Fatal(err)
	}
}

func (r *rig) start() {
	Start(Options{Version: r.version, Component: report.CLI, Root: r.root})
}

func (r *rig) files(dir string) []string {
	r.t.Helper()
	got, err := filepath.Glob(filepath.Join(r.home, ".orch", "telemetry", dir, "*"))
	if err != nil {
		r.t.Fatal(err)
	}
	return got
}

func (r *rig) command(mode string) *exec.Cmd {
	cmd := exec.Command(os.Args[0])
	cmd.Env = append(os.Environ(), "CAPTURE_TEST_CHILD="+mode, "CAPTURE_TEST_DSN="+r.dsn,
		"CAPTURE_TEST_ROOT="+r.root, "CAPTURE_TEST_VERSION="+r.version)
	return cmd
}

// crash runs a child that dies, and checks it still says so on stderr.
func (r *rig) crash(mode string) {
	r.t.Helper()
	var errs strings.Builder
	cmd := r.command(mode)
	cmd.Stderr = &errs
	if err := cmd.Run(); err == nil || !strings.Contains(errs.String(), "panic: ") || !strings.Contains(errs.String(), "goroutine ") {
		r.t.Fatalf("%s: %v, stderr %q", mode, err, errs.String())
	}
}

// sent is the reports the collector got, checked for poison.
func (r *rig) sent() []string {
	r.t.Helper()
	r.mu.Lock()
	defer r.mu.Unlock()
	for _, b := range r.bodies {
		for _, p := range poison {
			if strings.Contains(b, p) {
				r.t.Errorf("%q left in the report:\n%s", p, b)
			}
		}
	}
	return r.bodies
}

func (r *rig) wantOne(function string) {
	r.t.Helper()
	got := r.sent()
	if len(got) != 1 || !strings.Contains(got[0], "internal/telemetry/capture."+function+`"`) {
		r.t.Errorf("want one report from %s, got %q", function, got)
	}
}

func TestCrashInAGoroutine(t *testing.T) {
	r := newRig(t)
	r.crash("goroutine")
	files := r.files("crash")
	if len(files) != 1 {
		t.Fatalf("crash files: %q", files)
	}
	if info, err := os.Stat(files[0]); err != nil || info.Mode().Perm() != 0o600 {
		t.Errorf("%v %v", info.Mode(), err)
	}
	r.start()
	if got := r.files("crash"); len(got) != 1 || got[0] == files[0] {
		t.Errorf("after the next start: %q", got)
	}
	End(true)
	r.wantOne("boomInGoroutine")
	if got := r.files("crash"); len(got) != 0 {
		t.Errorf("after the end: %q", got)
	}
}

func TestRecoveredInAHandler(t *testing.T) {
	r := newRig(t)
	r.start()
	serve := func(v func()) (again any) {
		defer func() { again = recover() }()
		h := HTTP(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { v() }))
		h.ServeHTTP(httptest.NewRecorder(), httptest.NewRequest("GET", "/?token=hunter2", nil))
		return nil
	}
	if serve(func() { panic(http.ErrAbortHandler) }) != http.ErrAbortHandler {
		t.Error("an aborted request did not stay one")
	}
	if serve(boomInHandler) != secret() {
		t.Error("the panic did not go on to the server")
	}
	End(true)
	r.wantOne("boomInHandler")
}

// Every reason MaySend gives: nothing is written, what was waiting as a crash
// file is deleted, and nothing is sent.
func TestNothingWithoutPermission(t *testing.T) {
	choiceFile := func(body string) func(*rig) {
		return func(r *rig) { r.write(filepath.Join(r.home, ".orch", "telemetry.json"), body) }
	}
	project := func(body string) func(*rig) {
		return func(r *rig) { r.write(filepath.Join(r.root, ".orchestrator", "config.yaml"), body) }
	}
	for why, set := range map[telemetry.Reason]func(*rig){
		telemetry.ReasonDoNotTrack:        func(r *rig) { r.t.Setenv("DO_NOT_TRACK", "1") },
		telemetry.ReasonUnreadableChoice:  choiceFile(`{`),
		telemetry.ReasonOff:               choiceFile(`{"noticeVersion":1,"enabled":false}`),
		telemetry.ReasonProjectOff:        project("telemetry:\n  enabled: false\n"),
		telemetry.ReasonUnreadableProject: project(":\n\t- ["),
		telemetry.ReasonDevBuild:          func(r *rig) { r.version = "dev" },
		telemetry.ReasonCI:                func(r *rig) { r.t.Setenv("CI", "true") },
		telemetry.ReasonNoDestination:     func(r *rig) { r.dsn = ""; permit("") },
		telemetry.ReasonBadEndpoint:       choiceFile(`{"noticeVersion":1,"endpoint":"http://x"}`),
		telemetry.ReasonNoNotice:          choiceFile(`{}`),
	} {
		t.Run(string(why), func(t *testing.T) {
			r := newRig(t)
			// A crash from when reports were allowed.
			r.crash("goroutine")
			if len(r.files("crash")) != 1 {
				t.Fatal("no crash file to begin with")
			}
			set(r)
			r.start()
			if got := r.files("crash"); len(got) != 0 {
				t.Errorf("crash files: %q", got)
			}
			Fail(report.StartFailed, report.Database)
			func() {
				defer func() { Panic(recover()) }()
				boomInHandler()
			}()
			End(true)
			r.crash("goroutine")
			if c, q, s := r.files("crash"), r.files("queue"), r.sent(); len(c)+len(q)+len(s) != 0 {
				t.Errorf("crash %q, queued %q, sent %q", c, q, s)
			}
		})
	}
}

func TestTwoCrashAtOnce(t *testing.T) {
	r := newRig(t)
	var wg sync.WaitGroup
	for _, mode := range []string{"goroutine", "elsewhere"} {
		wg.Go(func() { r.crash(mode) })
	}
	wg.Wait()
	// The one that started last may have found the other dead already, and
	// queued its report.
	if c, q := r.files("crash"), r.files("queue"); len(c)+len(q) != 2 {
		t.Fatalf("crash %q, queued %q", c, q)
	}
	r.start()
	End(true)
	got := strings.Join(r.sent(), "")
	if len(r.sent()) != 2 || !strings.Contains(got, "boomInGoroutine") || !strings.Contains(got, "boomElsewhere") {
		t.Errorf("%q", r.sent())
	}
}

func TestCrashLoop(t *testing.T) {
	r := newRig(t)
	for range 6 {
		r.crash("goroutine")
		r.start()
		End(true)
	}
	if len(r.files("queue")) != 0 || len(r.files("crash")) != 0 {
		t.Errorf("left: %q %q", r.files("queue"), r.files("crash"))
	}
	r.wantOne("boomInGoroutine")
}

func TestALiveProcessKeepsItsFile(t *testing.T) {
	r := newRig(t)
	cmd := r.command("wait")
	in, err := cmd.StdinPipe()
	if err != nil {
		t.Fatal(err)
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := cmd.Start(); err != nil {
		t.Fatal(err)
	}
	if _, err := bufio.NewReader(out).ReadString('\n'); err != nil {
		t.Fatal(err)
	}
	theirs := r.files("crash")
	r.start()
	if len(theirs) != 1 || len(r.files("crash")) != 2 {
		t.Errorf("theirs %q, then %q", theirs, r.files("crash"))
	}
	End(false)
	_ = in.Close()
	_ = cmd.Process.Kill()
	_ = cmd.Wait()
	r.start()
	End(true)
	if len(r.files("crash")) != 0 || len(r.sent()) != 0 {
		t.Errorf("a killed process: %q, sent %q", r.files("crash"), r.sent())
	}
}

// What orch starts must not hold the crash file: it would look alive for as
// long as an agent runs.
func TestChildrenDoNotInherit(t *testing.T) {
	r := newRig(t)
	pidFile := filepath.Join(t.TempDir(), "pid")
	cmd := r.command("inherit")
	cmd.Env = append(cmd.Env, "CAPTURE_TEST_PID="+pidFile)
	// No pipes: the grandchild would hold Run until it ended.
	if err := cmd.Run(); err == nil {
		t.Fatal("did not crash")
	}
	pid := readPID(t, pidFile)
	defer func() { _ = pid.Kill() }()
	r.start()
	End(true)
	r.wantOne("boomInGoroutine")
}

func TestOnlyACrashIsReported(t *testing.T) {
	r := newRig(t)
	stack := "goroutine 1 [running]:\ngithub.com/Guria-Studio/orch/internal/x.F()\n\t/x/x.go:1\n"
	header := `{"component":"cli","version":"v1.2.3","projects":[]}` + "\n"
	dir := filepath.Join(r.home, ".orch", "telemetry", "crash")
	r.write(filepath.Join(dir, "quit.crash"), header+"SIGQUIT: quit\n\n"+stack)
	r.write(filepath.Join(dir, "wide.crash"), header+"panic: x\n\n"+stack)
	if err := os.Chmod(filepath.Join(dir, "wide.crash"), 0o644); err != nil {
		t.Fatal(err)
	}
	r.start()
	End(true)
	if len(r.files("crash")) != 0 || len(r.sent()) != 0 {
		t.Errorf("%q, sent %q", r.files("crash"), r.sent())
	}
}

// A project turned off after its failure was queued is asked again when the
// report would leave.
func TestAsksAgainBeforeSending(t *testing.T) {
	r := newRig(t)
	r.start()
	Fail(report.StartFailed, report.Database)
	if len(r.files("queue")) != 1 {
		t.Fatalf("%q", r.files("queue"))
	}
	End(false)
	config := filepath.Join(r.root, ".orchestrator", "config.yaml")
	r.write(config, "telemetry:\n  enabled: false\n")
	r.root = t.TempDir()
	r.start()
	End(true)
	if len(r.sent()) != 0 {
		t.Fatalf("sent %q", r.sent())
	}
	// And without the hour the refused send took.
	for _, file := range []string{config, filepath.Join(r.home, ".orch", "telemetry", "state.json")} {
		if err := os.Remove(file); err != nil {
			t.Fatal(err)
		}
	}
	r.start()
	End(true)
	if got := r.sent(); len(got) != 1 || !strings.Contains(got[0], `"start_failed"`) || !strings.Contains(got[0], `"code":"database"`) {
		t.Errorf("%q", got)
	}
}

// A process over several projects says nothing when one of them turns reports
// off.
func TestServesAsksEveryProject(t *testing.T) {
	r := newRig(t)
	off := t.TempDir()
	r.write(filepath.Join(off, ".orchestrator", "config.yaml"), "telemetry:\n  enabled: false\n")
	r.start()
	Serves(off)
	func() {
		defer func() { Panic(recover()) }()
		boomInHandler()
	}()
	End(true)
	if len(r.files("queue")) != 0 || len(r.sent()) != 0 {
		t.Errorf("%q %q", r.files("queue"), r.sent())
	}
}

func TestNeverStarted(t *testing.T) {
	r := newRig(t)
	Fail(report.StartFailed, report.Database)
	Panic("x")
	End(true)
	if _, err := os.Stat(filepath.Join(r.home, ".orch", "telemetry")); !os.IsNotExist(err) {
		t.Error("wrote without a Start")
	}
}

func readPID(t *testing.T, file string) *os.Process {
	t.Helper()
	b, err := os.ReadFile(file)
	if err != nil {
		t.Fatal(err)
	}
	n, err := strconv.Atoi(string(b))
	if err != nil {
		t.Fatal(err)
	}
	p, err := os.FindProcess(n)
	if err != nil {
		t.Fatal(err)
	}
	return p
}

// The install number is made when something needs it, not by every command.
func TestNothingQueuedMakesNoInstallNumber(t *testing.T) {
	r := newRig(t)
	r.start()
	End(true)
	if _, err := os.Stat(filepath.Join(r.home, ".orch", "install_id")); !os.IsNotExist(err) {
		t.Errorf("install_id: %v", err)
	}
}

// A server's daemon learns the answer after it has started, and it changes.
func TestArmsAndDisarmsAtAnyTime(t *testing.T) {
	r := newRig(t)
	Arm() // nothing started: nothing happens
	allowed := false
	Start(Options{Version: r.version, Component: report.Server, Root: r.root})
	Use(func() telemetry.Conditions {
		c := Current(true, false, nil)
		if !allowed {
			c.Choice.NoticeVersion = 0
		}
		return c
	})
	Arm()
	if got := r.files("crash"); len(got) != 0 {
		t.Fatalf("armed without permission: %q", got)
	}
	Fail(report.StartFailed, report.Database)
	if got := r.files("queue"); len(got) != 0 {
		t.Fatalf("queued without permission: %q", got)
	}
	allowed = true
	Arm()
	first := r.files("crash")
	Arm()
	if got := r.files("crash"); len(first) != 1 || !slices.Equal(got, first) {
		t.Fatalf("armed twice: %q then %q", first, got)
	}
	allowed = false
	Arm()
	Arm()
	if got := r.files("crash"); len(got) != 0 {
		t.Fatalf("disarmed: %q", got)
	}
	allowed = true
	Arm()
	if got := r.files("crash"); len(got) != 1 {
		t.Fatalf("armed again: %q", got)
	}
}

// What a daemon left before anyone answered waits for the answer, a day.
func TestAServersCrashWaitsForTheFirstAnswer(t *testing.T) {
	for name, tc := range map[string]struct {
		age    time.Duration
		answer string
		sent   int
	}{
		"yes":      {answer: `{"noticeVersion":1}`, sent: 1},
		"no":       {answer: `{"noticeVersion":1,"enabled":false}`},
		"too late": {age: 25 * time.Hour},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			cmd := r.command("goroutine")
			cmd.Env = append(cmd.Env, "CAPTURE_TEST_SERVER=1")
			if err := cmd.Run(); err == nil {
				t.Fatal("did not crash")
			}
			files := r.files("crash")
			if len(files) != 1 {
				t.Fatalf("%q", files)
			}
			if err := os.Chtimes(files[0], time.Time{}, time.Now().Add(-tc.age)); err != nil {
				t.Fatal(err)
			}
			choiceFile := filepath.Join(r.home, ".orch", "telemetry.json")
			r.write(choiceFile, `{}`)
			// Neither another command of that computer nor the daemon itself
			// deletes it for want of an answer.
			r.start()
			End(false)
			Start(Options{Version: r.version, Component: report.Server, Root: r.root})
			if tc.age > 0 {
				if got := r.files("crash"); len(got) != 0 {
					t.Fatalf("kept past a day: %q", got)
				}
				return
			}
			if got := r.files("crash"); !slices.Equal(got, files) {
				t.Fatalf("before the answer: %q, want %q", got, files)
			}
			r.write(choiceFile, tc.answer)
			Arm()
			if got := r.files("crash"); len(got) != tc.sent { // ours, when armed
				t.Errorf("after the answer: %q", got)
			}
			End(true)
			if len(r.sent()) != tc.sent {
				t.Errorf("sent %q", r.sent())
			}
		})
	}
}

// A server's crash file is a day's: past it, not even a yes sends it.
func TestAServersOldCrashIsNeverSent(t *testing.T) {
	r := newRig(t)
	cmd := r.command("goroutine")
	cmd.Env = append(cmd.Env, "CAPTURE_TEST_SERVER=1")
	if err := cmd.Run(); err == nil {
		t.Fatal("did not crash")
	}
	old := time.Now().Add(-25 * time.Hour)
	if err := os.Chtimes(r.files("crash")[0], old, old); err != nil {
		t.Fatal(err)
	}
	r.start()
	End(true)
	if got := r.sent(); len(got) != 0 || len(r.files("crash")) != 0 || len(r.files("queue")) != 0 {
		t.Errorf("sent %q, left %q %q", got, r.files("crash"), r.files("queue"))
	}
}

// A process that goes on for weeks has no command's end: it asks to send.
func TestSendSendsWhatWaits(t *testing.T) {
	r := newRig(t)
	r.start()
	Fail(report.StartFailed, report.Database)
	Send()
	sending.Wait()
	if got := r.sent(); len(got) != 1 {
		t.Errorf("sent %q", got)
	}
}

// One decision asks the daemon once, whatever the projects; a command's start
// decides once, and briefly; only a write asks again.
func TestAsksTheDaemonOnce(t *testing.T) {
	r := newRig(t)
	for range 2 { // two dead processes' files to decide about
		r.crash("goroutine")
	}
	var waits []time.Duration
	Start(Options{Version: r.version, Component: report.CLI, Root: r.root,
		Connected: func(c telemetry.Conditions, wait time.Duration) telemetry.Conditions {
			waits = append(waits, wait)
			return c
		}})
	// Once for both files, and again before the report they make is written.
	if !slices.Equal(waits, []time.Duration{startWait, startWait}) {
		t.Fatalf("at the start: %v, want two of %v", waits, startWait)
	}
	Serves(t.TempDir(), t.TempDir())
	waits = nil
	Fail(report.StartFailed, report.Database)
	// Once to decide, and again, briefly, just before it is written.
	if !slices.Equal(waits, []time.Duration{askWait, startWait}) {
		t.Errorf("after a failure: %v, want %v and %v", waits, askWait, startWait)
	}
}

// With nothing waiting, a command's end asks nothing.
func TestNothingWaitingAsksNothingAtTheEnd(t *testing.T) {
	r := newRig(t)
	asked := 0
	Start(Options{Version: r.version, Component: report.CLI, Root: r.root,
		Connected: func(c telemetry.Conditions, _ time.Duration) telemetry.Conditions {
			asked++
			return c
		}})
	End(true)
	if asked != 1 {
		t.Errorf("asked %d times, want the start's once", asked)
	}
}

// No Send starts once End has begun.
func TestNoSendStartsOnceEndHasBegun(t *testing.T) {
	r := newRig(t)
	asked, inSend := 0, 0
	r.start()
	Use(func() telemetry.Conditions { asked++; return Current(true, false, nil) })
	Transport = roundTrip(func(q *http.Request) (*http.Response, error) {
		before := asked
		Send()
		time.Sleep(50 * time.Millisecond)
		inSend = asked - before
		return nil, errors.New("down")
	})
	Fail(report.StartFailed, report.Database)
	End(true)
	sending.Wait()
	if inSend != 0 {
		t.Errorf("a send started while End ran: asked %d times", inSend)
	}
}

// A process that is no project's is not silenced by the project it was started
// in; a server's daemon, which does not set it, still is.
func TestNoProject(t *testing.T) {
	for name, o := range map[string]Options{
		"app":    {Component: report.App, NoProject: true},
		"server": {Component: report.Server},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			r.write(filepath.Join(r.root, ".orchestrator", "config.yaml"), "telemetry:\n  enabled: false\n")
			o.Version, o.Root = r.version, r.root
			Start(o)
			Fail(report.StartFailed, report.Database)
			if got := len(r.files("queue")); got != map[bool]int{true: 1, false: 0}[o.NoProject] {
				t.Errorf("queued %d", got)
			}
		})
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(q *http.Request) (*http.Response, error) { return f(q) }

// A command inside a project that turns reports off sends nothing, not even
// what other projects left waiting.
func TestOwnProjectHoldsBackEverything(t *testing.T) {
	r := newRig(t)
	r.start()
	Fail(report.StartFailed, report.Database)
	End(false)
	r.root = t.TempDir()
	r.write(filepath.Join(r.root, ".orchestrator", "config.yaml"), "telemetry:\n  enabled: false\n")
	r.start()
	End(true)
	if got := r.sent(); len(got) != 0 {
		t.Fatalf("sent %q", got)
	}
	if len(r.files("queue")) != 1 {
		t.Errorf("queue %q", r.files("queue"))
	}
}

// A no that comes while a send is being prepared leaves no install number.
func TestNoInstallNumberAfterANo(t *testing.T) {
	r := newRig(t)
	r.start()
	Fail(report.StartFailed, report.Database)
	asked := 0
	Use(func() telemetry.Conditions {
		c := Current(true, false, nil)
		if asked++; asked > 1 {
			off := false
			c.Choice.Enabled = &off
		}
		return c
	})
	End(true)
	if _, err := os.Stat(filepath.Join(r.home, ".orch", "install_id")); !os.IsNotExist(err) {
		t.Errorf("install_id: %v", err)
	}
}

// A data folder that is a link is not used: no crash file through it.
func TestLinkedDataFolderGetsNoCrashFile(t *testing.T) {
	r := newRig(t)
	elsewhere := t.TempDir()
	if err := os.Symlink(elsewhere, filepath.Join(r.home, ".orch", "telemetry")); err != nil {
		t.Fatal(err)
	}
	r.start()
	Fail(report.StartFailed, report.Database)
	if got, _ := os.ReadDir(elsewhere); len(got) != 0 {
		t.Errorf("wrote %v", got)
	}
}

// A no, or a daemon gone quiet, between the permission and the write holds the
// report back: the daemon is asked again in the last look.
func TestAsksTheDaemonAgainBeforeWriting(t *testing.T) {
	for name, after := range map[string]func(c *telemetry.Conditions){
		"said no": func(c *telemetry.Conditions) { c.ConnectedOff = true },
		"silent":  func(c *telemetry.Conditions) { c.ConnectedSilent = true },
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			asked := 0
			Start(Options{Version: r.version, Component: report.CLI, Root: r.root,
				Connected: func(c telemetry.Conditions, _ time.Duration) telemetry.Conditions {
					return c
				}})
			get().options.Connected = func(c telemetry.Conditions, wait time.Duration) telemetry.Conditions {
				if asked++; asked > 1 {
					after(&c)
				}
				return c
			}
			Fail(report.StartFailed, report.Database)
			if got := r.files("queue"); len(got) != 0 || asked != 2 {
				t.Errorf("queued %q, asked %d times", got, asked)
			}
		})
	}
}
