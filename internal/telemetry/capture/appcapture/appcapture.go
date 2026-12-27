// Package appcapture is what the desktop app reports of its own failures: its
// crashes and recovered panics, errors of its window and update steps that
// fail. It holds the logic the app, its own module, would otherwise test only
// there. Everything goes through capture, which asks the permission.
package appcapture

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/Guria-Studio/orch/internal/appupdate"
	"github.com/Guria-Studio/orch/internal/telemetry/capture"
	"github.com/Guria-Studio/orch/internal/telemetry/report"
	"github.com/Guria-Studio/orch/internal/update"
)

// Start begins for the app, after environment has set what of the person's
// shell the permission depends on. The choice and the notice are about the app
// itself, so no project is asked.
func Start(version string, environment func()) {
	environment()
	capture.Start(options(version))
}

// options name no Connected: what a server is told is not asked back.
func options(version string) capture.Options {
	return capture.Options{Version: version, Component: report.App, NoProject: true}
}

// Stop ends as the app quits: nothing is sent and nothing waited for.
func Stop() { capture.End(false) }

// When Run is woken: First after the app starts, then every Every. capture
// itself sends at most once an hour.
const (
	First = time.Minute
	Every = 15 * time.Minute
)

// Run keeps the crash file as the choice says, which `orch telemetry` may
// change while the app runs, and sends what waits. first and tick say when;
// capture itself sends at most once an hour. It blocks until ctx ends.
func Run(ctx context.Context, first, tick <-chan time.Time) {
	for {
		select {
		case <-ctx.Done():
			return
		case <-first:
		case <-tick:
		}
		capture.Arm()
		capture.Send()
	}
}

// ChoiceChanged follows the switch in Settings or the notice just closed: the
// crash file goes at once, or is made.
func ChoiceChanged() { capture.Arm() }

// Recovered reports a panic Wails recovered and says whether it must end the
// app. It must be called from Wails' PanicHandler, with the full stack it
// gives. Wails ends the app for a panic of its own goroutines, unless there is
// a handler; one in a bound method only fails that call.
func Recovered(err error, fullStack string) (fatal bool) {
	capture.Panic(err)
	return strings.Contains(fullStack, "/pkg/application.handlePanic(")
}

// Position is a place in the window's code.
type Position struct {
	File string `json:"file"`
	Line int    `json:"line"`
	Col  int    `json:"col"`
}

// What one window may say: the queue holds 20 a day, and these keep a loop in
// the window from costing anything before that.
const (
	windowPerMinute = 5
	maxPositions    = 50
	maxName         = 100
	maxLine         = 10_000_000
)

var windowKinds = map[string]report.Kind{
	"error": report.JSError, "type": report.JSTypeError, "reference": report.JSReferenceError,
	"range": report.JSRangeError, "syntax": report.JSSyntaxError, "rejection": report.JSRejection,
	"render": report.JSRender,
}

// Window takes what the window says of its errors, which it trusts with
// nothing: a kind of a fixed list and positions in the app's own scripts.
type Window struct {
	// Assets is the app's build of the window.
	Assets fs.FS
	Now    func() time.Time

	mu    sync.Mutex
	since time.Time
	count int
}

// Report queues one error of the window.
func (w *Window) Report(kind string, at []Position) {
	k, known := windowKinds[kind]
	if !known || len(at) == 0 || !w.room() {
		return
	}
	at = at[:min(len(at), maxPositions)]
	positions := make([]report.Position, 0, len(at))
	for _, p := range at {
		if len(p.File) <= maxName && p.Line >= 0 && p.Line < maxLine && p.Col >= 0 && p.Col < maxLine {
			positions = append(positions, report.Position(p))
		}
	}
	stack := report.WindowStack(w.Assets, positions)
	if stack.Empty() {
		return
	}
	capture.Report(report.Failure{Component: report.Window, Kind: k, Stack: stack})
}

func (w *Window) room() bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if now := w.Now(); now.Sub(w.since).Abs() >= time.Minute {
		w.since, w.count = now, 0
	}
	w.count++
	return w.count <= windowPerMinute
}

// theirs says err is this computer's situation and not a fault of orch's: no
// permission, no room, a disk that cannot be written, no network.
func theirs(err error) bool {
	return errors.Is(err, os.ErrPermission) || errors.Is(err, syscall.ENOSPC) || errors.Is(err, syscall.EROFS) ||
		errors.Is(err, syscall.EDQUOT) || errors.Is(err, context.Canceled) || capture.Offline(err)
}

// CheckFailed reports a check for a newer app that failed for a reason of
// orch's: a release whose manifest cannot be read.
func CheckFailed(err error) {
	var status *update.StatusError
	if theirs(err) || errors.Is(err, update.ErrNoManifest) ||
		// GitHub's request limit.
		errors.As(err, &status) && (status.Code == 403 || status.Code == 429) {
		return
	}
	capture.Fail(report.UpdateCheck, report.OtherCode)
}

var checks = map[string]report.Code{
	appupdate.CheckTeam: report.Team, appupdate.CheckSignature: report.Signature,
	appupdate.CheckGatekeeper: report.Gatekeeper, appupdate.CheckVersion: report.Version,
}

// BuildFailed reports a download or a verification of the newer app that
// failed. A tool that gave no answer, Gatekeeper turned off and a macOS too
// old say nothing against the build.
func BuildFailed(err error) {
	var v *appupdate.VerifyError
	switch {
	case errors.Is(err, appupdate.ErrCancelled), errors.Is(err, appupdate.ErrBusy):
	case errors.As(err, &v):
		if code, known := checks[v.Check]; known && !v.Unanswered {
			capture.Fail(report.UpdateVerify, code)
		}
	// Not the disk either: a copy by another tool that found it full need
	// not say so.
	case appupdate.Reason(err) == appupdate.ReasonNetwork, appupdate.Reason(err) == appupdate.ReasonDisk, theirs(err):
	case appupdate.Reason(err) == appupdate.ReasonChecksum:
		capture.Fail(report.UpdateVerify, report.Checksum)
	default:
		capture.Fail(report.UpdateDownload, report.OtherCode)
	}
}

// InstallFailed reports the install the update helper could not do. The helper
// is a process of its own, so it starts and ends capture here, and only when
// there is something to say.
func InstallFailed(version string, err error) {
	var f *appupdate.InstallFailure
	if !errors.As(err, &f) || !f.Counted || theirs(err) {
		return
	}
	kind, code := report.UpdateInstall, report.OtherCode
	switch {
	case f.Reason == appupdate.ReasonSelfCheck:
		code = report.SelfCheck
	case errors.Is(err, appupdate.ErrExchange):
		kind, code = report.UpdateReplace, report.Disk
	case f.Reason != appupdate.ReasonInstall:
		known := false
		if code, known = checks[f.Reason]; !known {
			return
		}
		kind = report.UpdateVerify
	}
	// The helper has the environment of the app that spawned it.
	Start(version, func() {})
	defer Stop()
	capture.Fail(kind, code)
}
