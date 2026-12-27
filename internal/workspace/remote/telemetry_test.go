package remote

import (
	"context"
	"encoding/json"
	"net"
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
