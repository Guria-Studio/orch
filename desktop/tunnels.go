package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/Guria-Studio/orch/internal/tunnel"
)

// Tunnels is the service behind the browser tab's "Compartir": it puts one of
// the project's local servers on the internet through a Cloudflare quick
// tunnel (a random https://xxxx-xxxx.trycloudflare.com address, no account),
// the way an editor's port forwarding does.
//
// Nothing is exposed without a person confirming it, and the backend enforces
// that, not only the dialog: PrepareShare returns what will happen with a
// short-lived single-use token, and Share starts nothing without it.
//
// Each share is its own tunnel.Manager. The Manager supervises exactly one
// child (its state machine refuses a second Start with ErrAlreadyRunning, and
// its lock, pid, state and log files live under one directory), which is the
// dashboard's shape; giving every share its own Manager and its own state
// directory reuses all of it (process group, SIGTERM then SIGKILL, URL capture
// and redaction) without touching the dashboard's use of the package.
type Tunnels struct {
	browser *Browser

	// Replaced by tests so no real cloudflared, clock or config file is used.
	now     func() time.Time
	lookup  func() tunnel.Binary
	host    func() tunnel.Host
	blocker func() string
	spawn   tunnel.SpawnFunc // nil: the package's real one
	// stateRoot holds one directory per share (the Manager's files); empty
	// means a folder under the system's temp directory.
	stateRoot string
	// emit tells the window the list of shares changed; main sets it.
	emit func(name string, data any)

	mu        sync.Mutex
	shares    map[string]*share
	tokens    map[string]pendingShare
	lastCheck time.Time
	closed    bool
	stopping  sync.WaitGroup
}

func newTunnels(b *Browser) *Tunnels {
	return &Tunnels{
		browser: b,
		now:     time.Now,
		lookup:  func() tunnel.Binary { return tunnel.LookupBinary("") },
		host:    tunnel.DetectHost,
		blocker: tunnel.ConfigBlocker,
		shares:  map[string]*share{},
		tokens:  map[string]pendingShare{},
	}
}

const (
	// Share states.
	ShareStarting = "starting"
	ShareLive     = "live"
	ShareFailed   = "failed"
	ShareStopped  = "stopped"

	maxShares          = 5
	shareTokenTTL      = 60 * time.Second
	shareCheckEvery    = 10 * time.Second
	maxPendingTokens   = 16
	maxShareErrorRunes = 300
	maxErrorLines      = 6
	urlWaitSeconds     = 30

	// reasonConfigBlocked: cloudflared is there but a config file stops quick
	// tunnels (the package's ConfigBlocker explains).
	reasonConfigBlocked = "config_blocked"

	// The window listens for this event to refresh its list and badge.
	eventSharesChanged = "shares-changed"
)

// ErrShareNotConfirmed is Share's answer to a missing, expired, used or
// mismatched confirmation. Nothing was started.
var ErrShareNotConfirmed = codedErr("share.not_confirmed", "the confirmation is missing, expired or for another port: press Share again")

// errShuttingDown refuses a share while the app quits.
var errShuttingDown = codedErr("share.shutting_down", "orch is shutting down")

func errInvalidPort(port int) error {
	return codedErr("share.invalid_port", fmt.Sprintf("%d is not a valid port", port), "port", strconv.Itoa(port))
}

func errShareLimit() error {
	return codedErr("share.limit", fmt.Sprintf("%d ports are already shared: stop one before sharing another", maxShares), "max", strconv.Itoa(maxShares))
}

// Share is one port on the internet (or on its way there).
type Share struct {
	ID      string `json:"id"`
	Root    string `json:"root"`
	Port    int    `json:"port"`
	Process string `json:"process"`
	// URL is empty until cloudflared reports it and it matches the quick
	// tunnel's address in full.
	URL       string    `json:"url"`
	State     string    `json:"state"` // starting | live | failed | stopped
	StartedAt time.Time `json:"startedAt"`
	Error     string    `json:"error"`
	// ErrorCode and ErrorParams say Error for the page to translate
	// (coded.go); params: "port", "exitCode", and "detail" (cloudflared's
	// sanitized last lines, as Error ends with them).
	ErrorCode   string            `json:"errorCode,omitempty"`
	ErrorParams map[string]string `json:"errorParams,omitempty"`
}

