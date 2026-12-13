package main

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"os"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/wailsapp/wails/v3/pkg/application"

	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/remote"
	"github.com/Guria-Studio/orch/internal/workspace/sshx"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// Servers are the saved servers and their connections (bound as a service;
// arch 002, C9). A server is saved by its ssh target, which is checked for
// syntax only; Connect dials it through a sshx.Dialer and keeps one
// remote.Client per server, whose state reaches the page as "server"
// events. desktop.json keeps the list (settings.go); ~/.ssh is never read
// or written here: ssh reads it.
//
// This is the skeleton of F5.1.T7: every bound signature of the plan is
// fixed here. List, Add, Remove, Connect and Disconnect are real; the others
// answer remote.protocol until F5.7.T4 (sessions, retry, upgrade, rename)
// and F6.1.T5 (folders) fill them.
type Servers struct {
	projects *Projects
	// dialer reaches a server's daemon; nil in a build without one (the
	// ssh dialer is F5.5.T4, wired by F5.7.T4), where Connect is refused.
	dialer  sshx.Dialer
	timeout time.Duration    // connect deadline: dial, HELLO and host.info
	now     func() time.Time // the clock of states' times
	started time.Time        // a server not dialed since is offline since then

	ctx      context.Context // ends with the service: every dial and connection
	cancel   context.CancelFunc
	wake     chan struct{} // cap 1: some server's state changed
	notified chan struct{} // closed when the notifier has returned

	mu     sync.Mutex
	emit   func(name string, data any)
	closed bool
	links  map[string]*link // by server id: its latest connection
	dirty  map[string]bool  // server ids whose state the page was not sent yet
}

// connectTimeout is the connect deadline (arch 002, *Named caps*): from
// the dial to host.info. Prompts are excepted once F5.7.T1 sees them.
const connectTimeout = 30 * time.Second

// States and steps of a server, as ServerInfo carries them.
const (
	stateConnecting = "connecting"
	stateConnected  = "connected"
	stateOffline    = "offline"
	stepDialing     = "dialing"
)

// link is one connection to a server, from Connect until it ends. Its
// fields but cancel and done are guarded by Servers.mu.
type link struct {
	state, step string
	since       time.Time // when it entered its state
	contact     time.Time // the last answer from the server; zero if none
	host        workspace.HostInfo
	err         error // why it is offline, if it failed
	client      *remote.Client
	stopping    bool // Disconnect, Remove or the shutdown ended it on purpose

	cancel context.CancelFunc // ends the dial or the connection
	done   chan struct{}      // closed when its goroutine has returned
}

