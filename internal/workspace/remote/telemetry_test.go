package remote

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"strings"
	"testing"

	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// The choice goes to a server once, and again only when it changes; a new
// connection starts over.
func TestShareChoiceSendsChangesOnly(t *testing.T) {
	near, far := net.Pipe()
	daemon := wire.NewConn(far, wire.Daemon)
	got := make(chan wire.Consent, 8)
	daemon.Handle(wire.MethodTelemetryConsent, consentRecorder(got))
	conn := wire.NewConn(near, wire.Client)
	c := New(conn, server)
	t.Cleanup(func() { _ = c.Close(); _ = daemon.Close() })

	now := wire.Consent{Answer: "yes", NoticeVersion: 1}
	share := func() {
		if err := c.ShareChoice(ctxT(t), func() wire.Consent { return now }); err != nil {
			t.Fatal(err)
		}
	}
	share()
	share()
	now.Answer = "no"
	share()
	for _, want := range []string{"yes", "no"} {
		if got := wait(t, got, want); got.Answer != want {
			t.Fatalf("answer = %q, want %q", got.Answer, want)
		}
	}
	if len(got) != 0 {
		t.Errorf("sent %d more", len(got))
	}
}

// An answer that was lost may have been taken: what was told before it is no
// longer known, so the same words are said again.
func TestShareChoiceAfterALostAnswer(t *testing.T) {
	near, far := net.Pipe()
	daemon := wire.NewConn(far, wire.Daemon)
	got := make(chan wire.Consent, 8)
	record := consentRecorder(got)
	daemon.Handle(wire.MethodTelemetryConsent, func(ctx context.Context, params json.RawMessage) (any, error) {
		out, err := record(ctx, params)
		if strings.Contains(string(params), "yes") {
			return nil, errors.New("the answer was lost")
		}
		return out, err
	})
	c := New(wire.NewConn(near, wire.Client), server)
	t.Cleanup(func() { _ = c.Close(); _ = daemon.Close() })

	for _, answer := range []string{"no", "yes", "no"} {
		_ = c.ShareChoice(ctxT(t), func() wire.Consent { return wire.Consent{Answer: answer} })
	}
	for _, want := range []string{"no", "yes", "no"} {
		if got := wait(t, got, want); got.Answer != want {
			t.Fatalf("answer = %q, want %q", got.Answer, want)
		}
	}
}

// The server has this computer's answer by the time a connection is handed
// out, before anything else is asked of it.
func TestDialTellsTheChoice(t *testing.T) {
	b := newBox(t, testKey)
	opts := upgradeOpts(b, newStateRecorder())
	opts.Consent = func() wire.Consent { return wire.Consent{Answer: "yes", NoticeVersion: 1} }
	cl, err := Dial(ctxT(t), opts)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = cl.Close() })
	if !b.gen.d.TelemetryConditions().ConnectedOn {
		t.Error("the daemon has not heard")
	}
}

// A daemon of another build whose upgrade is declined, or not yet answered,
// still hears a no. A yes is not sent to it.
func TestDialTellsANoToAnotherBuild(t *testing.T) {
	for _, answer := range []string{"no", "yes"} {
		t.Run(answer, func(t *testing.T) {
			b := newBox(t, oldBuild)
			twoTerminals(t, b.previousApp(t))
			opts := upgradeOpts(b, newStateRecorder())
			opts.Consent = func() wire.Consent { return wire.Consent{Answer: answer, NoticeVersion: 1} }
			_ = askFor(t, opts)
			got := b.gen.d.TelemetryConditions()
			if got.ConnectedOff != (answer == "no") || got.ConnectedOn {
				t.Errorf("off %v, on %v", got.ConnectedOff, got.ConnectedOn)
			}
		})
	}
}

// A daemon from before the message is left alone.
func TestShareChoiceWithAnOldDaemon(t *testing.T) {
	near, far := net.Pipe()
	daemon := wire.NewConn(far, wire.Daemon)
	c := New(wire.NewConn(near, wire.Client), server)
	t.Cleanup(func() { _ = c.Close(); _ = daemon.Close() })
	for range 2 {
		if err := c.ShareChoice(ctxT(t), func() wire.Consent { return wire.Consent{Answer: "no"} }); err != nil {
			t.Fatalf("an old daemon: %v", err)
		}
	}
	if err := c.Err(); err != nil {
		t.Errorf("the connection ended: %v", err)
	}
}

func consentRecorder(got chan<- wire.Consent) wire.Handler {
	return func(_ context.Context, params json.RawMessage) (any, error) {
		var p wire.Consent
		if err := json.Unmarshal(params, &p); err != nil {
			return nil, err
		}
		got <- p
		return nil, nil
	}
}
