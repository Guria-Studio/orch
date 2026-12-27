package appcapture

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"syscall"
	"testing"
	"testing/fstest"
	"time"

	"github.com/Guria-Studio/orch/internal/appupdate"
	"github.com/Guria-Studio/orch/internal/telemetry"
	"github.com/Guria-Studio/orch/internal/telemetry/capture"
	"github.com/Guria-Studio/orch/internal/telemetry/capture/capturetest"
	"github.com/Guria-Studio/orch/internal/telemetry/choice"
	"github.com/Guria-Studio/orch/internal/telemetry/report"
	"github.com/Guria-Studio/orch/internal/update"
)

var assets = fstest.MapFS{"assets/index-a1.js": {Data: []byte("abcdefgh\n" + strings.Repeat("x;\n", 2000))}}

func noShell() {}

var poison = []string{"jdoe", "hunter2", "acme", "secret-project", "example.com", "/Users/"}

func app(t *testing.T) string {
	t.Helper()
	home := capturetest.Permit(t)
	Start("v1.2.3", noShell)
	// A test waits for what a recovered panic sends behind; the app does not.
	t.Cleanup(func() { capture.End(true) })
	return home
}

func window() *Window {
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	return &Window{Assets: assets, Now: func() time.Time { return now }}
}

func raw(t *testing.T, home string) string {
	t.Helper()
	var all strings.Builder
	files, _ := filepath.Glob(filepath.Join(home, ".orch", "telemetry", "queue", "*.json"))
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		all.Write(b)
	}
	for _, p := range poison {
		if strings.Contains(all.String(), p) {
			t.Errorf("%q left in: %s", p, all.String())
		}
	}
	return all.String()
}

func want(t *testing.T, home string, w ...string) {
	t.Helper()
	raw(t, home)
	if got := capturetest.Queued(t, home); !slices.Equal(got, w) {
		t.Errorf("queued %q, want %q", got, w)
	}
}

func TestWindowTrustsNothing(t *testing.T) {
	home := app(t)
	w := window()
	secret := strings.Join(poison, " ")
	w.Report(secret, []Position{{File: "assets/index-a1.js", Line: 1, Col: 2}})
	w.Report("error", []Position{{File: secret}, {File: "assets/secret-project.js", Line: 1}, {File: "../index.html"},
		{File: "assets/index-a1.js", Line: -1}, {File: "assets/index-a1.js", Line: 1 << 40}})
	w.Report("error", nil)
	want(t, home)
	w.Report("type", []Position{{File: "assets/secret-project.js", Line: 1}, {File: "assets/index-a1.js", Line: 3, Col: 3}})
	if got := raw(t, home); !strings.Contains(got, "assets/index-a1.js") || !strings.Contains(got, `"window"`) {
		t.Errorf("%s", got)
	}
}

func TestAFloodOfWindowErrors(t *testing.T) {
	home := app(t)
	w := window()
	now := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	w.Now = func() time.Time { return now }
	flood := func() {
		for i := range 1000 {
			w.Report("error", []Position{{File: "assets/index-a1.js", Line: i + 1}})
		}
	}
	flood()
	if n := len(capturetest.Queued(t, home)); n != windowPerMinute {
		t.Errorf("in a minute: %d", n)
	}
	for range 10 {
		now = now.Add(time.Minute)
		flood()
	}
	if n := len(capturetest.Queued(t, home)); n > 20 {
		t.Errorf("in a day: %d", n)
	}
}

