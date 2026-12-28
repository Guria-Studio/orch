package daemon

import (
	"context"
	"encoding/json"

	"github.com/Guria-Studio/orch/internal/judge"
	"github.com/Guria-Studio/orch/internal/telemetry/capture"
	"github.com/Guria-Studio/orch/internal/workspace/local"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// judge.*: the app's window setting up the person's judge for a folder of this
// server (local/judge.go). The folder is admitted as for every file write; the
// files written outside it are this user's own, in ~/.orch. judge.key's params
// hold a secret: nothing here prints a request, quotes the decoder or passes a
// panic on.

type judgeParams struct {
	Root        string            `json:"root"`
	Destination string            `json:"destination"`
	Model       string            `json:"model"`
	Key         string            `json:"key"`
	Address     string            `json:"address"`
	On          bool              `json:"on"`
	Shown       judge.WindowShown `json:"shown"`
}

func (p judgeParams) String() string   { return "judge params" }
func (p judgeParams) GoString() string { return p.String() }

// guardJudge runs do, answering a panic with fixed words: its value may hold
// what was sent.
func guardJudge(ctx context.Context, p judgeParams, do func(context.Context, judgeParams) (any, error)) (result any, err error) {
	defer func() {
		if r := recover(); r != nil {
			capture.Panic(r) // its kind and where: nothing of its value leaves
			result, err = nil, &wire.Error{Code: wire.CodeInternal, Message: "the judge request failed"}
		}
	}()
	return do(ctx, p)
}

func (c *conn) judgeHandlers() map[string]wire.Handler {
	call := func(do func(context.Context, judgeParams) (any, error)) wire.Handler {
		return func(ctx context.Context, params json.RawMessage) (any, error) {
			var p judgeParams
			if json.Unmarshal(params, &p) != nil {
				return nil, &wire.Error{Code: wire.CodeInvalidParams, Message: "the judge request cannot be read"}
			}
			if _, known := judge.Info(p.Destination); p.Destination != "" && !known {
				return nil, &wire.Error{Code: wire.CodeInvalidParams, Message: "that is not a destination"}
			}
			if err := c.d.checkRegistered(p.Root); err != nil {
				return nil, err
			}
			dir, err := local.Admit(ctx, c.d.folders.roots, p.Root)
			if err != nil {
				return nil, err
			}
			_ = dir.Close() // opened to be admitted
			return guardJudge(ctx, p, do)
		}
	}
	return map[string]wire.Handler{
		wire.MethodJudgeRead: call(func(ctx context.Context, p judgeParams) (any, error) {
			return local.JudgeRead(ctx, p.Root)
		}),
		wire.MethodJudgeChoose: call(func(ctx context.Context, p judgeParams) (any, error) {
			return local.JudgeChoose(ctx, p.Root, p.Destination, p.Model)
		}),
		wire.MethodJudgeKey: call(func(ctx context.Context, p judgeParams) (any, error) {
			return local.JudgeSetKey(ctx, p.Root, p.Destination, p.Key, p.Address)
		}),
		wire.MethodJudgeKeyRemove: call(func(ctx context.Context, p judgeParams) (any, error) {
			return local.JudgeRemoveKey(ctx, p.Root, p.Destination)
		}),
		wire.MethodJudgeAddress: call(func(ctx context.Context, p judgeParams) (any, error) {
			return local.JudgeSetAddress(ctx, p.Root, p.Destination, p.Address)
		}),
		wire.MethodJudgeOn: call(func(ctx context.Context, p judgeParams) (any, error) {
			return local.JudgeSetOn(ctx, p.Root, p.On)
		}),
		wire.MethodJudgeApprove: call(func(ctx context.Context, p judgeParams) (any, error) {
			return local.JudgeApprove(ctx, p.Root, p.Shown)
		}),
		wire.MethodJudgeRevoke: call(func(ctx context.Context, p judgeParams) (any, error) {
			return local.JudgeRevoke(ctx, p.Root)
		}),
		wire.MethodJudgeTest: call(func(ctx context.Context, p judgeParams) (any, error) {
			return local.JudgeTest(ctx, p.Root, p.Destination, p.Model, p.Address)
		}),
	}
}
