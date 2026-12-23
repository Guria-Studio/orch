package remote

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/sshx"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// --- fakes -----------------------------------------------------------------

// fakeClock fires its timers only when Advance passes them, and hands its
// ticker channel to the test.
type fakeClock struct {
	mu     sync.Mutex
	now    time.Time
	timers []*fakeTimer
	ticks  chan time.Time
}

type fakeTimer struct {
	c       *fakeClock
	at      time.Time
	f       func()
	stopped bool
}

func newFakeClock() *fakeClock {
	return &fakeClock{now: time.Date(2026, 12, 13, 12, 0, 0, 0, time.UTC), ticks: make(chan time.Time)}
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) AfterFunc(d time.Duration, f func()) Timer {
	c.mu.Lock()
	defer c.mu.Unlock()
	t := &fakeTimer{c: c, at: c.now.Add(d), f: f}
	c.timers = append(c.timers, t)
	return t
}

func (c *fakeClock) Ticker(time.Duration) (<-chan time.Time, func()) { return c.ticks, func() {} }

func (t *fakeTimer) Stop() bool {
	t.c.mu.Lock()
	defer t.c.mu.Unlock()
	was := !t.stopped
	t.stopped = true
	return was
}

// Advance moves the clock on by d and runs the timers it passes.
func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	c.now = c.now.Add(d)
	var due []func()
	for _, t := range c.timers {
		if !t.stopped && !t.at.After(c.now) {
			t.stopped = true
			due = append(due, t.f)
		}
	}
	c.mu.Unlock()
	for _, f := range due {
		f()
	}
}

// fakeTransport serves probe+attach sessions from a pipe dialer's daemon
// when the key is installed, and a probe line otherwise; install sessions
// record what they were sent.
type fakeTransport struct {
	pipe  *sshx.PipeDialer
	probe string // the probe line a session without the key prints
	// probeAttach, when set, replaces ProbeAttach.
	probeAttach func(ctx context.Context, key string, onStep func(Step)) (io.ReadWriteCloser, error)
	finish      error // what Finish returns

	mu        sync.Mutex
	installed map[string]bool
	keys      []string // the key of each probe+attach, in order
	specs     []sshx.InstallSpec
	uploaded  bytes.Buffer
}

func (f *fakeTransport) ProbeAttach(ctx context.Context, key string, onStep func(Step)) (io.ReadWriteCloser, error) {
	f.mu.Lock()
	f.keys = append(f.keys, key)
	installed := f.installed[key]
	f.mu.Unlock()
	if f.probeAttach != nil {
		return f.probeAttach(ctx, key, onStep)
	}
	if installed {
		return f.pipe.Dial(ctx, "box")
	}
	return probeStream("Welcome to box\n" + f.probe + "\n"), nil
}

// ParseProbe is what the ssh transport does: sshx's parser and platform map.
func (f *fakeTransport) ParseProbe(out []byte) (Probe, error) {
	p, err := sshx.ParseProbe(out)
	if err != nil {
		return Probe{}, err
	}
	goos, goarch, err := p.Platform()
	if err != nil {
		return Probe{}, err
	}
	return Probe{Platform: Platform{goos, goarch}, Gzip: p.Gzip}, nil
}

func (f *fakeTransport) Install(_ context.Context, bin Binary) (InstallSession, error) {
	spec := sshx.InstallSpec{Key: bin.Key, Version: bin.Version, SHA256: bin.SHA256, Gzip: bin.Gzip, Size: bin.Size}
	if _, err := sshx.InstallCommand(spec); err != nil {
		return nil, err
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.specs = append(f.specs, spec)
	return &fakeInstall{f: f, key: spec.Key}, nil
}

func (f *fakeTransport) state() (keys []string, specs []sshx.InstallSpec, uploaded []byte) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.keys...), append([]sshx.InstallSpec(nil), f.specs...), bytes.Clone(f.uploaded.Bytes())
}

