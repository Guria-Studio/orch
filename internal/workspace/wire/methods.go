package wire

// Method names of arch 002's *Wire methods* table used in F5 (a remote
// terminal). Later phases add theirs here. The two marked frozen are the v1
// control set a daemon of another build still answers (C3 *Handshake*).
const (
	MethodHostInfo = "host.info" // → workspace.HostInfo

	MethodTermOpen   = "term.open"   // {dir, argv?, cols, rows} → {id}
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
	MethodFilesList   = "files.List"   // {root, rel} → Entry[]
	MethodFilesRead   = "files.Read"   // {root, rel} → FileContent
	MethodFilesWrite  = "files.Write"  // {root, rel, text, expected} → WriteResult

	// F6.2.T3: the rest of the Files methods the local side fills.
	MethodFilesBranch    = "files.Branch"    // {root} → string
	MethodFilesCheckout  = "files.Checkout"  // {root} → Checkout
	MethodFilesWorktrees = "files.Worktrees" // {root} → WorktreeList
	MethodFilesFind      = "files.Find"      // {root, query} → Entry[]
	MethodFilesImage     = "files.Image"     // {root, rel} → data URL string
	MethodFilesCreate    = "files.Create"    // {root, rel, name, isDir} → rel path
	MethodFilesRename    = "files.Rename"    // {root, rel, newName} → rel path
	MethodFilesDuplicate = "files.Duplicate" // {root, rel} → CopyResult
	MethodFilesPaste     = "files.Paste"     // {root, srcRel, dirRel} → CopyResult

	MethodGitStatus   = "git.Status"   // {root} → GitStatus; stub
	MethodSearchPaths = "search.paths" // {root} → PathList; stub
	MethodUploadBegin = "upload.begin" // {root, rel, size} → {channel, upload}; stub

	MethodSessionsList ="sessions.list" // → Session[]; frozen v1
	MethodSessionsEnd  = "sessions.end"  // {id}

	MethodDaemonShutdown = "daemon.shutdown" // {endSessions: true}; frozen v1

	MethodCancel = "$/cancel" // notification {id}: cancels a call's context on the far side
)