func TestNothingForEachReason(t *testing.T) {
	write := func(t *testing.T, home, body string) {
		if err := os.WriteFile(filepath.Join(home, ".orch", "telemetry.json"), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	conditions := func(change func(*telemetry.Conditions)) func(*testing.T, string) {
		return func(t *testing.T, _ string) {
			before := capture.Current
			capture.Current = func(release, off bool, err error) telemetry.Conditions {
				c := before(release, off, err)
				change(&c)
				return c
			}
		}
	}
	for why, set := range map[telemetry.Reason]func(*testing.T, string){
		telemetry.ReasonDoNotTrack:       func(t *testing.T, _ string) { t.Setenv("DO_NOT_TRACK", "1") },
		telemetry.ReasonUnreadableChoice: func(t *testing.T, h string) { write(t, h, "{") },
		telemetry.ReasonOff:              func(t *testing.T, h string) { write(t, h, `{"noticeVersion":1,"enabled":false}`) },
		telemetry.ReasonDevBuild:         conditions(func(c *telemetry.Conditions) { c.Release = false }),
		telemetry.ReasonCI:               func(t *testing.T, _ string) { t.Setenv("CI", "true") },
		telemetry.ReasonNoDestination:    conditions(func(c *telemetry.Conditions) { c.Destination = "" }),
		telemetry.ReasonBadEndpoint:      func(t *testing.T, h string) { write(t, h, `{"noticeVersion":1,"endpoint":"http://x"}`) },
		telemetry.ReasonNoNotice:         func(t *testing.T, h string) { write(t, h, `{}`) },
	} {
		t.Run(string(why), func(t *testing.T) {
			home := capturetest.Permit(t)
			set(t, home)
			Start("v1.2.3", noShell)
			t.Cleanup(Stop)
			window().Report("error", []Position{{File: "assets/index-a1.js", Line: 1}})
			func() {
				defer func() { Recovered(fmt.Errorf("%v", recover()), "") }()
				panic("x")
			}()
			CheckFailed(errors.New("x"))
			BuildFailed(&appupdate.VerifyError{Check: appupdate.CheckSignature, Err: errors.New("x")})
			InstallFailed("v1.2.3", &appupdate.InstallFailure{Reason: appupdate.ReasonSelfCheck, Err: errors.New("x"), Counted: true})
			tick := make(chan time.Time)
			ctx, cancel := context.WithCancel(context.Background())
			done := make(chan struct{})
			go func() { Run(ctx, nil, tick); close(done) }()
			tick <- time.Time{}
			cancel()
			<-done
			for _, dir := range []string{"queue", "crash"} {
				if files, _ := filepath.Glob(filepath.Join(home, ".orch", "telemetry", dir, "*")); len(files) != 0 {
					t.Errorf("%s: %q", dir, files)
				}
			}
		})
	}
}

func crashFiles(t *testing.T, home string) int {
	t.Helper()
	files, _ := filepath.Glob(filepath.Join(home, ".orch", "telemetry", "crash", "*"))
	return len(files)
}

func TestTheSwitch(t *testing.T) {
	home := app(t)
	for i, step := range []struct {
		do    func() error
		files int
	}{
		{choice.TurnOff, 0},
		{choice.TurnOn, 0}, // TurnOff forgot the notice
		{func() error { return choice.CloseNotice(false) }, 1},
		{func() error { return choice.CloseNotice(true) }, 0},
	} {
		if err := step.do(); err != nil {
			t.Fatal(err)
		}
		ChoiceChanged()
		if n := crashFiles(t, home); n != step.files && (i != 1 || n != 1) {
			t.Errorf("step %d: %d crash files", i, n)
		}
	}
}

// The app runs for days: it arms and sends by the clock, and a switch changed
// in a terminal is followed.
func TestRunSendsAndFollows(t *testing.T) {
	home := app(t)
	var mu sync.Mutex
	sent := 0
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		mu.Lock()
		sent++
		mu.Unlock()
	}))
	t.Cleanup(srv.Close)
	capture.Transport = srv.Client().Transport
	t.Cleanup(func() { capture.Transport = nil })
	capture.Current = func(release, off bool, err error) telemetry.Conditions {
		c := choice.Current(release, off, err)
		c.Testing, c.Destination = false, strings.Replace(srv.URL, "://", "://k@", 1)+"/1"
		return c
	}
	CheckFailed(errors.New("x"))
	first, tick := make(chan time.Time), make(chan time.Time)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { Run(ctx, first, tick); close(done) }()
	first <- time.Time{}
	for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(time.Millisecond) {
		mu.Lock()
		n := sent
		mu.Unlock()
		if n == 1 {
			break
		}
	}
	if err := choice.TurnOff(); err != nil {
		t.Fatal(err)
	}
	tick <- time.Time{}
	tick <- time.Time{} // the one before is done
	if n := crashFiles(t, home); n != 0 {
		t.Errorf("turned off elsewhere: %d crash files", n)
	}
	cancel()
	<-done
	mu.Lock()
	defer mu.Unlock()
	if sent != 1 {
		t.Errorf("sent %d", sent)
	}
}

