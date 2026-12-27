package main

import (
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/appupdate"
	"github.com/Guria-Studio/orch/internal/update"
)

// The rules are tested in internal/appupdate; here, that what is recorded is
// still there after a restart and is what Decide reads.
func TestPolicyKeptAcrossRestarts(t *testing.T) {
	dir := t.TempDir()
	store := func() *appupdate.Store {
		return (&updateChecker{configDir: func() (string, error) { return dir, nil }}).store()
	}
	now := time.Date(2026, 12, 26, 9, 0, 0, 0, time.UTC)
	m := update.Manifest{Version: "v0.31.0", Archive: &update.Archive{SHA256: "aa"}}
	recordAttempt(store(), "aa", appupdate.ErrCancelled, now)
	p := &policy{Current: "v0.30.0", Now: func() time.Time { return now }}
	want := decision{Action: appupdate.ActionNone, Reason: "cancelled"}
	if got := p.Decide(m, store().Read()); got != want {
		t.Errorf("Decide = %+v, want %+v", got, want)
	}
}
