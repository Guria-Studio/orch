package workspace

// The types of the Orch part (arch 002, *Interfaces*, C10): a dashboard
// request carried to the machine whose orch.db holds the project, the run
// state of a project, and a chunk of a run's log.

// MaxHTTPBody bounds a request's and a response's body on orch.http: 8 MiB
// (C10). Past it the call is refused with remote.too_large {cap}.
const MaxHTTPBody = 8 << 20

// HTTPRequest is one dashboard request (`/api/portfolio`, `/p/<id>/api/…`)
// served by the host's in-process portfolio handler.
type HTTPRequest struct {
	Method string            `json:"method"`
	Path   string            `json:"path"` // with its query, e.g. /p/alpha/api/events?since=3
	Header map[string]string `json:"header,omitempty"`
	Body   []byte            `json:"body,omitempty"`
	// IfNoneMatch is the ETag of the body the caller already holds: when the
	// answer's is the same, it comes back NotModified with no body.
	IfNoneMatch string `json:"ifNoneMatch,omitempty"`
}

// HTTPResponse is the portfolio handler's answer to an HTTPRequest.
type HTTPResponse struct {
	Status int               `json:"status"`
	Header map[string]string `json:"header,omitempty"`
	Body   []byte            `json:"body,omitempty"`
	ETag   string            `json:"etag,omitempty"` // a hash of the body
	// NotModified says the body is the one IfNoneMatch named: Body is empty.
	NotModified bool `json:"notModified,omitempty"`
}

// RunState is a project's `orch run`, as run.start and run.stop answer it.
type RunState struct {
	Running   bool              `json:"running"`
	PID       int               `json:"pid,omitempty"`
	Started   string            `json:"started,omitempty"`
	Log       string            `json:"log,omitempty"`
	Error     string            `json:"error,omitempty"`
	ErrorCode string            `json:"errorCode,omitempty"`
	Params    map[string]string `json:"params,omitempty"`
}

// OutChunk is a piece of a run's log, as run.attach delivers it (the file
// tail of C5: the view starts at most 1 MiB before the end, with a gap).
type OutChunk struct {
	Offset int64  `json:"offset"` // of Data[0] in the log
	Data   []byte `json:"data"`
	Gap    int64  `json:"gap,omitempty"` // bytes skipped before Offset
}
