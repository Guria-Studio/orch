package wire

import (
	"encoding/json"
	"fmt"
	"io"
)

// The socket's token exchange (docs/arch/002-remote-workspace.md, C4
// *Clients*). The daemon's unix socket admits only this OS user's processes
// (peer uid), and before it says anything else it asks for a token: a
// secret the daemon makes when it starts and keeps in ~/.orch/run/ws.token
// (0600), which `orch workspace attach` reads and presents. A process of
// this user that cannot read that file gets no HELLO and no method.
//
// The exchange happens on the socket only, between the attach and the
// daemon. The desktop never sees it: the attach passes the daemon's HELLO on
// once the exchange is through, and the frozen handshake (C3) goes on
// unchanged. An attach that finds a HELLO as the first frame (a daemon from
// before the exchange) passes it on as it is, so the desktop can still talk
// to that daemon to replace it (FR-14).
//
//	daemon → attach  AUTH {"scheme":"token"}
//	attach → daemon  AUTH {"token":"<64 hex>"}
//	daemon → attach  HELLO …, or GOAWAY remote.unauthorized and the close

// AuthScheme is the only scheme this release asks for and answers.
const AuthScheme = "token"

// ReasonUnauthorized is the GOAWAY reason a client gets when its token is
// missing or wrong.
const ReasonUnauthorized = "remote.unauthorized"

// AuthRequest is the daemon's first frame on its socket.
type AuthRequest struct {
	Scheme string `json:"scheme"` // AuthScheme
}

// AuthReply is the client's answer: the token as the file holds it.
type AuthReply struct {
	Token string `json:"token"`
}

// WriteAuth writes v (an AuthRequest or an AuthReply) as an AUTH frame.
func WriteAuth(w io.Writer, v any) error {
	b, err := json.Marshal(v)
	if err != nil {
		return fmt.Errorf("wire: encode AUTH: %w", err)
	}
	return WriteFrame(w, Frame{Type: TypeAuth, Payload: b})
}

// ParseAuthRequest decodes the daemon's AUTH payload; anything but a JSON
// object is remote.protocol.
func ParseAuthRequest(payload []byte) (AuthRequest, error) {
	var r AuthRequest
	return r, parseHello(payload, &r)
}

// ParseAuthReply decodes the client's AUTH payload; anything but a JSON
// object is remote.protocol.
func ParseAuthReply(payload []byte) (AuthReply, error) {
	var r AuthReply
	return r, parseHello(payload, &r)
}
