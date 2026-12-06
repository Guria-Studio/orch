// Package workspace is the seam between the desktop's bound methods and the
// machine that serves a folder: a local side (this machine) and a remote side
// (a server over SSH). It imports no Wails and no cgo, so the server binary
// can link it (arch_test.go).
package workspace

import "context"

// Host is one machine's workspace.
type Host interface {
	Info(ctx context.Context) (HostInfo, error) // os, arch, home, hostname, version, notices
	Files() Files
	Git() Git
	Search() Search
	Terminals() Terminals
	Orch() Orch
	Agents() Agents
}

// HostInfo describes the machine behind a Host.
type HostInfo struct {
	OS       string   `json:"os"`
	Arch     string   `json:"arch"`
	Home     string   `json:"home"`
	Hostname string   `json:"hostname"`
	Version  string   `json:"version"`
	Notices  []Notice `json:"notices,omitempty"`
}

// Notice is a coded remark about a host (remote.linger_needed, remote.foreign_orch).
type Notice struct {
	Code   string            `json:"code"`
	Params map[string]string `json:"params,omitempty"`
}

// Files, Git, Search, Orch and Agents are filled by F6.1, F7.1 and F8.1, each
// in its own skeleton.
type (
	Files  interface{}
	Git    interface{}
	Search interface{}
	Orch   interface{}
	Agents interface{}
)

// Terminals runs shells on a host. Paths are the host's own.
type Terminals interface {
	// Open starts a session; dir "" is home, argv nil is the login shell.
	Open(ctx context.Context, dir string, argv []string, size Size) (string, error)
	Write(ctx context.Context, id string, data []byte) error
	Resize(ctx context.Context, id string, size Size) error
	// Close hangs up the session (FR-19).
	Close(ctx context.Context, id string) error
	// Attach replays the stream from offset from, then goes live.
	Attach(ctx context.Context, id string, from int64, sink func(TermChunk)) (detach func(), err error)
}