type fakeInstall struct {
	f   *fakeTransport
	key string
}

func (s *fakeInstall) Write(p []byte) (int, error) {
	s.f.mu.Lock()
	defer s.f.mu.Unlock()
	return s.f.uploaded.Write(p)
}

func (s *fakeInstall) Upload(src io.Reader, tick func(time.Duration) (<-chan time.Time, func()), report func(int64)) (int64, error) {
	return sshx.Upload(s, src, tick, report)
}

func (s *fakeInstall) Finish() error {
	s.f.mu.Lock()
	defer s.f.mu.Unlock()
	if s.f.finish != nil {
		return s.f.finish
	}
	s.f.installed[s.key] = true
	return nil
}

func (s *fakeInstall) Close() error { return nil }

// probeStream is a session that printed out and ended.
func probeStream(out string) io.ReadWriteCloser {
	return struct {
		io.Reader
		io.Writer
		io.Closer
	}{strings.NewReader(out), io.Discard, io.NopCloser(nil)}
}

const (
	testKey     = "v1.0.0-0123456789ab"
	testVersion = "v1.0.0"
	testSHA     = "0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef"
	linuxProbe  = "ORCH-PROBE Linux x86_64 gz /usr/bin/sha256sum"
)

// fakeBinaries has one build for linux/amd64.
type fakeBinaries struct {
	data []byte
	open func() (io.ReadCloser, error) // nil: a reader of data

	mu    sync.Mutex
	asked []Platform
}

func (b *fakeBinaries) For(goos, goarch string) (Binary, error) {
	b.mu.Lock()
	b.asked = append(b.asked, Platform{goos, goarch})
	b.mu.Unlock()
	if goos != "linux" || goarch != "amd64" {
		return Binary{}, workspace.NewCoded("remote.no_server_binary", "none", "os", goos, "arch", goarch)
	}
	open := b.open
	if open == nil {
		open = func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(b.data)), nil }
	}
	return Binary{Key: testKey, Version: testVersion, SHA256: testSHA, Gzip: true, Size: int64(len(b.data)), Open: open}, nil
}

func (b *fakeBinaries) platforms() []Platform {
	b.mu.Lock()
	defer b.mu.Unlock()
	return append([]Platform(nil), b.asked...)
}

// stateRecorder keeps every published state and passes each on a channel.
type stateRecorder struct {
	mu  sync.Mutex
	all []State
	ch  chan State
}

func newStateRecorder() *stateRecorder { return &stateRecorder{ch: make(chan State, 1024)} }

func (r *stateRecorder) publish(s State) {
	r.mu.Lock()
	r.all = append(r.all, s)
	r.mu.Unlock()
	r.ch <- s
}

func (r *stateRecorder) states() []State {
	r.mu.Lock()
	defer r.mu.Unlock()
	return append([]State(nil), r.all...)
}

// steps names each state as "state/step", consecutive repeats folded.
func (r *stateRecorder) steps() []string {
	var out []string
	for _, s := range r.states() {
		n := s.State
		if s.Step != "" {
			n += "/" + s.Step
		}
		if len(out) == 0 || out[len(out)-1] != n {
			out = append(out, n)
		}
	}
	return out
}

// until receives states until one satisfies ok.
func (r *stateRecorder) until(t *testing.T, what string, ok func(State) bool) State {
	t.Helper()
	for {
		if s := wait(t, r.ch, what); ok(s) {
			return s
		}
	}
}

