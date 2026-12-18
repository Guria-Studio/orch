package wire

import (
	"bytes"
	"testing"
)

// A HELLO from a newer daemon or client carries fields this release does not
// know; the frozen v1 fields must still come through (FR-14).
func TestHelloV1WithExtraFieldsParses(t *testing.T) {
	server := []byte(`{"proto":1,"orch":"v0.31.0","build":"k-123","pid":4242,
		"started":"2026-12-06T10:00:00Z","boot":"b00t-id","os":"linux","arch":"arm64",
		"home":"/home/me","future":{"nested":[1,2]},"caps":["x"],"proto2":7}`)
	var buf bytes.Buffer
	if err := WriteFrame(&buf, Frame{Type: TypeHello, Payload: server}); err != nil {
		t.Fatal(err)
	}
	s, err := ReadServerHello(&buf)
	if err != nil {
		t.Fatalf("server HELLO: %v", err)
	}
	want := ServerHello{Proto: 1, Orch: "v0.31.0", Build: "k-123", PID: 4242,
		Started: "2026-12-06T10:00:00Z", Boot: "b00t-id", OS: "linux", Arch: "arm64", Home: "/home/me"}
	if s != want {
		t.Errorf("server HELLO = %+v, want %+v", s, want)
	}

	c, err := ParseClientHello([]byte(`{"proto":1,"orch":"v0.40.0","build":"k-9","client":"desk-1","window":3}`))
	if err != nil {
		t.Fatalf("client HELLO: %v", err)
	}
	if c != (ClientHello{Proto: 1, Orch: "v0.40.0", Build: "k-9", Client: "desk-1"}) {
		t.Errorf("client HELLO = %+v", c)
	}
}

func TestHelloRoundTripAndRefusals(t *testing.T) {
	var buf bytes.Buffer
	in := ClientHello{Proto: ProtoV1, Orch: "v0.31.0", Build: "k", Client: "c"}
	if err := WriteHello(&buf, in); err != nil {
		t.Fatal(err)
	}
	// The frozen JSON names, as written on the wire.
	f, err := ReadFrame(bytes.NewReader(buf.Bytes()))
	if err != nil || f.Type != TypeHello || string(f.Payload) != `{"proto":1,"orch":"v0.31.0","build":"k","client":"c"}` {
		t.Fatalf("HELLO frame = %+v %q, %v", f, f.Payload, err)
	}
	out, err := ReadClientHello(&buf)
	if err != nil || out != in {
		t.Fatalf("round trip = %+v, %v", out, err)
	}

	if _, err := ParseServerHello([]byte(`not json`)); !IsProtocol(err) {
		t.Errorf("garbage HELLO: %v, want remote.protocol", err)
	}
	buf.Reset()
	if err := WriteFrame(&buf, Frame{Type: TypeRPC, Payload: []byte(`{}`)}); err != nil {
		t.Fatal(err)
	}
	if _, err := ReadServerHello(&buf); !IsProtocol(err) {
		t.Errorf("an RPC frame in place of HELLO: %v, want remote.protocol", err)
	}
}

// encoding/json takes null into a struct without complaint; a HELLO must be
// an object, so null and other non-objects are refused in both directions.
func TestHelloNotAnObjectIsRefused(t *testing.T) {
	for _, p := range []string{`null`, ` null `, `[]`, `"hello"`, `1`, ``} {
		if _, err := ParseServerHello([]byte(p)); !IsProtocol(err) {
			t.Errorf("server HELLO %q: %v, want remote.protocol", p, err)
		}
		if _, err := ParseClientHello([]byte(p)); !IsProtocol(err) {
			t.Errorf("client HELLO %q: %v, want remote.protocol", p, err)
		}
	}
	if _, err := ParseClientHello([]byte(" \n{\"proto\":1}")); err != nil {
		t.Errorf("an object after whitespace: %v", err)
	}
}
