package appupdate

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"syscall"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/update"
)

var checked = time.Date(2026, 12, 26, 9, 0, 0, 0, time.UTC)

func release(version, sha string) update.Manifest {
	return update.Manifest{Version: version, Archive: &update.Archive{SHA256: sha, Size: 1}}
}

func decide(set func(*Policy), m update.Manifest, st State, at time.Time) Decision {
	p := &Policy{Current: "v0.30.0", Now: func() time.Time { return at }}
	if set != nil {
		set(p)
	}
	return p.Decide(m, st)
}

func TestPolicyRules(t *testing.T) {
	m := release("v0.31.0", "aa")
	builds := func(b Build) State { return State{CheckedAt: checked, Builds: map[string]Build{"aa": b}} }
	ready := State{Ready: &ReadyUpdate{Version: "v0.31.0", SHA256: "aa"}}
	asked := func(p *Policy) { p.Asked = true }
	download := Decision{Action: ActionDownload}
	none := func(r string) Decision { return Decision{Action: ActionNone, Reason: r} }
	off := func(r string) Decision { return Decision{Action: ActionNone, Reason: r, Discard: true} }
	ineligible := func(code string, more ...func(*Policy)) func(*Policy) {
		return func(p *Policy) {
			p.Ineligible = code
			for _, f := range more {
				f(p)
			}
		}
	}
	for name, c := range map[string]struct {
		set  func(*Policy)
		m    update.Manifest
		st   State
		want Decision
	}{
		"a newer app":            {m: m, want: download},
		"not newer":              {m: release("v0.30.0", "aa"), want: none("")},
		"only announced":         {m: update.Manifest{Version: "v0.31.0"}, want: none("")},
		"the variable":           {set: ineligible(OffEnv, asked), m: m, st: ready, want: off(OffEnv)},
		"update check off":       {set: ineligible(OffSetting, asked), m: m, want: off(OffSetting)},
		"a dev build":            {set: ineligible(OffDev), m: m, want: off(OffDev)},
		"cannot replace itself":  {set: ineligible(NotWritable, asked), m: m, want: none(NotWritable)},
		"automatic off":          {set: func(p *Policy) { p.AutoOff = true }, m: m, want: none("")},
		"automatic off, pressed": {set: func(p *Policy) { p.AutoOff, p.Asked = true, true }, m: m, want: download},
		"already ready":          {set: asked, m: m, st: ready, want: none("")},
		"a newer one than ready": {m: release("v0.32.0", "bb"), st: ready, want: download},
		"ready, built again":     {m: release("v0.31.0", "bb"), st: ready, want: download},
		"refused":                {set: asked, m: m, st: builds(Build{Refused: "team"}), want: none("team")},
		"refused, another sha":   {m: release("v0.31.0", "bb"), st: builds(Build{Refused: "team"}), want: download},
		"install failed twice":   {m: m, st: builds(Build{InstallFailures: 2}), want: none("install")},
		"twice, pressed":         {set: asked, m: m, st: builds(Build{InstallFailures: 2}), want: download},
		"install failed once":    {m: m, st: builds(Build{InstallFailures: 1}), want: download},
		"cancelled":              {m: m, st: builds(Build{Cancelled: true}), want: none("cancelled")},
		"cancelled, pressed":     {set: asked, m: m, st: builds(Build{Cancelled: true}), want: download},
		"three network failures": {m: m, st: builds(Build{NetworkFailures: 3}), want: none("network")},
		"three, pressed":         {set: asked, m: m, st: builds(Build{NetworkFailures: 3}), want: download},
		"no room":                {set: func(p *Policy) { p.NoRoom = true }, m: m, want: Decision{Action: ActionWait, Reason: "disk"}},
	} {
		if got := decide(c.set, c.m, c.st, checked); got != c.want {
			t.Errorf("%s: %+v, want %+v", name, got, c.want)
		}
	}
}

