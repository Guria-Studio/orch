package daemon

import (
	"context"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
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

// A folder the daemon admits counts from the moment it is known: at start,
// and at folders.sync.
func TestAdmittedFoldersCanTurnReportsOff(t *testing.T) {
	for name, restart := range map[string]bool{"synced": false, "loaded": true} {
		t.Run(name, func(t *testing.T) {
			home := reportingDaemon(t)
			off := filepath.Join(t.TempDir(), "p")
			config := filepath.Join(off, ".orchestrator", "config.yaml")
			if err := os.MkdirAll(filepath.Dir(config), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := os.WriteFile(config, []byte("telemetry:\n  enabled: false\n"), 0o600); err != nil {
				t.Fatal(err)
			}
			workspaceHome := t.TempDir()
			d, err := New(Options{Home: workspaceHome})
			if err != nil {
				t.Fatal(err)
			}
			t.Cleanup(func() { _ = d.Close() })
			if restart {
				if _, _, err := d.folders.sync("mac", []string{off}); err != nil {
					t.Fatal(err)
				}
				if d, err = New(Options{Home: workspaceHome}); err != nil {
					t.Fatal(err)
				}
				t.Cleanup(func() { _ = d.Close() })
			} else {
				params, err := json.Marshal(foldersSyncParams{Client: "mac", Folders: []string{off}})
				if err != nil {
					t.Fatal(err)
				}
				if _, err := (&conn{d: d}).foldersSync(context.Background(), params); err != nil {
					t.Fatal(err)
				}
			}
			capture.Fail(report.StartFailed, report.Database)
			if got := capturetest.Queued(t, home); len(got) != 0 {
				t.Errorf("queued %q", got)
			}
		})
	}
}
