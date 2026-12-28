package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	pathpkg "path"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/local"
	"github.com/Guria-Studio/orch/internal/workspace/remote"
	"github.com/Guria-Studio/orch/internal/workspace/sshx"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// Servers are the saved servers and their connections (bound as a service;
// arch 002, C9). A server is saved by its ssh target, which is checked for
// syntax only; Connect keeps one remote.Link per server (the connect
// sequence of F5.7.T1, the reconnect of T2, the upgrade question of T3), and
// every state the Link publishes reaches the page as a "server" event, in
// order. desktop.json keeps the list and the remote tabs (settings.go);
// ~/.ssh is never read or written here: ssh reads it.
type Servers struct {
	projects *Projects
	// transport is the sessions of a connect to a target (the system ssh in
	// production, a dialer in tests); nil in a build without one, where
	// Connect is refused.
	transport func(target string) remote.Transport
	// binaries are the server builds the app carries; nil when the
	// transport reaches daemons that are installed already (tests).
	binaries remote.BinarySource
	clock    remote.Clock // the connect and reconnect timers; nil is the wall clock
	jitter   func() float64
	timeout  time.Duration    // connect deadline: dial, HELLO and host.info
	now      func() time.Time // the clock of states' times
	started  time.Time        // a server not dialed since is offline since then

	ctx      context.Context // ends with the service: every dial and connection
	cancel   context.CancelFunc
	wake     chan struct{} // cap 1: events are queued
	notified chan struct{} // closed when the notifier has returned

	mu        sync.Mutex
	emit      func(name string, data any)
	closed    bool
	conns     map[string]*conn           // by server id: its latest connection
	queue     []ServerInfo               // events not sent yet, in order
	platforms map[string]remote.Platform // what each server runs, as it last said
}

// connectTimeout is the connect deadline (arch 002, *Named caps*): from
// the dial to host.info. Prompts are excepted by the connect itself.
const connectTimeout = 30 * time.Second

// probeOnlyKey is the key of a session that can only probe: no install is
// ever called that (remote/connect.go has the same one).
const probeOnlyKey = "probe-only"

// conn is one server's connection, from Connect until Disconnect or Remove.
// Its fields but id, ctx, cancel and done are guarded by Servers.mu.
type conn struct {
	id      string
	st      remote.State // the last state the connection published
	entered time.Time    // when it entered st.State
	host    workspace.HostInfo
	lk      *remote.Link          // nil until the first connect succeeded
	up      *remote.UpgradeNeeded // the question the first connect ended with
	opts    remote.ConnectOptions // what Connect dialed with, for the answer
	// stopping is set when Disconnect, Remove or the shutdown ends it on
	// purpose: no error is recorded for that.
	stopping bool

	ctx    context.Context
	cancel context.CancelFunc // ends the dial or the connection
	done   chan struct{}      // closed when the first connect has returned
}

func (c *conn) ended() bool {
	select {
	case <-c.done:
		return true
	default:
		return false
	}
}

// ServerInfo is a saved server and the state of its connection, as List
// returns it and the "server" event carries it.
type ServerInfo struct {
	ID     string `json:"id"`     // 8 hex
	Target string `json:"target"` // the ssh target as typed
	Name   string `json:"name"`   // the display name
	// State is connecting | connected | reconnecting | offline.
	State string `json:"state"`
	// Step is dialing | authenticating | approving | probing | installing |
	// starting | attaching while connecting.
	Step        string  `json:"step"`
	Progress    float64 `json:"progress"`      // installing, 0..1
	URL         string  `json:"url,omitempty"` // approving (Tailscale check mode)
	LastContact string  `json:"lastContact"`   // RFC 3339 UTC; "" before any
	OS          string  `json:"os"`
	Arch        string  `json:"arch"`
	Home        string  `json:"home"`
	// Version is the orch the server's daemon runs (host.info; a dev build's
	// install key, dev-<sha12>, in place of "dev"), "" until it answered:
	// after a connect it is this app's (an older or newer daemon is replaced,
	// remote/upgrade.go), and the row shows it.
	Version string `json:"version,omitempty"`
	// Error, ErrorCode and Params say why it is offline, when it failed.
	Error     string             `json:"error,omitempty"`
	ErrorCode string             `json:"errorCode,omitempty"`
	Params    map[string]string  `json:"params,omitempty"`
	Upgrade   *UpgradeAsk        `json:"upgrade,omitempty"` // FR-14
	Notices   []workspace.Notice `json:"notices,omitempty"` // from host.info
}

// UpgradeAsk is the question a server of another build asks before its
// daemon is replaced (FR-14): the orch it runs, the one this app replaces it
// with, and the sessions it would end.
type UpgradeAsk struct {
	From     string              `json:"from"`
	To       string              `json:"to"`
	Sessions []workspace.Session `json:"sessions"`
}

// RemoteTab is a remote terminal or chat to reopen on launch (D21).
type RemoteTab struct {
	Server  string `json:"server"`
	Kind    string `json:"kind"` // terminal | chat
	Session string `json:"session"`
	Title   string `json:"title"`
	// Root is the server folder (its qualified root) a terminal was opened
	// in, "" for a home terminal. A folder's terminal reopens as that
	// folder's, and closing its tab ends it; a home terminal's only detaches.
	Root string `json:"root,omitempty"`
}

func init() { application.RegisterEvent[ServerInfo]("server") }

// serversOptions are what tests change; the zero value is production's
// except for the transport, which main.go gives (productionServers).
type serversOptions struct {
	emit           func(name string, data any)
	connectTimeout time.Duration
	now            func() time.Time
	// clock times the connect deadline and the reconnect backoff, jitter
	// spreads the backoff: tests inject both so nothing waits for real.
	clock  remote.Clock
	jitter func() float64
	// transport and binaries replace the dialer newServers wraps.
	transport func(target string) remote.Transport
	binaries  remote.BinarySource
}

