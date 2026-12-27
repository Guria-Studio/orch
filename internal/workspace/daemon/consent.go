package daemon

// Telemetry on a server: each computer that connects says what its person
// chose (wire.MethodTelemetryConsent). The daemon holds that in memory, never
// in a file, and the server's own files still apply.
//
// A yes lasts while the connection that said it is alive: not closed, and not
// quiet for wire.DeadAfter, which a computer that pings never is (a sleeping
// one is). A no lasts until the same computer says yes, or the daemon exits.

import (
	"context"
	"encoding/json"
	"sync"

	"github.com/Guria-Studio/orch/internal/telemetry"
	"github.com/Guria-Studio/orch/internal/telemetry/capture"
	"github.com/Guria-Studio/orch/internal/telemetry/choice"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

type consents struct {
	mu  sync.Mutex
	yes map[string]*wire.Conn // by computer, the connection its yes came on
	no  map[string]bool

	// act orders what follows a change, one change at a time.
	act   sync.Mutex
	may   bool             // as of the last change
	why   telemetry.Reason // ditto
	told  bool             // TelemetryChanged has been called
	timer bool             // a look for quiet connections is armed
}

// TelemetryConditions is what decides now whether this server's orch may send
// an error report: its own files and build (Options.Telemetry) and what the
// connected computers said.
func (d *Daemon) TelemetryConditions() telemetry.Conditions {
	var c telemetry.Conditions
	if d.opts.Telemetry != nil {
		c = d.opts.Telemetry()
	}
	got := d.connected()
	c.ConnectedOn, c.ConnectedOff = got.On, got.Off
	return c
}

func (d *Daemon) connected() wire.Connected {
	d.consent.mu.Lock()
	defer d.consent.mu.Unlock()
	got := wire.Connected{Off: len(d.consent.no) > 0}
	for _, w := range d.consent.yes {
		select {
		case <-w.Done():
			continue
		default:
		}
		if d.silent(w) < wire.DeadAfter {
			got.On = true
		}
	}
	return got
}

func (d *Daemon) isClosed() bool {
	d.mu.Lock()
	defer d.mu.Unlock()
	return d.closed
}

// telemetryChanged acts on what may have changed: it tells TelemetryChanged of
// a new answer (and of the first), then drops what waits when a no came or
// the permission ended. With no answer yet, what waits is kept.
func (d *Daemon) telemetryChanged(saidNo bool) {
	d.consent.act.Lock()
	defer d.consent.act.Unlock()
	c := d.TelemetryConditions()
	may, why := telemetry.MaySend(c)
	ended := d.consent.may && !may
	if !d.consent.told || may != d.consent.may || why != d.consent.why {
		d.consent.told, d.consent.may, d.consent.why = true, may, why
		if d.opts.TelemetryChanged != nil {
			d.opts.TelemetryChanged(c)
		}
	}
	// A daemon has no command's end to send at: at each look, and each answer,
	// what waits goes while it may (capture limits how often).
	if may {
		capture.Send()
	}
	if saidNo || ended {
		if err := choice.DropWaiting(); err != nil {
			d.logf("telemetry: what was waiting could not be deleted: %v", err)
		}
	}
}

// watchQuiet looks again after wire.DeadAfter, for as long as a yes is held:
// nothing else says when a connection went quiet.
func (d *Daemon) watchQuiet() {
	d.consent.mu.Lock()
	arm := !d.consent.timer && len(d.consent.yes) > 0
	d.consent.timer = d.consent.timer || arm
	d.consent.mu.Unlock()
	if !arm {
		return
	}
	d.clock.AfterFunc(wire.DeadAfter, func() {
		d.consent.mu.Lock()
		d.consent.timer = false
		d.consent.mu.Unlock()
		if d.isClosed() {
			return
		}
		d.telemetryChanged(false)
		d.watchQuiet()
	})
}

// startTelemetry is the daemon's first look, once it is the one that serves.
func (d *Daemon) startTelemetry() {
	if d.opts.Telemetry != nil {
		d.telemetryChanged(false)
	}
}

func (c *conn) telemetryConsent(_ context.Context, params json.RawMessage) (any, error) {
	var p wire.Consent
	if err := decode(params, &p); err != nil {
		return nil, err
	}
	answer := telemetry.Answer(p.Answer)
	switch answer {
	case telemetry.AnswerYes, telemetry.AnswerNo, telemetry.AnswerUnknown:
	default:
		return nil, &wire.Error{Code: wire.CodeInvalidParams, Message: "telemetry.consent: answer must be yes, no or unknown"}
	}
	if c.client == "" {
		return nil, &wire.Error{Code: wire.CodeInvalidParams, Message: "telemetry.consent: the HELLO named no client"}
	}
	if answer == telemetry.AnswerYes && p.NoticeVersion < telemetry.NoticeVersion {
		answer = telemetry.AnswerUnknown
	}
	d := c.d
	d.consent.mu.Lock()
	switch answer {
	case telemetry.AnswerYes:
		delete(d.consent.no, c.client)
		d.consent.yes[c.client] = c.w
	case telemetry.AnswerNo:
		delete(d.consent.yes, c.client)
		d.consent.no[c.client] = true
	default:
		delete(d.consent.yes, c.client)
	}
	d.consent.mu.Unlock()
	d.telemetryChanged(answer == telemetry.AnswerNo)
	d.watchQuiet()
	return nil, nil
}

// leave forgets the yes said on w, which ended, unless a newer connection of
// the same computer has said its own.
func (d *Daemon) leave(client string, w *wire.Conn) {
	d.consent.mu.Lock()
	held := d.consent.yes[client] == w
	if held {
		delete(d.consent.yes, client)
	}
	d.consent.mu.Unlock()
	if held {
		d.telemetryChanged(false)
	}
}

func (c *conn) telemetryAnswer(_ context.Context, _ json.RawMessage) (any, error) {
	return c.d.connected(), nil
}
