package remote

import (
	"context"
	"errors"
	"time"

	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// Client deadlines of a git call (C6, NFR-7): when one ends the call, wire.Conn
// sends $/cancel, the server's handler sees its context cancelled (which kills
// the git child) and the call fails with remote.timeout.
const (
	gitReadDeadline   = 10 * time.Second
	gitWriteDeadline  = 30 * time.Second
	gitCommitDeadline = 2 * time.Minute
)

// GitDeadlines are the client's bounds on a git call: reads, writes (stage,
// unstage, discard) and commit. A zero field keeps its default (10 s, 30 s,
// 2 min); tests inject theirs instead of waiting.
type GitDeadlines struct {
	Read, Write, Commit time.Duration
}

// SetGitDeadlines replaces the git deadlines; set it before the first call.
func (c *Client) SetGitDeadlines(d GitDeadlines) { c.gitDeadlines = d }

type gitKind int

const (
	gitRead gitKind = iota
	gitWrite
	gitCommit
)

func (c *Client) gitDeadline(k gitKind) time.Duration {
	d, def := c.gitDeadlines.Read, gitReadDeadline
	switch k {
	case gitWrite:
		d, def = c.gitDeadlines.Write, gitWriteDeadline
	case gitCommit:
		d, def = c.gitDeadlines.Commit, gitCommitDeadline
	}
	if d <= 0 {
		return def
	}
	return d
}

// gitCall is conn.Call bounded by the deadline of its kind; a ctx the caller
// ended keeps its own error.
func (c *Client) gitCall(ctx context.Context, k gitKind, method string, params, result any) error {
	d := c.gitDeadline(k)
	cctx, cancel := context.WithTimeout(ctx, d)
	defer cancel()
	err := c.conn.Call(cctx, method, params, result)
	if err != nil && ctx.Err() == nil && errors.Is(err, context.DeadlineExceeded) {
		return timeoutErr(d)
	}
	return err
}

// gitPart is the Git of a remote server (C6): every method is the server's
// git.<Method>, run there with the server's git and identity. A failure the
// local side carries in its result (Status, Commit, TaskSource, TaskDiff) is
// carried in the result here too, including remote.timeout and a broken
// connection.
type gitPart struct {
	unfilled // only for Err: the "this part answers remote.protocol" check
	c        *Client
}

var _ workspace.Git = gitPart{}

func newGit(c *Client) gitPart { return gitPart{unfilled: unfilled{"git"}, c: c} }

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

type gitRelParams struct {
	Root string `json:"root"`
	Rel  string `json:"rel"`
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

// Status is the server's git.Status; a failure is carried in the result, as
// the local side does.
func (g gitPart) Status(ctx context.Context, root string) workspace.GitStatus {
	var out workspace.GitStatus
	if err := g.c.gitCall(ctx, gitRead, wire.MethodGitStatus, gitRootParams{root}, &out); err != nil {
		code, _ := workspace.CodeOf(err)
		return workspace.GitStatus{Error: err.Error(), ErrorCode: code}
	}
	return out
}

func (g gitPart) Diff(ctx context.Context, root, rel string, staged bool, lines int) (workspace.GitDiff, error) {
	var out workspace.GitDiff
	if err := g.c.gitCall(ctx, gitRead, wire.MethodGitDiff, gitDiffParams{root, rel, staged, lines}, &out); err != nil {
		return workspace.GitDiff{}, err
	}
	return out, nil
}

func (g gitPart) Stage(ctx context.Context, root string, paths []string) error {
	return g.c.gitCall(ctx, gitWrite, wire.MethodGitStage, gitPathsParams{root, nonNil(paths)}, nil)
}

func (g gitPart) Unstage(ctx context.Context, root string, paths []string) error {
	return g.c.gitCall(ctx, gitWrite, wire.MethodGitUnstage, gitPathsParams{root, nonNil(paths)}, nil)
}

func (g gitPart) StageAll(ctx context.Context, root string) error {
	return g.c.gitCall(ctx, gitWrite, wire.MethodGitStageAll, gitRootParams{root}, nil)
}

func (g gitPart) UnstageAll(ctx context.Context, root string) error {
	return g.c.gitCall(ctx, gitWrite, wire.MethodGitUnstageAll, gitRootParams{root}, nil)
}

func (g gitPart) StageHunk(ctx context.Context, root, rel string, hunkIndex int, diffHash string, lines int) error {
	return g.c.gitCall(ctx, gitWrite, wire.MethodGitStageHunk, gitHunkParams{root, rel, hunkIndex, diffHash, lines}, nil)
}

func (g gitPart) UnstageHunk(ctx context.Context, root, rel string, hunkIndex int, diffHash string, lines int) error {
	return g.c.gitCall(ctx, gitWrite, wire.MethodGitUnstageHunk, gitHunkParams{root, rel, hunkIndex, diffHash, lines}, nil)
}

func (g gitPart) PrepareDiscard(ctx context.Context, root, rel string) (workspace.DiscardFacts, error) {
	var out workspace.DiscardFacts
	if err := g.c.gitCall(ctx, gitRead, wire.MethodGitPrepareDiscard, gitRelParams{root, rel}, &out); err != nil {
		return workspace.DiscardFacts{}, err
	}
	return out, nil
}

func (g gitPart) Discard(ctx context.Context, root, rel, token string) error {
	return g.c.gitCall(ctx, gitWrite, wire.MethodGitDiscard, gitDiscardParams{root, rel, token}, nil)
}

// Commit commits what is staged with the server's identity; its failure,
// including remote.timeout, is carried in the result.
func (g gitPart) Commit(ctx context.Context, root, message string) workspace.GitCommitResult {
	var out workspace.GitCommitResult
	if err := g.c.gitCall(ctx, gitCommit, wire.MethodGitCommit, gitCommitParams{root, message}, &out); err != nil {
		code, params := workspace.CodeOf(err)
		return workspace.GitCommitResult{Error: err.Error(), ErrorCode: code, ErrorParams: params}
	}
	return out
}

func (g gitPart) TaskSource(ctx context.Context, projectRoot, taskID string) workspace.TaskSource {
	var out workspace.TaskSource
	if err := g.c.gitCall(ctx, gitRead, wire.MethodGitTaskSource, gitTaskParams{projectRoot, taskID}, &out); err != nil {
		code, params := workspace.CodeOf(err)
		return workspace.TaskSource{Kind: "none", Error: err.Error(), ErrorCode: code, Params: params}
	}
	return qualifyTaskSource(g.c.server, out)
}

func (g gitPart) TaskDiff(ctx context.Context, projectRoot, taskID string) workspace.TaskDiffList {
	var out workspace.TaskDiffList
	if err := g.c.gitCall(ctx, gitRead, wire.MethodGitTaskDiff, gitTaskParams{projectRoot, taskID}, &out); err != nil {
		code, params := workspace.CodeOf(err)
		return workspace.TaskDiffList{Error: err.Error(), ErrorCode: code, Params: params}
	}
	return out
}

func (g gitPart) TaskDiffFile(ctx context.Context, projectRoot, taskID string, e workspace.TaskDiffEntry, mergeBase, head string) (workspace.TaskDiffSides, error) {
	var out workspace.TaskDiffSides
	if err := g.c.gitCall(ctx, gitRead, wire.MethodGitTaskDiffFile, gitTaskFileParams{projectRoot, taskID, e, mergeBase, head}, &out); err != nil {
		return workspace.TaskDiffSides{}, err
	}
	return out, nil
}

// nonNil keeps an empty list a JSON [] on the wire, never null.
func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