func (l *link) ended() bool {
	select {
	case <-l.done:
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
	// Error, ErrorCode and Params say why it is offline, when it failed.
	Error     string             `json:"error,omitempty"`
	ErrorCode string             `json:"errorCode,omitempty"`
	Params    map[string]string  `json:"params,omitempty"`
	Upgrade   *UpgradeAsk        `json:"upgrade,omitempty"` // FR-14
	Notices   []workspace.Notice `json:"notices,omitempty"` // from host.info
}

// UpgradeAsk is the question a server of another build asks before its
// daemon is replaced (FR-14): the build it runs and the sessions it would end.
type UpgradeAsk struct {
	From     string              `json:"from"`
	Sessions []workspace.Session `json:"sessions"`
}

// RemoteTab is a remote terminal or chat to reopen on launch (D21).
type RemoteTab struct {
	Server  string `json:"server"`
	Kind    string `json:"kind"` // terminal | chat
	Session string `json:"session"`
	Title   string `json:"title"`
}

// DirList is a server directory's subdirectories, for the folder picker
// (FR-22; F6.1 fills it and moves it to the seam).
type DirList struct {
	Path      string   `json:"path"`
	Dirs      []string `json:"dirs"`
	Truncated bool     `json:"truncated,omitempty"`
}

func init() { application.RegisterEvent[ServerInfo]("server") }

// serversOptions are what tests change; the zero value is production's.
type serversOptions struct {
	emit           func(name string, data any)
	connectTimeout time.Duration
	now            func() time.Time
}

// newServers is the service over the settings of projects, dialing with
// dialer. Its notifier runs until ServiceShutdown.
func newServers(projects *Projects, dialer sshx.Dialer, opts serversOptions) *Servers {
	if opts.connectTimeout <= 0 {
		opts.connectTimeout = connectTimeout
	}
	if opts.now == nil {
		opts.now = time.Now
	}
	ctx, cancel := context.WithCancel(context.Background())
	s := &Servers{
		projects: projects, dialer: dialer, timeout: opts.connectTimeout, now: opts.now, started: opts.now(),
		ctx: ctx, cancel: cancel, wake: make(chan struct{}, 1), notified: make(chan struct{}),
		emit: opts.emit, links: map[string]*link{}, dirty: map[string]bool{},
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

// notify sends the page the state of every server that changed, one event
// per server with its state as it is when sent, so the last event of a
// server is always its current state (intermediate ones may be merged). It
// is the only caller of emit, which runs with no lock held.
func (s *Servers) notify() {
	defer close(s.notified)
	for {
		select {
		case <-s.ctx.Done():
			return
		case <-s.wake:
		}
		saved := s.projects.savedServers()
		s.mu.Lock()
		emit := s.emit
		var out []ServerInfo
		for _, srv := range saved {
			if s.dirty[srv.ID] {
				delete(s.dirty, srv.ID)
				out = append(out, s.infoLocked(srv))
			}
		}
		s.mu.Unlock()
		if emit == nil {
			continue
		}
		for _, info := range out {
			emit("server", info)
		}
	}
}

// markLocked records that l, the connection of server id, changed, unless
// a newer connection replaced it or the server was removed. s.mu is held.
func (s *Servers) markLocked(id string, l *link) {
	if s.links[id] != l {
		return
	}
	s.dirty[id] = true
	select {
	case s.wake <- struct{}{}:
	default: // a wake-up is pending already: it sends this one too
	}
}

// infoLocked is srv with the state of its connection. s.mu is held.
func (s *Servers) infoLocked(srv SavedServer) ServerInfo {
	info := ServerInfo{ID: srv.ID, Target: srv.Target, Name: srv.Name, State: stateOffline}
	l := s.links[srv.ID]
	if l == nil {
		return info
	}
	info.State, info.Step = l.state, l.step
	if !l.contact.IsZero() {
		info.LastContact = l.contact.UTC().Format(time.RFC3339)
	}
	info.OS, info.Arch, info.Home = l.host.OS, l.host.Arch, l.host.Home
	info.Notices = slices.Clone(l.host.Notices)
	if l.err != nil {
		info.Error = l.err.Error()
		info.ErrorCode, info.Params = codeOf(l.err)
	}
	return info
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

// notYet is what a method answers until its phase fills it.
func notYet(method string) error {
	return codedErr("remote.protocol", "Servers."+method+" is not available in this build of orch", "part", "servers."+method)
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

// unclosed is err unless it only says the stream was closed already.
func unclosed(err error) error {
	if errors.Is(err, net.ErrClosed) || errors.Is(err, os.ErrClosed) || errors.Is(err, io.ErrClosedPipe) {
		return nil
	}
	return err
}

// Connect is bound: starts connecting to server id and returns at once;
// "server" events follow until connected or offline. A server connecting
// or connected already is left as it is.
func (s *Servers) Connect(id string) error {
	srv, ok := s.projects.savedServer(id)
	if !ok {
		return badTarget(id)
	}
	if s.dialer == nil {
		return codedErr("remote.protocol", "this build of orch cannot connect to servers yet", "part", "servers.Connect")
	}
	client, err := s.projects.clientID()
	if err != nil {
		return err
	}
	hello := wire.ClientHello{Proto: wire.ProtoV1, Orch: version, Client: client}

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
	old := s.links[id]
	if old != nil && !old.ended() {
		return nil
	}
	ctx, cancel := context.WithCancel(s.ctx)
	l := &link{state: stateConnecting, step: stepDialing, since: s.now(), cancel: cancel, done: make(chan struct{})}
	if old != nil {
		l.contact, l.host = old.contact, old.host
	}
	s.links[id] = l
	s.markLocked(id, l)
	go s.run(ctx, l, srv, hello)
	return nil
}

// run is l's goroutine: dial, then wait for the connection to end, and
// record each state. ctx ends with Disconnect, Remove or the shutdown.
func (s *Servers) run(ctx context.Context, l *link, srv SavedServer, hello wire.ClientHello) {
	defer close(l.done)
	defer l.cancel()

	c, info, err := s.dial(ctx, srv, hello)
	if err != nil {
		s.offline(l, srv.ID, connectErr(err, s.timeout))
		return
	}
	s.mu.Lock()
	if l.stopping {
		s.mu.Unlock()
		cerr := unclosed(c.Close())
		s.offline(l, srv.ID, nil)
		if cerr != nil {
			s.setErr(l, srv.ID, connectErr(cerr, s.timeout))
		}
		return
	}
	now := s.now()
	l.state, l.step, l.since, l.contact, l.host, l.err, l.client = stateConnected, "", now, now, info, nil, c
	s.markLocked(srv.ID, l)
	s.mu.Unlock()

	select {
	case <-c.Done():
	case <-ctx.Done():
	}
	cerr := unclosed(c.Close())
	why := c.Err()
	switch code, _ := codeOf(why); code {
	case "":
		why = offlineErr(srv.Name, stateOffline, s.now(), errors.Join(why, cerr))
	case "remote.offline": // the coded sentence below says it, with the params the page needs
		why = offlineErr(srv.Name, stateOffline, s.now(), cerr)
	default: // a coded reason (remote.protocol…) is kept whole: added text would hide its code
		if cerr != nil {
			log.Printf("orch-desktop: closing the connection to %s: %v", srv.Name, cerr)
		}
	}
	s.offline(l, srv.ID, why)
	if cerr != nil { // ended on purpose: what closing failed with is still said
		s.setErr(l, srv.ID, connectErr(cerr, s.timeout))
	}
}

// offline records that l ended, failing with why; an end on purpose
// (Disconnect, Remove, shutdown) records no error.
func (s *Servers) offline(l *link, id string, why error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	l.state, l.step, l.since, l.client = stateOffline, "", s.now(), nil
	l.err = nil
	if !l.stopping {
		l.err = why
	}
	s.markLocked(id, l)
}

// setErr records err on l, which ended, if nothing else is recorded: what
// closing its stream failed with.
func (s *Servers) setErr(l *link, id string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if l.err == nil {
		l.err = err
		s.markLocked(id, l)
	}
}

// dial reaches srv, exchanges HELLO and reads host.info, all within the
// connect deadline. On failure nothing stays open.
func (s *Servers) dial(ctx context.Context, srv SavedServer, hello wire.ClientHello) (*remote.Client, workspace.HostInfo, error) {
	ctx, cancel := context.WithTimeout(ctx, s.timeout)
	defer cancel()
	rwc, err := s.dialer.Dial(ctx, srv.Target)
	if err != nil {
		return nil, workspace.HostInfo{}, err
	}
	c, err := remote.Connect(ctx, rwc, srv.ID, hello) // closes rwc when it fails
	if err != nil {
		return nil, workspace.HostInfo{}, err
	}
	info, err := c.Info(ctx)
	if err != nil {
		if cerr := unclosed(c.Close()); cerr != nil {
			err = errors.Join(err, cerr)
		}
		return nil, workspace.HostInfo{}, err
	}
	return c, info, nil
}

// stop ends l on purpose and waits for its goroutine, which returns once
// its context ends: the dial, HELLO, host.info and the wait all honour it.
func stop(l *link) {
	l.cancel()
	<-l.done
}

// Disconnect is bound: ends server id's connection, or its dial, and
// returns once it is offline. A server not connected is left as it is.
func (s *Servers) Disconnect(id string) error {
	if _, ok := s.projects.savedServer(id); !ok {
		return badTarget(id)
	}
	s.mu.Lock()
	l := s.links[id]
	if l != nil {
		l.stopping = true
	}
	s.mu.Unlock()
	if l != nil {
		stop(l)
	}
	return nil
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
	l := s.links[id]
	delete(s.links, id)
	delete(s.dirty, id)
	if l != nil {
		l.stopping = true
	}
	s.mu.Unlock()
	if l != nil {
		stop(l)
	}
	return nil
}

// client is server id's live client, for the router: known is false when
// no server id is saved; err is remote.offline when it is not connected.
func (s *Servers) client(id string) (c *remote.Client, known bool, err error) {
	srv, ok := s.projects.savedServer(id)
	if !ok {
		return nil, false, nil
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	l := s.links[id]
	if l != nil && l.state == stateConnected && l.client != nil {
		return l.client, true, nil
	}
	state, since := stateOffline, s.started
	if l != nil {
		state, since = l.state, l.since
	}
	return nil, true, offlineErr(srv.Name, state, since, nil)
}

// Rename is bound: a server's new display name (F5.7.T4).
func (s *Servers) Rename(id, name string) error { return notYet("Rename") }

// RetryNow is bound: dial a reconnecting server at once (F5.7.T4).
func (s *Servers) RetryNow(id string) error { return notYet("RetryNow") }

// StopRetrying is bound: leave a reconnecting server offline (F5.7.T4).
func (s *Servers) StopRetrying(id string) error { return notYet("StopRetrying") }

// AnswerUpgrade is bound: the person's answer to an UpgradeAsk (F5.7.T4).
func (s *Servers) AnswerUpgrade(id string, endSessions bool) error {
	return notYet("AnswerUpgrade")
}

// Sessions is bound: the server's live terminals and chats (F5.7.T4).
func (s *Servers) Sessions(id string) ([]workspace.Session, error) {
	return nil, notYet("Sessions")
}

// EndSession is bound: ends one of the server's sessions (F5.7.T4).
func (s *Servers) EndSession(id, session string) error { return notYet("EndSession") }

// Browse is bound: a server directory's subdirectories (F6.1.T5).
func (s *Servers) Browse(id, path string) (DirList, error) { return DirList{}, notYet("Browse") }

// AddFolder is bound: adds a server folder and returns its qualified root
// (F6.1.T5).
func (s *Servers) AddFolder(id, path string) (string, error) { return "", notYet("AddFolder") }

// RemoveFolder is bound: forgets a server folder by its root (F6.1.T5).
func (s *Servers) RemoveFolder(root string) error { return notYet("RemoveFolder") }

// Tabs is bound: the remote tabs to reopen on launch (D21), read by the
// page once; F5.7.T4 keeps them as remote terminals and chats open, attach
// and close.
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
	links := make([]*link, 0, len(s.links))
	for _, l := range s.links {
		l.stopping = true
		links = append(links, l)
	}
	s.mu.Unlock()
	s.cancel()
	for _, l := range links {
		<-l.done
	}
	<-s.notified
	return nil
}
