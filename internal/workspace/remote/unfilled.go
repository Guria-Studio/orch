package remote

import (
	"context"

	"github.com/Guria-Studio/orch/internal/workspace"
)

// unfilled still stands for Files, Git and Search until the phase that fills
// them (F6.2, F6.4): every method answers remote.protocol, and the ones whose
// result carries its own error say it there, as the local side does.

var (
	_ workspace.Files  = unfilled{}
	_ workspace.Git    = unfilled{}
	_ workspace.Search = unfilled{}
	_ workspace.Orch   = unfilled{}
)

// Orch (F7.1.T2 fills it with remote/orch.go).

func (u unfilled) HTTP(context.Context, workspace.HTTPRequest) (workspace.HTTPResponse, error) {
	return workspace.HTTPResponse{}, u.Err()
}
func (u unfilled) Init(context.Context, string) (string, error) { return "", u.Err() }
func (u unfilled) RecipeModels(context.Context) (workspace.RecipeModels, error) {
	return workspace.RecipeModels{}, u.Err()
}
func (u unfilled) InitWithRecipe(context.Context, string, workspace.RecipeOptions) (string, error) {
	return "", u.Err()
}
func (u unfilled) RunStart(context.Context, string) (workspace.RunState, error) {
	return workspace.RunState{}, u.Err()
}
func (u unfilled) RunStartWith(context.Context, string, workspace.RunOptions) (workspace.RunState, error) {
	return workspace.RunState{}, u.Err()
}
func (u unfilled) RunStop(context.Context, string, bool) (workspace.RunState, error) {
	return workspace.RunState{}, u.Err()
}
func (u unfilled) RunAttach(context.Context, string, int64, func(workspace.OutChunk)) (func(), error) {
	return nil, u.Err()
}

func (u unfilled) coded() (string, map[string]string) {
	code, params := workspace.CodeOf(u.Err())
	return code, params
}

// Files.

func (u unfilled) Branch(context.Context, string) (string, error) { return "", u.Err() }
func (u unfilled) Checkout(context.Context, string) (workspace.Checkout, error) {
	return workspace.Checkout{}, u.Err()
}
func (u unfilled) Worktrees(context.Context, string) (workspace.WorktreeList, error) {
	return workspace.WorktreeList{}, u.Err()
}
func (u unfilled) List(context.Context, string, string) ([]workspace.Entry, error) {
	return nil, u.Err()
}
func (u unfilled) Find(context.Context, string, string) ([]workspace.Entry, error) {
	return nil, u.Err()
}
func (u unfilled) Read(context.Context, string, string) (workspace.FileContent, error) {
	return workspace.FileContent{}, u.Err()
}
func (u unfilled) Fresh(context.Context, string, workspace.FreshRequest) (workspace.FreshResult, error) {
	return workspace.FreshResult{}, u.Err()
}
func (u unfilled) Image(context.Context, string, string) (string, error) { return "", u.Err() }
func (u unfilled) Write(context.Context, string, string, string, string) (workspace.WriteResult, error) {
	return workspace.WriteResult{}, u.Err()
}
func (u unfilled) Capabilities(context.Context) (workspace.Caps, error) {
	return workspace.Caps{}, u.Err()
}
func (u unfilled) Create(context.Context, string, string, string, bool) (string, error) {
	return "", u.Err()
}
func (u unfilled) Rename(context.Context, string, string, string) (string, error) {
	return "", u.Err()
}
func (u unfilled) Duplicate(context.Context, string, string) (workspace.CopyResult, error) {
	return workspace.CopyResult{}, u.Err()
}
func (u unfilled) Paste(context.Context, string, string, string) (workspace.CopyResult, error) {
	return workspace.CopyResult{}, u.Err()
}
func (u unfilled) Transfer(context.Context, string, workspace.TransferRequest) (workspace.TransferResult, error) {
	return workspace.TransferResult{}, u.Err()
}
func (u unfilled) Trash(context.Context, string, string) error { return u.Err() }
func (u unfilled) Trashed(context.Context) ([]workspace.TrashItem, error) {
	return nil, u.Err()
}
func (u unfilled) Upload(context.Context, string, string, int64) (workspace.Upload, error) {
	return workspace.Upload{}, u.Err()
}
func (u unfilled) Browse(context.Context, string) (workspace.DirList, error) {
	return workspace.DirList{}, u.Err()
}

// Git.

func (u unfilled) Status(context.Context, string) workspace.GitStatus {
	code, _ := u.coded()
	return workspace.GitStatus{Error: u.Err().Error(), ErrorCode: code}
}
func (u unfilled) Diff(context.Context, string, string, bool, int) (workspace.GitDiff, error) {
	return workspace.GitDiff{}, u.Err()
}
func (u unfilled) Stage(context.Context, string, []string) error   { return u.Err() }
func (u unfilled) Unstage(context.Context, string, []string) error { return u.Err() }
func (u unfilled) StageAll(context.Context, string) error          { return u.Err() }
func (u unfilled) UnstageAll(context.Context, string) error        { return u.Err() }
func (u unfilled) StageHunk(context.Context, string, string, int, string, int) error {
	return u.Err()
}
func (u unfilled) UnstageHunk(context.Context, string, string, int, string, int) error {
	return u.Err()
}
func (u unfilled) PrepareDiscard(context.Context, string, string) (workspace.DiscardFacts, error) {
	return workspace.DiscardFacts{}, u.Err()
}
func (u unfilled) Discard(context.Context, string, string, string) error { return u.Err() }
func (u unfilled) Commit(context.Context, string, string) workspace.GitCommitResult {
	code, params := u.coded()
	return workspace.GitCommitResult{Error: u.Err().Error(), ErrorCode: code, ErrorParams: params}
}
func (u unfilled) TaskSource(context.Context, string, string) workspace.TaskSource {
	code, params := u.coded()
	return workspace.TaskSource{Kind: "none", Error: u.Err().Error(), ErrorCode: code, Params: params}
}
func (u unfilled) TaskDiff(context.Context, string, string) workspace.TaskDiffList {
	code, params := u.coded()
	return workspace.TaskDiffList{Error: u.Err().Error(), ErrorCode: code, Params: params}
}
func (u unfilled) TaskDiffFile(context.Context, string, string, workspace.TaskDiffEntry, string, string) (workspace.TaskDiffSides, error) {
	return workspace.TaskDiffSides{}, u.Err()
}

// Search.

func (u unfilled) Paths(context.Context, string) (workspace.PathList, error) {
	return workspace.PathList{}, u.Err()
}
func (u unfilled) Start(context.Context, string, string, string, bool, func(workspace.SearchEvent)) error {
	return u.Err()
}
func (u unfilled) Cancel(context.Context, string) {}