// harness wires a connect to fakes over a pipe dialer.
type harness struct {
	tr    *fakeTransport
	bins  *fakeBinaries
	clock *fakeClock
	rec   *stateRecorder
	opts  ConnectOptions
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("HOME", dir)
	t.Setenv("SHELL", "/bin/sh")
	t.Setenv("HISTFILE", "")
	p := sshx.NewPipeDialer(sshx.PipeOptions{Dir: dir, Version: "v0.0.0-test", Logf: t.Logf})
	t.Cleanup(func() {
		if err := p.Close(); err != nil {
			t.Errorf("PipeDialer.Close: %v", err)
		}
	})
	h := &harness{
		tr:    &fakeTransport{pipe: p, probe: linuxProbe, installed: map[string]bool{}},
		bins:  &fakeBinaries{data: bytes.Repeat([]byte("orch"), 750)},
		clock: newFakeClock(),
		rec:   newStateRecorder(),
	}
	h.opts = ConnectOptions{
		Server: server, Transport: h.tr, Binaries: h.bins, Clock: h.clock,
		Hello:   wire.ClientHello{Proto: wire.ProtoV1, Client: "test"},
		Publish: h.rec.publish,
	}
	return h
}

type dialResult struct {
	c   *Client
	err error
}

// dial runs Dial in the background; the client is closed at cleanup.
func (h *harness) dial(t *testing.T) <-chan dialResult {
	t.Helper()
	ch := make(chan dialResult, 1)
	ctx := ctxT(t)
	go func() {
		c, err := Dial(ctx, h.opts)
		if c != nil {
			t.Cleanup(func() { _ = c.Close() })
		}
		ch <- dialResult{c, err}
	}()
	return ch
}

func equalSteps(t *testing.T, got, want []string) {
	t.Helper()
	if strings.Join(got, " → ") != strings.Join(want, " → ") {
		t.Errorf("states:\n got %s\nwant %s", strings.Join(got, " → "), strings.Join(want, " → "))
	}
}

// --- tests -----------------------------------------------------------------

func TestAnInstalledServerConnectsInOneSessionWithNoUpload(t *testing.T) {
	h := newHarness(t)
	h.tr.installed[testKey] = true
	h.opts.Platform = Platform{"linux", "amd64"}
	r := wait(t, h.dial(t), "Dial")
	if r.err != nil {
		t.Fatalf("Dial: %v", r.err)
	}
	equalSteps(t, h.rec.steps(), []string{
		"connecting/dialing", "connecting/probing", "connecting/attaching", "connected",
	})
	keys, specs, up := h.tr.state()
	if len(keys) != 1 || keys[0] != testKey {
		t.Errorf("probe+attach sessions: %v, want one with %s (FR-12)", keys, testKey)
	}
	if len(specs) != 0 || len(up) != 0 {
		t.Errorf("an installed server got %d install sessions and %d bytes", len(specs), len(up))
	}
	all := h.rec.states()
	if last := all[len(all)-1]; !last.LastContact.Equal(h.clock.Now()) {
		t.Errorf("connected's last contact = %v, want %v", last.LastContact, h.clock.Now())
	}
	if !all[0].LastContact.IsZero() {
		t.Errorf("dialing carries a contact before any: %v", all[0].LastContact)
	}
	info, err := r.c.Info(ctxT(t))
	if err != nil || info.Version != "v0.0.0-test" {
		t.Errorf("Info over the attach = %+v, %v", info, err)
	}
}

// gatedReader hands out the binary one chunk at a time: each Read reports
// on asked, then waits for a permit. Once it asks for chunk k, chunks
// before k were written and counted.
type gatedReader struct {
	chunks [][]byte
	asked  chan int
	permit chan struct{}
	next   int
}

func (g *gatedReader) Read(p []byte) (int, error) {
	if g.next == len(g.chunks) {
		return 0, io.EOF
	}
	g.asked <- g.next
	<-g.permit
	n := copy(p, g.chunks[g.next])
	g.next++
	return n, nil
}

func (g *gatedReader) Close() error { return nil }

