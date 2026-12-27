package cli_test

import (
	"context"
	"encoding/base64"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/cli"
	"github.com/Guria-Studio/orch/internal/telemetry"
	"github.com/Guria-Studio/orch/internal/workspace/daemon"
	"github.com/Guria-Studio/orch/internal/workspace/remote"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// A server's orch and the computers that connect to it, end to end: the real
// `orch workspace serve` in a process of its own, and a collector here.

// e2eWait is over the daemon's 15 s look.
const e2eWait = 40 * time.Second

type server struct {
	t      *testing.T
	home   string
	env    []string
	mu     sync.Mutex
	bodies []string
}

func newServer(t *testing.T) *server {
	t.Helper()
	home, err := os.MkdirTemp("/tmp", "oe") // short enough for the socket
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(home) })
	s := &server{t: t, home: home}
	collector := httptest.NewTLSServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		s.mu.Lock()
		defer s.mu.Unlock()
		s.bodies = append(s.bodies, string(b))
	}))
	t.Cleanup(collector.Close)
	for _, kv := range os.Environ() {
		name, _, _ := strings.Cut(kv, "=")
		switch name {
		case "HOME", "CI", "DO_NOT_TRACK", "ORCH_IN_RUN", "ORCH_TASK_ID", "ORCH_HOOK_EVENT":
		default:
			s.env = append(s.env, kv)
		}
	}
	s.env = append(s.env, "HOME="+home, "HISTFILE=",
		cli.E2EDSNEnv+"="+strings.Replace(collector.URL, "://", "://k@", 1)+"/1",
		cli.E2ECertEnv+"="+base64.StdEncoding.EncodeToString(collector.Certificate().Raw))
	return s
}

func (s *server) command(args ...string) *exec.Cmd {
	cmd := exec.Command(os.Args[0], args...) // #nosec G204 -- this test binary
	cmd.Env = append(s.env, cli.E2EChildEnv+"=1")
	cmd.Dir = s.home
	return cmd
}

type running struct {
	cmd    *exec.Cmd
	exited chan struct{}
	stderr *strings.Builder
}

// serve starts the daemon and waits until it accepts.
func (s *server) serve() *running {
	s.t.Helper()
	r := &running{cmd: s.command("workspace", "serve"), exited: make(chan struct{}), stderr: &strings.Builder{}}
	r.cmd.Stderr = r.stderr
	if err := r.cmd.Start(); err != nil {
		s.t.Fatal(err)
	}
	go func() { _ = r.cmd.Wait(); close(r.exited) }()
	s.t.Cleanup(func() { r.stop() })
	s.until("the daemon to accept", func() bool {
		nc, err := daemon.Dial(s.ctx(), daemon.SocketPath(s.home), daemon.TokenPath(s.home))
		if err == nil {
			_ = nc.Close()
		}
		return err == nil
	})
	return r
}

func (r *running) stop() {
	_ = r.cmd.Process.Signal(syscall.SIGTERM)
	<-r.exited
}

// crash kills the daemon by a panic of its own.
func (s *server) crash(r *running) {
	s.t.Helper()
	if err := r.cmd.Process.Signal(syscall.SIGUSR1); err != nil {
		s.t.Fatal(err)
	}
	select {
	case <-r.exited:
	case <-time.After(e2eWait):
		s.t.Fatal("the daemon did not crash")
	}
	if !strings.Contains(r.stderr.String(), "panic: ") {
		s.t.Fatalf("stderr: %q", r.stderr.String())
	}
}

func (s *server) ctx() context.Context {
	ctx, cancel := context.WithTimeout(context.Background(), e2eWait)
	s.t.Cleanup(cancel)
	return ctx
}

