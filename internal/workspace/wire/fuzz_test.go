package wire

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"runtime"
	"testing"
)

// FuzzReadFrame feeds arbitrary bytes to the frame reader, frame after frame
// until the input ends or a frame is refused (arch 002, *Risks / Framing
// bugs*). Its seed corpus is testdata/fuzz/FuzzReadFrame plus the f.Add
// seeds below; `go test` runs them as a normal test, and
// `go test -fuzz FuzzReadFrame ./internal/workspace/wire` explores further
// (a crasher it finds lands in that directory and joins the corpus).
//
// For every input: ReadFrame never panics; it fails only with io.EOF (the
// input ended between frames), io.ErrUnexpectedEOF (inside one) or
// remote.protocol; a frame it returns has a known type and at most
// MaxPayload bytes, encodes back to exactly the bytes it consumed, and was
// read allocating no more than MaxPayload bytes plus a small fixed overhead,
// whatever length the header claimed. Each payload then goes through the
// parser its type has and RPC frames through a reassembler, which must not
// panic either.
func FuzzReadFrame(f *testing.F) {
	for _, seed := range fuzzSeeds() {
		f.Add(seed)
	}
	f.Fuzz(func(t *testing.T, in []byte) {
		r := &countingReader{r: bytes.NewReader(in)}
		var rs reassembler
		for {
			before := r.n
			f, alloc, err := readFrameMeasured(r)
			if alloc > MaxPayload+readFrameOverhead {
				t.Fatalf("ReadFrame allocated %d bytes for one frame, more than the %d-byte cap allows", alloc, MaxPayload)
			}
			if err != nil {
				if !errors.Is(err, io.EOF) && !errors.Is(err, io.ErrUnexpectedEOF) && !IsProtocol(err) {
					t.Fatalf("ReadFrame failed with %v (%T), want io.EOF, io.ErrUnexpectedEOF or remote.protocol", err, err)
				}
				if errors.Is(err, io.EOF) && r.n != before {
					t.Fatalf("io.EOF after reading %d bytes of a frame; want io.ErrUnexpectedEOF", r.n-before)
				}
				return
			}
			if !f.Type.known() || len(f.Payload) > MaxPayload || cap(f.Payload) > MaxPayload {
				t.Fatalf("ReadFrame returned %s with %d bytes (cap %d)", f.Type, len(f.Payload), cap(f.Payload))
			}
			enc, err := AppendFrame(nil, f)
			if err != nil {
				t.Fatalf("a frame ReadFrame returned does not encode: %v", err)
			}
			if !bytes.Equal(enc, in[before:r.n]) {
				t.Fatalf("frame re-encodes to %x, but %x was read", enc, in[before:r.n])
			}
			parseFuzzed(t, &rs, f)
		}
	})
}

// readFrameOverhead is what one ReadFrame may allocate besides the payload:
// the Frame and its header, rounded up generously. The bound is what
// matters: a header claiming 4 GiB must cost no more than one claiming 16 KiB.
const readFrameOverhead = 4 << 10

// readFrameMeasured is ReadFrame, and how many bytes the heap grew by
// while it ran. runtime.MemStats counts every goroutine's allocations, so a
// stray one elsewhere can only make the check stricter, never let a large
// allocation through.
func readFrameMeasured(r io.Reader) (Frame, uint64, error) {
	var m0, m1 runtime.MemStats
	runtime.ReadMemStats(&m0)
	f, err := ReadFrame(r)
	runtime.ReadMemStats(&m1)
	return f, m1.TotalAlloc - m0.TotalAlloc, err
}

