package wire

import (
	"bytes"
	"compress/flate"
	"fmt"
	"io"
	"sync"

	"github.com/Guria-Studio/orch/internal/workspace"
)

// Message caps (arch 002, *Named caps*). An RPC message goes out in frames
// of at most MaxPayload bytes, each carrying the message's number in the
// frame id and FlagMore on all but the last; a message of DeflateFrom bytes
// or more is deflated first (FlagZ on every fragment). A reassembled message
// is at most MaxMessage bytes, both as it travels and once inflated.
const (
	MaxMessage  = 32 << 20
	DeflateFrom = 8 << 10
)

// errTooLarge is what a send of a message over MaxMessage returns, before
// any of it goes out. It is remote.protocol: the far side would refuse it.
func errTooLarge(n int) error {
	return workspace.NewCoded("remote.protocol",
		fmt.Sprintf("a message of %d bytes is over the %d-byte limit", n, MaxMessage))
}

var deflaters = sync.Pool{New: func() any {
	w, _ := flate.NewWriter(nil, flate.BestSpeed) // only fails for a bad level
	return w
}}

// deflate is b compressed with compress/flate.
func deflate(b []byte) []byte {
	var buf bytes.Buffer
	zw := deflaters.Get().(*flate.Writer)
	zw.Reset(&buf)
	_, _ = zw.Write(b) // a bytes.Buffer never fails
	_ = zw.Close()
	deflaters.Put(zw)
	return buf.Bytes()
}

// inflate is the message a FlagZ payload holds. A stream flate cannot read,
// or one that inflates past MaxMessage, is remote.protocol; it never
// allocates more than MaxMessage+1 bytes on the way.
func inflate(b []byte) ([]byte, error) {
	zr := flate.NewReader(bytes.NewReader(b))
	defer func() { _ = zr.Close() }()
	out, err := io.ReadAll(io.LimitReader(zr, MaxMessage+1))
	if err != nil || len(out) > MaxMessage {
		return nil, errProtocol()
	}
	return out, nil
}

// fragments splits an encoded message into the RPC frames that carry it,
// all numbered id: deflated from DeflateFrom bytes, cut at MaxPayload,
// FlagMore on every frame but the last. A message over MaxMessage, as given
// or as it would travel, is refused with remote.protocol.
func fragments(id uint32, msg []byte) ([]Frame, error) {
	if len(msg) > MaxMessage {
		return nil, errTooLarge(len(msg))
	}
	var flags uint8
	if len(msg) >= DeflateFrom {
		msg = deflate(msg)
		flags = FlagZ
		if len(msg) > MaxMessage { // incompressible, and grew past the cap
			return nil, errTooLarge(len(msg))
		}
	}
	frames := make([]Frame, 0, len(msg)/MaxPayload+1)
	for {
		n := min(len(msg), MaxPayload)
		f := Frame{Type: TypeRPC, Flags: flags, ID: id, Payload: msg[:n]}
		msg = msg[n:]
		if len(msg) > 0 {
			f.Flags |= FlagMore
		}
		frames = append(frames, f)
		if len(msg) == 0 {
			return frames, nil
		}
	}
}

// reassembler joins RPC fragments by message number, on the reader
// goroutine only. A conforming sender (Conn) hands over one fragmented
// message at a time, so what it holds stays within MaxMessage; it still
// takes fragments of several messages interleaved.
//
// Bounds: the bytes held across every message in progress never pass
// MaxMessage (checked before a fragment is kept, so nothing is buffered past
// the cap), and at most MaxCallsInFlight messages are in progress (so empty
// fragments cannot pile up under the byte bound). A fragment past either,
// or one whose FlagZ differs from its message's first, is remote.protocol:
// the connection closes and every fragment held goes with it.
type reassembler struct {
	parts map[uint32]*partial
	held  int // bytes in parts
}

type partial struct {
	buf []byte
	z   bool
}

// add takes one RPC frame. It returns the whole message once its last
// fragment arrived (ok true), inflated when it was deflated.
func (r *reassembler) add(f Frame) (msg []byte, ok bool, err error) {
	z := f.Flags&FlagZ != 0
	more := f.Flags&FlagMore != 0
	p := r.parts[f.ID]
	if p == nil && !more { // the common case: a message in one frame
		return finish(f.Payload, z)
	}
	if p == nil {
		if len(r.parts) >= MaxCallsInFlight {
			return nil, false, errProtocol()
		}
		if r.parts == nil {
			r.parts = map[uint32]*partial{}
		}
		p = &partial{z: z}
		r.parts[f.ID] = p
	} else if p.z != z {
		return nil, false, errProtocol()
	}
	if r.held+len(f.Payload) > MaxMessage {
		return nil, false, errProtocol()
	}
	p.buf = append(p.buf, f.Payload...)
	r.held += len(f.Payload)
	if more {
		return nil, false, nil
	}
	delete(r.parts, f.ID)
	r.held -= len(p.buf)
	return finish(p.buf, p.z)
}

func finish(b []byte, z bool) ([]byte, bool, error) {
	if !z {
		return b, true, nil
	}
	out, err := inflate(b)
	if err != nil {
		return nil, false, err
	}
	return out, true, nil
}
