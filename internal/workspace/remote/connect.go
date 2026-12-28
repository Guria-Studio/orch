package remote

// The connect sequence (docs/arch/002-remote-workspace.md, C6 *States*, C7
// *Probe + attach* and *Install*, D12; FR-4, FR-6, FR-10..FR-12, NFR-8,
// NFR-9). Dial runs, over an injected Transport:
//
//	probe+attach ─┬─ HELLO ─────────────────────────────────→ attaching → connected
//	              └─ ORCH-PROBE → platform check → install → probe+attach → …
//
// When the server has the install key, the first session is the attach
// (FR-12: one session). Otherwise it prints a probe line; the platform is
// checked before anything is sent (FR-11), the binary for it is uploaded by
// an install session, and a last probe+attach starts it. The ssh transport
// runs every session with ControlMaster, so they share one authentication
// (D12). Every change is handed to Publish with the last contact time.

import (
	"bufio"
	"context"
	"errors"
	"fmt"
	"io"
	"sync"
	"time"

	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// This file names sshx's functions but cannot import the package: sshx
// imports daemon, whose tests import remote. The Transport is where they
// meet (the ssh one wraps sshx; the tests' fake calls the same functions).

// ConnectDeadline is how long a connect waits on the server (arch *Named
// caps*). It is not spent while a prompt waits on the person
// (StepAuthenticating, StepApproving), and it starts again whenever the
// server shows progress (a new step, more of the binary accepted), so an
// upload over a slow link is not cut while bytes still move.
const ConnectDeadline = 30 * time.Second

// probeOnlyKey is the key of a first probe+attach when the server's
// platform is not known yet. Install keys are <version>-<12 hex>, so no
// install is ever called that: the session can only probe.
const probeOnlyKey = "probe-only"

// maxProbeOutput caps what a probe session may print before it ends: a
// login banner and the probe line fit many times over.
const maxProbeOutput = 64 << 10

// Transport runs the sessions of a connect on one server. The ssh transport
// is the system ssh with sshx's argv and ControlMaster; tests use a pipe
// dialer behind a fake probe.
type Transport interface {
	// ProbeAttach runs the probe+attach session for key
	// (sshx.ProbeAttachCommand) and returns its stream once the server has
	// written a first byte: the daemon's HELLO when key is installed, else
	// a probe line, after which the stream ends. onStep is told of prompts
	// while the session starts (StepApproving with its URL,
	// StepAuthenticating); it must not block. The session lives until ctx
	// ends or the stream is closed. Its failures are the classifier's coded
	// errors, returned unchanged.
	ProbeAttach(ctx context.Context, key string, onStep func(Step)) (io.ReadWriteCloser, error)
	// ParseProbe reads what a probe session printed (sshx.ParseProbe) and
	// maps it to the server's platform (sshx.Probe.Platform): an
	// unsupported one is remote.unsupported_platform {os, arch}, a missing
	// or malformed probe line remote.protocol.
	ParseProbe(out []byte) (Probe, error)
	// Install starts the install session for bin (sshx.InstallCommand with
	// bin's key, version, sha256 and gzip flag), whose stdin takes the
	// binary.
	Install(ctx context.Context, bin Binary) (InstallSession, error)
}

// Step is a prompt a session reports while it starts (sshx.Step).
type Step struct {
	Step string // StepApproving or StepAuthenticating
	URL  string // StepApproving's approval URL
}

// Probe is what a probe session said about the server.
type Probe struct {
	Platform      // GOOS and GOARCH of the server binary it needs
	Gzip     bool // gunzip is on the server's PATH
}

// InstallSession is a running install: the binary is uploaded to it, then
// Finish ends its input and says how it went.
type InstallSession interface {
	// Upload writes src to the session's input and calls report with the
	// bytes accepted on every tick of a ticker started with tick, and once
	// more with the total at the end (sshx.Upload, whose period is
	// sshx.ProgressInterval). It returns the bytes written and the copy's
	// error.
	Upload(src io.Reader, tick func(time.Duration) (<-chan time.Time, func()), report func(int64)) (int64, error)
	// Finish closes the session's input and waits for it to end: nil when
	// it printed ORCH-INSTALLED, else sshx.ClassifyInstall's coded error.
	Finish() error
	// Close abandons the session.
	Close() error
}

// Binary is one server build the app carries.
type Binary struct {
	Key     string // install key (sshx.ValidInstallKey)
	Version string // what `orch --version` prints after "orch version "
	SHA256  string // hex sha256 the install script checks
	Gzip    bool   // Open's stream is gzipped
	Size    int64  // bytes Open's stream holds: the progress total, and what a server with no sha256 tool checks
	Open    func() (io.ReadCloser, error)
}

// BinarySource gives the server build for a platform (desktop/serverbin.go):
// remote.no_server_binary {os, arch} when the app has none.
type BinarySource interface {
	For(goos, goarch string) (Binary, error)
}

// Timer is a pending AfterFunc.
type Timer interface{ Stop() bool }

// Clock is the time a connect reads: injected, so tests drive the deadline
// and the upload's progress ticks without sleeping.
type Clock interface {
	Now() time.Time
	AfterFunc(d time.Duration, f func()) Timer
	// Ticker starts a ticker of period d (sshx.Ticker).
	Ticker(d time.Duration) (<-chan time.Time, func())
}

// RealClock is the wall clock.
type RealClock struct{}

func (RealClock) Now() time.Time                            { return time.Now() }
func (RealClock) AfterFunc(d time.Duration, f func()) Timer { return time.AfterFunc(d, f) }
func (RealClock) Ticker(d time.Duration) (<-chan time.Time, func()) {
	t := time.NewTicker(d)
	return t.C, t.Stop
}

// Platform is a server's GOOS and GOARCH.
type Platform struct{ OS, Arch string }

// ConnectOptions configure Dial.
type ConnectOptions struct {
	Server    string           // the server's id, for the Client
	Transport Transport        // required
	Binaries  BinarySource     // required
	Hello     wire.ClientHello // the client's HELLO
	Clock     Clock            // nil is RealClock
	Publish   func(State)      // each state, in order, from one goroutine at a time; nil drops them
	Deadline  time.Duration    // 0 is ConnectDeadline
	// Platform is the server's platform as a previous connect found it
	// (the daemon's HELLO says it); zero when unknown. Known, the first
	// session is already the attach of its install key (FR-12).
	Platform Platform
	// LastContact is when the server was last heard from before this
	// connect; the states carry it until the server answers.
	LastContact time.Time
	// Upgrade is the upgrade question the person answered yes (FR-14,
	// upgrade.go): a daemon of another build whose live sessions were all
	// shown in it is shut down, ending them, and the connect reaches the
	// new build. nil ends the connect with the question instead.
	Upgrade *UpgradeAsk
	// Consent, when set, is the person's choice about error reports, told to
	// the daemon before the connection is used (telemetry.go).
	Consent func() wire.Consent
}

// connector is one run of Dial.
type connector struct {
	opts  ConnectOptions
	clock Clock

	mu   sync.Mutex
	st   State
	dl   *deadline
	done bool // the final state was published; later steps are dropped
}

// Dial connects to a server: it walks the connect states, publishing each,
// and returns a Client over the attach once connected. ctx must live as
// long as the connection: the sessions are killed when it ends. A failure
// publishes StateOffline with the error and returns it: the classifier's
// and the installer's coded errors unchanged, remote.unsupported_platform
// before anything is uploaded, remote.timeout when the server stays silent
// past the deadline, and an *UpgradeNeeded (remote.version_mismatch, its
// state carrying the question) when a daemon of another build holds
// sessions the person has not agreed to end (upgrade.go).
func Dial(ctx context.Context, opts ConnectOptions) (*Client, error) {
	if opts.Transport == nil || opts.Binaries == nil {
		return nil, errors.New("remote: Dial needs a Transport and a BinarySource")
	}
	if opts.Clock == nil {
		opts.Clock = RealClock{}
	}
	if opts.Deadline <= 0 {
		opts.Deadline = ConnectDeadline
	}
	c := &connector{opts: opts, clock: opts.Clock}
	c.st = State{State: StateConnecting, LastContact: opts.LastContact}

	connCtx, cancel := context.WithCancelCause(ctx)
	c.dl = newDeadline(c.clock, opts.Deadline, func() { cancel(errTimeout) })
	cl, err := c.runChecked(connCtx)
	c.dl.stop()
	if err != nil {
		if ctx.Err() == nil && errors.Is(context.Cause(connCtx), errTimeout) {
			err = timeoutErr(opts.Deadline)
		}
		cancel(err)
		c.finish(offlineState(err, c.clock.Now()))
		return nil, err
	}
	go func() { <-cl.Done(); cancel(nil) }() // ends with the connection
	c.finish(State{State: StateConnected})
	return cl, nil
}

// errTimeout is the cause the deadline cancels the connect with.
var errTimeout = errors.New("remote: connect deadline")

// timeoutErr is remote.timeout.
func timeoutErr(d time.Duration) error {
	return workspace.NewCoded("remote.timeout",
		fmt.Sprintf("remote: the server did not answer within %s", d))
}

func (c *connector) run(ctx context.Context) (*Client, error) {
	key := probeOnlyKey
	if p := c.opts.Platform; p.OS != "" && p.Arch != "" {
		if b, err := c.opts.Binaries.For(p.OS, p.Arch); err == nil {
			key = b.Key
		}
	}
	cl, probe, err := c.probeAttach(ctx, key, StepDialing)
	if err != nil || cl != nil {
		return cl, err
	}
	// ParseProbe refused an unsupported platform before anything was sent.
	bin, err := c.opts.Binaries.For(probe.OS, probe.Arch)
	if err != nil {
		return nil, err
	}
	if bin.Key != key {
		// The first session did not know the key: the server may have it.
		if cl, _, err = c.probeAttach(ctx, bin.Key, StepDialing); err != nil || cl != nil {
			return cl, err
		}
	}
	if err := c.install(ctx, bin, probe.Gzip); err != nil {
		return nil, err
	}
	cl, _, err = c.probeAttach(ctx, bin.Key, StepStarting)
	if err != nil {
		return nil, err
	}
	if cl == nil {
		const detail = "the server still has no orch after installing it"
		return nil, workspace.NewCoded("remote.install_failed", "remote: "+detail, "detail", detail)
	}
	return cl, nil
}

// probeAttach runs one probe+attach session under step and returns the
// Client when it attached, or what the probe said when it did not.
func (c *connector) probeAttach(ctx context.Context, key, step string) (*Client, Probe, error) {
	c.step(State{Step: step})
	rwc, err := c.opts.Transport.ProbeAttach(ctx, key, c.onStep)
	if err != nil {
		return nil, Probe{}, err
	}
	c.contact()
	c.step(State{Step: StepProbing})
	br := bufio.NewReader(rwc)
	first, err := br.Peek(1)
	if err != nil {
		_ = rwc.Close()
		return nil, Probe{}, err
	}
	if first[0] != 0 {
		// Text, not a frame (a HELLO frame's length starts with a zero
		// byte, its payload being far under 16 MiB): the probe line.
		out, err := io.ReadAll(io.LimitReader(br, maxProbeOutput))
		_ = rwc.Close() // the session has ended, or printed too much
		if err != nil {
			return nil, Probe{}, err
		}
		c.contact()
		p, err := c.opts.Transport.ParseProbe(out)
		return nil, p, err
	}
	c.step(State{Step: StepAttaching})
	cl, err := Connect(ctx, peeked{br, rwc}, c.opts.Server, c.opts.Hello)
	if err != nil {
		return nil, Probe{}, err
	}
	c.contact()
	return cl, Probe{}, nil
}

// install uploads bin through an install session, publishing its progress
// on every tick (NFR-9).
func (c *connector) install(ctx context.Context, bin Binary, gunzip bool) error {
	if bin.Gzip && !gunzip {
		const detail = "the server has no gunzip to unpack the binary"
		return workspace.NewCoded("remote.install_failed", "remote: "+detail, "detail", detail)
	}
	src, err := bin.Open()
	if err != nil {
		return err
	}
	defer func() { _ = src.Close() }() // read-only: its Close says nothing
	c.step(State{Step: StepInstalling, Total: bin.Size})
	sess, err := c.opts.Transport.Install(ctx, bin)
	if err != nil {
		return err
	}
	var last int64
	_, err = sess.Upload(src, c.clock.Ticker, func(n int64) {
		if n > last {
			last = n
			c.step(State{Step: StepInstalling, Done: n, Total: max(bin.Size, n)})
		}
	})
	if err != nil {
		_ = sess.Close()
		if cerr := context.Cause(ctx); cerr != nil {
			return cerr
		}
		return fmt.Errorf("remote: uploading the server binary: %w", err)
	}
	if err := sess.Finish(); err != nil {
		return err // ClassifyInstall's coded error, unchanged
	}
	c.contact()
	return nil
}

// onStep takes a prompt step the transport reports while a session starts.
func (c *connector) onStep(s Step) {
	c.step(State{Step: s.Step, URL: s.URL})
}

// step publishes a connecting state with step's fields and the last
// contact. Leaving a prompt, or reaching a new step, starts the deadline
// again; entering a prompt stops it.
func (c *connector) step(s State) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.done {
		return
	}
	s.State = StateConnecting
	s.LastContact = c.st.LastContact
	if prompting(s.Step) {
		c.dl.pause()
	} else {
		c.dl.restart()
	}
	c.st = s
	c.publishLocked()
}

