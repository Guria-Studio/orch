package remote

import (
	"bytes"
	"context"
	"errors"
	"io"
	"net"
	"regexp"
	"slices"
	"strconv"
	"sync"
	"syscall"
	"testing"

	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/daemon"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// --- a server whose daemon can be replaced, crash, or see the host reboot ---

const (
	oldBuild   = "v0.30.0-aaaaaaaaaaaa"
	oldVersion = "v0.30.0"
)

// box is one server for these tests: an in-process daemon of a chosen build
// on a temp HOME, reached over net.Pipe whatever the install key, as the
// attach command reaches whatever daemon owns the socket. Each daemon it
// starts is a new generation, which its HELLO shows as a new pid (they all
// run in the test's process); boot is the host's boot id. After a
// connection asks daemon.shutdown, the next dial waits for that daemon to
// exit and starts one of build next, as the new install's attach does.
type box struct {
	t    *testing.T
	home string

	mu       sync.Mutex
	gen      *boxDaemon
	n        int    // generations started
	boot     string // the host's boot id
	next     string // the build started after a shutdown
	shutdown bool   // a connection asked daemon.shutdown
	down     bool   // dials fail as an unreachable host
	live     []io.ReadWriteCloser
	// beforeShutdown, when set, runs once just before a daemon.shutdown
	// frame is written: what another Mac does between the app's list of
	// the sessions and its shutdown.
	beforeShutdown func()
}

// boxDaemon is one generation: its daemon and the connections it serves.
type boxDaemon struct {
	d       *daemon.Daemon
	build   string
	pid     int
	ctx     context.Context
	cancel  context.CancelFunc
	serving sync.WaitGroup
}

func newBox(t *testing.T, build string) *box {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	t.Setenv("SHELL", "/bin/sh")
	t.Setenv("HISTFILE", "")
	b := &box{t: t, home: home, boot: "boot-1", next: testKey}
	b.mu.Lock()
	b.startLocked(build)
	b.mu.Unlock()
	t.Cleanup(func() {
		b.mu.Lock()
		g := b.gen
		b.gen = nil
		b.mu.Unlock()
		if g != nil {
			if err := g.stop(); err != nil {
				t.Errorf("daemon.Close: %v", err)
			}
		}
	})
	return b
}

func (b *box) startLocked(build string) {
	b.t.Helper()
	d, err := daemon.New(daemon.Options{Home: b.home, Version: versionOf(build), Build: build, Logf: b.t.Logf})
	if err != nil {
		b.t.Fatalf("daemon.New: %v", err)
	}
	b.n++
	g := &boxDaemon{d: d, build: build, pid: 1000 + b.n}
	g.ctx, g.cancel = context.WithCancel(context.Background())
	b.gen = g
}

// versionOf is the orch version of a test build.
func versionOf(build string) string {
	if build == oldBuild {
		return oldVersion
	}
	return testVersion
}

// stop ends the generation as its process exiting would: every connection,
// then every session.
func (g *boxDaemon) stop() error {
	g.cancel()
	g.serving.Wait()
	return g.d.Close()
}

// dial is a stream to the daemon of the moment, its HELLO showing the
// generation's pid and the host's boot id; spy, when set, sees each write.
func (b *box) dial(spy func([]byte)) (io.ReadWriteCloser, error) {
	b.mu.Lock()
	if b.down {
		b.mu.Unlock()
		return nil, workspace.NewCoded("ssh.unreachable", "ssh: box is unreachable", "host", "box")
	}
	if b.shutdown { // the old daemon exits; the new install's attach starts its own
		old := b.gen
		b.shutdown = false
		b.mu.Unlock()
		if err := old.stop(); err != nil {
			b.t.Errorf("the shut-down daemon's Close: %v", err)
		}
		b.mu.Lock()
		b.startLocked(b.next)
	}
	g, boot := b.gen, b.boot
	client, srv := net.Pipe()
	g.serving.Add(1)
	go func() {
		defer g.serving.Done()
		if err := g.d.ServeConn(g.ctx, srv); err != nil {
			b.t.Logf("box: %v", err)
		}
	}()
	b.live = append(b.live, client)
	b.mu.Unlock()

	sh, err := wire.ReadServerHello(client)
	if err != nil {
		_ = client.Close()
		return nil, err
	}
	sh.PID, sh.Boot = g.pid, boot
	var hello bytes.Buffer
	if err := wire.WriteHello(&hello, sh); err != nil {
		_ = client.Close()
		return nil, err
	}
	return &boxStream{r: io.MultiReader(&hello, client), rwc: client, spy: spy}, nil
}

// boxStream is a dialed stream whose HELLO was rewritten.
type boxStream struct {
	r   io.Reader
	rwc io.ReadWriteCloser
	spy func([]byte)
}

func (s *boxStream) Read(p []byte) (int, error) { return s.r.Read(p) }
func (s *boxStream) Close() error               { return s.rwc.Close() }
func (s *boxStream) Write(p []byte) (int, error) {
	if s.spy != nil {
		s.spy(p)
	}
	return s.rwc.Write(p)
}

// sawShutdown is the spy of the app's connections: a frame naming
// daemon.shutdown means the daemon is going. beforeShutdown runs first,
// before the frame reaches the daemon.
func (b *box) sawShutdown(p []byte) {
	if bytes.Contains(p, []byte(`"`+wire.MethodDaemonShutdown+`"`)) {
		b.mu.Lock()
		hook := b.beforeShutdown
		b.beforeShutdown = nil
		b.mu.Unlock()
		if hook != nil {
			hook()
		}
		b.mu.Lock()
		b.shutdown = true
		b.mu.Unlock()
	}
}

// refusedShutdown tells the box the daemon.shutdown its spy saw was refused:
// the daemon serves on, and the next dial reaches it, not a new one.
func (b *box) refusedShutdown() {
	b.mu.Lock()
	b.shutdown = false
	b.mu.Unlock()
}

// cut drops every connection and fails new dials, until the next restart.
func (b *box) cut() {
	b.mu.Lock()
	b.down = true
	live := b.live
	b.live = nil
	b.mu.Unlock()
	for _, rwc := range live {
		_ = rwc.Close() // net.Pipe's Close never fails
	}
}

// restart replaces the daemon with a fresh one of the same build, as a crash
// and the next attach do; with reboot the host restarted too (a new boot
// id). Its sessions die with the old one. Dials work again afterwards.
func (b *box) restart(reboot bool) {
	b.t.Helper()
	b.cut()
	b.mu.Lock()
	old := b.gen
	b.mu.Unlock()
	if err := old.stop(); err != nil {
		b.t.Errorf("the crashed daemon's Close: %v", err)
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	b.startLocked(old.build)
	if reboot {
		b.boot = "boot-2"
	}
	b.down = false
}

// The box as a Transport: every key reaches the daemon of the moment.
func (b *box) ProbeAttach(_ context.Context, _ string, _ func(Step)) (io.ReadWriteCloser, error) {
	return b.dial(b.sawShutdown)
}

func (b *box) ParseProbe([]byte) (Probe, error) { return Probe{}, errors.New("box: no probe") }

func (b *box) Install(context.Context, Binary) (InstallSession, error) {
	return nil, errors.New("box: no install")
}

// previousApp is a client of the old build, as the app before its upgrade
// was: its daemon serves it everything.
func (b *box) previousApp(t *testing.T) *Client {
	t.Helper()
	rwc, err := b.dial(nil)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	c, err := Connect(ctxT(t), rwc, server, wire.ClientHello{Proto: wire.ProtoV1, Orch: oldVersion, Build: oldBuild, Client: "old"})
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

// twoTerminals opens two shells through c, each attached to a recorder.
func twoTerminals(t *testing.T, c *Client) ([]string, []*recorder) {
	t.Helper()
	var ids []string
	var recs []*recorder
	for range 2 {
		rec := newRecorder()
		id, _ := openAttached(t, c, rec)
		ids = append(ids, id)
		recs = append(recs, rec)
	}
	return ids, recs
}

// upgradeOpts are the options of the upgraded app (build testKey) dialing b.
func upgradeOpts(b *box, rec *stateRecorder) ConnectOptions {
	return ConnectOptions{
		Server: server, Transport: b, Binaries: &fakeBinaries{}, Clock: newFakeClock(),
		Hello:    wire.ClientHello{Proto: wire.ProtoV1, Orch: testVersion, Build: testKey, Client: "new"},
		Publish:  rec.publish,
		Platform: Platform{"linux", "amd64"},
	}
}

// askFor dials with opts and wants the upgrade question.
func askFor(t *testing.T, opts ConnectOptions) *UpgradeNeeded {
	t.Helper()
	cl, err := Dial(ctxT(t), opts)
	if cl != nil {
		_ = cl.Close()
		t.Fatalf("Dial connected to a daemon of another build with live sessions")
	}
	up, ok := asUpgrade(err)
	if !ok {
		t.Fatalf("Dial = %v, want the upgrade question", err)
	}
	return up
}

func sessionIDs(ss []workspace.Session) []string {
	var ids []string
	for _, s := range ss {
		ids = append(ids, s.ID)
	}
	slices.Sort(ids)
	return ids
}

func sorted(ids []string) []string {
	out := slices.Clone(ids)
	slices.Sort(out)
	return out
}

// lastState is the last state rec was handed.
func lastState(t *testing.T, rec *stateRecorder) State {
	t.Helper()
	all := rec.states()
	if len(all) == 0 {
		t.Fatal("no state was published")
	}
	return all[len(all)-1]
}

// stillRunning checks that each shell answers through c.
func stillRunning(t *testing.T, c *Client, ids []string, recs []*recorder) {
	t.Helper()
	for i, id := range ids {
		if err := c.Terminals().Write(ctxT(t), id, []byte("echo alive:$((20+22))\n")); err != nil {
			t.Fatalf("Write to %s: %v", id, err)
		}
		recs[i].waitText(t, "alive:42")
	}
}

// shellPIDs asks each shell its pid.
func shellPIDs(t *testing.T, c *Client, ids []string, recs []*recorder) []int {
	t.Helper()
	var pids []int
	re := regexp.MustCompile(`pid:(\d+)\.`)
	for i, id := range ids {
		if err := c.Terminals().Write(ctxT(t), id, []byte("echo pid:$$.\n")); err != nil {
			t.Fatalf("Write to %s: %v", id, err)
		}
		chunks := recs[i].waitFor(t, "the shell's pid", func(c []workspace.TermChunk) bool { return re.MatchString(text(c)) })
		n, _ := strconv.Atoi(re.FindStringSubmatch(text(chunks))[1])
		pids = append(pids, n)
	}
	return pids
}

// exited checks that no process has pid any more: the daemon's shutdown
// answers only once its sessions' commands have exited and been reaped.
func exited(t *testing.T, pids []int) {
	t.Helper()
	for _, pid := range pids {
		if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
			t.Errorf("shell %d is still there (kill 0: %v): its session was not ended", pid, err)
		}
	}
}

// --- The spec's "Done when" ---

func TestAMismatchedDaemonWithTwoTerminalsAsksListingBoth(t *testing.T) {
	b := newBox(t, oldBuild)
	ids, _ := twoTerminals(t, b.previousApp(t))
	rec := newStateRecorder()

	up := askFor(t, upgradeOpts(b, rec))

	if got := sessionIDs(up.Ask.Sessions); !slices.Equal(got, sorted(ids)) {
		t.Errorf("the ask lists %v, want both terminals %v", got, sorted(ids))
	}
	if up.Ask.From != oldVersion {
		t.Errorf("the ask's From = %q, want the server's %q", up.Ask.From, oldVersion)
	}
	if up.Ask.To != testVersion {
		t.Errorf("the ask's To = %q, want this app's %q", up.Ask.To, testVersion)
	}
	code, params := workspace.CodeOf(up)
	if code != "remote.version_mismatch" || params["from"] != oldBuild || params["to"] != testKey || params["sessions"] != "2" {
		t.Errorf("the error = %s %v, want remote.version_mismatch from %s to %s, 2 sessions", code, params, oldBuild, testKey)
	}
	st := lastState(t, rec)
	if st.State != StateOffline || st.Upgrade == nil || !isCode(st.Err, "remote.version_mismatch") {
		t.Fatalf("the state = %+v, want offline with the question and remote.version_mismatch", st)
	}
	if got := sessionIDs(st.Upgrade.Sessions); !slices.Equal(got, sorted(ids)) {
		t.Errorf("the state's ask lists %v, want %v", got, sorted(ids))
	}
	for _, s := range st.Upgrade.Sessions {
		if s.Kind != "terminal" {
			t.Errorf("session %s has kind %q, want terminal", s.ID, s.Kind)
		}
	}
}

func TestDecliningLeavesBothRunningAndTheServerOfflineWithTheMismatch(t *testing.T) {
	b := newBox(t, oldBuild)
	prev := b.previousApp(t)
	ids, recs := twoTerminals(t, prev)
	rec := newStateRecorder()
	opts := upgradeOpts(b, rec)

	up := askFor(t, opts)
	err := DeclineUpgrade(opts, up)

	if !isCode(err, "remote.version_mismatch") {
		t.Errorf("DeclineUpgrade = %v, want remote.version_mismatch", err)
	}
	st := lastState(t, rec)
	if st.State != StateOffline || st.Upgrade != nil || !isCode(st.Err, "remote.version_mismatch") {
		t.Fatalf("after declining the state = %+v, want offline with remote.version_mismatch and no question", st)
	}
	stillRunning(t, prev, ids, recs)
	left, err := prev.Sessions(ctxT(t))
	if err != nil {
		t.Fatalf("sessions.list: %v", err)
	}
	if got := sessionIDs(left); !slices.Equal(got, sorted(ids)) {
		t.Errorf("after declining the server lists %v, want both %v", got, sorted(ids))
	}
}

func TestAcceptingEndsThemAndConnectsToTheNewBuild(t *testing.T) {
	b := newBox(t, oldBuild)
	prev := b.previousApp(t)
	ids, recs := twoTerminals(t, prev)
	pids := shellPIDs(t, prev, ids, recs)
	rec := newStateRecorder()
	opts := upgradeOpts(b, rec)
	up := askFor(t, opts)

	cl, err := Dial(ctxT(t), AcceptUpgrade(opts, up.Ask))
	if err != nil {
		t.Fatalf("Dial after yes: %v", err)
	}
	t.Cleanup(func() { _ = cl.Close() })

	h, _ := cl.Hello()
	if h.Build != testKey || h.Orch != testVersion {
		t.Errorf("connected to build %q (%s), want the new %q (%s)", h.Build, h.Orch, testKey, testVersion)
	}
	exited(t, pids)
	wait(t, prev.Done(), "the old daemon to hang the previous app up")
	left, err := cl.Sessions(ctxT(t))
	if err != nil || len(left) != 0 {
		t.Errorf("the new daemon lists %v (%v), want none", left, err)
	}
	if st := lastState(t, rec); st.State != StateConnected || st.Upgrade != nil {
		t.Errorf("the last state = %+v, want connected", st)
	}
	// The new build serves everything, not only the control set.
	if _, err := cl.Terminals().Open(workspace.WithHomeTerminal(ctxT(t)), "", nil, size); err != nil {
		t.Errorf("Open on the new daemon: %v", err)
	}
}

// The desktop answers yes to a first connect's question by starting a new
// Link with the ask in its ConnectOptions (desktop/servers.go AnswerUpgrade,
// begin, run): Keep's first dial must carry it, or the same question comes
// back with the same sessions and the yes never ends them.
func TestKeepWithAnAcceptedAskEndsThemAndConnectsToTheNewBuild(t *testing.T) {
	b := newBox(t, oldBuild)
	prev := b.previousApp(t)
	ids, recs := twoTerminals(t, prev)
	pids := shellPIDs(t, prev, ids, recs)
	rec := newStateRecorder()
	opts := upgradeOpts(b, rec)
	up := askFor(t, opts)

	l, err := Keep(ctxT(t), LinkOptions{ConnectOptions: AcceptUpgrade(opts, up.Ask), Jitter: fixed(0.5)})
	if err != nil {
		t.Fatalf("Keep after yes: %v", err)
	}
	t.Cleanup(func() { _ = l.Close() })

	cl, err := l.Client()
	if err != nil {
		t.Fatalf("Client: %v", err)
	}
	if h, _ := cl.Hello(); h.Build != testKey {
		t.Errorf("connected to build %q, want the new %q", h.Build, testKey)
	}
	exited(t, pids)
}

// linkOnBox is a Link of this build (testKey) to a daemon of the same one.
func linkOnBox(t *testing.T) (*box, *Link, *stateRecorder, *fakeClock) {
	t.Helper()
	b := newBox(t, testKey)
	rec := newStateRecorder()
	clock := newFakeClock()
	opts := upgradeOpts(b, rec)
	opts.Clock = clock
	l, err := Keep(ctxT(t), LinkOptions{ConnectOptions: opts, Jitter: fixed(0.5)})
	if err != nil {
		t.Fatalf("Keep: %v", err)
	}
	t.Cleanup(func() { _ = l.Close() })
	return b, l, rec, clock
}

// restartedExit opens and attaches a terminal through l, restarts the box,
// reconnects, and returns the exit the stream ended with.
func restartedExit(t *testing.T, reboot bool) *workspace.TermExit {
	t.Helper()
	b, l, rec, clock := linkOnBox(t)
	terms := l.Terminals()
	id, err := terms.Open(workspace.WithHomeTerminal(ctxT(t)), "", nil, size)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	out := newRecorder()
	if _, err := terms.Attach(ctxT(t), id, 0, out.sink); err != nil {
		t.Fatalf("Attach: %v", err)
	}
	if err := terms.Write(ctxT(t), id, []byte("echo before:$((1+1))\n")); err != nil {
		t.Fatalf("Write: %v", err)
	}
	out.waitText(t, "before:2")

	b.restart(reboot)
	r1 := rec.until(t, "reconnecting", func(s State) bool { return s.State == StateReconnecting })
	clock.Advance(r1.Next.Sub(clock.Now()))
	rec.until(t, "connected again", func(s State) bool { return s.State == StateConnected })

	chunks := out.waitExit(t)
	last := chunks[len(chunks)-1]
	if before := text(chunks); !bytes.Contains([]byte(before), []byte("before:2")) {
		t.Errorf("the output before the restart is gone: %q", before)
	}
	if want := int64(len(text(chunks[:len(chunks)-1]))) + chunks[0].Offset; last.Offset != want {
		t.Errorf("the exit chunk is at %d, want %d (after the last byte handed on)", last.Offset, want)
	}
	// A new session on the new daemon works: the link is connected.
	if _, err := terms.Open(workspace.WithHomeTerminal(ctxT(t)), "", nil, size); err != nil {
		t.Errorf("Open after the restart: %v", err)
	}
	return last.Exit
}

func TestARestartedDaemonEndsEachAttachedTerminalWithDaemonRestarted(t *testing.T) {
	x := restartedExit(t, false)
	if x.Reason != ReasonDaemonRestarted || x.Code != -1 {
		t.Errorf("exit = %+v, want code -1 reason %q", *x, ReasonDaemonRestarted)
	}
}

func TestAChangedBootIDEndsEachAttachedTerminalWithServerRestarted(t *testing.T) {
	x := restartedExit(t, true)
	if x.Reason != ReasonServerRestarted || x.Code != -1 {
		t.Errorf("exit = %+v, want code -1 reason %q", *x, ReasonServerRestarted)
	}
}

// --- Beyond the spec's list ---

func TestASessionNotShownInTheAskIsNotEndedButAskedAbout(t *testing.T) {
	b := newBox(t, oldBuild)
	prev := b.previousApp(t)
	ids, recs := twoTerminals(t, prev)
	rec := newStateRecorder()
	opts := upgradeOpts(b, rec)
	up := askFor(t, opts)

	// Opened after the person saw the question: their yes does not cover it.
	third, err := prev.Terminals().Open(workspace.WithHomeTerminal(ctxT(t)), "", nil, size)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	again := askFor(t, AcceptUpgrade(opts, up.Ask))

	if got, want := sessionIDs(again.Ask.Sessions), sorted(append(slices.Clone(ids), third)); !slices.Equal(got, want) {
		t.Errorf("the new ask lists %v, want %v", got, want)
	}
	stillRunning(t, prev, ids, recs)
}

// openBeforeShutdown makes b open a terminal through c, attached to a
// recorder, just before the next daemon.shutdown frame reaches the daemon:
// another Mac opening one between the app's list and its shutdown (#819).
// The id and recorder are there once the shutdown was sent.
func openBeforeShutdown(t *testing.T, b *box, c func() *Client) (*string, *recorder) {
	t.Helper()
	id, rec := new(string), newRecorder()
	b.mu.Lock()
	defer b.mu.Unlock()
	b.beforeShutdown = func() { // on the app's connection's writer: no Fatal
		terms := c().Terminals()
		opened, err := terms.Open(workspace.WithHomeTerminal(ctxT(t)), "", nil, size)
		if err != nil {
			t.Errorf("Open before the shutdown: %v", err)
			return
		}
		if _, err := terms.Attach(ctxT(t), opened, 0, rec.sink); err != nil {
			t.Errorf("Attach before the shutdown: %v", err)
			return
		}
		*id = opened
	}
	return id, rec
}

func TestASessionOpenedBetweenTheListAndTheShutdownIsNotEndedButAskedAbout(t *testing.T) {
	b := newBox(t, oldBuild)
	prev := b.previousApp(t)
	ids, recs := twoTerminals(t, prev)
	rec := newStateRecorder()
	opts := upgradeOpts(b, rec)
	up := askFor(t, opts)

	// The yes lists the two again, agreed; the third opens before its
	// shutdown arrives.
	third, thirdRec := openBeforeShutdown(t, b, func() *Client { return prev })
	again := askFor(t, AcceptUpgrade(opts, up.Ask))
	b.refusedShutdown()

	if *third == "" {
		t.Fatal("the third terminal was not opened before the shutdown")
	}
	if got, want := sessionIDs(again.Ask.Sessions), sorted(append(slices.Clone(ids), *third)); !slices.Equal(got, want) {
		t.Errorf("the new ask lists %v, want all three %v", got, want)
	}
	if !isCode(again, "remote.version_mismatch") {
		t.Errorf("the error = %v, want remote.version_mismatch", again)
	}
	if st := lastState(t, rec); st.State != StateOffline || st.Upgrade == nil || len(st.Upgrade.Sessions) != 3 {
		t.Errorf("the last state = %+v, want offline asking about the three", st)
	}
	stillRunning(t, prev, append(slices.Clone(ids), *third), append(slices.Clone(recs), thirdRec))
}

// With nothing to end, the daemon is replaced without a question; a session
// opened between the empty list and the shutdown turns that into one.
func TestASessionOpenedBeforeANoSessionReplacementIsAskedAbout(t *testing.T) {
	b := newBox(t, oldBuild)
	var prev *Client
	opened, thirdRec := openBeforeShutdown(t, b, func() *Client {
		prev = b.previousApp(t)
		return prev
	})
	rec := newStateRecorder()

	up := askFor(t, upgradeOpts(b, rec))
	b.refusedShutdown()

	if *opened == "" {
		t.Fatal("the terminal was not opened before the shutdown")
	}
	if got := sessionIDs(up.Ask.Sessions); !slices.Equal(got, []string{*opened}) {
		t.Errorf("the ask lists %v, want the one opened %v", got, *opened)
	}
	stillRunning(t, prev, []string{*opened}, []*recorder{thirdRec})
}

func TestAMismatchedDaemonWithNoSessionIsReplacedWithoutAsking(t *testing.T) {
	b := newBox(t, oldBuild)
	rec := newStateRecorder()
	cl, err := Dial(ctxT(t), upgradeOpts(b, rec))
	if err != nil {
		t.Fatalf("Dial: %v", err)
	}
	t.Cleanup(func() { _ = cl.Close() })
	if h, _ := cl.Hello(); h.Build != testKey {
		t.Errorf("connected to build %q, want %q", h.Build, testKey)
	}
	for _, s := range rec.states() {
		if s.Upgrade != nil {
			t.Errorf("asked %+v with nothing to end", s.Upgrade)
		}
	}
}

func TestALinkThatMeetsAnotherBuildStopsOnTheQuestionUntilAnswered(t *testing.T) {
	b, l, rec, clock := linkOnBox(t)
	terms := l.Terminals()
	id, err := terms.Open(workspace.WithHomeTerminal(ctxT(t)), "", nil, size)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	out := newRecorder()
	if _, err := terms.Attach(ctxT(t), id, 0, out.sink); err != nil {
		t.Fatalf("Attach: %v", err)
	}

	// Another Mac replaced the daemon with an older build meanwhile; the
	// session lives on in this test as one the old app opened.
	b.cut()
	b.mu.Lock()
	old := b.gen
	b.mu.Unlock()
	if err := old.stop(); err != nil {
		t.Fatalf("Close: %v", err)
	}
	b.mu.Lock()
	b.startLocked(oldBuild)
	b.down = false
	b.mu.Unlock()
	prev := b.previousApp(t)
	ids, recs := twoTerminals(t, prev)
	pids := shellPIDs(t, prev, ids, recs)

	r1 := rec.until(t, "reconnecting", func(s State) bool { return s.State == StateReconnecting })
	clock.Advance(r1.Next.Sub(clock.Now()))
	asked := rec.until(t, "the question", func(s State) bool { return s.Upgrade != nil })
	if asked.State != StateOffline || !isCode(asked.Err, "remote.version_mismatch") {
		t.Errorf("the question's state = %+v, want offline with remote.version_mismatch", asked)
	}
	if got := sessionIDs(asked.Upgrade.Sessions); !slices.Equal(got, sorted(ids)) {
		t.Errorf("the link asks about %v, want %v", got, sorted(ids))
	}
	if n := clock.liveTimers(); n != 0 {
		t.Errorf("%d timers run while the question is open, want none: no more attempts", n)
	}

	if err := l.AnswerUpgrade(true); err != nil {
		t.Fatalf("AnswerUpgrade: %v", err)
	}
	rec.until(t, "connected to the new build", func(s State) bool { return s.State == StateConnected })
	exited(t, pids)
	if x := out.waitExit(t); x[len(x)-1].Exit.Reason != ReasonDaemonRestarted {
		t.Errorf("the link's stream ended with %+v, want %q", *x[len(x)-1].Exit, ReasonDaemonRestarted)
	}
	if err := l.AnswerUpgrade(false); err == nil {
		t.Error("AnswerUpgrade with no question open succeeded")
	}
}

// Two dev builds both say "dev": the question names their builds instead,
// or it reads "the server runs orch dev and this app needs dev".
func TestVersionName(t *testing.T) {
	for _, tc := range []struct{ orch, build, want string }{
		{"v0.30.0", "v0.30.0-aaaaaaaaaaaa", "v0.30.0"},
		{"dev", "dev-196b9c65f491", "dev-196b9c65f491"},
		{"", "dev-196b9c65f491", "dev-196b9c65f491"},
		{"dev", "", "dev"},
	} {
		if got := versionName(tc.orch, tc.build); got != tc.want {
			t.Errorf("versionName(%q, %q) = %q, want %q", tc.orch, tc.build, got, tc.want)
		}
	}
}

func TestRestartReason(t *testing.T) {
	base := wire.ServerHello{PID: 7, Started: "2026-12-13T12:00:00Z", Boot: "b1"}
	with := func(f func(*wire.ServerHello)) *wire.ServerHello { h := base; f(&h); return &h }
	for _, tc := range []struct {
		name string
		next *wire.ServerHello
		want string
	}{
		{"same daemon", with(func(*wire.ServerHello) {}), ""},
		{"new pid", with(func(h *wire.ServerHello) { h.PID = 8 }), ReasonDaemonRestarted},
		{"new start", with(func(h *wire.ServerHello) { h.Started = "2026-12-13T12:05:00Z" }), ReasonDaemonRestarted},
		{"new boot", with(func(h *wire.ServerHello) { h.Boot, h.PID = "b2", 8 }), ReasonServerRestarted},
		{"boot unknown, same daemon", with(func(h *wire.ServerHello) { h.Boot = "" }), ""},
		{"boot unknown, new pid", with(func(h *wire.ServerHello) { h.Boot, h.PID = "", 8 }), ReasonDaemonRestarted},
		{"no hello", nil, ""},
	} {
		if got := restartReason(&base, tc.next); got != tc.want {
			t.Errorf("%s: %q, want %q", tc.name, got, tc.want)
		}
	}
}
