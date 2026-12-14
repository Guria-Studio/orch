package remote

// Connection states (docs/arch/002-remote-workspace.md, C6 *States*, FR-4):
// connecting{step} → connected, reconnecting{attempt, next}, offline{since,
// reason}, each with the last time the server was heard from. A State is
// what a subscriber is handed on every change (C9 turns it into the
// "server" event's ServerInfo).

import (
	"encoding/json"
	"time"

	"github.com/Guria-Studio/orch/internal/workspace"
)

// The states of a server's connection.
const (
	StateConnecting   = "connecting"
	StateConnected    = "connected"
	StateReconnecting = "reconnecting"
	StateOffline      = "offline"
)

// The steps of StateConnecting, in the order a connect meets them.
const (
	StepDialing        = "dialing"        // ssh is starting; nothing heard yet
	StepAuthenticating = "authenticating" // a passphrase or password prompt is open (askpass)
	StepApproving      = "approving"      // a browser approval is pending (Tailscale check mode); sshx.StepApproving
	StepProbing        = "probing"        // the probe+attach session answered; reading what it said
	StepInstalling     = "installing"     // uploading the server binary: Done of Total bytes
	StepStarting       = "starting"       // the newly installed orch is starting its daemon
	StepAttaching      = "attaching"      // exchanging HELLO with the daemon
)

// prompting reports whether step waits on the person rather than on the
// server: the connect deadline does not run during it.
func prompting(step string) bool {
	return step == StepAuthenticating || step == StepApproving
}

// State is one server's connection state at a moment.
type State struct {
	State string // StateConnecting, …
	Step  string // StateConnecting only: StepDialing, …

	// Done and Total are StepInstalling's bytes uploaded and to upload.
	Done, Total int64
	// URL is StepApproving's approval URL (Tailscale check mode): https,
	// not a secret.
	URL string

	// LastContact is when the server was last heard from; zero when it
	// never was.
	LastContact time.Time
	// Since is when StateOffline began.
	Since time.Time
	// Attempt and Next are StateReconnecting's attempt number and when it
	// dials.
	Attempt int
	Next    time.Time

	// Err is why the server is offline; nil otherwise. A *workspace.Coded
	// gives the page its code and params.
	Err error
	// Upgrade is StateOffline's open upgrade question (FR-14): the daemon
	// runs another build and replacing it ends these sessions. Err is then
	// remote.version_mismatch.
	Upgrade *UpgradeAsk
}

// Progress is StepInstalling's fraction uploaded, 0..1; 0 when the total
// is unknown.
func (s State) Progress() float64 {
	if s.Total <= 0 {
		return 0
	}
	p := float64(s.Done) / float64(s.Total)
	if p > 1 {
		p = 1
	}
	return p
}

// stateJSON is State as the page reads it (ServerInfo's fields of the same
// names, arch *Bound methods). Times are RFC 3339 in UTC, left out when
// zero.
type stateJSON struct {
	State       string            `json:"state"`
	Step        string            `json:"step,omitempty"`
	Done        int64             `json:"done,omitempty"`
	Total       int64             `json:"total,omitempty"`
	Progress    float64           `json:"progress,omitempty"`
	URL         string            `json:"url,omitempty"`
	LastContact string            `json:"lastContact,omitempty"`
	Since       string            `json:"since,omitempty"`
	Attempt     int               `json:"attempt,omitempty"`
	Next        string            `json:"next,omitempty"`
	Error       string            `json:"error,omitempty"`
	ErrorCode   string            `json:"errorCode,omitempty"`
	Params      map[string]string `json:"params,omitempty"`
	Upgrade     *UpgradeAsk       `json:"upgrade,omitempty"`
}

// MarshalJSON writes the state for the page: Progress computed, times in
// RFC 3339 UTC, and Err split into its text, code and params.
func (s State) MarshalJSON() ([]byte, error) {
	j := stateJSON{
		State:       s.State,
		Step:        s.Step,
		Done:        s.Done,
		Total:       s.Total,
		Progress:    s.Progress(),
		URL:         s.URL,
		LastContact: stamp(s.LastContact),
		Since:       stamp(s.Since),
		Attempt:     s.Attempt,
		Next:        stamp(s.Next),
		Upgrade:     s.Upgrade,
	}
	if s.Err != nil {
		j.Error = s.Err.Error()
		j.ErrorCode, j.Params = workspace.CodeOf(s.Err)
	}
	return json.Marshal(j)
}

// stamp is t in RFC 3339 UTC, "" for the zero time.
func stamp(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339Nano)
}
