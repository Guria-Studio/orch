package remote

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"

	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// F31.2.T4: a run with options over the wire.
func TestRunStartWithRoundTrip(t *testing.T) {
	c, daemon := wireClient(t)
	var sent json.RawMessage
	daemon.Handle(wire.MethodRunStartWith, func(_ context.Context, p json.RawMessage) (any, error) {
		sent = p
		return workspace.RunState{Running: true, PID: 7}, nil
	})
	ctx := workspace.WithTrustedRun(ctxT(t), "3b1f")
	st, err := c.Orch().RunStartWith(ctx, "/srv/app", workspace.RunOptions{Small: true, StopAfterS: 60})
	if err != nil || st.PID != 7 {
		t.Fatalf("RunStartWith = %+v, %v", st, err)
	}
	var got map[string]any
	if err := json.Unmarshal(sent, &got); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"root": "/srv/app", "trusted": "3b1f", "small": true, "stop_after_s": float64(60)}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("sent %v", got)
	}
}

// A server from before the options would ignore them in run.start and start a
// full run: it is never asked to.
func TestRunStartWithOnAnOlderServerStartsNothing(t *testing.T) {
	c, daemon := wireClient(t)
	started := 0
	daemon.Handle(wire.MethodRunStart, func(context.Context, json.RawMessage) (any, error) {
		started++
		return workspace.RunState{Running: true}, nil
	})
	_, err := c.Orch().RunStartWith(ctxT(t), "/srv/app", workspace.RunOptions{Small: true})
	if code, _ := workspace.CodeOf(err); code != "run.options_unsupported" {
		t.Errorf("err = %v, want run.options_unsupported", err)
	}
	if started != 0 {
		t.Error("a full run was started")
	}
	// With no option it is an ordinary start, which any server takes.
	if _, err := c.Orch().RunStartWith(ctxT(t), "/srv/app", workspace.RunOptions{}); err != nil || started != 1 {
		t.Errorf("started %d, %v", started, err)
	}
}