// ShareFacts is what the confirmation dialog shows, and the token that proves
// it was shown for this port of this folder.
type ShareFacts struct {
	Root     string   `json:"root"`
	Port     int      `json:"port"`
	Process  string   `json:"process"`
	Command  string   `json:"command"`
	Warnings []string `json:"warnings"`
	// WarningCodes say each of Warnings for the page to translate, in the
	// same order (coded.go); the port they name is Port.
	WarningCodes []string `json:"warningCodes"`
	// Token is single use, bound to Root and Port, and valid until ExpiresAt.
	Token     string    `json:"token"`
	ExpiresAt time.Time `json:"expiresAt"`
}

type ShareInstallStep struct {
	Title   string `json:"title"`
	Command string `json:"command"`
}

type ShareInstallGuide struct {
	ID    string             `json:"id"`
	Label string             `json:"label"`
	Steps []ShareInstallStep `json:"steps"`
}

// ShareCapability says whether this machine can share, and when it cannot,
// how to fix it. orch never installs anything: the guides are for the person.
type ShareCapability struct {
	Available bool   `json:"available"`
	Reason    string `json:"reason"` // tunnel.ReasonOK, ReasonBinaryMissing or config_blocked
	Version   string `json:"version"`
	Blocker   string `json:"blocker"`
	// BlockerPath is the config file Blocker names, for the page's own wording.
	BlockerPath      string              `json:"blockerPath,omitempty"`
	Guides           []ShareInstallGuide `json:"guides"`
	RecommendedGuide string              `json:"recommendedGuide"`
	DocsURL          string              `json:"docsUrl"`
}

// MissingBinaryError is Share's answer when cloudflared is not on PATH: the
// package's own install guidance, with the structured guides beside it.
type MissingBinaryError struct{ Capability ShareCapability }

func (e *MissingBinaryError) Error() string { return tunnel.MissingBinaryMessage() }

// MarshalJSON is the Wails error's cause the page reads (coded.go): the code,
// and the capability with its install guides.
func (e *MissingBinaryError) MarshalJSON() ([]byte, error) {
	return json.Marshal(struct {
		Code       string          `json:"code"`
		Capability ShareCapability `json:"capability"`
	}{"share.cloudflared_missing", e.Capability})
}

type pendingShare struct {
	root    string
	port    int
	expires time.Time
}

type share struct {
	Share
	mgr *tunnel.Manager
	dir string
	pid int
	// stopped: a stop was asked for. failure: why this orch stopped it itself.
	stopped bool
	failure *Coded
}

// Capability is bound: whether cloudflared can create a quick tunnel here.
func (t *Tunnels) Capability() ShareCapability {
	bin := t.lookup()
	c := ShareCapability{Version: bin.Version, Reason: tunnel.ReasonOK, Guides: []ShareInstallGuide{}}
	switch {
	case !bin.Found:
		c.Reason = tunnel.ReasonBinaryMissing
		h := t.host()
		for _, g := range tunnel.InstallGuides(h.Arch) {
			guide := ShareInstallGuide{ID: g.ID, Label: g.Label}
			for _, s := range g.Steps {
				guide.Steps = append(guide.Steps, ShareInstallStep{Title: s.Title, Command: s.Command})
			}
			c.Guides = append(c.Guides, guide)
		}
		c.RecommendedGuide, c.DocsURL = h.RecommendedGuide, tunnel.DocsURL
	default:
		if path := t.blocker(); path != "" {
			c.Reason, c.Blocker, c.BlockerPath = reasonConfigBlocked, tunnel.BlockerMessage(path), path
		}
	}
	c.Available = c.Reason == tunnel.ReasonOK
	return c
}

// ready is nil when a quick tunnel can start: a *MissingBinaryError when
// cloudflared is not installed, a plain error when a config file blocks it.
func (t *Tunnels) ready() (tunnel.Binary, error) {
	c := t.Capability()
	switch c.Reason {
	case tunnel.ReasonOK:
		return t.lookup(), nil
	case tunnel.ReasonBinaryMissing:
		return tunnel.Binary{}, &MissingBinaryError{Capability: c}
	default:
		return tunnel.Binary{}, codedErr("share.config_blocked", c.Blocker, "path", c.BlockerPath)
	}
}

// listener is the project's process listening on port right now, by the same
// detection the start page lists.
func (t *Tunnels) listener(root string, port int) (Listener, error) {
	if port < 1 || port > 65535 {
		return Listener{}, errInvalidPort(port)
	}
	ls, err := t.browser.Listening(root)
	if err != nil {
		return Listener{}, err
	}
	for _, l := range ls {
		if l.Port != port || !l.Matched {
			continue
		}
		return l, nil
	}
	return Listener{}, codedErr("share.not_listening", fmt.Sprintf("port %d is not listening in this project", port), "port", strconv.Itoa(port))
}

