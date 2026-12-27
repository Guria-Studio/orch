package daemon

import (
	"context"
	"net/http"
	"slices"
	"testing"

	"github.com/Guria-Studio/orch/internal/telemetry"
	"github.com/Guria-Studio/orch/internal/telemetry/capture"
	"github.com/Guria-Studio/orch/internal/telemetry/capture/capturetest"
	"github.com/Guria-Studio/orch/internal/telemetry/report"
)

func reportingDaemon(t *testing.T) string {
	t.Helper()
	home := capturetest.Permit(t)
	capture.Start(capture.Options{Version: "v1.2.3", Component: report.Server, Root: t.TempDir()})
	// Waits for the sends a recovered panic starts, which End(false) does not.
	t.Cleanup(func() { capture.End(true) })
	return home
}

//go:noinline
func boomOpening() { panic("hunter2") }

//go:noinline
func boomInJudge() { panic("hunter2") }

func TestRecoveredPanicsAreReported(t *testing.T) {
	home := reportingDaemon(t)
	p := &portfolio{logf: func(string, ...any) {}, open: func(context.Context, []string, func(string, ...any)) (http.Handler, func(), error) {
		boomOpening()
		return nil, nil, nil
	}}
	if _, _, err := p.openSafely(context.Background(), nil); err == nil {
		t.Fatal("no error")
	}
	_, _ = guardJudge(context.Background(), judgeParams{}, func(context.Context, judgeParams) (any, error) {
		boomInJudge()
		return nil, nil
	})
	got := capturetest.Queued(t, home)
	want := []string{"server panic other workspace/daemon.boomInJudge", "server panic other workspace/daemon.boomOpening"}
	if !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
}

// The daemon takes the permission as a function: a server's comes from the
// person's Mac, after it has started.
func TestDaemonAsksTheFunctionItIsGiven(t *testing.T) {
	home := reportingDaemon(t)
	asked := false
	d, err := New(Options{Home: t.TempDir(), Telemetry: func() telemetry.Conditions {
		asked = true
		return telemetry.Conditions{} // may not: a development build
	}})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	capture.Fail(report.StartFailed, report.Database)
	if got := capturetest.Queued(t, home); !asked || len(got) != 0 {
		t.Errorf("asked %v, queued %q", asked, got)
	}
}
