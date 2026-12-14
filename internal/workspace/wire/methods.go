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

	MethodSessionsList = "sessions.list" // → Session[]; frozen v1
	MethodSessionsEnd  = "sessions.end"  // {id}

	MethodDaemonShutdown = "daemon.shutdown" // {endSessions: true}; frozen v1

	MethodCancel = "$/cancel" // notification {id}: cancels a call's context on the far side
)