func TestAFreshServerInstallsWithRisingProgressThenConnects(t *testing.T) {
	h := newHarness(t)
	data := h.bins.data
	g := &gatedReader{
		chunks: [][]byte{data[:1000], data[1000:2000], data[2000:]},
		asked:  make(chan int), permit: make(chan struct{}),
	}
	h.bins.open = func() (io.ReadCloser, error) { return g, nil }
	res := h.dial(t)

	for k := range g.chunks {
		wait(t, g.asked, "the upload's read")
		if k > 0 {
			h.clock.ticks <- h.clock.Now() // the progress tick (NFR-9)
			want := int64(k * 1000)
			h.rec.until(t, "installing progress", func(s State) bool {
				return s.Step == StepInstalling && s.Done == want
			})
		}
		g.permit <- struct{}{}
	}
	r := wait(t, res, "Dial")
	if r.err != nil {
		t.Fatalf("Dial: %v", r.err)
	}

	var done []int64
	for _, s := range h.rec.states() {
		if s.Step == StepInstalling {
			if s.Total != int64(len(data)) {
				t.Errorf("installing total = %d, want %d", s.Total, len(data))
			}
			done = append(done, s.Done)
		}
	}
	want := []int64{0, 1000, 2000, 3000}
	if len(done) != len(want) {
		t.Fatalf("installing progress %v, want %v", done, want)
	}
	for i := range want {
		if done[i] != want[i] {
			t.Errorf("installing progress %v, want %v", done, want)
			break
		}
	}
	equalSteps(t, h.rec.steps(), []string{
		"connecting/dialing", "connecting/probing", // probe, platform unknown
		"connecting/dialing", "connecting/probing", // the platform's key: not there either
		"connecting/installing",
		"connecting/starting", "connecting/probing", "connecting/attaching",
		"connected",
	})
	keys, specs, up := h.tr.state()
	if !bytes.Equal(up, data) {
		t.Errorf("uploaded %d bytes, want the binary's %d", len(up), len(data))
	}
	if len(specs) != 1 || specs[0] != (sshx.InstallSpec{Key: testKey, Version: testVersion, SHA256: testSHA, Gzip: true, Size: int64(len(data))}) {
		t.Errorf("install specs = %+v", specs)
	}
	if want := []string{probeOnlyKey, testKey, testKey}; strings.Join(keys, ",") != strings.Join(want, ",") {
		t.Errorf("probe+attach keys = %v, want %v", keys, want)
	}
}

func TestAKnownPlatformInstallsWithoutAnExtraProbe(t *testing.T) {
	h := newHarness(t)
	h.opts.Platform = Platform{"linux", "amd64"}
	h.clock.ticks = nil // no tick: Upload reports only its total
	r := wait(t, h.dial(t), "Dial")
	if r.err != nil {
		t.Fatalf("Dial: %v", r.err)
	}
	keys, specs, _ := h.tr.state()
	if strings.Join(keys, ",") != testKey+","+testKey || len(specs) != 1 {
		t.Errorf("sessions: probe+attach %v, installs %d; want probe, install, attach", keys, len(specs))
	}
}

func TestAnUnsupportedPlatformEndsOfflineWithNothingUploaded(t *testing.T) {
	h := newHarness(t)
	h.tr.probe = "ORCH-PROBE FreeBSD amd64 gz /sbin/sha256"
	r := wait(t, h.dial(t), "Dial")
	code, params := workspace.CodeOf(r.err)
	if code != "remote.unsupported_platform" || params["os"] != "FreeBSD" || params["arch"] != "amd64" {
		t.Fatalf("Dial = %v (%s %v), want remote.unsupported_platform {FreeBSD amd64}", r.err, code, params)
	}
	all := h.rec.states()
	last := all[len(all)-1]
	if last.State != StateOffline || last.Err != r.err || !last.Since.Equal(h.clock.Now()) {
		t.Errorf("final state = %+v", last)
	}
	if last.LastContact.IsZero() {
		t.Errorf("offline after a probe carries no last contact")
	}
	_, specs, up := h.tr.state()
	if len(specs) != 0 || len(up) != 0 {
		t.Errorf("%d install sessions, %d bytes uploaded to an unsupported server", len(specs), len(up))
	}
	if p := h.bins.platforms(); len(p) != 0 {
		t.Errorf("a binary was looked up for an unsupported server: %v", p)
	}
}

