package remote

// The person's judge of a server's folder, by the server's part (judge.*).
// judge.key carries a secret: no error made here holds what was sent.

import (
	"context"
	"errors"
	"time"

	"github.com/Guria-Studio/orch/internal/judge"
	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

const (
	judgeDeadline = 20 * time.Second
	// judgeTestDeadline leaves room for the 20 s the server's test may take.
	judgeTestDeadline = 30 * time.Second
)

type judgeParams struct {
	Root        string             `json:"root"`
	Destination string             `json:"destination,omitempty"`
	Model       string             `json:"model,omitempty"`
	Key         string             `json:"key,omitempty"`
	Address     string             `json:"address,omitempty"`
	On          bool               `json:"on,omitempty"`
	Shown       *judge.WindowShown `json:"shown,omitempty"`
}

func (p judgeParams) String() string   { return "judge params" }
func (p judgeParams) GoString() string { return p.String() }

// judge sends one request. late is the code of a request with no answer in
// time: judge.unconfirmed for a write, which may have been done.
func (c *Client) judge(ctx context.Context, deadline time.Duration, late, method string, p judgeParams, result any) error {
	ctx, cancel := context.WithTimeout(ctx, deadline)
	defer cancel()
	err := c.conn.Call(ctx, method, p, result)
	var rerr *wire.Error
	switch {
	case err == nil:
		return nil
	case errors.As(err, &rerr) && rerr.Code == wire.CodeMethodNotFound:
		return workspace.NewCoded("judge.server_unsupported", "the orch of this server is too old to set up the judge from here: update it; nothing was written")
	case errors.As(err, &rerr):
		// The server's own words, as this Mac says them.
		return errors.New(rerr.Message)
	case errors.Is(err, context.DeadlineExceeded):
		return workspace.NewCoded(late, "the server did not answer in time")
	}
	return err
}

func (c *Client) judgeState(ctx context.Context, late, method string, p judgeParams) (judge.WindowState, error) {
	var got judge.WindowState
	err := c.judge(ctx, judgeDeadline, late, method, p, &got)
	return got, err
}

func (c *Client) judgeWrite(ctx context.Context, method string, p judgeParams) (judge.WindowState, error) {
	return c.judgeState(ctx, "judge.unconfirmed", method, p)
}

// JudgeRead is local.JudgeRead by the server's part.
func (c *Client) JudgeRead(ctx context.Context, root string) (judge.WindowState, error) {
	return c.judgeState(ctx, "judge.no_answer", wire.MethodJudgeRead, judgeParams{Root: root})
}

// JudgeChoose is local.JudgeChoose by the server's part.
func (c *Client) JudgeChoose(ctx context.Context, root, destination, model string) (judge.WindowState, error) {
	return c.judgeWrite(ctx, wire.MethodJudgeChoose, judgeParams{Root: root, Destination: destination, Model: model})
}

// JudgeSetKey is local.JudgeSetKey by the server's part.
func (c *Client) JudgeSetKey(ctx context.Context, root, destination, key, address string) (judge.WindowState, error) {
	return c.judgeWrite(ctx, wire.MethodJudgeKey, judgeParams{Root: root, Destination: destination, Key: key, Address: address})
}

// JudgeRemoveKey is local.JudgeRemoveKey by the server's part.
func (c *Client) JudgeRemoveKey(ctx context.Context, root, destination string) (judge.WindowState, error) {
	return c.judgeWrite(ctx, wire.MethodJudgeKeyRemove, judgeParams{Root: root, Destination: destination})
}

// JudgeSetAddress is local.JudgeSetAddress by the server's part.
func (c *Client) JudgeSetAddress(ctx context.Context, root, destination, address string) (judge.WindowState, error) {
	return c.judgeWrite(ctx, wire.MethodJudgeAddress, judgeParams{Root: root, Destination: destination, Address: address})
}

// JudgeSetOn is local.JudgeSetOn by the server's part.
func (c *Client) JudgeSetOn(ctx context.Context, root string, on bool) (judge.WindowState, error) {
	return c.judgeWrite(ctx, wire.MethodJudgeOn, judgeParams{Root: root, On: on})
}

// JudgeApprove is local.JudgeApprove by the server's part.
func (c *Client) JudgeApprove(ctx context.Context, root string, shown judge.WindowShown) (judge.WindowApproval, error) {
	var got judge.WindowApproval
	err := c.judge(ctx, judgeDeadline, "judge.unconfirmed", wire.MethodJudgeApprove, judgeParams{Root: root, Shown: &shown}, &got)
	return got, err
}

// JudgeRevoke is local.JudgeRevoke by the server's part.
func (c *Client) JudgeRevoke(ctx context.Context, root string) (judge.WindowState, error) {
	return c.judgeWrite(ctx, wire.MethodJudgeRevoke, judgeParams{Root: root})
}

// JudgeTest is local.JudgeTest by the server's part: the server asks.
func (c *Client) JudgeTest(ctx context.Context, root, destination, model, address string) (judge.TestResult, error) {
	var got judge.TestResult
	err := c.judge(ctx, judgeTestDeadline, "judge.no_answer", wire.MethodJudgeTest, judgeParams{Root: root, Destination: destination, Model: model, Address: address}, &got)
	return got, err
}
