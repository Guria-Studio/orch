package show

import (
	"bufio"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sync"
)

// The bridge is the side channel between `orch mcp` and the chat session
// that handed it the socket (arch 004, D1–D3): one Unix socket per session
// in a fresh 0700 directory, and a random token every connection must name.
// One connection per tool call, newline-delimited JSON, at most
// MaxLineBytes a line:
//
//	MCP → chat   {"token": "<hex>", "show": <Shown without id>}
//	chat → MCP   {"id": "<id>", "outcome": "shown" | "chosen" | "dismissed" | "cancelled" | "timed_out", "choice": "<id>"}
//	chat → MCP   {"error": "<reason>"}
//
// The MCP side closing a connection before its reply abandons the request:
// Request.Closed tells the chat.

// The variables that carry a bridge to the `orch mcp` an agent starts: set
// by the chat session on the MCP server named orch, read by `orch mcp`.
const (
	EnvSocket = "ORCH_SHOW_SOCKET" // the socket's absolute path
	// EnvToken holds 32 random bytes, hex.
	EnvToken = "ORCH_SHOW_TOKEN" // #nosec G101 -- a variable's name, not a credential
)

// maxSocketPath is the longest socket path Listen makes: under the 104
// bytes macOS allows (108 on Linux), with room to spare.
const maxSocketPath = 100

// hello is a connection's first line.
type hello struct {
	Token string `json:"token"`
	Show  Shown  `json:"show"`
}

// Result is the chat's answer to a request.
type Result struct {
	ID      string `json:"id,omitempty"`
	Outcome string `json:"outcome,omitempty"`
	Choice  string `json:"choice,omitempty"`
	Error   string `json:"error,omitempty"`
}

// Bridge is the chat session's end: it listens and hands each request that
// names its token to Requests.
type Bridge struct {
	dir, socket, token string
	ln                 net.Listener
	reqs               chan *Request
	done               chan struct{}
	wg                 sync.WaitGroup

	mu     sync.Mutex
	conns  map[net.Conn]struct{}
	closed bool
}

// Listen opens a bridge in a new 0700 directory under parent (os.TempDir()
// when empty), or under /tmp when the socket's path would be too long
// there.
func Listen(parent string) (*Bridge, error) {
	if parent == "" {
		parent = os.TempDir()
	}
	// The directory's random suffix is 10 characters at most.
	if len(filepath.Join(parent, "orch-show-0123456789", "s")) > maxSocketPath {
		parent = "/tmp"
	}
	// MkdirTemp makes it 0700: only this user reaches the socket.
	dir, err := os.MkdirTemp(parent, "orch-show-")
	if err != nil {
		return nil, fmt.Errorf("show: a directory for the bridge: %w", err)
	}
	key := make([]byte, 32)
	if _, err := rand.Read(key); err != nil {
		_ = os.RemoveAll(dir)
		return nil, err
	}
	socket := filepath.Join(dir, "s")
	ln, err := net.Listen("unix", socket)
	if err != nil {
		_ = os.RemoveAll(dir)
		return nil, fmt.Errorf("show: listen: %w", err)
	}
	b := &Bridge{
		dir: dir, socket: socket, token: hex.EncodeToString(key), ln: ln,
		reqs: make(chan *Request, 8), done: make(chan struct{}), conns: map[net.Conn]struct{}{},
	}
	b.wg.Add(1)
	go b.accept()
	return b, nil
}

// Socket is the socket's absolute path: ORCH_SHOW_SOCKET.
func (b *Bridge) Socket() string { return b.socket }

// Token is what every connection must name: ORCH_SHOW_TOKEN.
func (b *Bridge) Token() string { return b.token }

// Requests are the components the MCP side sends, each to be answered with
// Reply.
func (b *Bridge) Requests() <-chan *Request { return b.reqs }

// Close stops listening, drops every open connection and removes the
// directory.
func (b *Bridge) Close() error {
	b.mu.Lock()
	if b.closed {
		b.mu.Unlock()
		return nil
	}
	b.closed = true
	for c := range b.conns {
		_ = c.Close()
	}
	b.mu.Unlock()
	close(b.done)
	err := b.ln.Close()
	b.wg.Wait()
	if rmErr := os.RemoveAll(b.dir); err == nil {
		err = rmErr
	}
	if errors.Is(err, net.ErrClosed) {
		err = nil
	}
	return err
}

func (b *Bridge) accept() {
	defer b.wg.Done()
	for {
		conn, err := b.ln.Accept()
		if err != nil {
			return // closed
		}
		b.mu.Lock()
		if b.closed {
			b.mu.Unlock()
			_ = conn.Close()
			return
		}
		b.conns[conn] = struct{}{}
		b.mu.Unlock()
		b.wg.Add(1)
		go b.serve(conn)
	}
}

func (b *Bridge) forget(conn net.Conn) {
	b.mu.Lock()
	delete(b.conns, conn)
	b.mu.Unlock()
	_ = conn.Close()
}

