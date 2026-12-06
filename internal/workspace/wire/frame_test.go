package wire

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"testing"
)

func TestFrameTypesRoundTrip(t *testing.T) {
	cases := []Frame{
		{Type: TypeHello, Payload: []byte(`{"proto":1}`)},
		{Type: TypeRPC, Flags: FlagMore | FlagZ, ID: 7, Payload: []byte(`{"jsonrpc":"2.0"}`)},
		{Type: TypeData, ID: 3, Payload: DataPayload(1<<40, []byte("hi"))},
		{Type: TypeCredit, ID: 3, Payload: Uint32Payload(256 << 10)},
		{Type: TypePing, ID: 1, Payload: Uint64Payload(42)},
		{Type: TypePong, ID: 1, Payload: Uint64Payload(42)},
		{Type: TypeGoaway, Payload: []byte("remote.version_mismatch")},
		{Type: TypeRPC, ID: 0xFFFFFFFF},                            // empty payload
		{Type: TypeData, ID: 9, Payload: make([]byte, MaxPayload)}, // exactly the limit
	}
	var buf bytes.Buffer
	for _, f := range cases {
		if err := WriteFrame(&buf, f); err != nil {
			t.Fatalf("write %s: %v", f.Type, err)
		}
	}
	for _, want := range cases {
		got, err := ReadFrame(&buf)
		if err != nil {
			t.Fatalf("read %s: %v", want.Type, err)
		}
		if got.Type != want.Type || got.Flags != want.Flags || got.ID != want.ID || !bytes.Equal(got.Payload, want.Payload) {
			t.Errorf("round trip of %s: got %+v", want.Type, got)
		}
	}
	if _, err := ReadFrame(&buf); err != io.EOF {
		t.Fatalf("after the last frame: %v, want io.EOF", err)
	}

	off, p, err := ParseData(cases[2].Payload)
	if err != nil || off != 1<<40 || string(p) != "hi" {
		t.Errorf("ParseData = %d %q %v", off, p, err)
	}
	if v, err := ParseUint32(cases[3].Payload); err != nil || v != 256<<10 {
		t.Errorf("ParseUint32 = %d %v", v, err)
	}
	if v, err := ParseUint64(cases[4].Payload); err != nil || v != 42 {
		t.Errorf("ParseUint64 = %d %v", v, err)
	}
}

// header builds a raw frame header, bypassing WriteFrame's own checks.
func header(n uint32, typ uint8, id uint32) []byte {
	h := make([]byte, HeaderLen)
	binary.BigEndian.PutUint32(h[0:4], n)
	h[4] = typ
	binary.BigEndian.PutUint32(h[6:10], id)
	return h
}

func TestReaderRefusesOversizeAndUnknownType(t *testing.T) {
	over := append(header(MaxPayload+1, uint8(TypeData), 1), make([]byte, MaxPayload+1)...)
	if _, err := ReadFrame(bytes.NewReader(over)); !IsProtocol(err) {
		t.Errorf("16 KiB + 1 payload: %v, want remote.protocol", err)
	}
	for _, typ := range []uint8{0, uint8(TypeGoaway) + 1, 0xFF} {
		if _, err := ReadFrame(bytes.NewReader(header(0, typ, 1))); !IsProtocol(err) {
			t.Errorf("type %d: %v, want remote.protocol", typ, err)
		}
	}
	// The writer refuses what the reader would.
	if err := WriteFrame(io.Discard, Frame{Type: TypeData, Payload: make([]byte, MaxPayload+1)}); err == nil {
		t.Error("WriteFrame sent a 16 KiB + 1 payload")
	}
	if err := WriteFrame(io.Discard, Frame{Type: 99}); err == nil {
		t.Error("WriteFrame sent an unknown type")
	}
	if _, _, err := ParseData([]byte{1, 2, 3}); !IsProtocol(err) {
		t.Errorf("DATA shorter than its offset: %v, want remote.protocol", err)
	}
}

func TestTruncatedFrame(t *testing.T) {
	var full bytes.Buffer
	if err := WriteFrame(&full, Frame{Type: TypeRPC, ID: 1, Payload: []byte("hello")}); err != nil {
		t.Fatal(err)
	}
	b := full.Bytes()
	for _, n := range []int{1, HeaderLen - 1, HeaderLen, len(b) - 1} {
		if _, err := ReadFrame(bytes.NewReader(b[:n])); !errors.Is(err, io.ErrUnexpectedEOF) {
			t.Errorf("first %d of %d bytes: %v, want io.ErrUnexpectedEOF", n, len(b), err)
		}
	}
}