func (s *server) until(what string, ok func() bool) {
	s.t.Helper()
	deadline := time.Now().Add(e2eWait)
	for !ok() {
		if time.Now().After(deadline) {
			s.t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

// mac connects a computer and says answer.
func (s *server) mac(id string, answer telemetry.Answer) *wire.Conn {
	s.t.Helper()
	nc, err := daemon.Dial(s.ctx(), daemon.SocketPath(s.home), daemon.TokenPath(s.home))
	if err != nil {
		s.t.Fatal(err)
	}
	conn, _, err := remote.Handshake(s.ctx(), nc, wire.ClientHello{Proto: wire.ProtoV1, Client: id})
	if err != nil {
		s.t.Fatal(err)
	}
	s.t.Cleanup(func() { _ = conn.Close() })
	s.say(conn, answer)
	return conn
}

func (s *server) say(conn *wire.Conn, answer telemetry.Answer) {
	s.t.Helper()
	p := wire.Consent{Answer: string(answer), NoticeVersion: telemetry.NoticeVersion}
	if err := conn.Call(s.ctx(), wire.MethodTelemetryConsent, p, nil); err != nil {
		s.t.Fatal(err)
	}
}

func (s *server) files(dir string) []string {
	s.t.Helper()
	got, err := filepath.Glob(filepath.Join(s.home, ".orch", "telemetry", dir, "*"))
	if err != nil {
		s.t.Fatal(err)
	}
	return got
}

// sent is the reports the collector got, checked for poison.
func (s *server) sent() []string {
	s.t.Helper()
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, b := range s.bodies {
		for _, p := range append([]string{s.home}, cli.E2EPoison...) {
			if strings.Contains(b, p) {
				s.t.Errorf("%q left in the report:\n%s", p, b)
			}
		}
	}
	return s.bodies
}

// crashed is a server whose daemon, a computer's yes in hand, died, and was
// started again with nobody connected.
func crashed(t *testing.T) (*server, *running, []string) {
	t.Helper()
	s := newServer(t)
	first := s.serve()
	s.mac("mac-a", telemetry.AnswerYes)
	s.crash(first)
	left := s.files("crash")
	if len(left) != 1 {
		t.Fatalf("crash files: %q", left)
	}
	return s, s.serve(), left
}

func TestADaemonsCrashIsSentOnAYes(t *testing.T) {
	t.Parallel()
	s, r, left := crashed(t)
	s.mac("mac-a", telemetry.AnswerYes)
	s.until("the report", func() bool { return len(s.sent()) > 0 })
	r.stop()
	got := s.sent()
	if len(got) != 1 || !strings.Contains(got[0], `internal/cli.boomInTheDaemon"`) {
		t.Errorf("want one report of the crash, got %q", got)
	}
	if now := s.files("crash"); len(now) != 0 {
		t.Errorf("crash files left: %q (was %q)", now, left)
	}
}

func TestADaemonsCrashGoesOnANo(t *testing.T) {
	t.Parallel()
	s, r, _ := crashed(t)
	s.mac("mac-a", telemetry.AnswerNo)
	r.stop()
	if got, files, queue := s.sent(), s.files("crash"), s.files("queue"); len(got)+len(files)+len(queue) != 0 {
		t.Errorf("sent %q, left %q %q", got, files, queue)
	}
}

func TestADaemonsCrashWaitsWhileNobodyAnswers(t *testing.T) {
	t.Parallel()
	s, r, left := crashed(t)
	r.stop()
	if got, files := s.sent(), s.files("crash"); len(got) != 0 || len(files) != 1 || files[0] != left[0] {
		t.Errorf("sent %q, files %q, want %q", got, files, left)
	}
}

func TestAYesAndANoSendNothing(t *testing.T) {
	t.Parallel()
	s, r, _ := crashed(t)
	// The no first: nothing may have left by the time the yes is heard.
	s.mac("mac-b", telemetry.AnswerNo)
	s.mac("mac-a", telemetry.AnswerYes)
	r.stop()
	if got, files, queue := s.sent(), s.files("crash"), s.files("queue"); len(got)+len(files)+len(queue) != 0 {
		t.Errorf("sent %q, left %q %q", got, files, queue)
	}
}

// A run nobody is reading queues its report and sends nothing: the daemon does.
func TestARunThatCannotStartIsSentByTheDaemon(t *testing.T) {
	t.Parallel()
	s := newServer(t)
	s.serve()
	s.mac("mac-a", telemetry.AnswerYes)
	root := filepath.Join(s.home, "acme-secret")
	for file, body := range map[string]string{"tasks.json": "{", "scripts/task-start.sh": ""} {
		if err := os.MkdirAll(filepath.Dir(filepath.Join(root, file)), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, file), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	out, err := s.command("run", "--project-root", root, "--project-id", "p").CombinedOutput()
	if err == nil {
		t.Fatalf("the run did not fail: %s", out)
	}
	s.until("the report", func() bool { return len(s.sent()) > 0 })
	if got := s.sent(); len(got) != 1 || !strings.Contains(got[0], "start_failed") {
		t.Errorf("sent %q", got)
	}
}