// parseFuzzed runs a frame's payload through what the connection's reader
// would do with it, short of acting on it; errors are expected, panics not.
func parseFuzzed(t *testing.T, rs *reassembler, f Frame) {
	t.Helper()
	switch f.Type {
	case TypeRPC:
		msg, whole, err := rs.add(f)
		if err != nil {
			*rs = reassembler{} // the connection would close here
			return
		}
		if whole {
			if len(msg) > MaxMessage {
				t.Fatalf("reassembled a %d-byte message, over MaxMessage", len(msg))
			}
			_, _ = decodeMessage(msg)
		}
		if rs.held > MaxMessage || len(rs.parts) > MaxCallsInFlight {
			t.Fatalf("reassembler holds %d bytes in %d messages", rs.held, len(rs.parts))
		}
	case TypeData:
		if off, p, err := ParseData(f.Payload); err == nil && len(p) > MaxDataChunk {
			t.Fatalf("DATA at %d carries %d bytes, over MaxDataChunk", off, len(p))
		}
	case TypePing, TypePong:
		_, _ = ParseUint64(f.Payload)
	case TypeCredit:
		_, _ = ParseUint32(f.Payload)
	case TypeGoaway:
		_ = goawayCause(f.Payload)
	case TypeHello:
		_, _ = ParseServerHello(f.Payload)
		_, _ = ParseClientHello(f.Payload)
	case TypeAuth:
		_, _ = ParseAuthRequest(f.Payload)
		_, _ = ParseAuthReply(f.Payload)
	}
}

type countingReader struct {
	r io.Reader
	n int
}

func (c *countingReader) Read(p []byte) (int, error) {
	n, err := c.r.Read(p)
	c.n += n
	return n, err
}

// fuzzSeeds are the in-code seeds: one valid frame of each type, frames back
// to back, and the edges of the header (the cap, one past it, a length near
// 4 GiB, an unknown type, a cut header, a cut payload, fragments).
func fuzzSeeds() [][]byte {
	enc := func(fs ...Frame) []byte {
		var b []byte
		for _, f := range fs {
			var err error
			if b, err = AppendFrame(b, f); err != nil {
				panic(err)
			}
		}
		return b
	}
	hdr := func(n uint32, typ, flags uint8, id uint32) []byte {
		h := make([]byte, HeaderLen)
		binary.BigEndian.PutUint32(h[0:4], n)
		h[4], h[5] = typ, flags
		binary.BigEndian.PutUint32(h[6:10], id)
		return h
	}
	rpc := []byte(`{"jsonrpc":"2.0","id":1,"method":"host.info"}`)
	full := enc(Frame{Type: TypeData, ID: 1, Payload: DataPayload(0, bytes.Repeat([]byte{'x'}, MaxDataChunk))})
	big := deflate(bytes.Repeat([]byte(`{"jsonrpc":"2.0","method":"n","params":"`), 1<<12))
	return [][]byte{
		{},
		enc(Frame{Type: TypeHello, Payload: []byte(`{"v":1,"build":"x"}`)}),
		enc(Frame{Type: TypeRPC, ID: 1, Payload: rpc}),
		enc(Frame{Type: TypeData, ID: 3, Payload: DataPayload(42, []byte("hello"))}),
		enc(Frame{Type: TypeCredit, ID: 3, Payload: Uint32Payload(StreamWindow)}),
		enc(Frame{Type: TypePing, Payload: Uint64Payload(7)}),
		enc(Frame{Type: TypePong, Payload: Uint64Payload(7)}),
		enc(Frame{Type: TypeGoaway, Payload: []byte("remote.upgrade")}),
		enc(Frame{Type: TypePing, Payload: Uint64Payload(1)}, Frame{Type: TypeRPC, ID: 2, Payload: rpc}, Frame{Type: TypePong}),
		enc(Frame{Type: TypeRPC, Flags: FlagMore, ID: 9, Payload: rpc[:10]}, Frame{Type: TypeRPC, ID: 9, Payload: rpc[10:]}),
		enc(Frame{Type: TypeRPC, Flags: FlagZ | FlagMore, ID: 4, Payload: big[:len(big)/2]}, Frame{Type: TypeRPC, Flags: FlagZ, ID: 4, Payload: big[len(big)/2:]}),
		enc(Frame{Type: TypeRPC, Flags: FlagZ, ID: 5, Payload: []byte("not deflate")}),
		full,
		full[:len(full)-1],
		append(hdr(MaxPayload+1, uint8(TypeData), 0, 1), 0),
		hdr(0xffffffff, uint8(TypeRPC), 0, 1),
		hdr(0xfffffff0, uint8(TypeData), 0, 1),
		hdr(4, 0, 0, 0),
		hdr(4, 8, 0, 0),
		hdr(4, 255, 0xff, 0xffffffff),
		hdr(8, uint8(TypeData), 0, 1)[:HeaderLen-3],
		append(hdr(8, uint8(TypePing), 0, 0), 1, 2, 3),
	}
}