// A network failure waits for the next daily check; three are the end of the
// automatic tries.
func TestPolicyNetworkFailures(t *testing.T) {
	m := release("v0.31.0", "aa")
	st := State{CheckedAt: checked}
	at := checked.Add(time.Minute)
	for i := 1; i <= 3; i++ {
		Record(&st, "aa", failure(ReasonNetwork, errors.New("reset")), at)
		if i == 3 {
			break
		}
		next := st.CheckedAt.Add(24 * time.Hour)
		if got := decide(nil, m, st, next.Add(-time.Second)); got.Action != ActionWait {
			t.Errorf("after failure %d, before the next check: %+v", i, got)
		}
		if got := decide(nil, m, st, next); got.Action != ActionDownload {
			t.Errorf("after failure %d, at the next check: %+v", i, got)
		}
		st.CheckedAt, at = next, next.Add(time.Minute)
	}
	if got := decide(nil, m, st, at.Add(100*24*time.Hour)); got.Action != ActionNone || got.Reason != "network" {
		t.Errorf("after three: %+v", got)
	}
	// A clock set back does not put it off for ever.
	st = State{Builds: map[string]Build{"aa": {NetworkFailures: 1, RetryAfter: checked.Add(1000 * time.Hour)}}}
	if got := decide(nil, m, st, checked); got.Action != ActionDownload {
		t.Errorf("a clock set back: %+v", got)
	}
}

func TestPolicyRecords(t *testing.T) {
	for name, c := range map[string]struct {
		err  error
		want Build
	}{
		"checksum":        {failure(ReasonChecksum, errors.New("x")), Build{Refused: "checksum"}},
		"gatekeeper":      {&VerifyError{Check: CheckGatekeeper, Err: errors.New("x")}, Build{Refused: "gatekeeper"}},
		"the person":      {ErrCancelled, Build{Cancelled: true}},
		"the app closing": {context.Canceled, Build{}},
		"a full disk":     {failure(ReasonDisk, fmt.Errorf("x: %w", syscall.ENOSPC)), Build{}},
		// Anything else the disk refuses would have the archive downloaded
		// again every day: it waits for the next day, a few times.
		"a rename refused": {failure(ReasonDisk, fs.ErrPermission), Build{Unanswered: ReasonDisk, UnansweredTries: 1, RetryAfter: checked.Add(retryEvery)}},
		"another download": {ErrBusy, Build{}},
	} {
		var st State
		Record(&st, "aa", c.err, checked)
		if st.Builds["aa"] != c.want {
			t.Errorf("%s: %+v", name, st.Builds["aa"])
		}
	}
	st := State{Builds: map[string]Build{"aa": {NetworkFailures: 2, Cancelled: true}}}
	Record(&st, "aa", nil, checked)
	if len(st.Builds) != 0 {
		t.Errorf("after it worked: %+v", st.Builds)
	}
}

// A release whose archive this app does not understand is only announced: it
// is not an attempt, and nothing is recorded against it.
func TestPolicyUnknownArchiveIsNoAttempt(t *testing.T) {
	m, err := update.ParseManifest([]byte(`{"schema":1,"version":"v0.31.0",` +
		`"url":"https://github.com/Guria-Studio/orch/releases/tag/v0.31.0",` +
		`"archive":{"url":"https://github.com/Guria-Studio/orch/releases/download/v0.31.0/orch.tar.zst","size":1,"sha256":"aa"}}`))
	if err != nil || m.Archive != nil {
		t.Fatalf("parsed %+v, %v", m, err)
	}
	st := State{CheckedAt: checked}
	for _, asked := range []bool{false, true} {
		got := decide(func(p *Policy) { p.Asked = asked }, m, st, checked)
		if got != (Decision{Action: ActionNone}) || len(st.Builds) != 0 {
			t.Errorf("asked %v: %+v, builds %+v", asked, got, st.Builds)
		}
	}
}

// Too old a macOS is no ban: the build is left alone while the system is older
// than it needs, asked for or not, and downloaded once it is not.
func TestPolicyWaitsForTheSystem(t *testing.T) {
	var st State
	Record(&st, sha, &VerifyError{Check: CheckSystem, Needs: "14.0", Err: errors.New("x")}, checked)
	if b := st.Builds[sha]; b.NeedsSystem != "14.0" || b.Refused != "" || b.InstallFailures != 0 {
		t.Fatalf("build = %+v", b)
	}
	for _, asked := range []bool{false, true} {
		p := Policy{Current: "v0.30.0", Now: func() time.Time { return checked }, System: "13.6", Asked: asked}
		if got := p.Decide(release("v0.31.0", sha), st); got != (Decision{Action: ActionNone, Reason: CheckSystem, Needs: "14.0"}) {
			t.Errorf("asked %v: %+v", asked, got)
		}
		p.System = "14.0"
		if got := p.Decide(release("v0.31.0", sha), st); got.Action != ActionDownload {
			t.Errorf("after the upgrade: %+v", got)
		}
		p.System = "13.6"
		if got := p.Decide(release("v0.32.0", "bb"), st); got.Action != ActionDownload {
			t.Errorf("another release: %+v", got)
		}
	}
}
