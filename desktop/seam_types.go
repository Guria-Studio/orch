package main

import "github.com/Guria-Studio/orch/internal/workspace"

// The result types of Files, Git and Search live in internal/workspace (arch
// 002, C1 and D3) so a remote host answers with the same JSON. These aliases
// keep the bound methods' signatures, and so the bindings' shapes, as they
// were: `wails3 generate bindings` follows an alias to the type it names.
type (
	Entry         = workspace.Entry
	FileContent   = workspace.FileContent
	WriteResult   = workspace.WriteResult
	ImportItem    = workspace.ImportItem
	ImportResult  = workspace.ImportResult
	CopyResult    = workspace.CopyResult
	OpenApp       = workspace.OpenApp
	Caps          = workspace.Caps
	Checkout      = workspace.Checkout
	DirList       = workspace.DirList
	GitChange     = workspace.GitChange
	GitStatus     = workspace.GitStatus
	GitLine       = workspace.GitLine
	GitHunk       = workspace.GitHunk
	GitDiff       = workspace.GitDiff
	GitCommitResult = workspace.GitCommitResult
	DiscardFacts  = workspace.DiscardFacts
	TaskSource    = workspace.TaskSource
	TaskDiffEntry = workspace.TaskDiffEntry
	TaskDiffList  = workspace.TaskDiffList
	DiffSide      = workspace.DiffSide
	TaskDiffSides = workspace.TaskDiffSides
	TaskWorktree  = workspace.TaskWorktree
	WorktreeList  = workspace.WorktreeList
	PathList      = workspace.PathList
	SearchMatch   = workspace.SearchMatch
	SearchFile    = workspace.SearchFile
	SearchEvent   = workspace.SearchEvent

	FolderOverview   = workspace.FolderOverview
	WorktreeOverview = workspace.WorktreeOverview
	PRSummary        = workspace.PRSummary
	OpenPR           = workspace.OpenPR
)
