package wire

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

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
func boomInWire() { panic("hunter2") }

func TestAHandlersPanicIsReported(t *testing.T) {
	home := reportingDaemon(t)
	_, err := runHandler(context.Background(), func(context.Context, json.RawMessage) (any, error) {
		boomInWire()
		return nil, nil
	}, nil)
	if err == nil {
		t.Fatal("no error")
	}
	if got, want := capturetest.Queued(t, home), []string{"server panic other workspace/wire.boomInWire"}; !slices.Equal(got, want) {
		t.Errorf("%q", got)
	}
}
