package remote

// The optional end-to-end test of docs/arch/002-remote-workspace.md (*Testing
// strategy*): the real ssh, a real sshd and a real `orch` built by the test.
//
//	ORCH_E2E_SSH=localhost go test ./internal/workspace/remote -run TestE2ESSH -v
//
// ORCH_E2E_SSH is an ssh target (sshx.ParseTarget) whose sshd accepts a key
// from the agent without asking anything (no password, no unknown host: the
// argv refuses both), and whose platform is this machine's, since the binary
// the test installs is built for it. It is skipped when unset.
//
// The test writes nothing under ~/.ssh (ssh only reads it) and installs into
// the server's ~/.orch/bin under a key of its own (version v0.0.0-e2e); its
// cleanup shuts the daemon down, removes that key's directory and puts
// `current` back where it was.

import (
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/sshx"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

const (
	e2eEnv     = "ORCH_E2E_SSH"
	e2eVersion = "v0.0.0-e2e"
	// e2eDeadline is the connect's deadline: the upload of a whole binary
	// goes through it, and it restarts while bytes move.
	e2eDeadline = 2 * time.Minute
)

// Remote helper commands, each plain sh under the login shell like the
// bootstrap scripts (no single quote, no `!` inside). Their {key} is an
// install key.
const (
	// e2eCurrent prints where ~/.orch/bin/current points, if it exists.
	e2eCurrent sshx.Script = `exec /bin/sh -c '` +
		`readlink "$HOME/.orch/bin/current" 2>/dev/null; exit 0'`
	// e2eRemove removes the key's directory and `current` when it points at it.
	e2eRemove sshx.Script = `exec /bin/sh -c '` +
		`B="$HOME/.orch/bin"; ` +
		`if [ "$(readlink "$B/current" 2>/dev/null)" = "{key}" ]; then rm -f "$B/current"; fi; ` +
		`rm -rf "$B/{key}"'`
	// e2eRestore points `current` at the key, when it is installed.
	e2eRestore sshx.Script = `exec /bin/sh -c '` +
		`B="$HOME/.orch/bin"; ` +
		`if [ -d "$B/{key}" ]; then ln -sfn "{key}" "$B/current"; fi'`
)

// sshTransport is remote.Transport over the system ssh, argv-only through
// sshx: the probe+attach session is sshx's dialer, the install session and
// the helper commands run sshx.Argv's arguments.
type sshTransport struct {
	target   string
	cacheDir string

	mu   sync.Mutex
	live []io.Closer // the probe+attach streams: killing one kills its ssh
}

func (s *sshTransport) ProbeAttach(ctx context.Context, key string, onStep func(Step)) (io.ReadWriteCloser, error) {
	cmd, err := sshx.ProbeAttachCommand(key)
	if err != nil {
		return nil, err
	}
	d := sshx.NewSSHDialer(sshx.SSHOptions{
		Command:  cmd,
		CacheDir: s.cacheDir,
		OnStep:   func(st sshx.Step) { onStep(Step{Step: st.Step, URL: st.URL}) },
	})
	rwc, err := d.Dial(ctx, s.target)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	s.live = append(s.live, rwc)
	s.mu.Unlock()
	return rwc, nil
}

func (s *sshTransport) ParseProbe(out []byte) (Probe, error) {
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

// cut kills the ssh process of every probe+attach session: the link drops
// the way a network failure drops it.
func (s *sshTransport) cut() {
	s.mu.Lock()
	live := s.live
	s.live = nil
	s.mu.Unlock()
	for _, c := range live {
		_ = c.Close() // kills ssh and reaps it; never fails
	}
}

// ssh builds the ssh process for cmd on the target.
func (s *sshTransport) ssh(ctx context.Context, cmd sshx.Command) (*exec.Cmd, error) {
	args, err := sshx.Argv(s.target, cmd, sshx.ArgvOptions{CacheDir: s.cacheDir, UID: os.Getuid()})
	if err != nil {
		return nil, err
	}
	c := exec.CommandContext(ctx, sshx.SSHPath(), args...)
	c.Env = sshx.SSHEnv(os.Environ(), "") // as the desktop runs it: no locale (#817)
	c.WaitDelay = 5 * time.Second // a ControlMaster that kept a pipe open
	return c, nil
}

// run runs a helper script to its end and returns its stdout.
func (s *sshTransport) run(ctx context.Context, script sshx.Script, key string) (string, error) {
	cmd, err := sshx.NewCommand(script, key)
	if err != nil {
		return "", err
	}
	c, err := s.ssh(ctx, cmd)
	if err != nil {
		return "", err
	}
	var out, errb bytes.Buffer
	c.Stdout, c.Stderr = &out, &errb
	if err := c.Run(); err != nil {
		return out.String(), &runError{err: err, stderr: errb.String()}
	}
	return out.String(), nil
}

type runError struct {
	err    error
	stderr string
}

func (e *runError) Error() string { return e.err.Error() + ": " + strings.TrimSpace(e.stderr) }

func (s *sshTransport) Install(ctx context.Context, bin Binary) (InstallSession, error) {
	cmd, err := sshx.InstallCommand(sshx.InstallSpec{Key: bin.Key, Version: bin.Version, SHA256: bin.SHA256, Gzip: bin.Gzip, Size: bin.Size})
	if err != nil {
		return nil, err
	}
	c, err := s.ssh(ctx, cmd)
	if err != nil {
		return nil, err
	}
	in, err := c.StdinPipe()
	if err != nil {
		return nil, err
	}
	sess := &sshInstall{cmd: c, in: in, host: hostOf(s.target)}
	c.Stdout, c.Stderr = &sess.stdout, &sess.stderr
	if err := c.Start(); err != nil {
		return nil, err
	}
	return sess, nil
}

// hostOf is the host of a target, for the classifier's messages.
func hostOf(target string) string {
	t, err := sshx.ParseTarget(target)
	if err != nil {
		return target
	}
	d := t.Destination
	if at := strings.LastIndexByte(d, '@'); at >= 0 {
		d = d[at+1:]
	}
	return d
}

type sshInstall struct {
	cmd    *exec.Cmd
	in     io.WriteCloser
	host   string
	stdout bytes.Buffer
	stderr bytes.Buffer
}

func (s *sshInstall) Upload(src io.Reader, tick func(time.Duration) (<-chan time.Time, func()), report func(int64)) (int64, error) {
	return sshx.Upload(s.in, src, tick, report)
}

func (s *sshInstall) Finish() error {
	_ = s.in.Close()
	err := s.cmd.Wait()
	status := 0
	if err != nil {
		status = -1
		if ps := s.cmd.ProcessState; ps != nil {
			status = ps.ExitCode()
		}
	}
	return sshx.ClassifyInstall(status, s.stderr.Bytes(), s.host)
}

func (s *sshInstall) Close() error {
	_ = s.in.Close()
	if s.cmd.Process != nil {
		_ = s.cmd.Process.Kill()
	}
	_ = s.cmd.Wait()
	return nil
}

// e2eBinaries has the one build of this machine's platform.
type e2eBinaries struct {
	gz      []byte
	sha     string
	version string
	key     string
}

func (b *e2eBinaries) For(goos, goarch string) (Binary, error) {
	if goos != runtime.GOOS || goarch != runtime.GOARCH {
		return Binary{}, workspace.NewCoded("remote.no_server_binary",
			"the e2e test carries a build for "+runtime.GOOS+"/"+runtime.GOARCH+" only", "os", goos, "arch", goarch)
	}
	return Binary{
		Key: b.key, Version: b.version, SHA256: b.sha, Gzip: true, Size: int64(len(b.gz)),
		Open: func() (io.ReadCloser, error) { return io.NopCloser(bytes.NewReader(b.gz)), nil },
	}, nil
}

// buildOrch builds ./cmd/orch for this machine into a temp dir and returns it
// gzipped, with its key (<version>-<sha12>).
func buildOrch(t *testing.T) *e2eBinaries {
	t.Helper()
	_, file, _, ok := runtime.Caller(0)
	if !ok {
		t.Fatal("cannot find the repository")
	}
	root := filepath.Join(filepath.Dir(file), "..", "..", "..") // internal/workspace/remote → root
	out := filepath.Join(t.TempDir(), "orch")
	build := exec.CommandContext(ctxT(t), "go", "build", "-ldflags", "-X main.version="+e2eVersion, "-o", out, "./cmd/orch")
	build.Dir = root
	if msg, err := build.CombinedOutput(); err != nil {
		t.Fatalf("go build ./cmd/orch: %v\n%s", err, msg)
	}
	raw, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	sum := sha256.Sum256(raw)
	sha := hex.EncodeToString(sum[:])
	var gz bytes.Buffer
	zw := gzip.NewWriter(&gz)
	if _, err := zw.Write(raw); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return &e2eBinaries{gz: gz.Bytes(), sha: sha, version: e2eVersion, key: e2eVersion + "-" + sha[:12]}
}

func TestE2ESSHInstallsConnectsAndSurvivesACutLink(t *testing.T) {
	target := os.Getenv(e2eEnv)
	if target == "" {
		t.Skipf("%s is not set: no real ssh to test against (e.g. %s=localhost)", e2eEnv, e2eEnv)
	}
	if _, err := sshx.ParseTarget(target); err != nil {
		t.Fatalf("%s=%q: %v", e2eEnv, target, err)
	}
	ctx := ctxT(t)
	bins := buildOrch(t)
	tr := &sshTransport{target: target, cacheDir: t.TempDir()}

	// Remember where `current` points, and put everything back at the end
	// (registered first, so it runs after the daemon is gone).
	prev, err := tr.run(ctx, e2eCurrent, bins.key)
	if err != nil {
		t.Fatalf("ssh %s: %v", target, err)
	}
	prev = strings.TrimSpace(prev)
	t.Cleanup(func() {
		cctx, cancel := context.WithTimeout(context.Background(), time.Minute)
		defer cancel()
		if _, err := tr.run(cctx, e2eRemove, bins.key); err != nil {
			t.Errorf("removing the installed key %s: %v", bins.key, err)
		}
		if prev != "" && prev != bins.key && sshx.ValidInstallKey(prev) == nil {
			if _, err := tr.run(cctx, e2eRestore, prev); err != nil {
				t.Errorf("restoring current -> %s: %v", prev, err)
			}
		}
	})

	rec := newStateRecorder()
	link, err := Keep(ctx, LinkOptions{ConnectOptions: ConnectOptions{
		Server: server, Transport: tr, Binaries: bins,
		Hello:    wire.ClientHello{Proto: wire.ProtoV1, Client: "e2e"},
		Publish:  rec.publish,
		Deadline: e2eDeadline,
	}})
	if err != nil {
		t.Fatalf("Keep over ssh %s: %v", target, err)
	}
	t.Cleanup(func() { _ = link.Close() })
	t.Cleanup(func() {
		// The daemon runs on, with the sessions: end it with the test.
		if cl, err := link.client(); err == nil {
			sctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			live, err := cl.Sessions(sctx)
			if err != nil {
				t.Errorf("sessions.list: %v", err)
			}
			if err := cl.Shutdown(sctx, idsOf(live)); err != nil {
				t.Errorf("daemon.shutdown: %v", err)
			}
		}
	})
	rec.until(t, "connected", func(s State) bool { return s.State == StateConnected })

	// A home terminal, with some output.
	terms := link.Terminals()
	id, err := terms.Open(workspace.WithHomeTerminal(ctx), "", nil, size)
	if err != nil {
		t.Fatalf("Open: %v", err)
	}
	out := newRecorder()
	if _, err := terms.Attach(ctx, id, 0, out.sink); err != nil {
		t.Fatalf("Attach: %v", err)
	}
	if err := terms.Write(ctx, id, []byte("echo e2e-before:$((6*7))\n")); err != nil {
		t.Fatalf("Write: %v", err)
	}
	out.waitText(t, "e2e-before:42")

	// Cut the link: kill the ssh process, then reconnect at once (the backoff
	// has its own tests) and attach again from the offset after the last byte.
	tr.cut()
	rec.until(t, "reconnecting", func(s State) bool { return s.State == StateReconnecting })
	link.RetryNow()
	rec.until(t, "connected again", func(s State) bool { return s.State == StateConnected })

	if err := terms.Write(ctx, id, []byte("echo e2e-after:$((1+2))\n")); err != nil {
		t.Fatalf("Write after the reconnect: %v", err)
	}
	chunks := out.waitText(t, "e2e-after:3")

	// The output is intact: nothing skipped, nothing repeated.
	next := chunks[0].Offset
	for _, c := range chunks {
		if c.Gap != 0 || c.Offset != next {
			t.Fatalf("chunk at %d (gap %d) after %d: the stream skipped or repeated bytes", c.Offset, c.Gap, next)
		}
		next = c.Offset + int64(len(c.Data))
	}
	if n := strings.Count(text(chunks), "e2e-before:42"); n != 1 {
		t.Errorf("e2e-before:42 appears %d times in the output, want 1:\n%s", n, text(chunks))
	}
}
