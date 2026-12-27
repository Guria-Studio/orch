package remote

import (
	"context"
	"errors"
	"time"

	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// choiceDeadline bounds telemetry.consent.
const choiceDeadline = 10 * time.Second

// ShareChoice tells the daemon what the person on this computer chose about
// anonymous error reports, when it differs from what this connection last
// told it. read runs under the lock that orders the sends, so the last word
// sent is the latest one. A daemon without the message is left alone.
func (c *Client) ShareChoice(ctx context.Context, read func() wire.Consent) error {
	c.choiceMu.Lock()
	defer c.choiceMu.Unlock()
	now := read()
	if c.choiceTold == now {
		return nil
	}
	err := c.callWithin(ctx, choiceDeadline, wire.MethodTelemetryConsent, now, nil)
	var refused *wire.Error
	if err != nil && (!errors.As(err, &refused) || refused.Code != wire.CodeMethodNotFound) {
		// The daemon may have taken it: what it holds is not known any more.
		c.choiceTold = wire.Consent{}
		return err
	}
	c.choiceTold = now
	return nil
}

// tellChoice tells cl's daemon the choice before anything else is asked of it.
// A failure does not stop the connect: ShareChoice is called again later.
func (c *connector) tellChoice(ctx context.Context, cl *Client) {
	if c.opts.Consent != nil {
		_ = cl.ShareChoice(ctx, c.opts.Consent)
	}
}