// newServers is the service over the settings of projects. It reaches the
// servers through dialer (a daemon that is installed already: the pipe and
// exec dialers of the tests) or, when dialer is nil, through opts.transport.
// Its notifier runs until ServiceShutdown.
func newServers(projects *Projects, dialer sshx.Dialer, opts serversOptions) *Servers {
	if opts.connectTimeout <= 0 {
		opts.connectTimeout = connectTimeout
	}
	if opts.now == nil {
		opts.now = time.Now
	}
	if opts.transport == nil && dialer != nil {
		opts.transport = func(target string) remote.Transport { return dialerTransport{dialer, target} }
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := &Servers{
		projects: projects, transport: opts.transport, binaries: opts.binaries,
		clock: opts.clock, jitter: opts.jitter, timeout: opts.connectTimeout, now: opts.now, started: opts.now(),
		ctx: ctx, cancel: cancel, wake: make(chan struct{}, 1), notified: make(chan struct{}),
		emit: opts.emit, conns: map[string]*conn{}, platforms: map[string]remote.Platform{},
	}
	go s.notify()
	return s
}

// setEmit sets where "server" events go (main.go, once the app exists).
func (s *Servers) setEmit(emit func(name string, data any)) {
	s.mu.Lock()
	s.emit = emit
	s.mu.Unlock()
}

// notify sends the page the queued events, in the order the states were
// published. It is the only caller of emit, which runs with no lock held.
func (s *Servers) notify() {
	defer close(s.notified)
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-s.wake:
		}
		s.mu.Lock()
		out, emit := s.queue, s.emit
		s.queue = nil
		s.mu.Unlock()
		if emit == nil {
			continue
		}
		for _, info := range out {
			emit("server", info)
		}
	}
}

// enqueueLocked queues the state of srv for the page. A connecting or
// reconnecting step that follows one of the same kind replaces it (the
// progress of an upload is not a history); every other state is kept, so
// the page sees connecting, connected, reconnecting, connected in order.
// s.mu is held.
func (s *Servers) enqueueLocked(srv SavedServer) {
	info := s.infoLocked(srv)
	if n := len(s.queue); n > 0 && s.queue[n-1].ID == info.ID && s.queue[n-1].State == info.State && s.queue[n-1].Step == info.Step &&
		(info.State == remote.StateConnecting || info.State == remote.StateReconnecting) {
		s.queue[n-1] = info
	} else {
		s.queue = append(s.queue, info)
	}
	select {
	case s.wake <- struct{}{}:
	default: // a wake-up is pending already: it sends this one too
	}
}

// enqueue is enqueueLocked for server id, unless it is not saved.
func (s *Servers) enqueue(id string) {
	srv, ok := s.projects.savedServer(id)
	if !ok {
		return
	}
	s.mu.Lock()
	s.enqueueLocked(srv)
	s.mu.Unlock()
}

// infoLocked is srv with the state of its connection. s.mu is held.
func (s *Servers) infoLocked(srv SavedServer) ServerInfo {
	info := ServerInfo{ID: srv.ID, Target: srv.Target, Name: srv.Name, State: remote.StateOffline}
	c := s.conns[srv.ID]
	if c == nil {
		return info
	}
	st := c.st
	if st.State != "" {
		info.State = st.State
	}
	info.Step, info.Progress, info.URL = st.Step, st.Progress(), st.URL
	if !st.LastContact.IsZero() {
		info.LastContact = st.LastContact.UTC().Format(time.RFC3339)
	}
	info.OS, info.Arch, info.Home, info.Version = c.host.OS, c.host.Arch, c.host.Home, c.host.Version
	info.Notices = slices.Clone(c.host.Notices)
	if st.Err != nil {
		info.Error = st.Err.Error()
		info.ErrorCode, info.Params = codeOf(st.Err)
	}
	if st.Upgrade != nil {
		info.Upgrade = &UpgradeAsk{From: st.Upgrade.From, To: st.Upgrade.To, Sessions: slices.Clone(st.Upgrade.Sessions)}
	}
	return info
}

// publish takes a state of c's connection: a step of the connect, connected,
// reconnecting, or offline. The first connect's "connected" waits for the
// host.info that follows it (run), so the page never sees a connected server
// without its home; a later one reads it again, the notices may have changed.
func (s *Servers) publish(c *conn, st remote.State) {
	if st.Err != nil {
		st.Err = connectErr(st.Err, s.timeout)
	}
	srv, ok := s.projects.savedServer(c.id)
	s.mu.Lock()
	if !ok || s.conns[c.id] != c {
		s.mu.Unlock() // removed, or a newer connection replaced it
		return
	}
	if c.stopping { // an end on purpose records no error and asks nothing
		st.Err, st.Upgrade = nil, nil
	}
	if c.st.State != st.State {
		c.entered = s.now()
	}
	c.st = st
	lk := c.lk
	if st.State == remote.StateConnected && lk == nil {
		s.mu.Unlock() // the first connect: run announces it with the host
		return
	}
	s.mu.Unlock()
	if st.State == remote.StateConnected {
		s.readHost(c, lk)
	}
	s.mu.Lock()
	if s.conns[c.id] == c {
		s.enqueueLocked(srv)
	}
	s.mu.Unlock()
}

// readHost reads host.info of lk into c, within the connect deadline.
func (s *Servers) readHost(c *conn, lk *remote.Link) {
	ctx, cancel := context.WithTimeout(c.ctx, s.timeout)
	defer cancel()
	info, err := lk.Info(ctx)
	if err != nil {
		return // the link says so itself if the connection went
	}
	s.mu.Lock()
	c.host = info
	if info.OS != "" && info.Arch != "" {
		s.platforms[c.id] = remote.Platform{OS: info.OS, Arch: info.Arch}
	}
	s.mu.Unlock()
	if cl, err := lk.Client(); err == nil {
		_ = cl.ShareChoice(ctx, consentNow)    // the connect told it; this is the change since
		_, _, _ = s.syncFolders(ctx, c.id, cl) // after every connect (FR-31); a failure is retried by the next
	}
}

