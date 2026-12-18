package sshx

import (
	"bytes"
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/workspace"
)

// fakeSSH puts an executable `ssh` running body (a /bin/sh script) first on
// PATH and returns the directory it may record into ($FAKE_SSH_OUT).
func fakeSSH(t *testing.T, body string) string {
	t.Helper()
	bin := t.TempDir()
	out := t.TempDir()
	script := "#!/bin/sh\n" + body + "\n"
	if err := os.WriteFile(filepath.Join(bin, "ssh"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", bin+string(os.PathListSeparator)+os.Getenv("PATH"))
	t.Setenv("FAKE_SSH_OUT", out)
	if got := SSHPath(); got != filepath.Join(bin, "ssh") {
		t.Fatalf("SSHPath() = %q, want the fake first on PATH", got)
	}
	return out
}

// shortCache is a cache dir short enough that the ControlPath stays under it
// rather than falling back to the shared /tmp/orch-<uid>: t.TempDir's path
// is too long for that on macOS.
func shortCache(t *testing.T) string {
	t.Helper()
	dir, err := os.MkdirTemp("/tmp", "sshx-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(dir) })
	return dir
}

func newSSH(t *testing.T, opts SSHOptions) *SSHDialer {
	t.Helper()
	if opts.Command.String() == "" {
		cmd, err := NewCommand(testScript, testKey)
		if err != nil {
			t.Fatal(err)
		}
		opts.Command = cmd
	}
	if opts.CacheDir == "" {
		opts.CacheDir = shortCache(t)
	}
	return NewSSHDialer(opts)
}

// await is what ch delivers, bounded by the test's deadline.
func await[T any](t *testing.T, ch <-chan T, what string) T {
	t.Helper()
	select {
	case v := <-ch:
		return v
	case <-ctxT(t).Done():
		t.Fatalf("timed out waiting for %s", what)
		panic("unreachable")
	}
}

func readFull(t *testing.T, r io.Reader, n int) string {
	t.Helper()
	got := make(chan string, 1)
	go func() {
		b := make([]byte, n)
		k, _ := io.ReadFull(r, b)
		got <- string(b[:k])
	}()
	return await(t, got, "the stream's bytes")
}

func TestSSHDialPassesTheGoldenArgvAndEnvironment(t *testing.T) {
	for _, c := range []struct{ golden, target string }{
		{"devbox", "devbox"},
		{"user-host-port", "me@100.64.0.7:2222"},
	} {
		t.Run(c.golden, func(t *testing.T) {
			out := fakeSSH(t, `for a in "$@"; do printf '%s\n' "$a"; done > "$FAKE_SSH_OUT/argv"
env > "$FAKE_SSH_OUT/env"
printf H
exec cat`)
			// The Mac's locale: never in ssh's environment, which a stock
			// SendEnv LANG LC_* would forward to the server (#817).
			t.Setenv("LC_ALL", "fr_FR.UTF-8")
			t.Setenv("LANG", "fr_FR.UTF-8")
			t.Setenv("LC_CTYPE", "UTF-8")
			t.Setenv("SSH_ASKPASS", "/inherited") // overridden for ssh
			cache := shortCache(t)
			d := newSSH(t, SSHOptions{CacheDir: cache, Askpass: "/Applications/Orch.app/Contents/MacOS/orch"})
			rwc, err := d.Dial(ctxT(t), c.target)
			if err != nil {
				t.Fatalf("Dial: %v", err)
			}
			t.Cleanup(func() { _ = rwc.Close() })

			// stdin and stdout are the stream.
			if got := readFull(t, rwc, 1); got != "H" {
				t.Fatalf("first byte = %q, want H", got)
			}
			if _, err := rwc.Write([]byte("ping\n")); err != nil {
				t.Fatal(err)
			}
			if got := readFull(t, rwc, 5); got != "ping\n" {
				t.Fatalf("echo = %q, want ping", got)
			}

			// The argv is the golden's, but for the ControlPath: the golden's
			// is a fixed text, the dial's is under this test's cache dir.
			want, err := os.ReadFile(filepath.Join("testdata", "argv", c.golden+".txt"))
			if err != nil {
				t.Fatal(err)
			}
			dir, cp := ControlPath(cache, os.Getuid())
			if !strings.HasPrefix(dir, cache) {
				t.Fatalf("ControlPath %s fell back from the cache dir %s", cp, cache)
			}
			wantArgv := strings.Replace(string(want), "ControlPath="+macCache+"/orch/ssh/%C", "ControlPath="+cp, 1)
			if wantArgv == string(want) {
				t.Fatal("the golden has no ControlPath to replace")
			}
			gotArgv, err := os.ReadFile(filepath.Join(out, "argv"))
			if err != nil {
				t.Fatal(err)
			}
			if string(gotArgv) != wantArgv {
				t.Errorf("ssh's argv:\n%s\nwant:\n%s", gotArgv, wantArgv)
			}

			env, err := os.ReadFile(filepath.Join(out, "env"))
			if err != nil {
				t.Fatal(err)
			}
			vars := map[string][]string{}
			for _, line := range strings.Split(string(env), "\n") {
				if k, v, ok := strings.Cut(line, "="); ok {
					vars[k] = append(vars[k], v)
				}
			}
			for k := range vars {
				if isLocaleVar(k) {
					t.Errorf("ssh's environment carries %s=%q: SendEnv would forward it", k, vars[k])
				}
			}
			for k, v := range map[string]string{
				"SSH_ASKPASS":         "/Applications/Orch.app/Contents/MacOS/orch",
				"SSH_ASKPASS_REQUIRE": "force",
				"ORCH_ASKPASS":        "1",
			} {
				if got := vars[k]; len(got) != 1 || got[0] != v {
					t.Errorf("ssh's %s = %q, want exactly %q", k, got, v)
				}
			}

			fi, err := os.Stat(dir)
			if err != nil || !fi.IsDir() || fi.Mode().Perm() != 0o700 {
				t.Errorf("the ControlMaster directory %s: %v, %v; want a 0700 directory", dir, fi, err)
			}
		})
	}
}

func TestSSHDialWithoutAskpassAddsNoAskpassEnvironment(t *testing.T) {
	out := fakeSSH(t, `env > "$FAKE_SSH_OUT/env"; printf H; exec cat`)
	t.Setenv("ORCH_ASKPASS", "")
	rwc, err := newSSH(t, SSHOptions{}).Dial(ctxT(t), "devbox")
	if err != nil {
		t.Fatal(err)
	}
	_ = rwc.Close()
	env, err := os.ReadFile(filepath.Join(out, "env"))
	if err != nil {
		t.Fatal(err)
	}
	if bytes.Contains(env, []byte("ORCH_ASKPASS=1")) || bytes.Contains(env, []byte("SSH_ASKPASS_REQUIRE")) {
		t.Errorf("askpass variables without Askpass:\n%s", env)
	}
	if bytes.Contains(env, []byte("LC_ALL=")) {
		t.Error("LC_ALL in ssh's environment: SendEnv would forward it")
	}
}

func fixture(t *testing.T, name string) string {
	t.Helper()
	p, err := filepath.Abs(filepath.Join("testdata", "stderr", name+".OpenSSH_9.9p2.txt"))
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("FIXTURE", p)
	return p
}

func TestSSHHostKeyUnknownFailsTheDial(t *testing.T) {
	fixture(t, "host_key_unknown")
	fakeSSH(t, `cat "$FIXTURE" >&2; exit 255`)
	rwc, err := newSSH(t, SSHOptions{}).Dial(ctxT(t), "me@build.example.invalid")
	if err == nil {
		_ = rwc.Close()
		t.Fatal("Dial succeeded")
	}
	code, params := workspace.CodeOf(err)
	if code != "ssh.host_key_unknown" || params["host"] != "build.example.invalid" {
		t.Errorf("Dial = %v (code %q, params %v), want ssh.host_key_unknown for build.example.invalid", err, code, params)
	}
}

// ssh failing after the stream began (the connection dropped) ends the
// stream's reads with the classified error, not a bare EOF.
func TestSSHFailingLaterEndsTheStreamWithItsCode(t *testing.T) {
	fixture(t, "unreachable_refused")
	fakeSSH(t, `printf H; read line; cat "$FIXTURE" >&2; exit 255`)
	rwc, err := newSSH(t, SSHOptions{}).Dial(ctxT(t), "devbox")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = rwc.Close() })
	if _, err := rwc.Write([]byte("go\n")); err != nil {
		t.Fatal(err)
	}
	got := make(chan error, 1)
	go func() { _, err := io.ReadAll(rwc); got <- err }()
	err = await(t, got, "the end of the stream")
	if code, _ := workspace.CodeOf(err); code != "ssh.unreachable" {
		t.Errorf("end of the stream = %v, want ssh.unreachable", err)
	}
}

func TestSSHSilentExitIsFailedWithItsLastLine(t *testing.T) {
	fakeSSH(t, `echo 'something odd' >&2; exit 3`)
	_, err := newSSH(t, SSHOptions{}).Dial(ctxT(t), "devbox")
	code, params := workspace.CodeOf(err)
	if code != "ssh.failed" || params["detail"] != "something odd" {
		t.Errorf("Dial = %v (%q %v), want ssh.failed {something odd}", err, code, params)
	}
}

func TestSSHRefusesABadTargetWithoutRunningSSH(t *testing.T) {
	out := fakeSSH(t, `touch "$FAKE_SSH_OUT/ran"; exit 0`)
	_, err := newSSH(t, SSHOptions{}).Dial(ctxT(t), "-oProxyCommand=evil")
	if code, _ := workspace.CodeOf(err); code != "remote.bad_target" {
		t.Errorf("Dial = %v, want remote.bad_target", err)
	}
	if _, err := os.Stat(filepath.Join(out, "ran")); !errors.Is(err, os.ErrNotExist) {
		t.Error("ssh ran for a refused target")
	}
}

// pidOf waits for the fake to write its pid to $FAKE_SSH_OUT/pid.
func pidOf(t *testing.T, out string) int {
	t.Helper()
	tick := time.NewTicker(10 * time.Millisecond)
	defer tick.Stop()
	for {
		if b, err := os.ReadFile(filepath.Join(out, "pid")); err == nil && bytes.HasSuffix(b, []byte("\n")) {
			pid, err := strconv.Atoi(strings.TrimSpace(string(b)))
			if err != nil {
				t.Fatal(err)
			}
			return pid
		}
		select {
		case <-tick.C:
		case <-ctxT(t).Done():
			t.Fatal("the fake ssh never wrote its pid")
		}
	}
}

func assertGone(t *testing.T, pid int) {
	t.Helper()
	// The dialer reaped it, so the pid no longer names a process.
	if err := syscall.Kill(pid, 0); !errors.Is(err, syscall.ESRCH) {
		t.Errorf("the fake ssh %d is still there: kill -0 = %v", pid, err)
		_ = syscall.Kill(pid, syscall.SIGKILL)
	}
}

func TestSSHCancelledContextKillsTheFake(t *testing.T) {
	out := fakeSSH(t, `echo $$ > "$FAKE_SSH_OUT/pid"; printf H; exec sleep 600`)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	rwc, err := newSSH(t, SSHOptions{}).Dial(ctx, "devbox")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = rwc.Close() })
	pid := pidOf(t, out)
	if got := readFull(t, rwc, 1); got != "H" {
		t.Fatalf("first byte = %q", got)
	}

	cancel()
	done := make(chan error, 1)
	go func() { _, err := io.ReadAll(rwc); done <- err }()
	_ = await(t, done, "the stream to end after the context") // whatever the read returns: it must end
	assertGone(t, pid)
}