// tunnelHost is where the tunnel reaches l: a server on ::1 only (a dev server
// bound to "localhost") is not on 127.0.0.1, where the tunnel connects by
// default, and would be shared as an error page.
func tunnelHost(l Listener) string {
	if strings.Contains(l.URL, tunnel.LoopbackV6) {
		return tunnel.LoopbackV6
	}
	return ""
}

func shareCommand(l Listener) string {
	// The Host is rewritten to localhost (AsLocalhost in startLocked): a dev
	// server that checks it (Vite, Astro) answers the tunnel's hostname 403.
	args := append(tunnel.ProviderArgsTo(tunnel.ProviderCloudflared, tunnelHost(l), l.Port), tunnel.AsLocalhostArgs(l.Port)...)
	return tunnel.Command + " " + strings.Join(args, " ")
}

func (s *share) active() bool { return s.view().State == ShareStarting || s.view().State == ShareLive }

// PrepareShare is bound: step one of sharing. It checks that port is one of
// root's servers and that cloudflared can run, starts nothing, and returns the
// facts to show with the token Share needs.
func (t *Tunnels) PrepareShare(root string, port int) (ShareFacts, error) {
	if port < 1 || port > 65535 {
		return ShareFacts{}, errInvalidPort(port)
	}
	if _, err := t.ready(); err != nil {
		return ShareFacts{}, err
	}
	l, err := t.listener(root, port)
	if err != nil {
		return ShareFacts{}, err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.closed {
		return ShareFacts{}, errShuttingDown
	}
	if t.activeLocked() >= maxShares {
		return ShareFacts{}, errShareLimit()
	}
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return ShareFacts{}, fmt.Errorf("could not create the confirmation: %w", err)
	}
	token := hex.EncodeToString(buf)
	now := t.now()
	for k, p := range t.tokens {
		if now.After(p.expires) {
			delete(t.tokens, k)
		}
	}
	for len(t.tokens) >= maxPendingTokens {
		var oldest string
		for k, p := range t.tokens {
			if oldest == "" || p.expires.Before(t.tokens[oldest].expires) {
				oldest = k
			}
		}
		delete(t.tokens, oldest)
	}
	expires := now.Add(shareTokenTTL)
	t.tokens[token] = pendingShare{root: root, port: port, expires: expires}
	return ShareFacts{
		Root: root, Port: port, Process: l.Process, Command: shareCommand(l),
		Warnings: []string{
			fmt.Sprintf("A public URL on the internet will be created that points to localhost:%d.", port),
			"Anyone with the link can reach this server. There is no authentication.",
			"The URL stays open until you stop it or quit the app.",
		},
		WarningCodes: []string{"share.warning.public_url", "share.warning.anyone", "share.warning.until_stopped"},
		Token:        token, ExpiresAt: expires,
	}, nil
}

// consume spends token: whatever the outcome, it is gone afterwards.
func (t *Tunnels) consume(token, root string, port int) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	p, ok := t.tokens[token]
	delete(t.tokens, token)
	return token != "" && ok && !t.now().After(p.expires) && p.root == root && p.port == port
}

func (t *Tunnels) activeLocked() int {
	n := 0
	for _, s := range t.shares {
		if s.active() {
			n++
		}
	}
	return n
}

// Share is bound: step two. It starts the tunnel only with the token
// PrepareShare gave for this very root and port, and re-checks everything the
// frontend said. A port already shared returns its existing share.
func (t *Tunnels) Share(root string, port int, token string) (Share, error) {
	if !t.consume(token, root, port) {
		return Share{}, ErrShareNotConfirmed
	}
	bin, err := t.ready()
	if err != nil {
		return Share{}, err
	}
	l, err := t.listener(root, port)
	if err != nil {
		return Share{}, err
	}

	t.mu.Lock()
	if t.closed {
		t.mu.Unlock()
		return Share{}, errShuttingDown
	}
	var stale []*share
	for id, s := range t.shares {
		if s.Port != port {
			continue
		}
		if s.active() {
			v := s.view()
			t.mu.Unlock()
			return v, nil
		}
		delete(t.shares, id) // a failed one does not hold the port
		stale = append(stale, s)
	}
	if t.activeLocked() >= maxShares {
		t.mu.Unlock()
		for _, s := range stale {
			t.halt(s)
		}
		return Share{}, errShareLimit()
	}
	s, err := t.startLocked(bin, root, l)
	if err == nil {
		t.shares[s.ID] = s
		t.lastCheck = t.now() // the listener was just verified
	}
	view := Share{}
	if err == nil {
		view = s.view()
	}
	t.mu.Unlock()
	for _, old := range stale {
		t.halt(old)
	}
	if err != nil {
		return Share{}, err
	}
	t.changed()
	return view, nil
}

