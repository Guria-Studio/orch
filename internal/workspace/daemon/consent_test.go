package daemon

import (
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/telemetry"
	"github.com/Guria-Studio/orch/internal/telemetry/report"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

const testCollector = "https://public@collector.example/7"

// serverSide is a daemon whose own build can send and whose answer changes are
// recorded. file is the server's own choice.
type serverSide struct {
	fixture
	mu      sync.Mutex
	file    telemetry.Choice
	changes chan telemetry.Reason
	silent  atomic.Int64 // how long every connection has been quiet
	clock   *fakeClock
}

func startServerSide(t *testing.T, setup ...func(*serverSide)) *serverSide {
	t.Helper()
	s := &serverSide{changes: make(chan telemetry.Reason, 64), clock: &fakeClock{arms: make(chan struct{}, 64)}}
	for _, f := range setup {
		f(s)
	}
	s.fixture = startDaemon(t, func(d *Daemon) {
		d.clock = s.clock
		d.silent = func(*wire.Conn) time.Duration { return time.Duration(s.silent.Load()) }
		d.opts.Telemetry = func() telemetry.Conditions {
			s.mu.Lock()
			defer s.mu.Unlock()
			return telemetry.Conditions{Choice: s.file, Destination: testCollector, Release: true}
		}
		d.opts.TelemetryChanged = func(c telemetry.Conditions) {
			_, why := telemetry.MaySend(c)
			s.changes <- why
		}
	})
	return s
}

func (s *serverSide) may(t *testing.T) (bool, telemetry.Reason) {
	t.Helper()
	return telemetry.MaySend(s.d.TelemetryConditions())
}

func (s *serverSide) wantReason(t *testing.T, want telemetry.Reason) {
	t.Helper()
	if _, why := s.may(t); why != want {
		t.Fatalf("reason = %q, want %q", why, want)
	}
}

// changed waits for the callback to report want.
func (s *serverSide) changed(t *testing.T, want telemetry.Reason) {
	t.Helper()
	for wait(t, s.changes, "the answer to change to "+string(want)) != want {
	}
}

// computer connects as the computer named id.
func computer(t *testing.T, f fixture, id string) *wire.Conn {
	t.Helper()
	nc, err := Dial(ctxT(t), f.sock, homeToken(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = nc.Close() })
	if err := nc.SetDeadline(time.Now().Add(testTimeout)); err != nil {
		t.Fatal(err)
	}
	if _, err := wire.ReadServerHello(nc); err != nil {
		t.Fatalf("server HELLO: %v", err)
	}
	if err := wire.WriteHello(nc, wire.ClientHello{Proto: wire.ProtoV1, Client: id}); err != nil {
		t.Fatalf("client HELLO: %v", err)
	}
	if err := nc.SetDeadline(time.Time{}); err != nil {
		t.Fatal(err)
	}
	c := wire.NewConn(nc, wire.Client)
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func say(t *testing.T, c *wire.Conn, answer telemetry.Answer) {
	t.Helper()
	p := wire.Consent{Answer: string(answer), NoticeVersion: telemetry.NoticeVersion}
	if err := c.Call(ctxT(t), wire.MethodTelemetryConsent, p, nil); err != nil {
		t.Fatalf("consent %s: %v", answer, err)
	}
}

// waiting puts a real queued report and a crash file in the daemon's home.
func waiting(t *testing.T, home string) (queue, crash string) {
	t.Helper()
	dir := filepath.Join(home, ".orch")
	r := report.Reporter{Dir: dir}
	if !r.Queue(true, report.Failure{Component: report.Server, Kind: report.Panic}) {
		t.Fatal("no report queued")
	}
	queue = filepath.Join(dir, telemetry.DataDir, telemetry.QueueDir)
	crash = filepath.Join(dir, telemetry.DataDir, telemetry.CrashDir, "daemon")
	if err := os.MkdirAll(filepath.Dir(crash), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(crash, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	return queue, crash
}

func inQueue(t *testing.T, queue string) int {
	t.Helper()
	all, err := os.ReadDir(queue)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return len(all)
}

func exists(t *testing.T, path string) bool {
	t.Helper()
	_, err := os.Stat(path)
	if err != nil && !os.IsNotExist(err) {
		t.Fatal(err)
	}
	return err == nil
}

// With nobody connected, or nobody who answered (an app from before the
// message sends none), the server's file decides.
func TestNobodySaidAnything(t *testing.T) {
	s := startServerSide(t)
	s.changed(t, telemetry.ReasonNoNotice) // told once at the start
	s.wantReason(t, telemetry.ReasonNoNotice)
	computer(t, s.fixture, "old-app")
	say(t, computer(t, s.fixture, "mac-a"), telemetry.AnswerUnknown)
	s.wantReason(t, telemetry.ReasonNoNotice)
}

func TestTwoComputersTheNoWins(t *testing.T) {
	s := startServerSide(t)
	a, b := computer(t, s.fixture, "mac-a"), computer(t, s.fixture, "mac-b")
	say(t, a, telemetry.AnswerYes)
	s.wantReason(t, telemetry.ReasonNone)
	s.changed(t, telemetry.ReasonNone)

	queue, crash := waiting(t, s.home)
	say(t, b, telemetry.AnswerNo)
	s.wantReason(t, telemetry.ReasonConnectedOff)
	s.changed(t, telemetry.ReasonConnectedOff)
	if inQueue(t, queue) != 0 || exists(t, crash) {
		t.Error("what was waiting outlived the no")
	}

	// The yes of another computer, and silence from this one, keep the no.
	say(t, a, telemetry.AnswerYes)
	say(t, b, telemetry.AnswerUnknown)
	s.wantReason(t, telemetry.ReasonConnectedOff)
	// Nor does closing the connection that said it.
	if err := b.Close(); err != nil {
		t.Fatal(err)
	}
	s.wantReason(t, telemetry.ReasonConnectedOff)

	// Only that computer takes it back.
	say(t, computer(t, s.fixture, "mac-b"), telemetry.AnswerYes)
	s.wantReason(t, telemetry.ReasonNone)
}

// The server's own off is above any computer's yes.
func TestTheServersOwnOffStays(t *testing.T) {
	no := false
	s := startServerSide(t, func(s *serverSide) { s.file.Enabled = &no })
	say(t, computer(t, s.fixture, "mac-a"), telemetry.AnswerYes)
	s.wantReason(t, telemetry.ReasonOff)
}

func TestAYesEndsWithItsConnection(t *testing.T) {
	s := startServerSide(t)
	c := computer(t, s.fixture, "mac-a")
	say(t, c, telemetry.AnswerYes)
	s.changed(t, telemetry.ReasonNone)
	queue, crash := waiting(t, s.home)
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	s.changed(t, telemetry.ReasonNoNotice)
	s.wantReason(t, telemetry.ReasonNoNotice)
	eventually(t, "what was waiting to be dropped", func() bool { return inQueue(t, queue) == 0 && !exists(t, crash) })
}

// A computer that sleeps leaves its connection open and quiet.
func TestAYesFromAQuietConnectionLapses(t *testing.T) {
	s := startServerSide(t)
	say(t, computer(t, s.fixture, "mac-a"), telemetry.AnswerYes)
	s.changed(t, telemetry.ReasonNone)
	queue, _ := waiting(t, s.home)

	s.silent.Store(int64(wire.DeadAfter - time.Second))
	s.clock.Advance(wire.DeadAfter)
	s.wantReason(t, telemetry.ReasonNone)
	if inQueue(t, queue) == 0 {
		t.Fatal("a live yes dropped the queue")
	}

	s.silent.Store(int64(wire.DeadAfter))
	s.wantReason(t, telemetry.ReasonNoNotice) // at once for who asks
	s.clock.Advance(wire.DeadAfter)
	s.changed(t, telemetry.ReasonNoNotice)
	eventually(t, "the queue to be dropped", func() bool { return inQueue(t, queue) == 0 })

	// Frames again: the connection, and its yes, were never lost.
	s.silent.Store(0)
	s.wantReason(t, telemetry.ReasonNone)
}

// A person who saw the notice on the server and left it on keeps what waits.
func TestALapseKeepsTheQueueWhereTheNoticeWasShown(t *testing.T) {
	s := startServerSide(t, func(s *serverSide) { s.file.NoticeVersion = telemetry.NoticeVersion })
	c := computer(t, s.fixture, "mac-a")
	say(t, c, telemetry.AnswerYes)
	queue, crash := waiting(t, s.home)
	if err := c.Close(); err != nil {
		t.Fatal(err)
	}
	s.wantReason(t, telemetry.ReasonNone)
	s.silent.Store(int64(time.Hour))
	s.clock.Advance(wire.DeadAfter)
	s.wantReason(t, telemetry.ReasonNone)
	if inQueue(t, queue) == 0 || !exists(t, crash) {
		t.Error("the queue was dropped")
	}
}

// A new daemon remembers nothing: what was left waits for the first answer.
func TestARestartedDaemonWaitsForAnAnswer(t *testing.T) {
	for _, tc := range []struct {
		answer telemetry.Answer
		why    telemetry.Reason
		kept   bool
	}{
		{telemetry.AnswerYes, telemetry.ReasonNone, true},
		{telemetry.AnswerNo, telemetry.ReasonConnectedOff, false},
		{telemetry.AnswerUnknown, telemetry.ReasonNoNotice, true},
	} {
		t.Run(string(tc.answer), func(t *testing.T) {
			var queue, crash string
			s := startServerSide(t)
			queue, crash = waiting(t, s.home)
			s.wantReason(t, telemetry.ReasonNoNotice)
			say(t, computer(t, s.fixture, "mac-a"), tc.answer)
			s.wantReason(t, tc.why)
			if kept := inQueue(t, queue) != 0 && exists(t, crash); kept != tc.kept {
				t.Errorf("kept = %v, want %v", kept, tc.kept)
			}
		})
	}
}

// Other processes of this server ask the daemon what its computers said.
func TestAskingTheDaemon(t *testing.T) {
	s := startServerSide(t)
	c := computer(t, s.fixture, "mac-a")
	ask := func() wire.Connected {
		var got wire.Connected
		if err := c.Call(ctxT(t), wire.MethodTelemetryAnswer, nil, &got); err != nil {
			t.Fatal(err)
		}
		return got
	}
	if got := ask(); got != (wire.Connected{}) {
		t.Errorf("before any answer: %+v", got)
	}
	say(t, c, telemetry.AnswerYes)
	say(t, computer(t, s.fixture, "mac-b"), telemetry.AnswerNo)
	if got := ask(); got != (wire.Connected{On: true, Off: true}) {
		t.Errorf("after a yes and a no: %+v", got)
	}
}

func TestAYesOfAnOlderNoticeCountsForNothing(t *testing.T) {
	s := startServerSide(t)
	c := computer(t, s.fixture, "mac-a")
	p := wire.Consent{Answer: string(telemetry.AnswerYes), NoticeVersion: telemetry.NoticeVersion - 1}
	if err := c.Call(ctxT(t), wire.MethodTelemetryConsent, p, nil); err != nil {
		t.Fatal(err)
	}
	s.wantReason(t, telemetry.ReasonNoNotice)
}

func TestAMalformedAnswerIsRefused(t *testing.T) {
	s := startServerSide(t)
	c := computer(t, s.fixture, "mac-a")
	if err := c.Call(ctxT(t), wire.MethodTelemetryConsent, wire.Consent{Answer: "perhaps"}, nil); err == nil {
		t.Error("an unknown word was taken")
	}
	anonymous := computer(t, s.fixture, "")
	if err := anonymous.Call(ctxT(t), wire.MethodTelemetryConsent, wire.Consent{Answer: "no"}, nil); err == nil {
		t.Error("an answer of no computer was taken")
	}
	s.wantReason(t, telemetry.ReasonNoNotice)
}

func eventually(t *testing.T, what string, ok func() bool) {
	t.Helper()
	ctx := ctxT(t)
	for !ok() {
		select {
		case <-ctx.Done():
			t.Fatalf("timed out waiting for %s", what)
		case <-time.After(time.Millisecond):
		}
	}
}

// Another server process asks over the socket; with no daemon there is no
// answer.
func TestAsk(t *testing.T) {
	s := startServerSide(t)
	say(t, computer(t, s.fixture, "mac-a"), telemetry.AnswerNo)
	got, err := ask(ctxT(t), s.sock, TokenPath(s.home), "")
	if err != nil || got != (wire.Connected{Off: true}) {
		t.Errorf("ask = %+v, %v", got, err)
	}
	if _, err := ask(ctxT(t), filepath.Join(shortDir(t), "none.sock"), TokenPath(s.home), ""); err == nil {
		t.Error("no daemon, yet an answer")
	}
}