// contact records that the server was heard from now.
func (c *connector) contact() {
	c.mu.Lock()
	c.st.LastContact = c.clock.Now()
	c.mu.Unlock()
}

// finish publishes the final state; nothing is published after it.
func (c *connector) finish(s State) {
	c.mu.Lock()
	defer c.mu.Unlock()
	s.LastContact = c.st.LastContact
	c.st = s
	c.done = true
	c.publishLocked()
}

func (c *connector) publishLocked() {
	if c.opts.Publish != nil {
		c.opts.Publish(c.st)
	}
}

// peeked is a stream whose first bytes a bufio.Reader already holds.
type peeked struct {
	r *bufio.Reader
	io.ReadWriteCloser
}

func (p peeked) Read(b []byte) (int, error) { return p.r.Read(b) }

// deadline fires once after d of running time; pause stops the count and
// restart starts a fresh d.
type deadline struct {
	clock Clock
	d     time.Duration
	fire  func()

	mu      sync.Mutex
	timer   Timer
	stopped bool
}

func newDeadline(clock Clock, d time.Duration, fire func()) *deadline {
	dl := &deadline{clock: clock, d: d, fire: fire}
	dl.restart()
	return dl
}

func (dl *deadline) restart() {
	dl.mu.Lock()
	defer dl.mu.Unlock()
	if dl.stopped {
		return
	}
	if dl.timer != nil {
		dl.timer.Stop()
	}
	dl.timer = dl.clock.AfterFunc(dl.d, dl.fire)
}

func (dl *deadline) pause() {
	dl.mu.Lock()
	defer dl.mu.Unlock()
	if dl.timer != nil {
		dl.timer.Stop()
		dl.timer = nil
	}
}

func (dl *deadline) stop() {
	dl.mu.Lock()
	defer dl.mu.Unlock()
	dl.stopped = true
	if dl.timer != nil {
		dl.timer.Stop()
		dl.timer = nil
	}
}