//go:noinline
func boomInApp() { var p *int; *p = 1 }

func TestRecoveredPanics(t *testing.T) {
	home := app(t)
	var fatal bool
	func() {
		defer func() {
			r := recover()
			fatal = Recovered(r.(error), "github.com/wailsapp/wails/v3/pkg/application.(*BoundMethod).Call.func1()\n")
		}()
		boomInApp()
	}()
	if fatal {
		t.Error("a bound method's panic must not end the app")
	}
	want(t, home, "app nil_dereference other telemetry/capture/appcapture.boomInApp")
	if !Recovered(errors.New("x"), "x\ngithub.com/wailsapp/wails/v3/pkg/application.handlePanic({0x0})\n\t/x.go:1\n") {
		t.Error("what Wails ends the app for must still end it")
	}
}

func TestUpdateSteps(t *testing.T) {
	disk := func(errno error) error {
		return &appupdate.Failure{Reason: appupdate.ReasonDisk, Err: &fs.PathError{Op: "write", Path: "/Users/jdoe/x", Err: errno}}
	}
	verify := func(check string) error { return &appupdate.VerifyError{Check: check, Err: errors.New("acme")} }
	install := func(reason string, err error) error {
		return &appupdate.InstallFailure{Reason: reason, Err: err, Counted: true}
	}
	for name, tc := range map[string]struct {
		do   func()
		want string
	}{
		"check: offline":  {do: func() { CheckFailed(&url.Error{Op: "Get", Err: syscall.ECONNREFUSED}) }},
		"check: none":     {do: func() { CheckFailed(update.ErrNoManifest) }},
		"check: limit":    {do: func() { CheckFailed(&update.StatusError{Code: 429}) }},
		"check: status":   {do: func() { CheckFailed(&update.StatusError{Code: 500}) }, want: "update_check other"},
		"check: manifest": {do: func() { CheckFailed(errors.New("unknown schema")) }, want: "update_check other"},

		"download: offline":     {do: func() { BuildFailed(&appupdate.Failure{Reason: appupdate.ReasonNetwork, Err: io.ErrUnexpectedEOF}) }},
		"download: cancelled":   {do: func() { BuildFailed(appupdate.ErrCancelled) }},
		"download: busy":        {do: func() { BuildFailed(appupdate.ErrBusy) }},
		"download: no room":     {do: func() { BuildFailed(disk(syscall.ENOSPC)) }},
		"download: not allowed": {do: func() { BuildFailed(disk(syscall.EACCES)) }},
		"download: read only":   {do: func() { BuildFailed(disk(syscall.EROFS)) }},
		// An outside tool's full disk need not say ENOSPC.
		"download: disk":    {do: func() { BuildFailed(disk(syscall.EIO)) }},
		"download: unknown": {do: func() { BuildFailed(errors.New("acme")) }, want: "update_download other"},
		"download: checksum": {do: func() { BuildFailed(&appupdate.Failure{Reason: appupdate.ReasonChecksum, Err: errors.New("x")}) },
			want: "update_verify checksum"},

		"verify: team":       {do: func() { BuildFailed(verify(appupdate.CheckTeam)) }, want: "update_verify team"},
		"verify: signature":  {do: func() { BuildFailed(verify(appupdate.CheckSignature)) }, want: "update_verify signature"},
		"verify: gatekeeper": {do: func() { BuildFailed(verify(appupdate.CheckGatekeeper)) }, want: "update_verify gatekeeper"},
		"verify: version":    {do: func() { BuildFailed(verify(appupdate.CheckVersion)) }, want: "update_verify version"},
		"verify: turned off": {do: func() { BuildFailed(verify(appupdate.CheckGatekeeperOff)) }},
		"verify: old system": {do: func() { BuildFailed(verify(appupdate.CheckSystem)) }},
		"verify: no answer": {do: func() {
			BuildFailed(&appupdate.VerifyError{Check: appupdate.CheckSignature, Err: errors.New("x"), Unanswered: true})
		}},

		"install: self check": {do: func() { InstallFailed("v1.2.3", install(appupdate.ReasonSelfCheck, errors.New("acme"))) },
			want: "update_install self_check"},
		"install: copy": {do: func() { InstallFailed("v1.2.3", install(appupdate.ReasonInstall, errors.New("acme"))) },
			want: "update_install other"},
		"install: exchange": {do: func() {
			InstallFailed("v1.2.3", install(appupdate.ReasonInstall, fmt.Errorf("%w: %w", appupdate.ErrExchange, syscall.EIO)))
		}, want: "update_replace disk"},
		"install: check": {do: func() { InstallFailed("v1.2.3", install(appupdate.CheckSignature, errors.New("x"))) },
			want: "update_verify signature"},
		"install: not allowed": {do: func() { InstallFailed("v1.2.3", install(appupdate.ReasonInstall, syscall.EPERM)) }},
		"install: kept": {do: func() {
			InstallFailed("v1.2.3", &appupdate.InstallFailure{Reason: appupdate.ReasonDisk, Err: errors.New("x")})
		}},
		"install: waits": {do: func() { InstallFailed("v1.2.3", errors.New("an app is running")) }},
	} {
		t.Run(name, func(t *testing.T) {
			home := app(t)
			tc.do()
			got := capturetest.Queued(t, home)
			raw(t, home)
			switch {
			case tc.want == "" && len(got) != 0:
				t.Errorf("%q", got)
			case tc.want != "" && (len(got) != 1 || !strings.HasPrefix(got[0], "app "+tc.want)):
				t.Errorf("%q, want %q", got, tc.want)
			}
		})
	}
}