// serve reads a connection's one request and hands it on.
func (b *Bridge) serve(conn net.Conn) {
	defer b.wg.Done()
	sc := bufio.NewScanner(conn)
	sc.Buffer(make([]byte, 0, 4096), MaxLineBytes)
	refuse := func(reason string) {
		_ = writeLine(conn, Result{Error: reason})
		b.forget(conn)
	}
	if !sc.Scan() {
		if errors.Is(sc.Err(), bufio.ErrTooLong) {
			refuse(fmt.Sprintf("a line over %d bytes", MaxLineBytes))
			return
		}
		b.forget(conn) // a probe, or a client gone before it spoke
		return
	}
	var h hello
	if err := json.Unmarshal(sc.Bytes(), &h); err != nil {
		refuse("not a request: " + err.Error())
		return
	}
	if subtle.ConstantTimeCompare([]byte(h.Token), []byte(b.token)) != 1 {
		refuse("wrong token")
		return
	}
	if h.Show.Component != Tasks && h.Show.Component != Options {
		refuse(fmt.Sprintf("unknown component %q", h.Show.Component))
		return
	}
	r := &Request{Shown: h.Show, conn: conn, closed: make(chan struct{}), forget: b.forget}
	// Anything after the request, or its end, means the MCP side is done
	// with it: an Options it no longer waits for.
	go func() {
		for sc.Scan() {
		}
		close(r.closed)
	}()
	select {
	case b.reqs <- r:
	case <-b.done:
		refuse("the conversation is closed")
	}
}

// Request is one component the MCP side sent. The chat sets Shown.ID and
// answers with Reply exactly once.
type Request struct {
	Shown  Shown
	conn   net.Conn
	closed chan struct{}
	forget func(net.Conn)
	once   sync.Once
}

// Closed is closed when the MCP side hangs up: after Reply, or before it
// when the agent abandoned the call.
func (r *Request) Closed() <-chan struct{} { return r.closed }

// Reply answers the request with outcome (and the choice, for chosen) and
// closes its connection. Only the first call counts.
func (r *Request) Reply(outcome, choice string) error {
	err := errors.New("show: request already answered")
	r.once.Do(func() {
		err = writeLine(r.conn, Result{ID: r.Shown.ID, Outcome: outcome, Choice: choice})
		r.forget(r.conn)
	})
	return err
}

func writeLine(conn net.Conn, v any) error {
	line, err := json.Marshal(v)
	if err != nil {
		return err
	}
	_, err = conn.Write(append(line, '\n'))
	return err
}

// Client is the MCP side's end of a bridge.
type Client struct {
	socket, token string
}

// Dial checks that a bridge answers at socket and returns a client for it.
func Dial(socket, token string) (*Client, error) {
	if socket == "" || token == "" {
		return nil, errors.New("show: no bridge: ORCH_SHOW_SOCKET and ORCH_SHOW_TOKEN must both be set")
	}
	conn, err := net.Dial("unix", socket)
	if err != nil {
		return nil, fmt.Errorf("show: the bridge does not answer: %w", err)
	}
	_ = conn.Close()
	return &Client{socket: socket, token: token}, nil
}

// Show sends s and waits for the chat's answer: at once for a plain
// component, until the operator answers (or the wait ends) for one with
// Wait. When ctx ends first the connection is closed, which the chat reads
// as the call abandoned, and ctx's error is returned.
func (c *Client) Show(ctx context.Context, s Shown) (Result, error) {
	var d net.Dialer
	conn, err := d.DialContext(ctx, "unix", c.socket)
	if err != nil {
		return Result{}, fmt.Errorf("show: the bridge does not answer: %w", err)
	}
	defer func() { _ = conn.Close() }()
	if err := writeLine(conn, hello{Token: c.token, Show: s}); err != nil {
		return Result{}, fmt.Errorf("show: send: %w", err)
	}
	type answer struct {
		res Result
		err error
	}
	got := make(chan answer, 1)
	go func() {
		sc := bufio.NewScanner(conn)
		sc.Buffer(make([]byte, 0, 4096), MaxLineBytes)
		if !sc.Scan() {
			err := sc.Err()
			if err == nil {
				err = errors.New("the conversation closed the bridge")
			}
			got <- answer{err: fmt.Errorf("show: %w", err)}
			return
		}
		var res Result
		if err := json.Unmarshal(sc.Bytes(), &res); err != nil {
			got <- answer{err: fmt.Errorf("show: a reply that is not JSON: %w", err)}
			return
		}
		if res.Error != "" {
			got <- answer{err: fmt.Errorf("show: the chat refused it: %s", res.Error)}
			return
		}
		got <- answer{res: res}
	}()
	select {
	case a := <-got:
		return a.res, a.err
	case <-ctx.Done():
		_ = conn.Close()
		<-got
		return Result{}, ctx.Err()
	}
}