func (t *Tunnels) startLocked(bin tunnel.Binary, root string, l Listener) (*share, error) {
	idb := make([]byte, 8)
	if _, err := rand.Read(idb); err != nil {
		return nil, fmt.Errorf("could not create the tunnel: %w", err)
	}
	id := hex.EncodeToString(idb)
	base := t.stateRoot
	if base == "" {
		base = filepath.Join(os.TempDir(), "orch-shares")
	}
	dir := filepath.Join(base, id)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("could not create the tunnel: %w", err)
	}
	mgr := tunnel.NewManager(dir, t.spawn, 200)
	st, err := mgr.Start(tunnel.ManagerConfig{
		Provider: tunnel.ProviderCloudflared, Command: bin.Path, Port: l.Port, Host: tunnelHost(l), AsLocalhost: true, URLParseTimeoutS: urlWaitSeconds,
	})
	if err != nil {
		_ = os.RemoveAll(dir)
		return nil, fmt.Errorf("could not start cloudflared: %w", err)
	}
	pid := 0
	if st.PID != nil {
		pid = *st.PID
	}
	return &share{
		Share: Share{ID: id, Root: root, Port: l.Port, Process: l.Process, State: ShareStarting, StartedAt: t.now()},
		mgr:   mgr, dir: dir, pid: pid,
	}, nil
}

// view is the share as the window sees it, read off the Manager. The URL is
// only ever the quick tunnel's own address, checked in full here once more.
func (s *share) view() Share {
	v := s.Share
	st := s.mgr.Status()
	switch {
	case s.stopped:
		v.State = ShareStopped
	case s.failure != nil:
		v.State, v.Error, v.ErrorCode, v.ErrorParams = ShareFailed, s.failure.Error(), s.failure.Code, s.failure.Params
	case st.State == tunnel.StateError || st.State == tunnel.StateIdle || st.State == tunnel.StateStopping:
		v.State = ShareFailed
		e := newCoded("share.cloudflared_exited", "cloudflared exited")
		if st.LastExitCode != nil {
			code := strconv.Itoa(*st.LastExitCode)
			e = newCoded("share.cloudflared_exited_code", "cloudflared exited (code "+code+")", "exitCode", code)
		}
		v.Error, v.ErrorCode, v.ErrorParams = e.Error(), e.Code, e.Params
		if tail := sanitizeTail(s.mgr.LogsSnapshot()); tail != "" {
			v.Error += ": " + tail
			if v.ErrorParams == nil {
				v.ErrorParams = map[string]string{}
			}
			v.ErrorParams["detail"] = tail
		}
	case st.URL != nil && tunnel.IsQuickTunnelURL(*st.URL):
		v.State, v.URL = ShareLive, *st.URL
	default:
		v.State = ShareStarting
		if st.LastError != nil && *st.LastError == "url_parse_timeout" {
			v.Error, v.ErrorCode = "cloudflared has not given a URL yet; you can stop it", "share.no_url_yet"
		}
	}
	return v
}

// List is bound: every share, oldest first. At most every shareCheckEvery it
// also asks which servers still listen, and stops the share of one that does
// not; nothing polls in the background, so the window's refresh drives it.
func (t *Tunnels) List() []Share {
	t.mu.Lock()
	var roots []string
	due := !t.lastCheck.IsZero() && t.now().Sub(t.lastCheck) < shareCheckEvery
	if !due {
		for _, s := range t.shares {
			if s.active() && !sliceHas(roots, s.Root) {
				roots = append(roots, s.Root)
			}
		}
		if len(roots) > 0 {
			t.lastCheck = t.now()
		}
	} else {
		roots = nil
	}
	t.mu.Unlock()

	var gone []*share
	for _, root := range roots {
		ls, err := t.browser.Listening(root)
		if err != nil {
			continue // not knowing is not a reason to close a share
		}
		t.mu.Lock()
		for _, s := range t.shares {
			if s.Root != root || !s.active() {
				continue
			}
			found := false
			for _, l := range ls {
				if l.Port == s.Port && l.Matched {
					found = true
					break
				}
			}
			if !found {
				s.failure = newCoded("share.server_stopped", fmt.Sprintf("The server on port %d stopped listening: the public URL was closed.", s.Port), "port", strconv.Itoa(s.Port))
				gone = append(gone, s)
			}
		}
		t.mu.Unlock()
	}
	for _, s := range gone {
		t.halt(s)
	}
	if len(gone) > 0 {
		t.changed()
	}

	t.mu.Lock()
	defer t.mu.Unlock()
	out := make([]Share, 0, len(t.shares))
	for _, s := range t.shares {
		out = append(out, s.view())
	}
	sort.Slice(out, func(i, j int) bool {
		if !out[i].StartedAt.Equal(out[j].StartedAt) {
			return out[i].StartedAt.Before(out[j].StartedAt)
		}
		return out[i].ID < out[j].ID
	})
	return out
}

