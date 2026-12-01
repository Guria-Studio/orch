// Package acp is a client for the Agent Client Protocol
// (https://agentclientprotocol.com): JSON-RPC 2.0 over an agent's stdin and
// stdout, one message per line. It starts an agent, opens a session, sends a
// prompt and reports the session's updates as they stream. orch uses it to run
// a task on any ACP agent (orch acp run); a desktop chat can use it the same
// way.
//
// The client advertises no file-system or terminal capability, so the agent
// does its own reads, writes and commands; requests it sends for them anyway
// are refused as unknown methods.
package acp

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os/exec"
	"sync"
	"syscall"
)

// ProtocolVersion is the ACP major version the client speaks.
const ProtocolVersion = 1

// Client is one running agent process and its JSON-RPC connection.
type Client struct {
	cmd *exec.Cmd
	in  io.WriteCloser

	mu           sync.Mutex
	onUpdate     func(json.RawMessage)
	onPermission func(PermissionRequest) string
	nextID       int
	pending      map[int]chan response
	closed       error
	done         chan struct{}
	writeMu      sync.Mutex
}

type response struct {
	Result json.RawMessage
	Err    *RPCError
}

// RPCError is a JSON-RPC error object.
type RPCError struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

func (e *RPCError) Error() string { return fmt.Sprintf("acp error %d: %s", e.Code, e.Message) }

// message is any JSON-RPC message on the wire.
type message struct {
	JSONRPC string           `json:"jsonrpc"`
	ID      *json.RawMessage `json:"id,omitempty"`
	Method  string           `json:"method,omitempty"`
	Params  json.RawMessage  `json:"params,omitempty"`
	Result  json.RawMessage  `json:"result,omitempty"`
	Error   *RPCError        `json:"error,omitempty"`
}

// Start runs argv in dir with env (nil inherits) and connects to it. Its
// stderr goes to stderr (nil discards). The process gets its own process
// group, so Close can stop whatever it started.
func Start(argv []string, dir string, env []string, stderr io.Writer) (*Client, error) {
	if len(argv) == 0 {
		return nil, errors.New("acp: no agent command")
	}
	cmd := exec.Command(argv[0], argv[1:]...) // #nosec G204 G702 -- the agent command the operator configured or the ACP registry names, exec'd without a shell like every provider's argv
	cmd.Dir = dir
	cmd.Env = env
	cmd.Stderr = stderr
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("acp: starting %s: %w", argv[0], err)
	}
	c := &Client{cmd: cmd, in: in, pending: map[int]chan response{}, done: make(chan struct{})}
	go c.read(out)
	return c, nil
}

// OnUpdate sets the handler that receives every session/update
// notification's params, raw. Safe to call while the agent runs.
func (c *Client) OnUpdate(f func(json.RawMessage)) {
	c.mu.Lock()
	c.onUpdate = f
	c.mu.Unlock()
}

// OnPermission sets the handler that picks the option to answer a
// session/request_permission with; "" cancels the request. Without one,
// every request is cancelled.
func (c *Client) OnPermission(f func(PermissionRequest) string) {
	c.mu.Lock()
	c.onPermission = f
	c.mu.Unlock()
}

func (c *Client) handlers() (func(json.RawMessage), func(PermissionRequest) string) {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.onUpdate, c.onPermission
}

// Close ends the agent's process group and waits for it.
func (c *Client) Close() error {
	_ = c.in.Close()
	if c.cmd.Process != nil {
		_ = syscall.Kill(-c.cmd.Process.Pid, syscall.SIGTERM)
	}
	<-c.done
	err := c.cmd.Wait()
	var exit *exec.ExitError
	if errors.As(err, &exit) {
		return nil // stopped on purpose
	}
	return err
}