// shareChoice tells every connected server what the person chose about error
// reports, without waiting for any: one already told is not told again.
func (s *Servers) shareChoice() {
	s.mu.Lock()
	var links []*remote.Link
	for _, c := range s.conns {
		if c.lk != nil && c.st.State == remote.StateConnected {
			links = append(links, c.lk)
		}
	}
	s.mu.Unlock()
	for _, lk := range links {
		if cl, err := lk.Client(); err == nil {
			go func() { _ = cl.ShareChoice(s.ctx, consentNow) }() // ditto
		}
	}
}

// List is bound: the saved servers and their states, by display name.
func (s *Servers) List() []ServerInfo {
	saved := s.projects.savedServers()
	s.mu.Lock()
	out := make([]ServerInfo, 0, len(saved))
	for _, srv := range saved {
		out = append(out, s.infoLocked(srv))
	}
	s.mu.Unlock()
	slices.SortStableFunc(out, func(a, b ServerInfo) int {
		if c := strings.Compare(strings.ToLower(a.Name), strings.ToLower(b.Name)); c != 0 {
			return c
		}
		return strings.Compare(a.ID, b.ID)
	})
	return out
}

// Add is bound: saves target as a server named name (the target when name
// is blank). It checks the target's syntax only and reaches no network; a
// target already saved is returned as it is.
func (s *Servers) Add(target, name string) (ServerInfo, error) {
	if err := checkTarget(target); err != nil {
		return ServerInfo{}, err
	}
	if name = displayName(name); name == "" {
		name = target
	}
	srv, _, err := s.projects.addServer(target, name)
	if err != nil {
		return ServerInfo{}, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.infoLocked(srv), nil
}

// Rename is bound: server id's new display name (the target when blank). It
// is kept in desktop.json and sent as a "server" event.
func (s *Servers) Rename(id, name string) error {
	srv, ok := s.projects.savedServer(id)
	if !ok {
		return badTarget(id)
	}
	if name = displayName(name); name == "" {
		name = srv.Target
	}
	found, err := s.projects.renameServer(id, name)
	if err != nil {
		return err
	}
	if !found {
		return badTarget(id)
	}
	s.enqueue(id)
	return nil
}

// Limits of what Add takes.
const (
	maxTargetLen = 255 // bytes of an ssh target
	maxNameRunes = 80  // characters of a display name
)

// checkTarget admits an ssh target by its syntax (arch 002, C7 *Argv*): an
// alias or a host, optionally user@ before it and :port (1-65535) after
// it; never starting with "-" (on the whole or the host), with no
// whitespace, control character, quote, backslash, ";", "$" or backtick,
// and no IPv6 literal. Anything else is remote.bad_target {target}.
func checkTarget(target string) error {
	if target == "" || len(target) > maxTargetLen || !utf8.ValidString(target) || target[0] == '-' {
		return badTarget(target)
	}
	for _, r := range target {
		if unicode.IsSpace(r) || unicode.IsControl(r) || strings.ContainsRune("'\"\\;$`", r) {
			return badTarget(target)
		}
	}
	dest := target
	if i := strings.LastIndexByte(target, ':'); i >= 0 {
		if !validPort(target[i+1:]) {
			return badTarget(target)
		}
		dest = target[:i]
	}
	host := dest
	if i := strings.IndexByte(dest, '@'); i >= 0 {
		if i == 0 {
			return badTarget(target)
		}
		host = dest[i+1:]
	}
	if host == "" || host[0] == '-' || strings.ContainsAny(host, "@:[]") {
		return badTarget(target)
	}
	return nil
}

// validPort: 1 to 5 decimal digits naming 1-65535.
func validPort(p string) bool {
	if p == "" || len(p) > 5 {
		return false
	}
	for i := 0; i < len(p); i++ {
		if p[i] < '0' || p[i] > '9' {
			return false
		}
	}
	n, err := strconv.Atoi(p)
	return err == nil && n >= 1 && n <= 65535
}

// displayName is a display name without surrounding space, control
// characters or invalid UTF-8, cut to maxNameRunes.
func displayName(name string) string {
	name = strings.Map(func(r rune) rune {
		if unicode.IsControl(r) {
			return -1
		}
		return r
	}, strings.ToValidUTF8(name, ""))
	name = strings.TrimSpace(name)
	if utf8.RuneCountInString(name) > maxNameRunes {
		name = strings.TrimSpace(string([]rune(name)[:maxNameRunes]))
	}
	return name
}

// badTarget is remote.bad_target {target}: a server target or a root the
// page gave that is not valid, or names no saved server.
func badTarget(target string) error {
	return codedErr("remote.bad_target", "not a valid server or remote folder: "+target, "target", target)
}

// offlineErr is remote.offline {server, state, since}.
func offlineErr(name, state string, since time.Time, cause error) error {
	text := fmt.Sprintf("%s is offline (%s since %s)", name, state, since.UTC().Format(time.RFC3339))
	if cause != nil {
		text += ": " + cause.Error()
	}
	return codedErr("remote.offline", text, "server", name, "state", state, "since", since.UTC().Format(time.RFC3339))
}

// maxDetail caps the detail of ssh.failed: the last line of what failed.
const maxDetail = 200

// connectErr is how a failed connect reaches the page: a coded error as it
// is; a passed deadline as remote.timeout; anything else as ssh.failed
// with its last line.
func connectErr(err error, timeout time.Duration) error {
	if code, _ := codeOf(err); code != "" {
		return err
	}
	var coded *Coded
	if errors.As(err, &coded) { // coded, with text added around it
		return err
	}
	if errors.Is(err, context.DeadlineExceeded) {
		return codedErr("remote.timeout", "the server did not answer within "+timeout.String())
	}
	detail := strings.TrimSpace(err.Error())
	if i := strings.LastIndexByte(detail, '\n'); i >= 0 {
		detail = strings.TrimSpace(detail[i+1:])
	}
	if len(detail) > maxDetail {
		detail = strings.ToValidUTF8(detail[:maxDetail], "")
	}
	return codedErr("ssh.failed", "the ssh connection failed: "+detail, "detail", detail)
}

// Connect is bound: starts connecting to server id and returns at once;
// "server" events follow until connected or offline. A server connecting,
// connected or reconnecting already is left as it is, except that one
// waiting for its next attempt (or stopped by StopRetrying or an upgrade
// question) dials now.
func (s *Servers) Connect(id string) error {
	srv, ok := s.projects.savedServer(id)
	if !ok {
		return badTarget(id)
	}
	if s.transport == nil {
		return codedErr("remote.protocol", "this build of orch cannot connect to servers yet", "part", "servers.Connect")
	}
	client, err := s.projects.clientID()
	if err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.closed {
		return errors.New("orch is closing")
	}
	// Checked again under s.mu: once Remove has taken s.mu, no new
	// connection of a removed server can start.
	if _, ok := s.projects.savedServer(id); !ok {
		return badTarget(id)
	}
	if c := s.conns[id]; c != nil {
		if c.lk != nil {
			c.lk.RetryNow()
			return nil
		}
		if !c.ended() {
			return nil
		}
	}
	s.begin(srv, client, nil)
	return nil
}

// begin starts a connection to srv, which replaces the last one; ask is an
// upgrade the person agreed to. s.mu is held.
func (s *Servers) begin(srv SavedServer, client string, ask *remote.UpgradeAsk) {
	ctx, cancel := context.WithCancel(s.ctx)
	c := &conn{
		id: srv.ID, ctx: ctx, cancel: cancel, done: make(chan struct{}), entered: s.now(),
		st: remote.State{State: remote.StateConnecting, Step: remote.StepDialing},
	}
	if old := s.conns[srv.ID]; old != nil {
		c.host, c.st.LastContact = old.host, old.st.LastContact
	}
	s.conns[srv.ID] = c
	s.enqueueLocked(srv)
	go s.run(c, srv, client, ask)
}

// run is the goroutine of c's first connect: the connect sequence, then the
// Link that keeps the connection. It returns once connected or failed; the
// Link goes on by itself, its states coming through publish.
func (s *Servers) run(c *conn, srv SavedServer, client string, ask *remote.UpgradeAsk) {
	defer close(c.done)
	binaries := s.binaries
	if binaries == nil {
		binaries = noBinaries{}
	}
	tr := s.transport(srv.Target)
	opts := remote.ConnectOptions{
		Server: srv.ID, Transport: tr, Binaries: binaries, Clock: s.clock, Deadline: s.timeout, Upgrade: ask,
		Hello:   wire.ClientHello{Proto: wire.ProtoV1, Orch: version, Client: client},
		Publish: func(st remote.State) { s.publish(c, st) },
		Consent: consentNow, // told before anything else, also to another build
	}
	s.mu.Lock()
	opts.LastContact = c.st.LastContact
	s.mu.Unlock()
	if s.binaries != nil {
		if err := s.identify(c, tr, &opts); err != nil {
			s.publish(c, remote.State{State: remote.StateOffline, Since: s.now(), Err: err, LastContact: opts.LastContact})
			return
		}
	}
	s.mu.Lock()
	c.opts = opts
	s.mu.Unlock()

	lk, err := remote.Keep(c.ctx, remote.LinkOptions{ConnectOptions: opts, Jitter: s.jitter})
	if err != nil {
		var up *remote.UpgradeNeeded
		if errors.As(err, &up) { // its state, asking, was published
			s.mu.Lock()
			c.up = up
			s.mu.Unlock()
		}
		return
	}
	s.mu.Lock()
	c.lk = lk
	stopping := c.stopping
	s.mu.Unlock()
	if stopping {
		_ = lk.Close() // Disconnect or Remove is waiting for this goroutine
		return
	}
	s.readHost(c, lk)
	if srv, ok := s.projects.savedServer(c.id); ok {
		s.mu.Lock()
		if s.conns[c.id] == c {
			s.enqueueLocked(srv)
		}
		s.mu.Unlock()
	}
}

// identify gives opts what a real server needs: the platform it runs and the
// install key of the build for it, which the client's HELLO carries (a daemon
// of another build serves only the frozen control set). A server not seen
// since the app started is probed first, which costs one session on the
// connection ssh keeps (D12).
func (s *Servers) identify(c *conn, tr remote.Transport, opts *remote.ConnectOptions) error {
	s.mu.Lock()
	p, known := s.platforms[c.id]
	s.mu.Unlock()
	if !known {
		var err error
		if p, err = s.probe(c, tr); err != nil {
			return err
		}
	}
	bin, err := s.binaries.For(p.OS, p.Arch)
	if err != nil {
		return err
	}
	opts.Platform, opts.Hello.Build = p, bin.Key
	return nil
}

// probe is the platform tr's server runs, from a session that can only probe.
func (s *Servers) probe(c *conn, tr remote.Transport) (remote.Platform, error) {
	rwc, err := tr.ProbeAttach(c.ctx, probeOnlyKey, func(step remote.Step) {
		s.publish(c, remote.State{State: remote.StateConnecting, Step: step.Step, URL: step.URL})
	})
	if err != nil {
		return remote.Platform{}, err
	}
	defer func() { _ = rwc.Close() }() // a session that has ended: nothing to say
	out, err := io.ReadAll(io.LimitReader(rwc, 64<<10))
	if err != nil && len(out) == 0 {
		return remote.Platform{}, err
	}
	probe, err := tr.ParseProbe(out)
	if err != nil {
		return remote.Platform{}, err
	}
	return probe.Platform, nil
}

// noBinaries is the source of a build with no server binaries.
type noBinaries struct{}

func (noBinaries) For(goos, goarch string) (remote.Binary, error) {
	return remote.Binary{}, noServerBinary(goos, goarch)
}

// Disconnect is bound: ends server id's connection, or its dial, and
// returns once it is offline. Its sessions keep running on the server.
func (s *Servers) Disconnect(id string) error {
	srv, ok := s.projects.savedServer(id)
	if !ok {
		return badTarget(id)
	}
	s.mu.Lock()
	c := s.conns[id]
	if c != nil {
		c.stopping = true
	}
	s.mu.Unlock()
	if c == nil {
		return nil
	}
	cerr := s.hangUp(c)
	s.mu.Lock()
	if s.conns[id] == c {
		c.st = remote.State{State: remote.StateOffline, Since: s.now(), LastContact: c.st.LastContact}
		c.entered, c.up, c.lk = c.st.Since, nil, nil // a later Connect dials afresh
		if cerr != nil {
			c.st.Err = connectErr(cerr, s.timeout)
		}
		s.enqueueLocked(srv)
	}
	s.mu.Unlock()
	return nil
}

// hangUp ends c's dial and its link, and waits for both: what closing the
// connection failed with is returned.
func (s *Servers) hangUp(c *conn) error {
	c.cancel()
	<-c.done
	s.mu.Lock()
	lk := c.lk
	s.mu.Unlock()
	if lk == nil {
		return nil
	}
	return lk.Close()
}

// Remove is bound (the page confirms first): forgets server id, with its
// folders and tabs, ending its connection. Nothing on the server is touched
// (FR-2): its daemon and terminals keep running. An id not saved is
// nothing to do.
func (s *Servers) Remove(id string) error {
	removed, err := s.projects.removeServer(id)
	if err != nil || !removed {
		return err
	}
	s.mu.Lock()
	c := s.conns[id]
	delete(s.conns, id)
	s.queue = slices.DeleteFunc(s.queue, func(e ServerInfo) bool { return e.ID == id })
	delete(s.platforms, id)
	if c != nil {
		c.stopping = true
	}
	s.mu.Unlock()
	if c != nil {
		if cerr := s.hangUp(c); cerr != nil {
			return cerr
		}
	}
	return nil
}

// RetryNow is bound: dial server id at once, whether it waits for its next
// attempt, was stopped by StopRetrying, or is offline.
func (s *Servers) RetryNow(id string) error { return s.Connect(id) }

// StopRetrying is bound: a server reconnecting stops trying and stays
// offline until Connect or RetryNow. A server in any other state is left as
// it is.
func (s *Servers) StopRetrying(id string) error {
	if _, ok := s.projects.savedServer(id); !ok {
		return badTarget(id)
	}
	s.mu.Lock()
	var lk *remote.Link
	if c := s.conns[id]; c != nil {
		lk = c.lk
	}
	s.mu.Unlock()
	if lk != nil {
		lk.Stop()
	}
	return nil
}

// AnswerUpgrade is bound: the person's answer to the UpgradeAsk of a "server"
// event (FR-14). Yes ends the sessions it listed, replaces the daemon and
// connects; no leaves the server offline with remote.version_mismatch and
// every session running.
func (s *Servers) AnswerUpgrade(id string, endSessions bool) error {
	srv, ok := s.projects.savedServer(id)
	if !ok {
		return badTarget(id)
	}
	noQuestion := codedErr("remote.protocol", "no upgrade question is open for this server", "part", "servers.AnswerUpgrade")
	s.mu.Lock()
	c := s.conns[id]
	if c == nil || s.closed {
		s.mu.Unlock()
		return noQuestion
	}
	if lk := c.lk; lk != nil { // a reconnect found another build
		s.mu.Unlock()
		if _, open := lk.Upgrade(); !open {
			return noQuestion
		}
		return lk.AnswerUpgrade(endSessions)
	}
	up, opts := c.up, c.opts
	if up == nil {
		s.mu.Unlock()
		return noQuestion
	}
	c.up = nil
	if endSessions { // the first connect asked: connect again, this time agreeing
		ask := up.Ask
		s.begin(srv, opts.Hello.Client, &ask)
		s.mu.Unlock()
		return nil
	}
	s.mu.Unlock()
	_ = remote.DeclineUpgrade(opts, up) // publishes offline with the mismatch and no question
	return nil
}

// live is server id's link while it is connected, with the HELLO it connects
// with and what host.info said; known is false when no server id is saved,
// and err is remote.offline when it is not connected.
func (s *Servers) live(id string) (lk *remote.Link, hello wire.ClientHello, host workspace.HostInfo, known bool, err error) {
	srv, ok := s.projects.savedServer(id)
	if !ok {
		return nil, hello, host, false, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	c := s.conns[id]
	if c != nil && c.lk != nil && c.st.State == remote.StateConnected {
		return c.lk, c.opts.Hello, c.host, true, nil
	}
	state, since := remote.StateOffline, s.started
	if c != nil && c.st.State != "" {
		state, since = c.st.State, c.entered
	}
	return nil, hello, host, true, offlineErr(srv.Name, state, since, nil)
}

// client is server id's live host, for the router: known is false when no
// server id is saved; err is remote.offline when it is not connected. The
// host is the Link, so what is attached to it survives a reconnect.
func (s *Servers) client(id string) (h workspace.Host, known bool, err error) {
	lk, _, _, known, err := s.live(id)
	if lk == nil {
		return nil, known, err
	}
	return lk, true, nil
}

// sessionsTimeout bounds a call that opens its own connection.
const sessionsTimeout = 30 * time.Second

// sessionJSON is one entry of sessions.list's result (frozen v1).
type sessionJSON struct {
	ID      string `json:"id"`
	Kind    string `json:"kind"`
	Title   string `json:"title"`
	Dir     string `json:"dir"`
	Started string `json:"started"`
}

// aside runs call on a connection of its own to server id, which must be
// connected, and hangs it up after: the sessions it touches keep running
// there. Both sessions.* calls are in the frozen control set, so it answers
// while the server's link is busy or of another build.
func (s *Servers) aside(id string, call func(ctx context.Context, conn *wire.Conn) error) error {
	_, hello, host, known, err := s.live(id)
	if !known {
		return badTarget(id)
	}
	if err != nil {
		return err
	}
	srv, _ := s.projects.savedServer(id)
	ctx, cancel := context.WithTimeout(s.ctx, sessionsTimeout)
	defer cancel()
	key := probeOnlyKey
	if s.binaries != nil {
		bin, err := s.binaries.For(host.OS, host.Arch)
		if err != nil {
			return err
		}
		key = bin.Key
	}
	rwc, err := s.transport(srv.Target).ProbeAttach(ctx, key, func(remote.Step) {})
	if err != nil {
		return connectErr(err, sessionsTimeout)
	}
	conn, _, err := remote.Handshake(ctx, rwc, hello) // closes rwc when it fails
	if err != nil {
		return connectErr(err, sessionsTimeout)
	}
	err = call(ctx, conn)
	_ = conn.Close() // a hang-up of this connection only
	return err
}

// Sessions is bound: the live terminals and chats of server id, the ones
// opened before a relaunch included (FR-18).
func (s *Servers) Sessions(id string) ([]workspace.Session, error) {
	var got []sessionJSON
	if err := s.aside(id, func(ctx context.Context, conn *wire.Conn) error {
		return conn.Call(ctx, wire.MethodSessionsList, nil, &got)
	}); err != nil {
		return nil, err
	}
	out := make([]workspace.Session, 0, len(got))
	for _, e := range got {
		out = append(out, workspace.Session{ID: e.ID, Kind: e.Kind, Title: e.Title, Dir: e.Dir, Started: e.Started})
	}
	return out, nil
}

// EndSession is bound: ends one session of server id, whichever window holds
// it, and returns once it is gone (sessions.end waits for the command to
// exit). Its tab is forgotten, and so is that of a session gone already.
func (s *Servers) EndSession(id, session string) error {
	err := s.aside(id, func(ctx context.Context, conn *wire.Conn) error {
		return conn.Call(ctx, wire.MethodSessionsEnd, struct {
			ID string `json:"id"`
		}{session}, nil)
	})
	if code, _ := codeOf(err); code == "remote.bad_target" || code == "remote.offline" {
		return err // no such server, or out of reach: the session may still run
	}
	if terr := s.projects.removeRemoteTab(id, session); terr != nil {
		err = errors.Join(err, terr)
	}
	return err
}

// remoteClient is server id's current connection, for the calls the Link does
// not forward: known is false when no server id is saved; err is
// remote.offline when it is not connected.
func (s *Servers) remoteClient(id string) (cl *remote.Client, known bool, err error) {
	lk, _, _, known, err := s.live(id)
	if lk == nil {
		return nil, known, err
	}
	cl, err = lk.Client()
	return cl, true, err
}

// folderAllowed is whether path on server is a folder this Mac added there,
// or a task worktree beside one (<folder>.worktrees/<id> or
// <folder>/.worktrees/<id>, where the server verifies it is one).
func (s *Servers) folderAllowed(server, path string) bool {
	for _, f := range s.projects.remoteFolderPaths(server) {
		if path == f {
			return true
		}
		if dir := pathpkg.Dir(path); dir == f+".worktrees" || dir == f+"/.worktrees" {
			return true
		}
	}
	return false
}

// syncFolders sends the server this Mac's folders on it (folders.sync), with
// this Mac's client id. It runs after every connect, the first and each
// reconnect, so a server that lost its registry admits them again; a failure
// leaves the folders saved here, and the next connect sends them again.
func (s *Servers) syncFolders(ctx context.Context, id string, cl *remote.Client) (admitted []string, refused []remote.FolderRefusal, err error) {
	client, err := s.projects.clientID()
	if err != nil {
		return nil, nil, err
	}
	return cl.SyncFolders(ctx, client, s.projects.remoteFolderPaths(id))
}

// Browse is bound: the subdirectories of path on server id ("" is the SSH
// user's home), for the folder picker. Only directories are listed, and the
// list is capped by the server (Truncated).
func (s *Servers) Browse(id, path string) (DirList, error) {
	cl, known, err := s.remoteClient(id)
	if !known {
		return DirList{}, badTarget(id)
	}
	if err != nil {
		return DirList{}, err
	}
	return cl.Files().Browse(s.ctx, path)
}

// AddFolder is bound: adds path of server id as a folder this Mac works in
// and returns its qualified root (remote://<id><path>). The server validates
// it through folders.sync: a path that is missing, not a directory or not
// absolute, or too broad ("/", home, a system root: remote.folder_too_broad),
// is refused with its coded error and nothing is saved.
func (s *Servers) AddFolder(id, path string) (string, error) {
	root := workspace.QualifyRoot(id, path)
	if _, _, _, err := workspace.ParseRoot(root); err != nil || !isServerID(id) {
		return "", badTarget(root)
	}
	cl, known, err := s.remoteClient(id)
	if !known {
		return "", badTarget(root)
	}
	if err != nil {
		return "", err
	}
	client, err := s.projects.clientID()
	if err != nil {
		return "", err
	}
	old := s.projects.remoteFolderPaths(id)
	list := old
	if !slices.Contains(old, path) {
		list = append(slices.Clone(old), path)
	}
	admitted, refused, err := cl.SyncFolders(s.ctx, client, list)
	if err != nil {
		return "", err
	}
	for _, r := range refused {
		if r.Path == path {
			return "", folderRefused(r)
		}
	}
	if !slices.Contains(admitted, path) {
		return "", folderRefused(remote.FolderRefusal{Path: path, Code: "files.not_added"})
	}
	if err := s.projects.addRemoteFolder(id, path); err != nil {
		_, _, _ = cl.SyncFolders(s.ctx, client, old) // best effort: back to what is saved
		return "", err
	}
	return root, nil
}

// folderRefused is the coded error of one folder folders.sync refused.
func folderRefused(r remote.FolderRefusal) error {
	switch r.Code {
	case "remote.not_a_folder":
		return codedErr(r.Code, "the folder "+r.Path+" does not exist on the server or cannot be read", "path", r.Path)
	case "remote.folder_too_broad": // #815: "/", home, what holds home, a system root
		return codedErr(r.Code, "the folder "+r.Path+" covers too much of the server to add; add a project folder inside it", "path", r.Path)
	}
	return local.ErrNotAdded(r.Path)
}

// RemoveFolder is bound: forgets a server folder by its root. From then on
// the root is refused here; the server hears of it at once when connected, or
// at the next connect. A root that is not saved is nothing to do.
func (s *Servers) RemoveFolder(root string) error {
	id, path, isRemote, err := workspace.ParseRoot(root)
	if err != nil {
		return err
	}
	if !isRemote {
		return badTarget(root)
	}
	removed, err := s.projects.removeRemoteFolder(id, path)
	if err != nil || !removed {
		return err
	}
	if cl, known, cerr := s.remoteClient(id); known && cerr == nil {
		_, _, _ = s.syncFolders(s.ctx, id, cl) // best effort: the next connect sends it again
	}
	return nil
}

// Folders is bound: the server folders this Mac added (AddFolder), on every
// saved server, in the order they were added, whatever the connection state:
// the sidebar lists them under their server, offline ones too. Never nil.
func (s *Servers) Folders() []RemoteFolder { return s.projects.remoteFolders() }

// Tabs is bound: the remote tabs to reopen on launch (D21), read by the
// page once. The Go side keeps them: a remote terminal is recorded when it
// opens or is attached, and forgotten when it is closed, ended or exits, not
// when it is only detached.
func (s *Servers) Tabs() []RemoteTab { return s.projects.remoteTabs() }

// ServiceShutdown ends every connection and dial (the servers' sessions
// keep running there) and the notifier, and waits for them.
func (s *Servers) ServiceShutdown() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	conns := make([]*conn, 0, len(s.conns))
	for _, c := range s.conns {
		c.stopping = true
		conns = append(conns, c)
	}
	s.mu.Unlock()
	s.cancel()
	var errs []error
	for _, c := range conns {
		errs = append(errs, s.hangUp(c))
	}
	<-s.notified
	return errors.Join(errs...)
}

// dialerTransport reaches a daemon that is installed already through a
// dialer: the pipe and exec dialers of the tests. The key is ignored, and a
// server that would need a probe or an install is a protocol error.
type dialerTransport struct {
	d      sshx.Dialer
	target string
}

func (t dialerTransport) ProbeAttach(ctx context.Context, _ string, _ func(remote.Step)) (io.ReadWriteCloser, error) {
	return t.d.Dial(ctx, t.target)
}

func (dialerTransport) ParseProbe([]byte) (remote.Probe, error) {
	return remote.Probe{}, codedErr("remote.protocol", "this dialer reaches installed daemons only", "part", "probe")
}

func (dialerTransport) Install(context.Context, remote.Binary) (remote.InstallSession, error) {
	return nil, codedErr("remote.protocol", "this dialer reaches installed daemons only", "part", "install")
}

// productionServers is what main.go gives newServers: the system ssh with the
// app as its askpass helper (D8), and the server binaries next to the app.
func productionServers() serversOptions {
	askpass, _ := os.Executable() // "": a prompt goes where ssh sends it
	return serversOptions{
		binaries:  newServerBinarySource(func() (*ServerBinaries, error) { return findServerBinaries(version) }),
		transport: func(target string) remote.Transport { return &sshTransport{target: target, askpass: askpass} },
	}
}

// newServerBinarySource is the bundle find opens, as a BinarySource that
// calls find on each For until it succeeds, then keeps what it found. A
// bundle built after the app started (`wails3 task build:server` under
// `wails3 dev`) is then used by the next connect, with no restart.
func newServerBinarySource(find func() (*ServerBinaries, error)) remote.BinarySource {
	return &lazyServerBinaries{find: find}
}

// lazyServerBinaries is newServerBinarySource's source.
type lazyServerBinaries struct {
	find func() (*ServerBinaries, error)
	mu   sync.Mutex
	b    *ServerBinaries // nil until find succeeds
}

func (l *lazyServerBinaries) For(goos, goarch string) (remote.Binary, error) {
	l.mu.Lock()
	if l.b == nil {
		b, err := l.find()
		if err != nil {
			l.mu.Unlock()
			if code, _ := codeOf(err); code == "remote.no_server_binary" {
				return remote.Binary{}, noServerBinary(goos, goarch) // with the platform asked for
			}
			return remote.Binary{}, err
		}
		l.b = b
	}
	b := l.b
	l.mu.Unlock()
	return serverBinarySource{b}.For(goos, goarch)
}

// serverBinarySource gives the remote package the bundle's builds.
type serverBinarySource struct{ b *ServerBinaries }

func (s serverBinarySource) For(goos, goarch string) (remote.Binary, error) {
	bin, err := s.b.For(goos, goarch)
	if err != nil {
		return remote.Binary{}, err
	}
	st, err := os.Stat(bin.Path)
	if err != nil {
		return remote.Binary{}, noServerBinary(goos, goarch)
	}
	return remote.Binary{
		Key: bin.Key, Version: s.b.version, SHA256: s.b.sums[serverBinName(goos, goarch)],
		Gzip: true, Size: st.Size(), Open: bin.Open,
	}, nil
}

// sshTransport runs the sessions of a connect through the system ssh
// (arch 002, C7): sshx's argv, ControlMaster and classifier. Nothing under
// ~/.ssh is read or written here; ssh does that, and the person answers its
// prompts through the askpass helper.
type sshTransport struct {
	target  string
	askpass string
}

func (t *sshTransport) ProbeAttach(ctx context.Context, key string, onStep func(remote.Step)) (io.ReadWriteCloser, error) {
	cmd, err := sshx.ProbeAttachCommand(key)
	if err != nil {
		return nil, err
	}
	d := sshx.NewSSHDialer(sshx.SSHOptions{Command: cmd, Askpass: t.askpass, OnStep: func(st sshx.Step) {
		if onStep != nil {
			onStep(remote.Step{Step: st.Step, URL: st.URL})
		}
	}})
	return d.Dial(ctx, t.target)
}

func (t *sshTransport) ParseProbe(out []byte) (remote.Probe, error) {
	p, err := sshx.ParseProbe(out)
	if err != nil {
		return remote.Probe{}, err
	}
	goos, goarch, err := p.Platform()
	if err != nil {
		return remote.Probe{}, err
	}
	return remote.Probe{Platform: remote.Platform{OS: goos, Arch: goarch}, Gzip: p.Gzip}, nil
}

// maxInstallOutput caps what an install session's stdout and stderr keep.
const maxInstallOutput = 16 << 10

// Install starts the install session: ssh running sshx's install script, its
// stdin taking the binary. The session prints nothing until it has the whole
// upload, so it is not an sshx dial, which waits for a first byte.
func (t *sshTransport) Install(ctx context.Context, bin remote.Binary) (remote.InstallSession, error) {
	cmd, err := sshx.InstallCommand(sshx.InstallSpec{Key: bin.Key, Version: bin.Version, SHA256: bin.SHA256, Gzip: bin.Gzip, Size: bin.Size})
	if err != nil {
		return nil, err
	}
	cacheDir, _ := userCacheDir() // "": ControlPath falls back to /tmp/orch-<uid>
	args, err := sshx.Argv(t.target, cmd, sshx.ArgvOptions{CacheDir: cacheDir, UID: os.Getuid()})
	if err != nil {
		return nil, err
	}
	env := sshx.SSHEnv(os.Environ(), t.askpass) // no locale: SendEnv would forward it (#817)
	host := t.target
	if tg, err := sshx.ParseTarget(t.target); err == nil {
		host = tg.Destination
	}
	if at := strings.LastIndexByte(host, '@'); at >= 0 {
		host = host[at+1:]
	}
	c := exec.CommandContext(ctx, sshx.SSHPath())
	c.Args = append([]string{"ssh"}, args...)
	c.Env = env
	c.WaitDelay = 2 * time.Second
	sess := &sshInstall{cmd: c, host: host}
	if sess.stdin, err = c.StdinPipe(); err != nil {
		return nil, fmt.Errorf("ssh install: stdin: %w", err)
	}
	c.Stdout, c.Stderr = &sess.stdout, &sess.stderr
	if err := c.Start(); err != nil {
		return nil, fmt.Errorf("ssh install: %w", err)
	}
	return sess, nil
}

// tailBuffer keeps the last maxInstallOutput bytes written to it.
type tailBuffer struct {
	mu sync.Mutex
	b  []byte
}

func (t *tailBuffer) Write(p []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.b = append(t.b, p...)
	if over := len(t.b) - maxInstallOutput; over > 0 {
		t.b = t.b[over:]
	}
	return len(p), nil
}

func (t *tailBuffer) bytes() []byte {
	t.mu.Lock()
	defer t.mu.Unlock()
	return bytes.Clone(t.b)
}

// sshInstall is a running install session.
type sshInstall struct {
	cmd            *exec.Cmd
	host           string
	stdin          io.WriteCloser
	stdout, stderr tailBuffer
}

func (s *sshInstall) Upload(src io.Reader, tick func(time.Duration) (<-chan time.Time, func()), report func(int64)) (int64, error) {
	return sshx.Upload(s.stdin, src, tick, report)
}

// Finish ends the session's input and waits for ssh: nil when the script
// printed ORCH-INSTALLED, else the classifier's coded error.
func (s *sshInstall) Finish() error {
	_ = s.stdin.Close() // ssh may have exited already
	_ = s.cmd.Wait()    // its status, below, says how it went
	status := -1
	if ps := s.cmd.ProcessState; ps != nil {
		status = ps.ExitCode()
	}
	if err := sshx.ClassifyInstall(status, s.stderr.bytes(), s.host); err != nil {
		return err
	}
	if !bytes.Contains(s.stdout.bytes(), []byte("ORCH-INSTALLED")) {
		const detail = "the install session ended without saying it installed"
		return codedErr("remote.install_failed", detail, "detail", detail)
	}
	return nil
}

// Close abandons the session.
func (s *sshInstall) Close() error {
	_ = s.stdin.Close()
	if s.cmd.Process != nil {
		_ = s.cmd.Process.Kill()
	}
	_ = s.cmd.Wait()
	return nil
}
