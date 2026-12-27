package show

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func listen(t *testing.T) *Bridge {
	t.Helper()
	b, err := Listen("")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = b.Close() })
	return b
}

// next is the bridge's next request; it fails after 10 s.
func next(t *testing.T, b *Bridge) *Request {
	t.Helper()
	select {
	case r := <-b.Requests():
		return r
	case <-time.After(10 * time.Second):
		t.Fatal("no request")
		return nil
	}
}

func TestShowReachesTheChatAndItsReplyTheClient(t *testing.T) {
	b := listen(t)
	c, err := Dial(b.Socket(), b.Token())
	if err != nil {
		t.Fatal(err)
	}
	got := make(chan Result, 1)
	go func() {
		res, err := c.Show(context.Background(), Shown{Component: Options, V: Version, Wait: true, Data: json.RawMessage(`{}`)})
		if err != nil {
			t.Error(err)
		}
		got <- res
	}()
	r := next(t, b)
	if r.Shown.Component != Options || !r.Shown.Wait {
		t.Fatalf("request = %+v", r.Shown)
	}
	r.Shown.ID = "7"
	if err := r.Reply(OutcomeChosen, "2"); err != nil {
		t.Fatal(err)
	}
	if res := <-got; res.ID != "7" || res.Outcome != OutcomeChosen || res.Choice != "2" {
		t.Errorf("result = %+v", res)
	}
}

// raw sends one line on a fresh connection and returns the first line back.
func raw(t *testing.T, socket string, line []byte) string {
	t.Helper()
	conn, err := net.Dial("unix", socket)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close() }()
	// An oversize line is refused before it is all read: the write may
	// fail, the reply is still there.
	_, _ = conn.Write(append(line, '\n'))
	r := bufio.NewReader(conn)
	s, _ := r.ReadString('\n')
	return s
}

func TestAWrongTokenNeverReachesTheChat(t *testing.T) {
	b := listen(t)
	reply := raw(t, b.Socket(), []byte(`{"token":"nope","show":{"component":"tasks","v":1,"data":{}}}`))
	if !strings.Contains(reply, `"error"`) {
		t.Errorf("reply = %q, want an error", reply)
	}
	if _, err := (&Client{socket: b.Socket(), token: "nope"}).Show(context.Background(), Shown{Component: Tasks}); err == nil {
		t.Error("Show with a wrong token succeeded")
	}
	select {
	case r := <-b.Requests():
		t.Errorf("request %+v reached the chat", r.Shown)
	default:
	}
}

func TestAnOversizeLineIsRefused(t *testing.T) {
	b := listen(t)
	line := []byte(`{"token":"` + b.Token() + `","show":{"component":"tasks","data":"` + strings.Repeat("x", MaxLineBytes) + `"}}`)
	if reply := raw(t, b.Socket(), line); !strings.Contains(reply, `"error"`) {
		t.Errorf("reply = %q, want an error", reply)
	}
	select {
	case r := <-b.Requests():
		t.Errorf("request %+v reached the chat", r.Shown)
	default:
	}
}

func TestAnUnknownComponentIsRefused(t *testing.T) {
	b := listen(t)
	if reply := raw(t, b.Socket(), []byte(`{"token":"`+b.Token()+`","show":{"component":"gantt","data":{}}}`)); !strings.Contains(reply, `"error"`) {
		t.Errorf("reply = %q, want an error", reply)
	}
}

// Every component of the catalog crosses the bridge (F10: estimate, spend).
func TestEveryCatalogComponentReachesTheChat(t *testing.T) {
	b := listen(t)
	for _, c := range Components {
		go func() {
			conn, err := net.Dial("unix", b.Socket())
			if err != nil {
				return
			}
			defer func() { _ = conn.Close() }()
			_, _ = conn.Write([]byte(`{"token":"` + b.Token() + `","show":{"component":"` + c + `","v":1,"data":{}}}` + "\n"))
			_, _ = bufio.NewReader(conn).ReadString('\n')
		}()
		select {
		case r := <-b.Requests():
			if r.Shown.Component != c {
				t.Errorf("got %q, want %q", r.Shown.Component, c)
			}
			_ = r.Reply(OutcomeShown, "")
		case <-time.After(10 * time.Second):
			t.Fatalf("%s never reached the chat", c)
		}
	}
	if len(Components) != 7 {
		t.Errorf("Components = %v, want tasks, options, estimate, spend, chart, table and permissions", Components)
	}
}

func TestAnAbandonedWaitIsSeenClosed(t *testing.T) {
	b := listen(t)
	c, err := Dial(b.Socket(), b.Token())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		_, err := c.Show(ctx, Shown{Component: Options, Wait: true, Data: json.RawMessage(`{}`)})
		done <- err
	}()
	r := next(t, b)
	cancel()
	if err := <-done; !errors.Is(err, context.Canceled) {
		t.Errorf("Show = %v, want context.Canceled", err)
	}
	select {
	case <-r.Closed():
	case <-time.After(10 * time.Second):
		t.Fatal("the listener never saw the connection close")
	}
}

// macOS caps a socket path at 104 bytes, and its $TMPDIR is long.
func TestTheSocketPathFitsWithALongTempDir(t *testing.T) {
	long := filepath.Join(t.TempDir(), strings.Repeat("d", 60), strings.Repeat("e", 60))
	if err := os.MkdirAll(long, 0o700); err != nil {
		t.Fatal(err)
	}
	b, err := Listen(long)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = b.Close() }()
	if n := len(b.Socket()); n > 104 {
		t.Errorf("socket path is %d bytes: %s", n, b.Socket())
	}
	if _, err := Dial(b.Socket(), b.Token()); err != nil {
		t.Errorf("Dial: %v", err)
	}
}

func TestCloseRemovesTheDirectory(t *testing.T) {
	b, err := Listen("")
	if err != nil {
		t.Fatal(err)
	}
	dir := filepath.Dir(b.Socket())
	if fi, err := os.Stat(dir); err != nil || fi.Mode().Perm() != 0o700 {
		t.Fatalf("dir = %v, %v; want a 0700 directory", fi, err)
	}
	if len(b.Token()) != 64 {
		t.Errorf("token = %q, want 32 bytes in hex", b.Token())
	}
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(dir); !os.IsNotExist(err) {
		t.Errorf("stat after Close = %v, want not exist", err)
	}
	if _, err := Dial(b.Socket(), b.Token()); err == nil {
		t.Error("Dial reached a closed bridge")
	}
}
