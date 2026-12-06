package wire

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
)

// The handshake is FROZEN (arch 002, C3 *Handshake (frozen)*): the desktop
// must read the HELLO of a daemon of another version to replace it (FR-14).
// So the frame layout, TypeHello's number and the fields below never change
// meaning or JSON name; new fields may be added, and a reader ignores fields
// it does not know (encoding/json's default, which nothing here may turn
// off). A HELLO travels in one frame, before any RPC.

// ProtoV1 is the protocol version this release speaks.
const ProtoV1 = 1

// ServerHello is the daemon's HELLO to the client.
type ServerHello struct {
	Proto   int    `json:"proto"`
	Orch    string `json:"orch"`    // orch version, "v0.31.0"
	Build   string `json:"build"`   // install key: differs → only the frozen control set
	PID     int    `json:"pid"`     // the daemon's pid
	Started string `json:"started"` // when the daemon started, RFC 3339 UTC
	Boot    string `json:"boot"`    // the kernel's boot id (server restart vs daemon restart, FR-20)
	OS      string `json:"os"`      // runtime.GOOS
	Arch    string `json:"arch"`    // runtime.GOARCH
	Home    string `json:"home"`    // the OS user's home on the server
}

// ClientHello is the client's HELLO to the daemon.
type ClientHello struct {
	Proto  int    `json:"proto"`
	Orch   string `json:"orch"`
	Build  string `json:"build"`
	Client string `json:"client"` // the desktop's client id
}

// WriteHello writes h (a ServerHello or a ClientHello) as a HELLO frame.
func WriteHello(w io.Writer, h any) error {
	b, err := json.Marshal(h)
	if err != nil {
		return fmt.Errorf("wire: encode HELLO: %w", err)
	}
	return WriteFrame(w, Frame{Type: TypeHello, Payload: b})
}

// ReadServerHello reads the daemon's HELLO frame off r.
func ReadServerHello(r io.Reader) (ServerHello, error) {
	var h ServerHello
	err := readHello(r, &h)
	return h, err
}

// ReadClientHello reads the client's HELLO frame off r.
func ReadClientHello(r io.Reader) (ClientHello, error) {
	var h ClientHello
	err := readHello(r, &h)
	return h, err
}

// ParseServerHello decodes a HELLO payload from a daemon.
func ParseServerHello(payload []byte) (ServerHello, error) {
	var h ServerHello
	return h, parseHello(payload, &h)
}

// ParseClientHello decodes a HELLO payload from a client.
func ParseClientHello(payload []byte) (ClientHello, error) {
	var h ClientHello
	return h, parseHello(payload, &h)
}

func readHello(r io.Reader, v any) error {
	f, err := ReadFrame(r)
	if err != nil {
		return err
	}
	if f.Type != TypeHello {
		return errProtocol()
	}
	return parseHello(f.Payload, v)
}

// parseHello accepts any JSON object, whatever else it carries; a payload
// that is not one (null, an array, a string…) is remote.protocol.
// encoding/json takes null into a struct without an error, so the object is
// checked for first.
func parseHello(payload []byte, v any) error {
	if t := bytes.TrimLeft(payload, " \t\r\n"); len(t) == 0 || t[0] != '{' {
		return errProtocol()
	}
	if err := json.Unmarshal(payload, v); err != nil {
		return errProtocol()
	}
	return nil
}