func sliceHas(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// halt ends a share's process and removes its files. It is safe to call twice
// and from several goroutines: the Manager signals the whole process group
// (SIGTERM, then SIGKILL after 5 s), and a last look at the pid makes sure
// nothing is left.
func (t *Tunnels) halt(s *share) {
	if _, err := s.mgr.Stop(); err != nil && !errors.Is(err, tunnel.ErrNotRunning) {
		log.Printf("orch-desktop: stopping a shared port: %v", err)
	}
	if s.pid > 0 && syscall.Kill(s.pid, 0) == nil {
		_ = syscall.Kill(-s.pid, syscall.SIGKILL) // the child leads its own group
		_ = syscall.Kill(s.pid, syscall.SIGKILL)
	}
	_ = os.RemoveAll(s.dir)
}

// Stop is bound: ends a share, or dismisses a failed one. Stopping what is not
// there is not an error.
func (t *Tunnels) Stop(id string) error {
	t.mu.Lock()
	s, ok := t.shares[id]
	if !ok {
		t.mu.Unlock()
		return nil
	}
	delete(t.shares, id)
	s.stopped = true
	t.stopping.Add(1)
	t.mu.Unlock()
	defer t.stopping.Done()
	t.halt(s)
	t.changed()
	return nil
}

// shutdown ends every share and refuses new ones. It is not exported so it is
// not bound to the page: main runs it when the app quits, and running it twice
// is harmless.
func (t *Tunnels) shutdown() {
	t.mu.Lock()
	t.closed = true
	all := make([]*share, 0, len(t.shares))
	for id, s := range t.shares {
		s.stopped = true
		all = append(all, s)
		delete(t.shares, id)
	}
	t.stopping.Add(len(all))
	t.mu.Unlock()
	for _, s := range all {
		t.halt(s)
		t.stopping.Done()
	}
	t.stopping.Wait()
	if len(all) > 0 {
		t.changed()
	}
}

func (t *Tunnels) changed() {
	if t.emit != nil {
		t.emit(eventSharesChanged, nil)
	}
}

var (
	tailBearer = regexp.MustCompile(`(?i)(bearer\s+)\S+`)
	tailSecret = regexp.MustCompile(`(?i)((?:token|secret|key|password|passwd|auth\w*|credential\w*)\s*[=:]\s*)\S+`)
	tailUUID   = regexp.MustCompile(`\b[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}\b`)
	// A long unbroken run of token characters. No hyphen in the class, so the
	// quick tunnel's own hyphenated words are not mistaken for one.
	tailLong = regexp.MustCompile(`[A-Za-z0-9_+=/]{24,}`)
)

// sanitizeTail is the last lines of cloudflared's output as one short string
// for the window: anything shaped like a token, key or id is replaced, and the
// whole is cut to maxShareErrorRunes.
func sanitizeTail(lines []string) string {
	var kept []string
	for _, l := range lines {
		if l = strings.TrimSpace(l); l != "" {
			kept = append(kept, l)
		}
	}
	if len(kept) > maxErrorLines {
		kept = kept[len(kept)-maxErrorLines:]
	}
	for i, l := range kept {
		l = tailBearer.ReplaceAllString(l, "${1}***")
		l = tailSecret.ReplaceAllString(l, "${1}***")
		l = tailUUID.ReplaceAllString(l, "***")
		l = tailLong.ReplaceAllString(l, "***")
		kept[i] = l
	}
	out := strings.Join(kept, " | ")
	if r := []rune(out); len(r) > maxShareErrorRunes {
		out = string(r[:maxShareErrorRunes]) + "…"
	}
	return out
}
