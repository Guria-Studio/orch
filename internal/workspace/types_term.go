package workspace

// Size is a terminal's grid.
type Size struct{ Cols, Rows int }

// TermChunk is one piece of a terminal session's output stream.
type TermChunk struct {
	Offset int64     // of Data[0] in the session's stream
	Data   []byte    // output bytes
	Gap    int64     // bytes skipped before Offset (FR-17)
	Exit   *TermExit // last chunk
}

// TermExit says how a terminal session ended.
type TermExit struct {
	Code   int
	Reason string // "exited" | "signal" | "closed" | "daemon_restarted" | "server_restarted"
}

// Session is a live terminal or chat on a host (sessions.list, Servers.Sessions).
type Session struct {
	ID, Kind, Title, Dir, Started string // Kind "terminal" | "chat"
}