func TestADialThatNeverAnswersEndsAtTheDeadline(t *testing.T) {
	h := newHarness(t)
	h.tr.probeAttach = func(ctx context.Context, _ string, _ func(Step)) (io.ReadWriteCloser, error) {
		<-ctx.Done() // ssh hangs until killed
		return nil, ctx.Err()
	}
	res := h.dial(t)
	h.rec.until(t, "dialing", func(s State) bool { return s.Step == StepDialing })
	h.clock.Advance(ConnectDeadline - time.Second)
	select {
	case r := <-res:
		t.Fatalf("Dial ended before the deadline: %v", r.err)
	default:
	}
	h.clock.Advance(time.Second)
	r := wait(t, res, "Dial")
	if code, _ := workspace.CodeOf(r.err); code != "remote.timeout" {
		t.Fatalf("Dial = %v, want remote.timeout", r.err)
	}
	all := h.rec.states()
	if last := all[len(all)-1]; last.State != StateOffline || last.Err != r.err {
		t.Errorf("final state = %+v", last)
	}
}

func TestAnApprovalURLSurfacesAsApprovingAndStopsTheDeadline(t *testing.T) {
	h := newHarness(t)
	h.tr.installed[testKey] = true
	h.opts.Platform = Platform{"linux", "amd64"}
	const url = "https://login.tailscale.com/a/l1b2c3"
	release := make(chan struct{})
	h.tr.probeAttach = func(ctx context.Context, _ string, onStep func(Step)) (io.ReadWriteCloser, error) {
		onStep(Step{Step: StepApproving, URL: url})
		<-release
		return h.tr.pipe.Dial(ctx, "box")
	}
	res := h.dial(t)
	s := h.rec.until(t, "approving", func(s State) bool { return s.Step == StepApproving })
	if s.URL != url || s.State != StateConnecting {
		t.Errorf("approving state = %+v", s)
	}
	h.clock.Advance(10 * time.Minute) // the person takes their time: prompts are excepted
	close(release)
	r := wait(t, res, "Dial")
	if r.err != nil {
		t.Fatalf("Dial after approval: %v", r.err)
	}
	equalSteps(t, h.rec.steps(), []string{
		"connecting/dialing", "connecting/approving", "connecting/probing", "connecting/attaching", "connected",
	})
}

// remote cannot import sshx (sshx → daemon, whose tests import remote), so
// the names it shares with sshx are checked here.
func TestStepNamesMatchSshx(t *testing.T) {
	if StepApproving != sshx.StepApproving {
		t.Errorf("StepApproving = %q, sshx says %q", StepApproving, sshx.StepApproving)
	}
	if err := sshx.ValidInstallKey(probeOnlyKey); err != nil {
		t.Errorf("probeOnlyKey %q: %v", probeOnlyKey, err)
	}
}

func TestCodedFailuresPassThroughUnchanged(t *testing.T) {
	t.Run("classifier", func(t *testing.T) {
		h := newHarness(t)
		refused := workspace.NewCoded("ssh.auth_refused", "denied", "host", "box")
		h.tr.probeAttach = func(context.Context, string, func(Step)) (io.ReadWriteCloser, error) {
			return nil, refused
		}
		if r := wait(t, h.dial(t), "Dial"); r.err != refused {
			t.Errorf("Dial = %v, want the classifier's error itself", r.err)
		}
	})
	t.Run("installer", func(t *testing.T) {
		h := newHarness(t)
		h.clock.ticks = nil
		noSpace := workspace.NewCoded("remote.no_space", "full")
		h.tr.finish = noSpace
		r := wait(t, h.dial(t), "Dial")
		if r.err != noSpace {
			t.Errorf("Dial = %v, want the installer's error itself", r.err)
		}
		all := h.rec.states()
		if last := all[len(all)-1]; last.State != StateOffline || !errors.Is(last.Err, noSpace) {
			t.Errorf("final state = %+v", last)
		}
	})
}
