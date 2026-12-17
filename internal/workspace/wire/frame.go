// Package wire is the remote workspace's protocol (docs/arch/002-remote-workspace.md,
// C3; decision D6): typed binary frames over one byte stream, JSON-RPC 2.0
// calls in RPC frames, and numbered streams of offset-stamped DATA. Both
// ends run this same code. Standard library only: no gRPC, no HTTP/2.
//
// This is the skeleton of F5.1.T2. F5.2 adds fragmentation and deflate (the
// MORE and Z flags), the writer's priority queues, credits and liveness on
// top, without changing what the package exposes here.
package wire

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"

	"github.com/Guria-Studio/orch/internal/workspace"
)

// FrameType is a frame's second header field. The numbers are part of the
// protocol: HELLO's must never change (it is read across versions, FR-14).
type FrameType uint8

const (
	TypeHello  FrameType = 1 // frozen v1 handshake document (hello.go)
	TypeRPC    FrameType = 2 // one JSON-RPC 2.0 message; id numbers the message
	TypeData   FrameType = 3 // stream bytes for channel id: uint64 offset + bytes
	TypeCredit FrameType = 4 // uint32 bytes granted on channel id (F5.2)
	TypePing   FrameType = 5 // uint64 nonce
	TypePong   FrameType = 6 // the ping's uint64 nonce
	TypeGoaway FrameType = 7 // reason code, as text
	TypeAuth   FrameType = 8 // the socket's token exchange, before any HELLO (auth.go)
)

func (t FrameType) String() string {
	switch t {
	case TypeHello:
		return "HELLO"
	case TypeRPC:
		return "RPC"
	case TypeData:
		return "DATA"
	case TypeCredit:
		return "CREDIT"
	case TypePing:
		return "PING"
	case TypePong:
		return "PONG"
	case TypeGoaway:
		return "GOAWAY"
	case TypeAuth:
		return "AUTH"
	}
	return fmt.Sprintf("FrameType(%d)", uint8(t))
}

func (t FrameType) known() bool { return t >= TypeHello && t <= TypeAuth }

// Flags of an RPC frame (F5.2 sets them; the skeleton never does).
const (
	FlagMore uint8 = 1 << 0 // another fragment of this message follows
	FlagZ    uint8 = 1 << 1 // the reassembled message is deflated
)

const (
	// MaxPayload is the largest payload a frame carries, so that a
	// keystroke's echo waits at most one frame behind bulk traffic (NFR-7).
	MaxPayload = 16 << 10
	// HeaderLen is the frame header: uint32 length | uint8 type | uint8
	// flags | uint32 id, big endian. length counts the payload only.
	HeaderLen = 4 + 1 + 1 + 4
	// dataHeader is a DATA payload's uint64 offset.
	dataHeader = 8
	// MaxDataChunk is the most stream bytes one DATA frame carries.
	MaxDataChunk = MaxPayload - dataHeader
)

// Frame is one unit on the wire.
type Frame struct {
	Type    FrameType
	Flags   uint8
	ID      uint32
	Payload []byte
}

// errProtocol is what a peer that breaks the framing gets: the connection
// cannot go on, and the window shows remote.protocol.
func errProtocol() error {
	return workspace.NewCoded("remote.protocol", "the server answered in a way orch cannot read")
}

// IsProtocol reports whether err is a remote.protocol refusal.
func IsProtocol(err error) bool {
	code, _ := workspace.CodeOf(err)
	return code == "remote.protocol"
}

// AppendFrame appends f's encoding to b. It refuses an unknown type or a
// payload over MaxPayload, which the far side would refuse anyway.
func AppendFrame(b []byte, f Frame) ([]byte, error) {
	if !f.Type.known() {
		return b, fmt.Errorf("wire: cannot send frame type %d", uint8(f.Type))
	}
	if len(f.Payload) > MaxPayload {
		return b, fmt.Errorf("wire: %s payload of %d bytes is over the %d-byte frame limit", f.Type, len(f.Payload), MaxPayload)
	}
	var h [HeaderLen]byte
	binary.BigEndian.PutUint32(h[0:4], uint32(len(f.Payload))) // #nosec G115 -- bounded by MaxPayload above
	h[4] = uint8(f.Type)
	h[5] = f.Flags
	binary.BigEndian.PutUint32(h[6:10], f.ID)
	b = append(b, h[:]...)
	return append(b, f.Payload...), nil
}

// WriteFrame writes f to w in one Write call.
func WriteFrame(w io.Writer, f Frame) error {
	b, err := AppendFrame(make([]byte, 0, HeaderLen+len(f.Payload)), f)
	if err != nil {
		return err
	}
	_, err = w.Write(b)
	return err
}

// ReadFrame reads exactly one frame from r and nothing past it, so a HELLO
// can be read off a raw stream before a Conn takes it over. It returns
// io.EOF when r ends cleanly between frames, io.ErrUnexpectedEOF when it
// ends inside one, and remote.protocol for an unknown type or a payload over
// MaxPayload (checked before any payload is read or allocated).
func ReadFrame(r io.Reader) (Frame, error) {
	var h [HeaderLen]byte
	if _, err := io.ReadFull(r, h[:]); err != nil {
		return Frame{}, err // io.EOF before the first byte, io.ErrUnexpectedEOF after
	}
	n := binary.BigEndian.Uint32(h[0:4])
	f := Frame{Type: FrameType(h[4]), Flags: h[5], ID: binary.BigEndian.Uint32(h[6:10])}
	if !f.Type.known() || n > MaxPayload {
		return Frame{}, errProtocol()
	}
	if n == 0 {
		return f, nil
	}
	f.Payload = make([]byte, n)
	if _, err := io.ReadFull(r, f.Payload); err != nil {
		if errors.Is(err, io.EOF) {
			err = io.ErrUnexpectedEOF // the header promised a payload
		}
		return Frame{}, err
	}
	return f, nil
}

// DataPayload is a DATA frame's payload: offset, then bytes.
func DataPayload(offset uint64, p []byte) []byte {
	b := make([]byte, dataHeader+len(p))
	binary.BigEndian.PutUint64(b, offset)
	copy(b[dataHeader:], p)
	return b
}

// ParseData splits a DATA payload into its offset and bytes; a payload too
// short to hold the offset is remote.protocol.
func ParseData(payload []byte) (uint64, []byte, error) {
	if len(payload) < dataHeader {
		return 0, nil, errProtocol()
	}
	return binary.BigEndian.Uint64(payload), payload[dataHeader:], nil
}

// Uint64Payload encodes a PING or PONG nonce.
func Uint64Payload(v uint64) []byte {
	return binary.BigEndian.AppendUint64(nil, v)
}

// ParseUint64 decodes a PING or PONG nonce.
func ParseUint64(payload []byte) (uint64, error) {
	if len(payload) != 8 {
		return 0, errProtocol()
	}
	return binary.BigEndian.Uint64(payload), nil
}

// Uint32Payload encodes a CREDIT grant.
func Uint32Payload(v uint32) []byte {
	return binary.BigEndian.AppendUint32(nil, v)
}

// ParseUint32 decodes a CREDIT grant.
func ParseUint32(payload []byte) (uint32, error) {
	if len(payload) != 4 {
		return 0, errProtocol()
	}
	return binary.BigEndian.Uint32(payload), nil
}