func TestSSHCancelledContextDuringTheDialKillsTheFake(t *testing.T) {
	out := fakeSSH(t, `echo $$ > "$FAKE_SSH_OUT/pid"; exec sleep 600`)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	type result struct{ err error }
	got := make(chan result, 1)
	go func() {
		rwc, err := newSSH(t, SSHOptions{}).Dial(ctx, "devbox")
		if rwc != nil {
			_ = rwc.Close()
		}
		got <- result{err}
	}()
	pid := pidOf(t, out)
	cancel()
	if r := await(t, got, "the dial to end"); !errors.Is(r.err, context.Canceled) {
		t.Errorf("Dial = %v, want context.Canceled", r.err)
	}
	assertGone(t, pid)
}

func TestSSHApprovalURLIsAStep(t *testing.T) {
	fx := fixture(t, "tailscale_check")
	fakeSSH(t, `cat "$FIXTURE" >&2; printf H; exec cat`)
	src, err := os.ReadFile(fx)
	if err != nil {
		t.Fatal(err)
	}
	wantURL, _ := Classify(0, src, "devbox")
	if wantURL == "" {
		t.Fatal("the fixture carries no approval URL")
	}
	steps := make(chan Step, 4)
	rwc, err := newSSH(t, SSHOptions{OnStep: func(s Step) { steps <- s }}).Dial(ctxT(t), "devbox")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = rwc.Close() })
	if s := await(t, steps, "the approving step"); s != (Step{Step: StepApproving, URL: wantURL}) {
		t.Errorf("step = %+v, want approving %s", s, wantURL)
	}
}

