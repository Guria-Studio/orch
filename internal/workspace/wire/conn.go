package wire

import (
	"bufio"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"
	"sync/atomic"
	"time"

	"github.com/Guria-Studio/orch/internal/telemetry/capture"
)

// Side says which end of the connection a Conn is. It only splits the
// channel numbers: each side numbers the streams it opens with its own
// parity, so the two never pick the same one.
type Side uint8

const (
	Client Side = iota // opens odd channels: 1, 3, 5…
	Daemon             // opens even channels: 2, 4, 6…
)

// Handler answers one incoming request. params is the request's raw params
// (nil when it sent none). A *workspace.Coded error reaches the caller as
// the same *workspace.Coded (errors.go). ctx ends when the caller cancels
// the call ($/cancel) or the connection closes.
type Handler func(ctx context.Context, params json.RawMessage) (any, error)

// NotifyHandler takes one incoming notification. It runs on the reader
// goroutine, in order with the DATA frames around it, so it must not block.
type NotifyHandler func(params json.RawMessage)

// message is one JSON-RPC 2.0 request, notification or response.
type message struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      *uint64         `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

// incoming is how a received message is decoded: every member stays raw,
// so that one sent as null ("error":null, "id":null) counts as present,
// which a typed field cannot tell from an absent one.
type incoming struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Method  json.RawMessage `json:"method"`
	Params  json.RawMessage `json:"params"`
	Result  json.RawMessage `json:"result"`
	Error   json.RawMessage `json:"error"`
}

type response struct {
	result json.RawMessage
	err    error
}

type cancelParams struct {
	ID uint64 `json:"id"`
}

// Conn is one protocol connection over a byte stream (the ssh session's
// stdio, or net.Pipe in tests), after the HELLOs were exchanged on it. One
// reader goroutine takes frames in; one writer goroutine sends them out of
// three priority queues (writer.go: control, interactive, bulk; channels
// round-robin inside one). Both end when the connection closes.
type Conn struct {
	rwc  io.ReadWriteCloser
	r    *bufio.Reader
	side Side

	w         *writer       // the priority writer (writer.go)
	pongs     chan Frame    // PING replies waiting for the writer (MaxPendingPongs)
	cancels   chan uint64   // ids of our cancelled calls, for $/cancel (MaxCallsInFlight)
	pings     chan uint64   // cap 1: the liveness PING's nonce, waiting for the writer (liveness.go)
	clock     Clock         // what liveness reads (Options.Clock)
	born      time.Time     // clock.Now() when the Conn was made
	lastFrame atomic.Int64  // when the last frame came in, as a time.Duration since born
	done      chan struct{} // closed once, by shutdown
	closeOnce sync.Once
	closeErr  error         // what closing rwc returned; set once, by shutdown
	msgSeq    atomic.Uint32 // RPC message numbers: every fragment of one message carries its number
	rs        reassembler   // the reader's messages in progress; touched by readFrames only
	base      context.Context
	cancel    context.CancelFunc

	mu         sync.Mutex
	closed     bool
	cause      error // why the connection ended; set once, by shutdown
	leaving    error // the reason GoAway gives; once set, it is the cause whatever ends the conn
	unaccepted int   // the peer's channels opened by DATA, not yet accepted
	nextCall   uint64
	pending    map[uint64]chan response      // our calls in flight: sent, not yet answered (MaxCallsInFlight)
	inflight   map[uint64]context.CancelFunc // the peer's calls we serve, until the reply is handed over (MaxCallsInFlight)
	handlers   map[string]Handler
	notifies   map[string]NotifyHandler
	nextChan   uint32
	streams    map[uint32]*Stream
	gone       map[uint32]bool   // the peer's channels we closed (Stream.Close): late DATA is dropped
	credits    map[uint32]uint32 // grants owed to the peer, per channel, until controlLoop sends them (credit.go)
	creditKick chan struct{}     // cap 1: credits has something to send

	// For tests: when set, handOver calls it between queueing an item and
	// waiting for it, to stand for a sender the scheduler left behind.
	afterEnqueue atomic.Pointer[func()]
}

// MaxCallsInFlight bounds calls both ways (arch 002, *Named caps*). A call
// is in flight on the calling side from the moment it is handed to the
// writer until its response arrives, even when its caller gave up (the
// handler may still run on the far side), and Call refuses the next one
// with remote.busy without sending it. On the serving side a request holds
// its place from the moment it is read until its reply is handed to the
// writer, which is always inside the caller's span; so a request past the
// bound means the peer does not count, and it is remote.protocol. A peer
// that sends requests and reads no replies thus costs at most this many
// handler goroutines.
const MaxCallsInFlight = 64

// NewConn starts a connection over rwc with the default Options. The caller
// must not read or write rwc afterwards; Close closes it.
func NewConn(rwc io.ReadWriteCloser, side Side) *Conn {
	return NewConnWith(rwc, side, Options{})
}

// NewConnWith is NewConn with opts. A Client side pings and watches for a
// dead link (liveness.go); a Daemon side only answers PINGs.
func NewConnWith(rwc io.ReadWriteCloser, side Side, opts Options) *Conn {
	clock := opts.Clock
	if clock == nil {
		clock = realClock{}
	}
	ctx, cancel := context.WithCancel(context.Background())
	c := &Conn{
		rwc:        rwc,
		r:          bufio.NewReaderSize(rwc, HeaderLen+MaxPayload),
		side:       side,
		pongs:      make(chan Frame, MaxPendingPongs),
		cancels:    make(chan uint64, MaxCallsInFlight),
		pings:      make(chan uint64, 1),
		clock:      clock,
		born:       clock.Now(),
		done:       make(chan struct{}),
		base:       ctx,
		cancel:     cancel,
		pending:    map[uint64]chan response{},
		inflight:   map[uint64]context.CancelFunc{},
		handlers:   map[string]Handler{},
		notifies:   map[string]NotifyHandler{},
		streams:    map[uint32]*Stream{},
		gone:       map[uint32]bool{},
		credits:    map[uint32]uint32{},
		creditKick: make(chan struct{}, 1),
	}
	if side == Client {
		c.nextChan = 1
	} else {
		c.nextChan = 2
	}
	c.w = newWriter(rwc, c.done, func() { c.shutdown(errOffline()) })
	go c.w.run()
	go c.controlLoop()
	go c.readLoop()
	if side == Client {
		// The ticker is made here, not in the goroutine, so a test that
		// advances its clock right after NewConnWith returns moves it.
		go c.livenessLoop(clock.NewTicker(PingInterval))
	}
	return c
}

// Handle registers h for incoming requests named method, replacing any
// earlier one. A request for a method with no handler gets -32601.
func (c *Conn) Handle(method string, h Handler) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.handlers[method] = h
}

// HandleNotify registers h for incoming notifications named method.
// Notifications with no handler are dropped.
func (c *Conn) HandleNotify(method string, h NotifyHandler) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.notifies[method] = h
}

// Done is closed when the connection is gone.
func (c *Conn) Done() <-chan struct{} { return c.done }

// Err is why the connection ended: nil while it is open, remote.offline
// after Close, a write failure or the peer hanging up, remote.protocol
// when the peer broke the protocol (a bad frame, a malformed message, too
// many streams opened at once), remote.timeout when the peer went silent
// for DeadAfter, and a GOAWAY's reason code when either end said GOAWAY.
func (c *Conn) Err() error {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.cause
}

// Close ends the connection: every pending call and every stream fails with
// remote.offline, handlers' contexts are cancelled and rwc is closed. It
// returns what closing rwc returned, whoever closed it (Close, or the
// reader or writer giving up), so every Close says the same.
func (c *Conn) Close() error {
	c.shutdown(errOffline())
	return c.closeErr // written inside closeOnce, which Do has waited for
}

// shutdown ends the connection once, failing pending calls and streams with
// cause (the first cause wins; later ones are ignored).
func (c *Conn) shutdown(cause error) {
	c.closeOnce.Do(func() {
		c.mu.Lock()
		c.closed = true
		if c.leaving != nil {
			cause = c.leaving // GoAway's reason wins over the hang-up it causes
		}
		c.cause = cause
		for id, ch := range c.pending {
			ch <- response{err: cause} // buffered: never blocks
			delete(c.pending, id)
		}
		streams := c.streams
		c.streams = map[uint32]*Stream{}
		c.unaccepted = 0
		c.mu.Unlock()
		for _, s := range streams {
			s.fail(cause)
		}
		c.cancel()
		close(c.done)
		c.closeErr = c.rwc.Close()
	})
}

// Call sends a request and waits for its response, decoding the result into
// result (unless result is nil). It returns the handler's *workspace.Coded
// refusal as one, remote.offline when the connection is or goes away,
// remote.busy without sending anything when MaxCallsInFlight calls are in
// flight, remote.protocol without sending anything when the request is over
// MaxMessage, and ctx's error when ctx ends first. A call that ctx ends after
// it was sent (or after its first fragment was) asks the far side to cancel
// it and stays in flight until the far side answers.
func (c *Conn) Call(ctx context.Context, method string, params, result any) error {
	p, err := marshalParams(params)
	if err != nil {
		return err
	}
	ch := make(chan response, 1)
	c.mu.Lock()
	if c.closed {
		cause := c.cause
		c.mu.Unlock()
		return cause
	}
	if len(c.pending) >= MaxCallsInFlight {
		c.mu.Unlock()
		return errBusy()
	}
	c.nextCall++
	id := c.nextCall
	c.pending[id] = ch
	c.mu.Unlock()

	// The handoff to the writer waits on ctx too: a writer stuck on a peer
	// that stopped reading must not hold a cancelled call. A request that
	// was never handed over is not in flight.
	if started, err := c.sendMessageCtx(ctx, message{JSONRPC: "2.0", ID: &id, Method: method, Params: p}); err != nil {
		if !started {
			c.forget(id)
			return err
		}
		// Part of it went out and the rest follows in the background, so the
		// far side will run it: it stays in flight until answered, like a
		// call cancelled after it was sent. The $/cancel is Control, so it
		// reaches the far side before the request's last fragment and does
		// nothing there: the handler runs to its end.
		select {
		case c.cancels <- id:
		default:
		}
		return err
	}
	select {
	case r := <-ch:
		if r.err != nil {
			return r.err
		}
		if result == nil || len(r.result) == 0 {
			return nil
		}
		if err := json.Unmarshal(r.result, result); err != nil {
			return fmt.Errorf("wire: decode %s result: %w", method, err)
		}
		return nil
	case <-ctx.Done():
		// The $/cancel goes out from controlLoop: the writer may be stuck,
		// and the caller returns now either way. The queue never blocks;
		// when it is full the far side's handler just runs to its end. The
		// call keeps its place in pending: its late response (into ch,
		// buffered) frees it.
		select {
		case c.cancels <- id:
		default:
		}
		return ctx.Err()
	}
}

func (c *Conn) forget(id uint64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	delete(c.pending, id)
}

// Notify sends a notification: a request with no id and no response.
func (c *Conn) Notify(method string, params any) error {
	p, err := marshalParams(params)
	if err != nil {
		return err
	}
	return c.sendMessage(message{JSONRPC: "2.0", Method: method, Params: p})
}

func marshalParams(params any) (json.RawMessage, error) {
	if params == nil {
		return nil, nil
	}
	b, err := json.Marshal(params)
	if err != nil {
		return nil, fmt.Errorf("wire: encode params: %w", err)
	}
	return b, nil
}

// sendMessage sends m in as many RPC frames as it takes (fragments). A
// message over MaxMessage is refused with remote.protocol, unsent.
func (c *Conn) sendMessage(m message) error {
	_, err := c.sendMessageCtx(context.Background(), m)
	return err
}

// sendMessageCtx is sendMessage that gives up when ctx ends before the
// writer takes the message's first frame. started says whether any frame
// was taken: a message whose ctx ends after its first fragment stays queued
// and the writer finishes it, because the far side holds that fragment
// against its reassembly budget until the last one comes.
//
// A message under InteractiveBelow bytes is Interactive, a larger one Bulk
// (control says Control: $/cancel). Every fragmented message waits in one
// lane, so the fragments of one go out back to back with respect to any
// other fragmented message (a message in one frame may pass between them)
// and the far side never holds more than one partial message from a
// conforming peer.
func (c *Conn) sendMessageCtx(ctx context.Context, m message) (started bool, err error) {
	return c.sendMessageAs(ctx, m, false)
}

func (c *Conn) sendMessageAs(ctx context.Context, m message, control bool) (started bool, err error) {
	b, err := json.Marshal(m)
	if err != nil {
		return false, fmt.Errorf("wire: encode message: %w", err)
	}
	frames, err := fragments(c.msgSeq.Add(1), b)
	if err != nil {
		return false, err
	}
	encoded := make([][]byte, len(frames))
	for i, f := range frames {
		if encoded[i], err = AppendFrame(make([]byte, 0, HeaderLen+len(f.Payload)), f); err != nil {
			return false, err
		}
	}
	p, lane := Bulk, laneFor(len(frames))
	switch {
	case control:
		p, lane = Control, laneControl
	case len(b) < InteractiveBelow:
		p = Interactive
	}
	return c.handOver(ctx, p, lane, encoded)
}

// sendFrame queues one frame in lane of priority p and returns once the
// writer has taken it, so frames handed over by one goroutine go out in that
// order whatever their queues. It gives up when ctx ends first.
func (c *Conn) sendFrame(ctx context.Context, p Priority, lane uint64, f Frame) error {
	b, err := AppendFrame(make([]byte, 0, HeaderLen+len(f.Payload)), f)
	if err != nil {
		return err
	}
	_, err = c.handOver(ctx, p, lane, [][]byte{b})
	return err
}

// send hands over one frame that is not a stream's DATA nor part of a
// message: the control types go in the control queue, anything else in
// the interactive one.
func (c *Conn) send(f Frame) error {
	p := Interactive
	switch f.Type {
	case TypePing, TypePong, TypeCredit, TypeGoaway:
		p = Control
	}
	return c.sendFrame(context.Background(), p, laneControl, f)
}

// handOver queues frames as one item and waits until the writer has taken
// the last of them. When ctx ends first the item is withdrawn if none of it
// went out (started false); otherwise it stays queued and the writer sends
// the rest, and started is true.
func (c *Conn) handOver(ctx context.Context, p Priority, lane uint64, frames [][]byte) (started bool, err error) {
	select {
	case <-c.done:
		return false, c.Err()
	default:
	}
	if err := ctx.Err(); err != nil {
		return false, err
	}
	it := c.w.enqueue(p, lane, frames)
	if f := c.afterEnqueue.Load(); f != nil {
		(*f)()
	}
	select {
	case <-it.done:
		return true, nil
	case <-c.done:
		// The writer may have taken the item before the connection went (the
		// peer read it and hung up): taken is handed over, as the select
		// would have said had it seen it.done first. Both can be ready at
		// once, and select picks at random.
		if !c.w.withdraw(p, it) {
			return false, c.Err()
		}
		select {
		case <-it.done:
			return true, nil
		default:
			return true, c.Err()
		}
	case <-ctx.Done():
		if !c.w.withdraw(p, it) {
			return false, ctx.Err()
		}
		select {
		case <-it.done:
			return true, nil // taken whole while ctx ended
		default:
			return true, ctx.Err()
		}
	}
}

// MaxPendingPongs is how many PONGs may wait for the writer. The reader
// queues each PING's reply without blocking and drops PINGs past it, so a
// peer that sends PINGs but reads nothing costs a fixed amount of memory.
const MaxPendingPongs = 4

// controlLoop hands queued PINGs, PONGs, CREDIT grants and $/cancel
// notifications to the writer, one at a time: one goroutine for all of them,
// however many are owed.
func (c *Conn) controlLoop() {
	for {
		var err error
		select {
		case n := <-c.pings:
			err = c.send(Frame{Type: TypePing, Payload: Uint64Payload(n)})
		case f := <-c.pongs:
			err = c.send(f)
		case <-c.creditKick:
			err = c.sendCredits()
		case id := <-c.cancels:
			p, _ := marshalParams(cancelParams{ID: id}) // a struct of one uint64 always encodes
			_, err = c.sendMessageAs(context.Background(),
				message{JSONRPC: "2.0", Method: MethodCancel, Params: p}, true)
		case <-c.done:
			return
		}
		if err != nil { // only once the connection is gone
			return
		}
	}
}

// readLoop takes frames until the stream ends or the peer breaks the
// protocol; either closes the connection, with the reason kept in Err. It
// never waits on the writer (a reply it owes goes out from its own
// goroutine): over a synchronous pipe, a reader blocked on its writer while
// the far side does the same would deadlock.
func (c *Conn) readLoop() {
	c.shutdown(c.readFrames())
}

// readFrames returns why reading stopped: remote.protocol for a peer that
// broke the protocol, remote.offline for one that hung up, and a GOAWAY's
// reason (goawayCause) for one that said GOAWAY.
func (c *Conn) readFrames() error {
	for {
		f, err := ReadFrame(c.r)
		if err != nil {
			if IsProtocol(err) {
				return err
			}
			return errOffline()
		}
		c.noteFrame() // any frame at all keeps the link alive
		switch f.Type {
		case TypeRPC:
			msg, whole, err := c.rs.add(f)
			if err != nil {
				return err
			}
			if !whole {
				continue // more fragments of this message to come
			}
			if err := c.takeMessage(msg); err != nil {
				return err
			}
		case TypeData:
			off, p, err := ParseData(f.Payload)
			if err != nil {
				return err
			}
			if err := c.deliver(f.ID, off, p); err != nil {
				return err
			}
		case TypePing:
			// Never wait here: a full queue means the peer is not reading
			// its PONGs, and the PING is dropped.
			select {
			case c.pongs <- Frame{Type: TypePong, ID: f.ID, Payload: f.Payload}:
			default:
			}
		case TypeCredit:
			if err := c.takeCredit(f.ID, f.Payload); err != nil {
				return err
			}
		case TypeGoaway:
			return goawayCause(f.Payload)
		case TypeHello, TypeAuth:
			return errProtocol() // both come once, before NewConn
		default: // PONG: noteFrame above was all it is for
		}
	}
}

// msgKind is what a valid JSON-RPC 2.0 message is.
type msgKind uint8

const (
	kindRequest msgKind = iota + 1
	kindNotification
	kindResponse
)

// decoded is a validated JSON-RPC 2.0 message.
type decoded struct {
	kind   msgKind
	id     uint64
	method string
	params json.RawMessage
	result json.RawMessage
	err    *rpcError // a response's error; nil for a result
}

// decodeMessage validates one RPC payload as a JSON-RPC 2.0 object before
// anything acts on it: jsonrpc "2.0"; a request or notification has a
// non-empty string method and neither result nor error, and a request's id
// is a number; a response has a number id, no method or params, and exactly
// one of result and error (null counts as present), its error an object with
// an integer code and a string message, and a refusal's (-32001) data
// carrying its code. Anything else is remote.protocol.
func decodeMessage(payload []byte) (decoded, error) {
	var m incoming
	if err := json.Unmarshal(payload, &m); err != nil || m.JSONRPC != "2.0" {
		return decoded{}, errProtocol()
	}
	var d decoded
	hasID := len(m.ID) > 0
	if hasID {
		var id *uint64
		if err := json.Unmarshal(m.ID, &id); err != nil || id == nil {
			return decoded{}, errProtocol()
		}
		d.id = *id
	}
	if len(m.Method) > 0 {
		if err := json.Unmarshal(m.Method, &d.method); err != nil || d.method == "" ||
			len(m.Result) > 0 || len(m.Error) > 0 {
			return decoded{}, errProtocol()
		}
		d.params = m.Params
		d.kind = kindNotification
		if hasID {
			d.kind = kindRequest
		}
		return d, nil
	}
	if !hasID || len(m.Params) > 0 || (len(m.Result) > 0) == (len(m.Error) > 0) {
		return decoded{}, errProtocol()
	}
	d.kind = kindResponse
	if len(m.Error) == 0 {
		d.result = m.Result
		return d, nil
	}
	rerr, ok := decodeError(m.Error)
	if !ok {
		return decoded{}, errProtocol()
	}
	d.err = rerr
	return d, nil
}

// decodeError reads a response's error object; ok is false when it is not
// one (null, not an object, code or message missing or of the wrong type,
// or a refusal without its code).
func decodeError(raw json.RawMessage) (*rpcError, bool) {
	var e struct {
		Code    *int            `json:"code"`
		Message *string         `json:"message"`
		Data    json.RawMessage `json:"data"`
	}
	if err := json.Unmarshal(raw, &e); err != nil || e.Code == nil || e.Message == nil {
		return nil, false
	}
	r := &rpcError{Code: *e.Code, Message: *e.Message}
	if r.Code != CodeRefused {
		return r, true // data, if any, is free-form for other errors
	}
	if err := json.Unmarshal(e.Data, &r.Data); err != nil || r.Data == nil || r.Data.Code == "" {
		return nil, false
	}
	return r, true
}

// takeMessage handles one RPC payload. A message that decodeMessage refuses,
// or a request past MaxCallsInFlight or reusing an id in flight, is
// remote.protocol: it never runs a handler nor completes a pending call.
func (c *Conn) takeMessage(payload []byte) error {
	d, err := decodeMessage(payload)
	if err != nil {
		return err
	}
	switch d.kind {
	case kindRequest:
		return c.serve(d.id, d.method, d.params)
	case kindNotification:
		if d.method == MethodCancel {
			var p cancelParams
			if json.Unmarshal(d.params, &p) == nil {
				c.mu.Lock()
				cancel := c.inflight[p.ID]
				c.mu.Unlock()
				if cancel != nil {
					cancel()
				}
			}
			return nil
		}
		c.mu.Lock()
		h := c.notifies[d.method]
		c.mu.Unlock()
		if h != nil {
			h(d.params)
		}
		return nil
	default: // kindResponse
		c.mu.Lock()
		ch := c.pending[d.id]
		delete(c.pending, d.id)
		c.mu.Unlock()
		if ch == nil {
			return nil // a call that was never sent, or already answered
		}
		if d.err != nil {
			ch <- response{err: fromRPCError(d.err)} // buffered: never blocks
		} else {
			ch <- response{result: d.result}
		}
		return nil
	}
}

// serve runs the handler for one incoming request on its own goroutine and
// sends its response. The request holds its place in inflight until the
// response is handed to the writer, so a peer that reads no replies cannot
// make it start more than MaxCallsInFlight goroutines: one request past that,
// or one reusing an id still in flight, is remote.protocol.
func (c *Conn) serve(id uint64, method string, params json.RawMessage) error {
	c.mu.Lock()
	if _, dup := c.inflight[id]; dup || len(c.inflight) >= MaxCallsInFlight {
		c.mu.Unlock()
		return errProtocol()
	}
	ctx, cancel := context.WithCancel(c.base)
	h := c.handlers[method]
	c.inflight[id] = cancel
	c.mu.Unlock()
	go func() {
		defer func() {
			c.mu.Lock()
			delete(c.inflight, id)
			c.mu.Unlock()
			cancel()
		}()
		reply := message{JSONRPC: "2.0", ID: &id}
		if h == nil {
			reply.Error = &rpcError{Code: CodeMethodNotFound, Message: "no method " + method}
		} else if result, err := runHandler(ctx, h, params); err != nil {
			reply.Error = toRPCError(err)
		} else if b, err := json.Marshal(result); err != nil {
			reply.Error = &rpcError{Code: CodeInternal, Message: "encode result: " + err.Error()}
		} else {
			reply.Result = b
		}
		if err := c.sendMessage(reply); err != nil && !IsOffline(err) {
			// The answer is over MaxMessage: the caller gets that refusal
			// (remote.protocol) rather than waiting forever.
			_ = c.sendMessage(message{JSONRPC: "2.0", ID: &id, Error: toRPCError(err)})
		}
	}()
	return nil
}

func runHandler(ctx context.Context, h Handler, params json.RawMessage) (result any, err error) {
	defer func() {
		if r := recover(); r != nil {
			capture.Panic(r)
			err = &Error{Code: CodeInternal, Message: fmt.Sprintf("handler panicked: %v", r)}
		}
	}()
	return h(ctx, params)
}

// Chunk is a run of a stream's bytes and where it starts in the stream.
type Chunk struct {
	Offset uint64
	Data   []byte
}

// ErrStreamClosed is what Recv and Send return after the stream's own Close.
var ErrStreamClosed = errors.New("wire: stream closed")

// Stream is one numbered channel of DATA frames, both ways. The side that
// opens it (OpenStream) sends its number to the other in a call's result,
// and the other takes it with AcceptStream. Chunks arrive in the order sent,
// each with its offset.
type Stream struct {
	c  *Conn
	id uint32

	accepted bool // the peer's channel was taken with AcceptStream (guarded by c.mu)

	mu     sync.Mutex
	queue  []Chunk
	queued int           // bytes in queue, at most MaxStreamBuffer
	err    error         // set once: ErrStreamClosed, ErrStreamOverflow or the conn's cause
	signal chan struct{} // cap 1: something was queued or err was set
	next   uint64        // Write's next offset
	pri    Priority      // the writer queue its DATA waits in: Interactive unless SetPriority

	// Flow control (credit.go).
	credit     int64         // bytes this side may still send: StreamWindow, less what went out, plus grants
	creditWake chan struct{} // closed and replaced when credit or err changes: wakes writers in reserve
	taken      int           // bytes Recv handed out that the consumer has not marked Consumed
	unacked    int           // bytes consumed and not yet granted (below CreditBatch)
}

// Receive budget. Credits keep a conforming sender within StreamWindow of
// what the consumer handed on; the receive budget is what the receiving side
// still holds against a peer that ignores them. MaxStreamBuffer is four
// windows, so a conforming peer never reaches it. A stream holds at most
// MaxStreamBuffer bytes not yet taken by
// Recv, in at most MaxStreamChunks chunks (so empty or tiny DATA frames
// cannot pile up under the byte budget), and DATA may open at most
// MaxUnaccepted of the peer's channels before AcceptStream takes them.
//
// Overflow policy: a stream whose buffer would pass either bound drops
// what it held and fails with ErrStreamOverflow (its later DATA is ignored),
// so one stuck reader costs its own stream, not the connection. The stream
// stays registered, empty, until its own Close: an overflowed channel not
// yet accepted keeps its MaxUnaccepted place (AcceptStream then hands it
// over failed), so overflowing fresh channels one after another cannot grow
// the connection's state. DATA opening one channel more than MaxUnaccepted
// is a protocol break: it closes the connection with remote.protocol.
const (
	MaxStreamBuffer = 1 << 20
	MaxStreamChunks = 4096
	MaxUnaccepted   = 16
)

// ErrStreamOverflow is what Recv and Send return once a stream's receive
// buffer overflowed (MaxStreamBuffer).
var ErrStreamOverflow = errors.New("wire: stream receive buffer overflowed")

func newStream(c *Conn, id uint32) *Stream {
	return &Stream{c: c, id: id, signal: make(chan struct{}, 1), pri: Interactive,
		credit: StreamWindow, creditWake: make(chan struct{})}
}

// ID is the stream's channel number.
func (s *Stream) ID() uint32 { return s.id }

// SetPriority picks the writer queue the stream's DATA waits in: Interactive
// (the default: a terminal, whose echo a person waits on) or Bulk (agent and
// run output). Control is for the connection's own frames and is taken as
// Interactive here.
func (s *Stream) SetPriority(p Priority) {
	if p != Bulk {
		p = Interactive
	}
	s.mu.Lock()
	s.pri = p
	s.mu.Unlock()
}

func (c *Conn) own(ch uint32) bool {
	return (ch%2 == 1) == (c.side == Client)
}

// OpenStream allocates a channel this side numbers and registers it.
func (c *Conn) OpenStream() (*Stream, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return nil, c.cause
	}
	id := c.nextChan
	c.nextChan += 2
	s := newStream(c, id)
	c.streams[id] = s
	return s, nil
}

// AcceptStream takes the peer's channel ch (a number the peer's OpenStream
// gave and sent in a result). DATA that arrived for it before is kept.
func (c *Conn) AcceptStream(ch uint32) (*Stream, error) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.closed {
		return nil, c.cause
	}
	if ch == 0 || c.own(ch) || c.gone[ch] {
		return nil, fmt.Errorf("wire: channel %d is not the peer's open stream", ch)
	}
	if s := c.streams[ch]; s != nil {
		if !s.accepted {
			s.accepted = true
			c.unaccepted--
		}
		return s, nil
	}
	s := newStream(c, ch)
	s.accepted = true
	c.streams[ch] = s
	return s, nil
}

// deliver queues DATA for channel ch. DATA for one of the peer's channels
// not yet accepted opens it, so nothing sent before AcceptStream is lost;
// DATA for a channel closed here, or one of ours never opened, is dropped.
// It returns remote.protocol when the DATA would open a channel past
// MaxUnaccepted; a stream past MaxStreamBuffer fails on its own.
func (c *Conn) deliver(ch uint32, off uint64, p []byte) error {
	c.mu.Lock()
	s := c.streams[ch]
	if s == nil {
		if ch == 0 || c.own(ch) || c.gone[ch] || c.closed {
			c.mu.Unlock()
			return nil
		}
		if c.unaccepted >= MaxUnaccepted {
			c.mu.Unlock()
			return errProtocol()
		}
		s = newStream(c, ch)
		c.streams[ch] = s
		c.unaccepted++
	}
	c.mu.Unlock()
	s.mu.Lock()
	if s.err == nil {
		if s.queued+len(p) > MaxStreamBuffer || len(s.queue) >= MaxStreamChunks {
			s.queue, s.queued, s.err = nil, 0, ErrStreamOverflow
		} else {
			s.queue = append(s.queue, Chunk{Offset: off, Data: p})
			s.queued += len(p)
		}
	}
	s.mu.Unlock()
	s.wake()
	return nil
}

// drop unregisters s (its own Close): later DATA for its channel is ignored.
// Only Close retires a peer's channel into gone, and only a channel this
// side accepted or a stream it opened can be closed, so gone grows with this
// side's own AcceptStream calls, never with what the peer sends.
func (c *Conn) drop(s *Stream) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.streams[s.id] == s {
		delete(c.streams, s.id)
		if !c.own(s.id) && !s.accepted {
			c.unaccepted--
		}
	}
	if !c.own(s.id) {
		c.gone[s.id] = true
	}
}

func (s *Stream) wake() {
	select {
	case s.signal <- struct{}{}:
	default:
	}
}

func (s *Stream) fail(err error) {
	s.mu.Lock()
	if s.err == nil {
		s.err = err
		s.wakeWriters()
	}
	s.mu.Unlock()
	s.wake()
}

// Recv returns the stream's next chunk. After the connection closes it
// still hands over what had arrived, then returns the connection's Err;
// after the stream's own Close it returns ErrStreamClosed, and after an
// overflow ErrStreamOverflow.
func (s *Stream) Recv(ctx context.Context) (Chunk, error) {
	for {
		s.mu.Lock()
		if errors.Is(s.err, ErrStreamClosed) {
			s.mu.Unlock()
			return Chunk{}, ErrStreamClosed
		}
		if len(s.queue) > 0 {
			ch := s.queue[0]
			s.queue[0] = Chunk{}
			s.queue = s.queue[1:]
			s.queued -= len(ch.Data)
			s.taken += len(ch.Data) // owed back to the sender once Consumed
			s.mu.Unlock()
			return ch, nil
		}
		err := s.err
		s.mu.Unlock()
		if err != nil {
			return Chunk{}, err
		}
		select {
		case <-s.signal:
		case <-ctx.Done():
			return Chunk{}, ctx.Err()
		}
	}
}

// Send sends p as stream bytes starting at offset, in frames of at most
// MaxDataChunk bytes, and moves Write's next offset past them.
func (s *Stream) Send(offset uint64, p []byte) error {
	return s.SendCtx(context.Background(), offset, p)
}

// SendCtx is Send that gives up when ctx ends before the writer takes the
// next frame (a writer stuck on a peer that stopped reading must not hold
// the caller). Frames already handed over stay sent: Write's next offset
// moves past them, whatever SendCtx returns.
func (s *Stream) SendCtx(ctx context.Context, offset uint64, p []byte) error {
	_, err := s.sendFrames(ctx, offset, p)
	return err
}

// sendFrames hands p to the writer in DATA frames from offset and returns
// how many bytes it handed over. Each frame first waits for credit (reserve,
// credit.go), outside the writer, so a channel at zero credit holds only
// this goroutine; a frame then carries at most what credit allows. An empty
// p still sends one offset-only frame, which costs no credit.
func (s *Stream) sendFrames(ctx context.Context, offset uint64, p []byte) (int, error) {
	s.mu.Lock()
	err, pri := s.err, s.pri
	s.mu.Unlock()
	if err != nil {
		return 0, err
	}
	sent := 0
	defer func() {
		s.mu.Lock()
		s.next = offset
		s.mu.Unlock()
	}()
	for {
		n := min(len(p), MaxDataChunk)
		if n > 0 {
			if n, err = s.reserve(ctx, n); err != nil {
				return sent, err
			}
		}
		b, err := AppendFrame(make([]byte, 0, HeaderLen+dataHeader+n), Frame{Type: TypeData, ID: s.id, Payload: DataPayload(offset, p[:n])})
		if err != nil {
			s.refund(n)
			return sent, err
		}
		if started, err := s.c.handOver(ctx, pri, uint64(s.id), [][]byte{b}); err != nil {
			if !started {
				s.refund(n) // the frame never went out
			}
			return sent, err
		}
		offset += uint64(n) // #nosec G115 -- n is at most MaxDataChunk
		sent += n
		p = p[n:]
		if len(p) == 0 {
			return sent, nil
		}
	}
}

// Write sends p at the stream's next offset (0 for a fresh stream, or
// where the last Send ended).
func (s *Stream) Write(p []byte) (int, error) {
	return s.WriteCtx(context.Background(), p)
}

// WriteCtx is Write that gives up when ctx ends before the writer takes
// the next frame (SendCtx). It returns how many bytes were handed over.
// Concurrent writes on one stream may interleave their frames: a caller
// that needs each write whole serialises them.
func (s *Stream) WriteCtx(ctx context.Context, p []byte) (int, error) {
	s.mu.Lock()
	off := s.next
	s.mu.Unlock()
	return s.sendFrames(ctx, off, p)
}

// Close stops the stream on this side: queued chunks are dropped and DATA
// that still arrives for it is ignored. The far side learns that a stream
// ended from its method's own notification (term.exit), not from here.
func (s *Stream) Close() error {
	s.c.drop(s)
	s.mu.Lock()
	s.queue, s.queued = nil, 0
	s.err = ErrStreamClosed
	s.wakeWriters() // a writer waiting for credit returns ErrStreamClosed
	s.mu.Unlock()
	s.wake()
	return nil
}
