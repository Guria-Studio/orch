package remote

import (
	"context"
	"encoding/json"
	"log"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/judge"
	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

const judgeMarker = "sk-marker-4f9a1c77"

// judgeCalls are every request, the writes first marked.
func judgeCalls(c *Client) map[string]func(context.Context) error {
	state := func(_ judge.WindowState, err error) error { return err }
	return map[string]func(context.Context) error{
		"read":   func(ctx context.Context) error { return state(c.JudgeRead(ctx, "/srv/app")) },
		"choose": func(ctx context.Context) error { return state(c.JudgeChoose(ctx, "/srv/app", "own", "m")) },
		"key":    func(ctx context.Context) error { return state(c.JudgeSetKey(ctx, "/srv/app", "own", judgeMarker, "http://127.0.0.1:1")) },
		"remove": func(ctx context.Context) error { return state(c.JudgeRemoveKey(ctx, "/srv/app", "own")) },
		"address": func(ctx context.Context) error {
			return state(c.JudgeSetAddress(ctx, "/srv/app", "own", "http://127.0.0.1:1"))
		},
		"on":     func(ctx context.Context) error { return state(c.JudgeSetOn(ctx, "/srv/app", true)) },
		"revoke": func(ctx context.Context) error { return state(c.JudgeRevoke(ctx, "/srv/app")) },
		"approve": func(ctx context.Context) error {
			_, err := c.JudgeApprove(ctx, "/srv/app", judge.WindowShown{})
			return err
		},
		"test": func(ctx context.Context) error {
			_, err := c.JudgeTest(ctx, "/srv/app", "own", "m", "http://127.0.0.1:1")
			return err
		},
	}
}

func TestJudgeKeyOverTheWire(t *testing.T) {
	c, daemon := wireClient(t)
	var sent map[string]any
	daemon.Handle(wire.MethodJudgeKey, func(_ context.Context, p json.RawMessage) (any, error) {
		if err := json.Unmarshal(p, &sent); err != nil {
			return nil, err
		}
		return judge.WindowState{Keys: map[string]bool{"own": true}}, nil
	})
	daemon.Handle(wire.MethodJudgeAddress, func(context.Context, json.RawMessage) (any, error) {
		return nil, &wire.Error{Code: wire.CodeInternal, Message: "the address of \"own\" is wrong"}
	})
	st, err := c.JudgeSetKey(ctxT(t), "/srv/app", "own", judgeMarker, "http://127.0.0.1:1")
	if err != nil || !st.Keys["own"] || sent["key"] != judgeMarker || sent["root"] != "/srv/app" || sent["address"] != "http://127.0.0.1:1" {
		t.Fatalf("%+v %v %v", st, err, sent)
	}
	// The server's own words, as the Mac says them.
	_, err = c.JudgeSetAddress(ctxT(t), "/srv/app", "own", "x")
	if err == nil || err.Error() != "the address of \"own\" is wrong" {
		t.Errorf("err = %v", err)
	}
}

func TestJudgeOfAnOlderServer(t *testing.T) {
	c, _ := wireClient(t)
	for name, call := range judgeCalls(c) {
		if code, params := workspace.CodeOf(call(ctxT(t))); code != "judge.server_unsupported" || len(params) != 0 {
			t.Errorf("%s: %s", name, code)
		}
	}
}

// No answer in time, or a connection that drops halfway: a write is not known
// to be done, and nothing says the key.
func TestJudgeWithNoAnswer(t *testing.T) {
	logs := &strings.Builder{}
	oldSlog, oldLog := slog.Default(), log.Writer()
	slog.SetDefault(slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	log.SetOutput(logs)
	t.Cleanup(func() { slog.SetDefault(oldSlog); log.SetOutput(oldLog) })

	c, daemon := wireClient(t)
	stop := make(chan struct{})
	t.Cleanup(func() { close(stop) })
	hang := func(ctx context.Context, _ json.RawMessage) (any, error) {
		select {
		case <-ctx.Done():
		case <-stop:
		}
		return nil, ctx.Err()
	}
	for _, m := range []string{wire.MethodJudgeRead, wire.MethodJudgeKey, wire.MethodJudgeTest} {
		daemon.Handle(m, hang)
	}
	calls := judgeCalls(c)
	for name, want := range map[string]string{"key": "judge.unconfirmed", "read": "judge.no_answer", "test": "judge.no_answer"} {
		ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
		err := calls[name](ctx)
		cancel()
		if code, _ := workspace.CodeOf(err); code != want || strings.Contains(err.Error(), judgeMarker) {
			t.Errorf("%s = %s %v, want %s", name, code, err, want)
		}
	}

	dropped := make(chan error, 1)
	go func() { dropped <- calls["key"](ctxT(t)) }()
	time.Sleep(100 * time.Millisecond)
	_ = daemon.Close()
	err := <-dropped
	if code, _ := workspace.CodeOf(err); err == nil || code != "remote.offline" && code != "judge.unconfirmed" ||
		strings.Contains(err.Error(), judgeMarker) {
		t.Errorf("dropped = %v", err)
	}
	if strings.Contains(logs.String(), judgeMarker) {
		t.Errorf("the key is in a log:\n%s", logs.String())
	}
}
