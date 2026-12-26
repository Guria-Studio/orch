package project

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/state"
)

// A limited run's status says its limits (F31.2); a plain run's, and an older
// orch's, says none.
func TestTheRunsStatusGivesItsLimits(t *testing.T) {
	ctx := context.Background()
	dir := t.TempDir()
	db, _, err := state.Open(ctx, filepath.Join(dir, "orch.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	b := state.NewSQLite(db, "p", dir)
	read := func() RunWire {
		t.Helper()
		info, err := ReadRun(ctx, b, dir)
		if err != nil || info == nil {
			t.Fatalf("ReadRun = %v, %v", info, err)
		}
		return info.OnTheWire()
	}

	if err := b.StartRun(ctx, "r1", "auto"); err != nil {
		t.Fatal(err)
	}
	if w := read(); w.OnlySmall || w.StopAfterS != 0 {
		t.Errorf("a plain run = %+v", w)
	}
	if err := b.AppendEvent(ctx, "r1", state.Event{RunID: "r1", EventType: "run_started", TS: state.FormatTS(time.Now()),
		Extra: map[string]any{"only_small": true, "stop_after_s": 3600}}); err != nil {
		t.Fatal(err)
	}
	if w := read(); !w.OnlySmall || w.StopAfterS != 3600 {
		t.Errorf("a limited run = %+v", w)
	}
}