// The helper is a process of its own, which never started capture.
func TestInstallFailedInTheHelper(t *testing.T) {
	home := capturetest.Permit(t)
	InstallFailed("v1.2.3", &appupdate.InstallFailure{Reason: appupdate.ReasonSelfCheck, Err: errors.New("x"), Counted: true})
	want(t, home, "app update_install self_check")
	if crashFiles(t, home) != 0 {
		t.Error("left a crash file")
	}
}

// Quitting the app waits for no send: the update installs on the way out.
func TestStopWaitsForNothing(t *testing.T) {
	capturetest.Permit(t)
	release := make(chan struct{})
	srv := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	t.Cleanup(srv.Close)
	t.Cleanup(func() { close(release) })
	capture.Transport = srv.Client().Transport
	t.Cleanup(func() { capture.Transport = nil })
	capture.Current = func(release, off bool, err error) telemetry.Conditions {
		c := choice.Current(release, off, err)
		c.Testing, c.Destination = false, strings.Replace(srv.URL, "://", "://k@", 1)+"/1"
		return c
	}
	Start("v1.2.3", noShell)
	func() {
		defer func() { Recovered(fmt.Errorf("%v", recover()), "") }()
		panic("x")
	}()
	start := time.Now()
	Stop()
	if took := time.Since(start); took > 500*time.Millisecond {
		t.Errorf("quitting took %s", took)
	}
	// The send behind ends on its own limit.
	time.Sleep(2200 * time.Millisecond)
}

// The app is no project's, and asks no daemon what connected computers said.
func TestTheAppAsksNoDaemon(t *testing.T) {
	o := options("v1.2.3")
	if o.Component != report.App || !o.NoProject || o.Connected != nil {
		t.Errorf("%+v", o)
	}
}

// What the environment says, DO_NOT_TRACK above all, is read before anything
// asks for the permission.
func TestTheEnvironmentComesFirst(t *testing.T) {
	home := capturetest.Permit(t)
	Start("v1.2.3", func() { t.Setenv("DO_NOT_TRACK", "1") })
	t.Cleanup(Stop)
	if crashFiles(t, home) != 0 {
		t.Error("armed before the environment was read")
	}
}

func TestWindowNumbersAreTheScripts(t *testing.T) {
	home := app(t)
	w := window()
	for _, p := range [][2]int{{0, 1}, {1, -1}, {1, 10}, {2003, 1}, {2, 4}, {123456, 7}} {
		w.Report("error", []Position{{File: "assets/index-a1.js", Line: p[0], Col: p[1]}})
	}
	want(t, home)
	w.Now = func() time.Time { return time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC) }
	w.Report("error", []Position{{File: "assets/index-a1.js", Line: 1, Col: 9}})
	if got := capturetest.Queued(t, home); len(got) != 1 {
		t.Errorf("the end of a line: %q", got)
	}
}