func TestStderrTailKeepsTheLast64KiB(t *testing.T) {
	var lines []string
	s := &stderrTail{onLine: func(l string) { lines = append(lines, l) }}
	big := bytes.Repeat([]byte("x"), MaxStderr)
	for _, chunk := range [][]byte{[]byte("first\n"), big, []byte("\nmid"), []byte("dle\nlast\n")} {
		if n, err := s.Write(chunk); err != nil || n != len(chunk) {
			t.Fatalf("Write = %d, %v", n, err)
		}
	}
	got := s.Bytes()
	if len(got) != MaxStderr || !bytes.HasSuffix(got, []byte("\nmiddle\nlast\n")) {
		t.Errorf("kept %d bytes ending %q, want the last %d", len(got), got[max(0, len(got)-20):], MaxStderr)
	}
	if len(lines) != 4 || lines[0] != "first" || len(lines[1]) != maxStderrLine || lines[2] != "middle" || lines[3] != "last" {
		t.Errorf("lines: %d, first %q, want first, a capped line, middle, last", len(lines), lines[0])
	}
}

// SSHEnv drops every locale variable, whatever its spelling, keeps the rest
// and adds the askpass environment last (#817).
func TestSSHEnvDropsTheLocaleAndAddsAskpass(t *testing.T) {
	got := SSHEnv([]string{"HOME=/h", "LANG=fr_FR.UTF-8", "LC_ALL=C", "LC_CTYPE=UTF-8", "LC_MESSAGES=de_DE", "LANGUAGE=fr", "LCX=keep", "PATH=/bin"}, "/app/orch")
	want := append([]string{"HOME=/h", "LCX=keep", "PATH=/bin"}, AskpassEnv("/app/orch")...)
	if strings.Join(got, "\n") != strings.Join(want, "\n") {
		t.Errorf("SSHEnv = %q, want %q", got, want)
	}
	if got := SSHEnv([]string{"LANG=C", "HOME=/h"}, ""); len(got) != 1 || got[0] != "HOME=/h" {
		t.Errorf("SSHEnv without askpass = %q", got)
	}
}
