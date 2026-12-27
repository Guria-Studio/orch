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
	"os"
	"os/exec"
	"slices"
	"sync"
	"syscall"
	"time"
)

// ProtocolVersion is the ACP major version the client speaks.
const ProtocolVersion = 1

// Client is one running agent process and its JSON-RPC connection.
type Client struct {
	cmd *exec.Cmd
	// runner is the folder a package runner was started in, nil for others.
	runner   *RunnerDir
	in       io.WriteCloser
	ownGroup bool

	mu           sync.Mutex
	onUpdate     func(json.RawMessage)
	onPermission func(PermissionRequest) string
	nextID       int
	pending      map[int]chan response
	closed       error
	done         chan struct{}
	exit         error // what Close's wait reported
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

	// local marks an error the client made up (the agent's output ended),
	// not one the agent sent; it reuses -32000 but is not an auth request.
	local bool
}

func (e *RPCError) Error() string { return fmt.Sprintf("acp error %d: %s", e.Code, e.Message) }

// AuthRequiredCode is ACP's JSON-RPC code for "authentication required".
const AuthRequiredCode = -32000

// ErrAuthRequired is what errors.Is matches when the agent answered a call
// (session/new, typically) with ACP's "authentication required" error.
var ErrAuthRequired = errors.New("acp: authentication required")

// Is makes an agent's -32000 answer match ErrAuthRequired; the code stays
// readable on the error through errors.As.
func (e *RPCError) Is(target error) bool {
	return target == ErrAuthRequired && e.Code == AuthRequiredCode && !e.local
}

// message is any JSON-RPC message on the wire.
type message struct {
	JSONRPC string           `json:"jsonrpc"`
	ID      *json.RawMessage `json:"id,omitempty"`
	Method  string           `json:"method,omitempty"`
	Params  json.RawMessage  `json:"params,omitempty"`
	Result  json.RawMessage  `json:"result,omitempty"`
	Error   *RPCError        `json:"error,omitempty"`
}

// StartOptions is the agent process to start.
type StartOptions struct {
	Argv   []string
	Dir    string
	Env    []string  // nil inherits
	Stderr io.Writer // nil discards
	// SameGroup keeps the agent in the caller's process group: orch's
	// bridge runs under the engine, which stops a task by signalling the
	// bridge's whole group, and an agent in a group of its own would outlive
	// it. Otherwise (a desktop chat) the agent gets its own group, which
	// Close stops whole.
	SameGroup bool
	// RunnerDir is the folder the engine made for a package runner to start
	// in; "" and the client makes and removes its own.
	RunnerDir string
}

// Start runs the agent under ctx — cancelling it stops the agent — and
// connects to it. A package runner starts in a folder of orch's, not in Dir,
// which Close removes: the session is what names the folder to work in.
func Start(ctx context.Context, o StartOptions) (*Client, error) {
	if len(o.Argv) == 0 {
		return nil, errors.New("acp: no agent command")
	}
	cmd := exec.CommandContext(ctx, o.Argv[0], o.Argv[1:]...) // #nosec G204 G702 -- the agent command the operator configured or the ACP registry names, exec'd without a shell like every provider's argv
	cmd.Dir = o.Dir
	cmd.Env = o.Env
	cmd.Stderr = o.Stderr
	if !o.SameGroup {
		cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	}
	c := &Client{cmd: cmd, ownGroup: !o.SameGroup, pending: map[int]chan response{}, done: make(chan struct{})}
	cmd.Cancel = func() error { return c.signal(syscall.SIGKILL) }
	cmd.WaitDelay = 5 * time.Second
	in, err := cmd.StdinPipe()
	if err != nil {
		return nil, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, err
	}
	if PackageRunner(o.Argv) {
		if o.RunnerDir != "" {
			c.runner, err = OpenRunnerDir(o.RunnerDir)
		} else {
			c.runner, err = NewRunnerDir()
		}
		if err != nil {
			return nil, fmt.Errorf("acp: a folder to start %s in: %w", o.Argv[0], err)
		}
		cmd.Dir, cmd.ExtraFiles = c.runner.Path, []*os.File{c.runner.Lock()}
		if cmd.Env != nil {
			cmd.Env = append(slices.Clip(cmd.Env), "PWD="+c.runner.Path)
		}
	}
	if err := cmd.Start(); err != nil {
		c.closeRunner()
		return nil, fmt.Errorf("acp: starting %s: %w", o.Argv[0], err)
	}
	c.in = in
	go c.read(out)
	return c, nil
}

// signal sends sig to the agent's group when it has its own, else to the
// agent alone.
func (c *Client) signal(sig syscall.Signal) error {
	if c.cmd.Process == nil {
		return nil
	}
	if c.ownGroup {
		return syscall.Kill(-c.cmd.Process.Pid, sig)
	}
	return c.cmd.Process.Signal(sig)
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

// Done is closed once the agent's output has ended: it exited (or closed
// its stdout), whether or not Close was called. Nothing more comes from it;
// Close still reaps the process, and is the only wait on it.
func (c *Client) Done() <-chan struct{} { return c.done }

// Exit is how the agent's process ended as Close's wait saw it: nil for a
// clean exit, or before Close returned; else an *exec.ExitError ("exit
// status 3", "signal: killed"). An agent Close stopped ended by its signal.
func (c *Client) Exit() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.exit
}

func (c *Client) closeRunner() {
	if c.runner != nil {
		c.runner.Close()
	}
}

// Close ends the agent's process group and waits for it.
func (c *Client) Close() error {
	_ = c.in.Close()
	_ = c.signal(syscall.SIGTERM)
	<-c.done
	err := c.cmd.Wait()
	c.closeRunner()
	c.mu.Lock()
	c.exit = err
	c.mu.Unlock()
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
		ch <- response{Err: &RPCError{Code: -32000, Message: err.Error(), local: true}}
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
		if err := json.Unmarshal(m.Params, &req); err != nil {
			// Unreadable params are the agent's bug: say so, rather than
			// decide on a request nobody could read.
			reply.Error = &RPCError{Code: -32602, Message: "invalid params: " + err.Error()}
			_ = c.write(reply)
			return
		}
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