// Call sends a request and waits for its response.
func (c *Client) Call(ctx context.Context, method string, params, result any) error {
	c.mu.Lock()
	if c.closed != nil {
		c.mu.Unlock()
		return c.closed
	}
	id := c.nextID
	c.nextID++
	ch := make(chan response, 1)
	c.pending[id] = ch
	c.mu.Unlock()

	raw, err := json.Marshal(params)
	if err != nil {
		return err
	}
	idRaw := json.RawMessage(fmt.Sprint(id))
	if err := c.write(message{JSONRPC: "2.0", ID: &idRaw, Method: method, Params: raw}); err != nil {
		return err
	}
	select {
	case <-ctx.Done():
		c.mu.Lock()
		delete(c.pending, id)
		c.mu.Unlock()
		return ctx.Err()
	case r := <-ch:
		if r.Err != nil {
			return r.Err
		}
		if result != nil && len(r.Result) > 0 {
			return json.Unmarshal(r.Result, result)
		}
		return nil
	}
}

// Notify sends a notification (no response).
func (c *Client) Notify(method string, params any) error {
	raw, err := json.Marshal(params)
	if err != nil {
		return err
	}
	return c.write(message{JSONRPC: "2.0", Method: method, Params: raw})
}

func (c *Client) write(m message) error {
	b, err := json.Marshal(m)
	if err != nil {
		return err
	}
	c.writeMu.Lock()
	defer c.writeMu.Unlock()
	_, err = c.in.Write(append(b, '\n'))
	return err
}

// read dispatches every line the agent writes until its stdout closes.
func (c *Client) read(out io.Reader) {
	defer close(c.done)
	sc := bufio.NewScanner(out)
	sc.Buffer(make([]byte, 64*1024), 64*1024*1024) // a tool result can be large
	for sc.Scan() {
		var m message
		if json.Unmarshal(sc.Bytes(), &m) != nil {
			continue // not a JSON-RPC line; agents may log to stdout
		}
		switch {
		case m.Method != "" && m.ID != nil:
			go c.answer(m)
		case m.Method != "":
			if onUpdate, _ := c.handlers(); m.Method == "session/update" && onUpdate != nil {
				onUpdate(m.Params)
			}
		case m.ID != nil:
			var id int
			if json.Unmarshal(*m.ID, &id) != nil {
				continue
			}
			c.mu.Lock()
			ch := c.pending[id]
			delete(c.pending, id)
			c.mu.Unlock()
			if ch != nil {
				ch <- response{Result: m.Result, Err: m.Error}
			}
		}
	}
	err := sc.Err()
	if err == nil {
		err = errors.New("acp: the agent closed its output")
	}
	c.mu.Lock()
	c.closed = err
	for id, ch := range c.pending {
		ch <- response{Err: &RPCError{Code: -32000, Message: err.Error()}}
		delete(c.pending, id)
	}
	c.mu.Unlock()
}

// answer replies to a request the agent sent.
func (c *Client) answer(m message) {
	reply := message{JSONRPC: "2.0", ID: m.ID}
	switch m.Method {
	case "session/request_permission":
		var req PermissionRequest
		_ = json.Unmarshal(m.Params, &req)
		choice := ""
		if _, onPermission := c.handlers(); onPermission != nil {
			choice = onPermission(req)
		}
		outcome := map[string]any{"outcome": "cancelled"}
		if choice != "" {
			outcome = map[string]any{"outcome": "selected", "optionId": choice}
		}
		reply.Result, _ = json.Marshal(map[string]any{"outcome": outcome})
	default:
		reply.Error = &RPCError{Code: -32601, Message: "method not found: " + m.Method}
	}
	_ = c.write(reply)
}

// PermissionRequest is session/request_permission's params.
type PermissionRequest struct {
	SessionID string             `json:"sessionId"`
	Options   []PermissionOption `json:"options"`
	ToolCall  json.RawMessage    `json:"toolCall"`
}

// PermissionOption is one answer a permission request offers.
type PermissionOption struct {
	OptionID string `json:"optionId"`
	Name     string `json:"name"`
	Kind     string `json:"kind"` // allow_once, allow_always, reject_once, reject_always
}

// AllowOnce picks the request's allow_once option: the answer for an
// unattended run, where nobody is there to ask. A request that offers no
// allow_once is cancelled — allow_always would grant a lasting permission
// nobody decided.
func AllowOnce(req PermissionRequest) string {
	for _, o := range req.Options {
		if o.Kind == "allow_once" {
			return o.OptionID
		}
	}
	return ""
}
