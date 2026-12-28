package wire

// Method names of arch 002's *Wire methods* table used in F5 (a remote
// terminal). Later phases add theirs here. The two marked frozen are the v1
// control set a daemon of another build still answers (C3 *Handshake*).
const (
	MethodHostInfo = "host.info" // → workspace.HostInfo

	MethodTermOpen   = "term.open"   // {dir, argv?, cols, rows, home?} → {id}; dir "" needs home (#815)
	MethodTermAttach = "term.attach" // {id, from} → {channel, start, gap}; DATA both ways
	MethodTermDetach = "term.detach" // {id}
	MethodTermResize = "term.resize" // {id, cols, rows}
	MethodTermClose  = "term.close"  // {id}
	MethodTermExit   = "term.exit"   // notification {id, code, reason}

	MethodFoldersSync = "folders.sync" // {client, folders[]} → {admitted[], refused[{path, code}]}
	MethodFsBrowse    = "fs.browse"    // {path} → workspace.DirList; directories only

	// F6.1: files.<Method> and git.<Method> are 1:1 with the bound methods
	// (params by name); only List and Read are served so far, the rest answer
	// remote.protocol {detail: "not implemented"} until F6.2–F6.5.
	MethodFilesList  = "files.List"  // {root, rel} → Entry[]
	MethodFilesRead  = "files.Read"  // {root, rel} → FileContent
	MethodFilesWrite = "files.Write" // {root, rel, text, expected} → WriteResult

	// F6.2.T3: the rest of the Files methods the local side fills.
	MethodFilesBranch    = "files.Branch"    // {root} → string
	MethodFilesCheckout  = "files.Checkout"  // {root} → Checkout
	MethodFilesWorktrees = "files.Worktrees" // {root} → WorktreeList
	MethodFilesOverview  = "files.Overview"  // {roots} → FolderOverview[]
	MethodFilesFind      = "files.Find"      // {root, query} → Entry[]
	MethodFilesImage     = "files.Image"     // {root, rel} → data URL string
	MethodFilesCreate    = "files.Create"    // {root, rel, name, isDir} → rel path
	MethodFilesRename    = "files.Rename"    // {root, rel, newName} → rel path
	MethodFilesDuplicate = "files.Duplicate" // {root, rel} → CopyResult
	MethodFilesPaste     = "files.Paste"     // {root, srcRel, dirRel} → CopyResult
	MethodFilesTransfer  = "files.Transfer"  // {root, req} → TransferResult

	// FR-52: the server's trash (D18). files.Trashed lists it for the whole
	// server, whichever folder an item came from.
	MethodFilesTrash   = "files.Trash"   // {root, rel}
	MethodFilesTrashed = "files.Trashed" // → TrashItem[]

	// F27.2: which of the shown files and folders changed. The daemon keeps
	// nothing between calls: the caller sends back the stamps it got.
	MethodFilesFresh = "files.Fresh" // {root, req} → FreshResult

	MethodGitStatus    = "git.Status"    // {root} → GitStatus
	MethodSearchPaths  = "search.paths"  // {root} → PathList; one bulk, deflated message
	MethodUploadBegin  = "upload.begin"  // {root, rel, size} → {channel, upload}; DATA up on channel
	MethodUploadCommit = "upload.commit" // {upload, sha256} → {path, renamed}
	MethodUploadCancel = "upload.cancel" // {upload}

	// F6.4: the rest of Git, 1:1 with the bound methods (params by name). A
	// failure the local side carries in its result (Status, Commit, TaskSource,
	// TaskDiff) travels in the result; the others answer a coded error.
	MethodGitDiff           = "git.Diff"           // {root, rel, staged, lines} → GitDiff
	MethodGitStage          = "git.Stage"          // {root, paths[]}
	MethodGitUnstage        = "git.Unstage"        // {root, paths[]}
	MethodGitStageAll       = "git.StageAll"       // {root}
	MethodGitUnstageAll     = "git.UnstageAll"     // {root}
	MethodGitStageHunk      = "git.StageHunk"      // {root, rel, hunkIndex, diffHash, lines}
	MethodGitUnstageHunk    = "git.UnstageHunk"    // {root, rel, hunkIndex, diffHash, lines}
	MethodGitPrepareDiscard = "git.PrepareDiscard" // {root, rel} → DiscardFacts
	MethodGitDiscard        = "git.Discard"        // {root, rel, token}
	MethodGitCommit         = "git.Commit"         // {root, message} → GitCommitResult
	MethodGitTaskSource     = "git.TaskSource"     // {root, taskId} → TaskSource
	MethodGitTaskDiff       = "git.TaskDiff"       // {root, taskId} → TaskDiffList
	MethodGitTaskDiffFile   = "git.TaskDiffFile"   // {root, taskId, entry, mergeBase, head} → TaskDiffSides

	// F6.5: project search. search.start answers at once and the daemon then
	// notifies search.batch {id, seq, event} (event is a workspace.SearchEvent,
	// the last one with done set; seq counts from 0 so the client delivers in
	// order whatever queue each notification took); search.cancel stops it.
	// One search per connection: a start replaces that connection's running
	// search only, never another connection's (#819).
	MethodSearchStart  = "search.start"  // {id, root, query, matchCase}
	MethodSearchCancel = "search.cancel" // {id}
	MethodSearchBatch  = "search.batch"  // notification {id, seq, event}

	// F7.1: orch on the server (C10). orch.http is served by the daemon's
	// in-process portfolio, and orch.init by its host's orch.
	MethodOrchHTTP = "orch.http" // workspace.HTTPRequest → workspace.HTTPResponse
	MethodOrchInit = "orch.init" // {root} → {output}
	MethodRunStart = "run.start" // {root, trusted} → workspace.RunState; trusted is the hash of the commands the person allowed (F27.3)
	// F31.2.T4: a method of its own, so that a daemon without it answers
	// -32601 and never starts a full run by ignoring an option.
	MethodRunStartWith = "run.start_with" // {root, trusted, small, stop_after_s} → workspace.RunState
	MethodRunStop      = "run.stop"       // {root, now} → workspace.RunState
	MethodRunAttach    = "run.attach"     // {root, from} → {channel, start, gap}

	// F31.1.T4; a daemon without them answers -32601.
	MethodOrchRecipeModels = "orch.recipe_models" // → workspace.RecipeModels
	MethodOrchInitRecipe   = "orch.init_recipe"   // {root, …workspace.RecipeOptions} → {output}

	// F8.1: agents on the server (C11). The daemon holds each conversation as
	// a registry session of kind "chat"; ids on the wire are its session ids.
	// chat.attach answers a Bulk DATA channel whose frames are JSON lines,
	// one workspace.ChatChunk each, at offset Seq; live events only until
	// F8.3's log. agents.ids and agents.list answer agent ids (what
	// agents.open's spec names); every chat.* method takes a session id.
	MethodAgentsIDs      = "agents.ids"      // {dir} → string[]
	MethodAgentsList     = "agents.list"     // {dir} → AgentInfo[]
	MethodAgentsOpen     = "agents.open"     // {dir, spec, resume} → Opened
	MethodChatAttach     = "chat.attach"     // {id, from} → {channel}
	MethodChatAck        = "chat.ack"        // {id, upTo}
	MethodChatSend       = "chat.send"       // {id, text}
	MethodChatSendBlocks = "chat.sendBlocks" // {id, blocks}
	MethodChatAnswer     = "chat.answer"     // {id, permission, option}
	MethodChatSetOption  = "chat.setOption"  // {id, category, value}
	MethodChatSetMode    = "chat.setMode"    // {id, mode}
	MethodChatCancel     = "chat.cancel"     // {id}
	MethodChatClose      = "chat.close"      // {id}
	MethodChatState      = "chat.state"      // {id} → chat.State

	// The "Add project" menu on a server (workspace.Repos, local/repos.go):
	// a clone or a new repository in a directory picked with fs.browse,
	// outside any registered folder. They answer the server path; the Mac then
	// registers it with folders.sync, as adding a folder does. repo.clone runs
	// up to 10 minutes; a $/cancel kills git and removes what it wrote.
	MethodRepoClone  = "repo.clone"  // {parent, name, url} → {path}
	MethodRepoCreate = "repo.create" // {parent, name} → {path}

	MethodSessionsList = "sessions.list" // → Session[]; frozen v1
	MethodSessionsEnd  = "sessions.end"  // {id}

	// {endSessions: true, expect?: [id]}; frozen v1. expect is additive
	// (#819): the sessions the client listed and may end. A live session not
	// in it refuses with remote.sessions_changed and ends nothing; a missing
	// or null expect checks nothing, [] ends none.
	MethodDaemonShutdown = "daemon.shutdown"

	// A person's claude allow rules for a registered folder, from the app's
	// window: validated, written to the folder's settings and recorded in this
	// user's own ~/.orch, whose paths the daemon chooses. A daemon without
	// them answers -32601.
	MethodClaudeGrant  = "claude.grant"  // {root, rules[]} → {rules[]} added
	MethodClaudeRemove = "claude.remove" // {root, rules[]} → {rules[]} removed
	MethodClaudeLeave  = "claude.leave"  // {root, rules[]} → {rules[]} empty

	// The person's judge for a registered folder, from the app's window
	// (F32): their choice, key, address and approval in this user's ~/.orch.
	// No answer holds a key. A daemon without them answers -32601.
	MethodJudgeRead      = "judge.read"       // {root} → judge.WindowState
	MethodJudgeChoose    = "judge.choose"     // {root, destination, model} → WindowState
	MethodJudgeKey       = "judge.key"        // {root, destination, key} → WindowState
	MethodJudgeKeyRemove = "judge.key.remove" // {root, destination} → WindowState
	MethodJudgeAddress   = "judge.address"    // {root, destination, address} → WindowState
	MethodJudgeOn        = "judge.on"         // {root, on} → WindowState
	MethodJudgeApprove   = "judge.approve"    // {root, shown} → judge.WindowApproval
	MethodJudgeRevoke    = "judge.revoke"     // {root} → WindowState
	MethodJudgeTest      = "judge.test"       // {root, destination, model} → judge.TestResult

	MethodCancel = "$/cancel" // notification {id}: cancels a call's context on the far side
)

// The person's choice about anonymous error reports, told to a server's daemon
// by each computer that connects. The daemon holds it in memory only. A daemon
// without these answers -32601.
const (
	MethodTelemetryConsent = "telemetry.consent" // Consent
	MethodTelemetryAnswer  = "telemetry.answer"  // → Connected
)

// Consent is one computer's answer: telemetry.Answer's words, and the version
// of the notice its person was shown.
type Consent struct {
	Answer        string `json:"answer"`
	NoticeVersion int    `json:"noticeVersion"`
}

// Connected is what the daemon's computers said, for the other processes of
// the server: one said yes, one said no.
type Connected struct {
	On  bool `json:"on"`
	Off bool `json:"off"`
}
