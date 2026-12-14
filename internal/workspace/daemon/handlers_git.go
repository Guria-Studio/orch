package daemon

import (
	"context"
	"encoding/json"

	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// git.<Method> (F6.4): 1:1 with workspace.Git, params by name. Every call goes
// to the local host's Git, which runs git only through runGit and its
// allow-list, as the server's user (the server's git, PATH and identity), and
// admits root and every path through the daemon's folder registry
// (local.Admit): a path outside the folders the clients synced is refused
// there, not here. A failure the local side carries in its result (Status,
// Commit, TaskSource, TaskDiff) travels in the result; the rest answer the
// coded error. The connection's $/cancel ends ctx, which kills the git child.

type gitRootParams struct {
	Root string `json:"root"`
}

type gitPathsParams struct {
	Root  string   `json:"root"`
	Paths []string `json:"paths"`
}

type gitDiffParams struct {
	Root   string `json:"root"`
	Rel    string `json:"rel"`
	Staged bool   `json:"staged"`
	Lines  int    `json:"lines"`
}

type gitHunkParams struct {
	Root      string `json:"root"`
	Rel       string `json:"rel"`
	HunkIndex int    `json:"hunkIndex"`
	DiffHash  string `json:"diffHash"`
	Lines     int    `json:"lines"`
}

type gitDiscardParams struct {
	Root  string `json:"root"`
	Rel   string `json:"rel"`
	Token string `json:"token"`
}

type gitCommitParams struct {
	Root    string `json:"root"`
	Message string `json:"message"`
}

type gitTaskParams struct {
	Root   string `json:"root"`
	TaskID string `json:"taskId"`
}

type gitTaskFileParams struct {
	Root      string                  `json:"root"`
	TaskID    string                  `json:"taskId"`
	Entry     workspace.TaskDiffEntry `json:"entry"`
	MergeBase string                  `json:"mergeBase"`
	Head      string                  `json:"head"`
}

// gitCall decodes the params into P and runs f on the host's Git; a call that
// answers nothing but an error returns the empty object.
func gitCall[P any](c *conn, f func(ctx context.Context, g workspace.Git, p P) (any, error)) wire.Handler {
	return func(ctx context.Context, params json.RawMessage) (any, error) {
		var p P
		if err := decode(params, &p); err != nil {
			return nil, err
		}
		return f(ctx, c.d.host.Git(), p)
	}
}

// gitDone is the answer of a call whose result is only its error.
func gitDone(err error) (any, error) {
	if err != nil {
		return nil, err
	}
	return struct{}{}, nil
}

func (c *conn) gitHandlers() map[string]wire.Handler {
	return map[string]wire.Handler{
		wire.MethodGitStatus: gitCall(c, func(ctx context.Context, g workspace.Git, p gitRootParams) (any, error) {
			return g.Status(ctx, p.Root), nil
		}),
		wire.MethodGitDiff: gitCall(c, func(ctx context.Context, g workspace.Git, p gitDiffParams) (any, error) {
			return g.Diff(ctx, p.Root, p.Rel, p.Staged, p.Lines)
		}),
		wire.MethodGitStage: gitCall(c, func(ctx context.Context, g workspace.Git, p gitPathsParams) (any, error) {
			return gitDone(g.Stage(ctx, p.Root, p.Paths))
		}),
		wire.MethodGitUnstage: gitCall(c, func(ctx context.Context, g workspace.Git, p gitPathsParams) (any, error) {
			return gitDone(g.Unstage(ctx, p.Root, p.Paths))
		}),
		wire.MethodGitStageAll: gitCall(c, func(ctx context.Context, g workspace.Git, p gitRootParams) (any, error) {
			return gitDone(g.StageAll(ctx, p.Root))
		}),
		wire.MethodGitUnstageAll: gitCall(c, func(ctx context.Context, g workspace.Git, p gitRootParams) (any, error) {
			return gitDone(g.UnstageAll(ctx, p.Root))
		}),
		wire.MethodGitStageHunk: gitCall(c, func(ctx context.Context, g workspace.Git, p gitHunkParams) (any, error) {
			return gitDone(g.StageHunk(ctx, p.Root, p.Rel, p.HunkIndex, p.DiffHash, p.Lines))
		}),
		wire.MethodGitUnstageHunk: gitCall(c, func(ctx context.Context, g workspace.Git, p gitHunkParams) (any, error) {
			return gitDone(g.UnstageHunk(ctx, p.Root, p.Rel, p.HunkIndex, p.DiffHash, p.Lines))
		}),
		wire.MethodGitPrepareDiscard: gitCall(c, func(ctx context.Context, g workspace.Git, p gitDiffParams) (any, error) {
			return g.PrepareDiscard(ctx, p.Root, p.Rel)
		}),
		wire.MethodGitDiscard: gitCall(c, func(ctx context.Context, g workspace.Git, p gitDiscardParams) (any, error) {
			return gitDone(g.Discard(ctx, p.Root, p.Rel, p.Token))
		}),
		wire.MethodGitCommit: gitCall(c, func(ctx context.Context, g workspace.Git, p gitCommitParams) (any, error) {
			return g.Commit(ctx, p.Root, p.Message), nil
		}),
		wire.MethodGitTaskSource: gitCall(c, func(ctx context.Context, g workspace.Git, p gitTaskParams) (any, error) {
			return g.TaskSource(ctx, p.Root, p.TaskID), nil
		}),
		wire.MethodGitTaskDiff: gitCall(c, func(ctx context.Context, g workspace.Git, p gitTaskParams) (any, error) {
			return g.TaskDiff(ctx, p.Root, p.TaskID), nil
		}),
		wire.MethodGitTaskDiffFile: gitCall(c, func(ctx context.Context, g workspace.Git, p gitTaskFileParams) (any, error) {
			return g.TaskDiffFile(ctx, p.Root, p.TaskID, p.Entry, p.MergeBase, p.Head)
		}),
	}
}
