package daemon

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// Ask is what the computers connected to this user's daemon said, for another
// process of the server. build is the caller's install key: a daemon of
// another build refuses the question, and no daemon is an error.
func Ask(ctx context.Context, home, build string) (wire.Connected, error) {
	return ask(ctx, SocketPath(home), TokenPath(home), build)
}

func ask(ctx context.Context, socket, tokenFile, build string) (wire.Connected, error) {
	var got wire.Connected
	// No token, no daemon of this home: a long home's socket is elsewhere,
	// and is not dialed for nothing.
	if _, err := os.Stat(tokenFile); err != nil {
		return got, fmt.Errorf("daemon: ask: %w", err)
	}
	nc, err := Dial(ctx, socket, tokenFile)
	if err != nil {
		return got, err
	}
	defer func() { _ = nc.Close() }() // the answer is in; nothing to say
	if deadline, ok := ctx.Deadline(); ok {
		if err := nc.SetDeadline(deadline); err != nil {
			return got, fmt.Errorf("daemon: ask: %w", err)
		}
	}
	if _, err := wire.ReadServerHello(nc); err != nil {
		return got, fmt.Errorf("daemon: ask: %w", err)
	}
	hello := wire.ClientHello{Proto: wire.ProtoV1, Build: build, Client: fmt.Sprintf("process-%d", os.Getpid())}
	if err := wire.WriteHello(nc, hello); err != nil {
		return got, fmt.Errorf("daemon: ask: %w", err)
	}
	if err := nc.SetDeadline(time.Time{}); err != nil {
		return got, fmt.Errorf("daemon: ask: %w", err)
	}
	w := wire.NewConn(nc, wire.Client)
	defer func() { _ = w.Close() }()
	err = w.Call(ctx, wire.MethodTelemetryAnswer, nil, &got)
	return got, err
}
