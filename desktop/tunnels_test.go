package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/tunnel"
)

// rig is a Tunnels whose listeners, clock and cloudflared are fakes: lsof says
// what rig.listeners says, and a "cloudflared" is a shell that prints
// rig.output and then sleeps (or exits, when rig.exit is set). No real tunnel
// ever starts.
type tunnelRig struct {
	*Tunnels
	b    *Browser
	root string

	mu        sync.Mutex
	listeners []fakeListener
	lsofCalls int
	spawns    [][]string
	pids      []int
	output    string
	exit      bool
	clock     time.Time
	emitted   int
}

type fakeListener struct {
	port    int
	process string
	host    string
	inside  bool
}

const goodURL = "https://seasonal-deck-organisms-sf.trycloudflare.com"

func newTunnelRig(t *testing.T) *tunnelRig {
	t.Helper()
	b, root := browserFixture(t)
	r := &tunnelRig{b: b, root: root, clock: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC), output: "INF |  " + goodURL + "  |"}
	r.listeners = []fakeListener{
		{port: 5173, process: "node", host: "*", inside: true},
		{port: 8000, process: "python3", host: "127.0.0.1", inside: true},
		{port: 7000, process: "ControlCenter", host: "*", inside: false},
	}
	b.run = func(_ context.Context, name string, args ...string) ([]byte, error) {
		r.mu.Lock()
		defer r.mu.Unlock()
		var sb strings.Builder
		if slices.Contains(args, "cwd") {
			for _, l := range r.listeners {
				if l.inside {
					fmt.Fprintf(&sb, "p%d\nfcwd\nn%s\n", 1000+l.port, root)
				}
			}
			return []byte(sb.String()), nil
		}
		r.lsofCalls++
		for _, l := range r.listeners {
			fmt.Fprintf(&sb, "p%d\nc%s\nn%s:%d\n", 1000+l.port, l.process, l.host, l.port)
		}
		return []byte(sb.String()), nil
	}
	tn := newTunnels(b)
	tn.stateRoot = t.TempDir()
	tn.now = func() time.Time { r.mu.Lock(); defer r.mu.Unlock(); return r.clock }
	tn.lookup = func() tunnel.Binary {
		return tunnel.Binary{Found: true, Path: "/fake/bin/cloudflared", Version: "cloudflared version 2026.1.0"}
	}
	tn.blocker = func() string { return "" }
	tn.spawn = r.spawn
	tn.emit = func(string, any) { r.mu.Lock(); r.emitted++; r.mu.Unlock() }
	r.Tunnels = tn
	t.Cleanup(tn.shutdown)
	return r
}

// spawn is the SpawnFunc: it records argv and starts a shell in place of
// cloudflared, in its own process group like the real one.
func (r *tunnelRig) spawn(argv []string) (tunnel.Spawned, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.spawns = append(r.spawns, slices.Clone(argv))
	script := `printf '%s\n' "$1"; exec sleep 300`
	if r.exit {
		script = `printf '%s\n' "$1"; exit 3`
	}
	cmd := exec.Command("sh", "-c", script, "sh", r.output)
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	pr, pw, err := os.Pipe()
	if err != nil {
		return tunnel.Spawned{}, err
	}
	cmd.Stdout, cmd.Stderr = pw, pw
	if err := cmd.Start(); err != nil {
		return tunnel.Spawned{}, err
	}
	_ = pw.Close()
	r.pids = append(r.pids, cmd.Process.Pid)
	return tunnel.Spawned{Cmd: cmd, Stdout: pr}, nil
}

func (r *tunnelRig) advance(d time.Duration) { r.mu.Lock(); r.clock = r.clock.Add(d); r.mu.Unlock() }
func (r *tunnelRig) spawnCount() int         { r.mu.Lock(); defer r.mu.Unlock(); return len(r.spawns) }
func (r *tunnelRig) setListeners(l ...fakeListener) {
	r.mu.Lock()
	r.listeners = l
	r.mu.Unlock()
}
func (r *tunnelRig) calls() int { r.mu.Lock(); defer r.mu.Unlock(); return r.lsofCalls }

// confirm is the two-step flow a person goes through.
func (r *tunnelRig) confirm(t *testing.T, port int) Share {
	t.Helper()
	f, err := r.PrepareShare(r.root, port)
	if err != nil {
		t.Fatalf("PrepareShare(%d): %v", port, err)
	}
	s, err := r.Share(r.root, port, f.Token)
	if err != nil {
		t.Fatalf("Share(%d): %v", port, err)
	}
	return s
}

func alive(pid int) bool { return syscall.Kill(pid, 0) == nil }

func waitFor(t *testing.T, what string, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatalf("timed out waiting for %s", what)
		}
		time.Sleep(10 * time.Millisecond)
	}
}

func only(t *testing.T, tn *Tunnels) Share {
	t.Helper()
	l := tn.List()
	if len(l) != 1 {
		t.Fatalf("List = %+v, want one share", l)
	}
	return l[0]
}

func TestPrepareShareReturnsTheFactsAndStartsNothing(t *testing.T) {
	r := newTunnelRig(t)
	f, err := r.PrepareShare(r.root, 5173)
	if err != nil {
		t.Fatal(err)
	}
	if f.Port != 5173 || f.Process != "node" || f.Root != r.root {
		t.Errorf("facts = %+v", f)
	}
	if want := "cloudflared tunnel --no-autoupdate --url http://127.0.0.1:5173 --http-host-header localhost:5173"; f.Command != want {
		t.Errorf("Command = %q, want %q", f.Command, want)
	}
	if f.Token == "" || len(f.Token) < 32 {
		t.Errorf("Token = %q, want a long random one", f.Token)
	}
	if !f.ExpiresAt.Equal(r.clock.Add(shareTokenTTL)) {
		t.Errorf("ExpiresAt = %v", f.ExpiresAt)
	}
	joined := strings.Join(f.Warnings, " ")
	for _, want := range []string{"public", "anyone", "authentication", "stop it", "localhost:5173"} {
		if !strings.Contains(strings.ToLower(joined), want) {
			t.Errorf("warnings %q lack %q", joined, want)
		}
	}
	// The page says each warning in its own language by code (coded.go).
	if want := []string{"share.warning.public_url", "share.warning.anyone", "share.warning.until_stopped"}; !slices.Equal(f.WarningCodes, want) || len(f.Warnings) != len(want) {
		t.Errorf("warning codes = %v, want %v beside %d warnings", f.WarningCodes, want, len(f.Warnings))
	}
	if r.spawnCount() != 0 || len(r.List()) != 0 {
		t.Error("PrepareShare started something")
	}
	f2, _ := r.PrepareShare(r.root, 5173)
	if f2.Token == f.Token {
		t.Error("two prepares gave the same token")
	}
}

func TestPrepareShareRefusals(t *testing.T) {
	r := newTunnelRig(t)
	outside := t.TempDir()
	for name, tc := range map[string]struct {
		root string
		port int
		code string
	}{
		"port zero":                    {r.root, 0, "share.invalid_port"},
		"negative":                     {r.root, -1, "share.invalid_port"},
		"above 65535":                  {r.root, 65536, "share.invalid_port"},
		"not listening":                {r.root, 9999, "share.not_listening"},
		"listening, not the project's": {r.root, 7000, "share.not_listening"},
		"folder never added":           {outside, 5173, "files.not_added"},
	} {
		if _, err := r.PrepareShare(tc.root, tc.port); err == nil {
			t.Errorf("%s: accepted", name)
		} else if code, params := codeOf(err); code != tc.code || (code == "files.not_added" && params["root"] != tc.root) || (code != "files.not_added" && params["port"] != strconv.Itoa(tc.port)) {
			t.Errorf("%s: code = %q %v, want %q", name, code, params, tc.code)
		}
	}

	if r.spawnCount() != 0 {
		t.Error("a refusal started something")
	}
}

// A server bound to ::1 only (a dev server on "localhost") is not reachable
// through 127.0.0.1: the tunnel is pointed at [::1], and the dialog says so.
func TestShareReachesAnIPv6OnlyServer(t *testing.T) {
	r := newTunnelRig(t)
	r.setListeners(fakeListener{port: 3000, process: "node", host: "[::1]", inside: true})
	f, err := r.PrepareShare(r.root, 3000)
	if err != nil {
		t.Fatalf("PrepareShare of an IPv6-only listener: %v", err)
	}
	if want := "cloudflared tunnel --no-autoupdate --url http://[::1]:3000 --http-host-header localhost:3000"; f.Command != want {
		t.Errorf("Command = %q, want %q", f.Command, want)
	}
	if _, err := r.Share(r.root, 3000, f.Token); err != nil {
		t.Fatal(err)
	}
	want := []string{"/fake/bin/cloudflared", "tunnel", "--no-autoupdate", "--url", "http://[::1]:3000", "--http-host-header", "localhost:3000"}
	if len(r.spawns) != 1 || !slices.Equal(r.spawns[0], want) {
		t.Errorf("argv = %v, want %v", r.spawns, want)
	}
}

func TestShareNeedsAConfirmationToken(t *testing.T) {
	r := newTunnelRig(t)
	// Every case gets its own fresh token: a refused attempt burns the one it
	// used, so cases must not share one.
	cases := map[string]func(token string) (Share, error){
		"no token":       func(string) (Share, error) { return r.Share(r.root, 5173, "") },
		"invented":       func(string) (Share, error) { return r.Share(r.root, 5173, strings.Repeat("a", 32)) },
		"another port":   func(tok string) (Share, error) { return r.Share(r.root, 8000, tok) },
		"another root":   func(tok string) (Share, error) { return r.Share(t.TempDir(), 5173, tok) },
		"a prefix of it": func(tok string) (Share, error) { return r.Share(r.root, 5173, tok[:8]) },
	}
	for name, call := range cases {
		f, err := r.PrepareShare(r.root, 5173)
		if err != nil {
			t.Fatal(err)
		}
		s, err := call(f.Token)
		if !errors.Is(err, ErrShareNotConfirmed) {
			t.Errorf("%s: err = %v, want ErrShareNotConfirmed", name, err)
		} else if code, _ := codeOf(err); code != "share.not_confirmed" {
			t.Errorf("%s: code = %q", name, code)
		}
		if s.ID != "" {
			t.Errorf("%s: returned a share %+v", name, s)
		}
		// A mismatched attempt with the real token burns it: no retrying.
		if name == "another port" || name == "another root" {
			if _, err := r.Share(r.root, 5173, f.Token); !errors.Is(err, ErrShareNotConfirmed) {
				t.Errorf("%s: the token still worked after a mismatched call: %v", name, err)
			}
		}
	}
	if r.spawnCount() != 0 || len(r.List()) != 0 {
		t.Fatal("something was started without a valid confirmation")
	}
}

func TestShareTokenIsSingleUse(t *testing.T) {
	r := newTunnelRig(t)
	f, _ := r.PrepareShare(r.root, 5173)
	if _, err := r.Share(r.root, 5173, f.Token); err != nil {
		t.Fatal(err)
	}
	if _, err := r.Share(r.root, 5173, f.Token); !errors.Is(err, ErrShareNotConfirmed) {
		t.Errorf("reusing the token: %v", err)
	}
	// Not for another port either, even though the first share is still up.
	f2, _ := r.PrepareShare(r.root, 8000)
	if _, err := r.Share(r.root, 5173, f2.Token); !errors.Is(err, ErrShareNotConfirmed) {
		t.Errorf("a token for 8000 opened 5173: %v", err)
	}
	if n := r.spawnCount(); n != 1 {
		t.Errorf("%d tunnels started, want 1", n)
	}
}

func TestShareTokenExpires(t *testing.T) {
	r := newTunnelRig(t)
	f, _ := r.PrepareShare(r.root, 5173)
	r.advance(shareTokenTTL + time.Second)
	if _, err := r.Share(r.root, 5173, f.Token); !errors.Is(err, ErrShareNotConfirmed) {
		t.Errorf("an expired token: %v", err)
	}
	if r.spawnCount() != 0 {
		t.Error("an expired confirmation started a tunnel")
	}
	// Just inside the limit still works.
	f, _ = r.PrepareShare(r.root, 5173)
	r.advance(shareTokenTTL - time.Second)
	if _, err := r.Share(r.root, 5173, f.Token); err != nil {
		t.Errorf("a token inside its time: %v", err)
	}
}

func TestShareRechecksTheListener(t *testing.T) {
	r := newTunnelRig(t)
	f, _ := r.PrepareShare(r.root, 5173)
	// The server stopped between the dialog and the click.
	r.setListeners()
	if _, err := r.Share(r.root, 5173, f.Token); err == nil {
		t.Fatal("shared a port nobody listens on")
	}
	if r.spawnCount() != 0 {
		t.Error("started a tunnel to nowhere")
	}
	// ...and another project's process took the port: no longer matched.
	r.setListeners(fakeListener{port: 5173, process: "other", host: "*", inside: false})
	f, _ = r.PrepareShare(r.root, 5173)
	_ = f
}

func TestShareStartsAQuickTunnelAndGoesLive(t *testing.T) {
	r := newTunnelRig(t)
	s := r.confirm(t, 5173)
	if s.ID == "" || s.Port != 5173 || s.Process != "node" || s.Root != r.root || s.StartedAt.IsZero() {
		t.Errorf("share = %+v", s)
	}
	if s.State != ShareStarting && s.State != ShareLive {
		t.Errorf("State = %q", s.State)
	}
	want := []string{"/fake/bin/cloudflared", "tunnel", "--no-autoupdate", "--url", "http://127.0.0.1:5173", "--http-host-header", "localhost:5173"}
	if len(r.spawns) != 1 || !slices.Equal(r.spawns[0], want) {
		t.Errorf("argv = %v, want %v", r.spawns, want)
	}
	waitFor(t, "the URL", func() bool { return only(t, r.Tunnels).State == ShareLive })
	live := only(t, r.Tunnels)
	if live.URL != goodURL || live.Error != "" {
		t.Errorf("live = %+v", live)
	}
	if r.emitted == 0 {
		t.Error("nothing told the window a share began")
	}
	// A share is not a visit: nothing reached the recents.
	if st := r.b.State(); len(st.Recent) != 0 {
		t.Errorf("recents = %v", st.Recent)
	}
}

func TestShareNeverShowsAnUnexpectedURL(t *testing.T) {
	r := newTunnelRig(t)
	r.output = `error: Post "https://api.trycloudflare.com/tunnel" see https://evil.example.com and https://x.trycloudflare.com.evil.com`
	r.confirm(t, 5173)
	waitFor(t, "the output to be read", func() bool { return len(r.Tunnels.logTail(only(t, r.Tunnels).ID)) > 0 })
	if s := only(t, r.Tunnels); s.URL != "" || s.State != ShareStarting {
		t.Errorf("share = %+v, want no URL and still starting", s)
	}
}

func TestShareDuplicateReturnsTheExistingOne(t *testing.T) {
	r := newTunnelRig(t)
	a := r.confirm(t, 5173)
	b := r.confirm(t, 5173)
	if a.ID != b.ID {
		t.Errorf("second share of the same port = %q, want %q", b.ID, a.ID)
	}
	if r.spawnCount() != 1 || len(r.List()) != 1 {
		t.Errorf("%d tunnels, %d shares; want 1 and 1", r.spawnCount(), len(r.List()))
	}
}

func TestShareCapsSimultaneousShares(t *testing.T) {
	r := newTunnelRig(t)
	var ls []fakeListener
	for i := 0; i < maxShares+1; i++ {
		ls = append(ls, fakeListener{port: 4000 + i, process: "node", host: "*", inside: true})
	}
	r.setListeners(ls...)
	for i := 0; i < maxShares; i++ {
		r.confirm(t, 4000+i)
	}
	f, err := r.PrepareShare(r.root, 4000+maxShares)
	if err == nil {
		_, err = r.Share(r.root, 4000+maxShares, f.Token)
	}
	if err == nil {
		t.Fatal("went past the cap")
	}
	if code, params := codeOf(err); code != "share.limit" || params["max"] != strconv.Itoa(maxShares) {
		t.Errorf("past the cap: code = %q %v", code, params)
	}
	if r.spawnCount() != maxShares {
		t.Errorf("%d tunnels", r.spawnCount())
	}
	// Stopping one makes room.
	if err := r.Stop(r.List()[0].ID); err != nil {
		t.Fatal(err)
	}
	r.confirm(t, 4000+maxShares)
}

func TestStopKillsTheProcessAndIsIdempotent(t *testing.T) {
	r := newTunnelRig(t)
	s := r.confirm(t, 5173)
	pid := r.pids[0]
	if !alive(pid) {
		t.Fatal("the fake tunnel is not running")
	}
	if err := r.Stop(s.ID); err != nil {
		t.Fatal(err)
	}
	if alive(pid) {
		t.Error("the process outlived Stop")
	}
	if len(r.List()) != 0 {
		t.Errorf("List = %+v after Stop", r.List())
	}
	for _, id := range []string{s.ID, "no-such-share", ""} {
		if err := r.Stop(id); err != nil {
			t.Errorf("Stop(%q) again: %v", id, err)
		}
	}
	if _, err := os.Stat(r.stateRoot + "/" + s.ID); !os.IsNotExist(err) {
		t.Errorf("the share's state directory is still there: %v", err)
	}
	if r.emitted < 2 {
		t.Errorf("emitted %d events, want one for the share and one for the stop", r.emitted)
	}
}

func TestShutdownStopsEverythingAndRefusesNewShares(t *testing.T) {
	r := newTunnelRig(t)
	r.confirm(t, 5173)
	r.confirm(t, 8000)
	pids := slices.Clone(r.pids)
	r.shutdown()
	for _, p := range pids {
		if alive(p) {
			t.Errorf("pid %d outlived shutdown", p)
		}
	}
	if len(r.List()) != 0 {
		t.Error("shares left after shutdown")
	}
	r.shutdown() // twice: the shutdown hook may fire more than once
	if f, err := r.PrepareShare(r.root, 5173); err == nil {
		if _, err := r.Share(r.root, 5173, f.Token); err == nil {
			t.Error("a share began after the app was shutting down")
		}
	}
}

func TestShareStopsWhenItsServerStopsListening(t *testing.T) {
	r := newTunnelRig(t)
	s := r.confirm(t, 5173)
	waitFor(t, "live", func() bool { return only(t, r.Tunnels).State == ShareLive })
	pid := r.pids[0]
	calls := r.calls()

	// Listing again straight away does not run lsof again: no tight polling.
	r.setListeners()
	r.List()
	r.List()
	if r.calls() != calls {
		t.Errorf("lsof ran %d more times inside the throttle window", r.calls()-calls)
	}
	if got := only(t, r.Tunnels); got.State != ShareLive {
		t.Errorf("State = %q inside the throttle window", got.State)
	}

	r.advance(shareCheckEvery + time.Second)
	got := only(t, r.Tunnels)
	if got.ID != s.ID || got.State != ShareFailed || !strings.Contains(got.Error, "5173") || got.URL != "" {
		t.Errorf("after the listener went: %+v", got)
	}
	if got.ErrorCode != "share.server_stopped" || got.ErrorParams["port"] != "5173" {
		t.Errorf("after the listener went: code = %q %v", got.ErrorCode, got.ErrorParams)
	}
	waitFor(t, "the process to be gone", func() bool { return !alive(pid) })
	// A dead share does not count against the cap, and the person dismisses it.
	if err := r.Stop(s.ID); err != nil || len(r.List()) != 0 {
		t.Errorf("dismiss: %v, %+v", err, r.List())
	}
}

func TestShareKeepsRunningWhenTheListenerCheckFails(t *testing.T) {
	r := newTunnelRig(t)
	r.confirm(t, 5173)
	r.advance(shareCheckEvery + time.Second)
	good := r.b.run
	r.b.run = func(context.Context, string, ...string) ([]byte, error) {
		return nil, errors.New("lsof is not available")
	}
	if got := only(t, r.Tunnels); got.State == ShareFailed || got.State == ShareStopped {
		t.Errorf("a failed lsof stopped the share: %+v", got)
	}
	r.b.run = good
}

func TestAChildThatExitsMarksTheShareFailedWithItsTail(t *testing.T) {
	r := newTunnelRig(t)
	r.exit = true
	r.output = "ERR failed to connect token=abcdef0123456789abcdef0123456789 and Bearer eyJhbGciOiJIUzI1NiJ9.payload.signature end"
	r.confirm(t, 5173)
	waitFor(t, "failed", func() bool { return only(t, r.Tunnels).State == ShareFailed })
	s := only(t, r.Tunnels)
	if !strings.Contains(s.Error, "failed to connect") {
		t.Errorf("Error = %q, want the tail of the output", s.Error)
	}
	if !strings.HasPrefix(s.ErrorCode, "share.cloudflared_exited") || !strings.Contains(s.ErrorParams["detail"], "failed to connect") || !strings.Contains(s.Error, s.ErrorParams["detail"]) {
		t.Errorf("code = %q %v, want the exit's code and the tail as its detail", s.ErrorCode, s.ErrorParams)
	}
	for _, secret := range []string{"abcdef0123456789abcdef0123456789", "eyJhbGci", "signature"} {
		if strings.Contains(s.Error, secret) {
			t.Errorf("Error %q leaks %q", s.Error, secret)
		}
	}
	if s.URL != "" {
		t.Errorf("a failed share carries a URL: %q", s.URL)
	}
	// A failed share does not hold the port: sharing it again is allowed.
	r.exit = false
	r.output = "INF " + goodURL
	again := r.confirm(t, 5173)
	if again.ID == s.ID {
		t.Error("a failed share was returned as the duplicate")
	}
}

func TestSanitizeTail(t *testing.T) {
	long := strings.Repeat("x", 900)
	got := sanitizeTail([]string{"one", "token=abcdefgh12345678", "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", "id 123e4567-e89b-12d3-a456-426614174000", "Authorization: Bearer abcdefgh.ijkl", long})
	if len([]rune(got)) > maxShareErrorRunes+1 {
		t.Errorf("tail is %d runes", len([]rune(got)))
	}
	for _, leak := range []string{"abcdefgh12345678", "aaaaaaaaaaaaaaaaaaaaaaaa", "123e4567-e89b", "abcdefgh.ijkl"} {
		if strings.Contains(got, leak) {
			t.Errorf("tail %q leaks %q", got, leak)
		}
	}
	if sanitizeTail(nil) != "" || sanitizeTail([]string{"", "  "}) != "" {
		t.Error("an empty tail is not empty")
	}
	if got := sanitizeTail([]string{"a", "b", "c", "d", "e", "f", "g", "h"}); strings.Contains(got, "a") && strings.Contains(got, "b") && !strings.Contains(got, "h") {
		t.Errorf("tail %q is not the last lines", got)
	}
}

func TestCapability(t *testing.T) {
	r := newTunnelRig(t)
	c := r.Capability()
	if !c.Available || c.Reason != tunnel.ReasonOK || c.Version == "" {
		t.Errorf("capability = %+v", c)
	}

	r.lookup = func() tunnel.Binary { return tunnel.Binary{} }
	c = r.Capability()
	if c.Available || c.Reason != tunnel.ReasonBinaryMissing {
		t.Errorf("missing binary: %+v", c)
	}
	if len(c.Guides) == 0 || c.RecommendedGuide == "" && c.DocsURL == "" {
		t.Errorf("no install guidance: %+v", c)
	}
	for _, g := range c.Guides {
		if g.ID == "" || len(g.Steps) == 0 || g.Steps[0].Command == "" {
			t.Errorf("empty guide %+v", g)
		}
	}

	// A cloudflared config file stops quick tunnels: say so, do not try.
	r.lookup = func() tunnel.Binary { return tunnel.Binary{Found: true, Path: "/x/cloudflared"} }
	r.blocker = func() string { return "/home/u/.cloudflared/config.yml" }
	c = r.Capability()
	if c.Available || c.Reason != reasonConfigBlocked || !strings.Contains(c.Blocker, "config.yml") || c.BlockerPath != "/home/u/.cloudflared/config.yml" {
		t.Errorf("blocked: %+v", c)
	}
	if _, err := r.PrepareShare(r.root, 5173); err == nil {
		t.Error("a blocked cloudflared was prepared")
	} else if code, params := codeOf(err); code != "share.config_blocked" || params["path"] != c.BlockerPath {
		t.Errorf("blocked: code = %q %v", code, params)
	}
}

func TestShareWithoutCloudflaredReturnsTheInstallGuidanceAndInstallsNothing(t *testing.T) {
	r := newTunnelRig(t)
	f, err := r.PrepareShare(r.root, 5173)
	if err != nil {
		t.Fatal(err)
	}
	r.lookup = func() tunnel.Binary { return tunnel.Binary{} }
	_, err = r.Share(r.root, 5173, f.Token)
	var missing *MissingBinaryError
	if !errors.As(err, &missing) {
		t.Fatalf("err = %v, want *MissingBinaryError", err)
	}
	if !strings.Contains(missing.Error(), "cloudflared") || len(missing.Capability.Guides) == 0 {
		t.Errorf("error = %q, guides = %d", missing.Error(), len(missing.Capability.Guides))
	}
	// What the page gets as the Wails error's cause (coded.go).
	if b, _ := json.Marshal(&err); !strings.HasPrefix(string(b), `{"code":"share.cloudflared_missing"`) {
		t.Errorf("cause = %s", b)
	}
	if _, err := r.PrepareShare(r.root, 5173); !errors.As(err, &missing) {
		t.Errorf("PrepareShare without cloudflared: %v", err)
	}
	if r.spawnCount() != 0 {
		t.Error("something was started")
	}
}

func TestShareSpawnFailureLeavesNothingBehind(t *testing.T) {
	r := newTunnelRig(t)
	r.Tunnels.spawn = func([]string) (tunnel.Spawned, error) { return tunnel.Spawned{}, errors.New("exec format error") }
	f, _ := r.PrepareShare(r.root, 5173)
	if _, err := r.Share(r.root, 5173, f.Token); err == nil {
		t.Fatal("a failed spawn was reported as a share")
	}
	if len(r.List()) != 0 {
		t.Errorf("List = %+v", r.List())
	}
	if ents, _ := os.ReadDir(r.stateRoot); len(ents) != 0 {
		t.Errorf("state left behind: %v", ents)
	}
}

func TestTokensDoNotPileUp(t *testing.T) {
	r := newTunnelRig(t)
	for i := 0; i < maxPendingTokens*3; i++ {
		if _, err := r.PrepareShare(r.root, 5173); err != nil {
			t.Fatal(err)
		}
	}
	r.mu.Lock()
	r.mu.Unlock()
	if n := r.pendingTokens(); n > maxPendingTokens {
		t.Errorf("%d pending tokens, cap %d", n, maxPendingTokens)
	}
}

func (t *Tunnels) logTail(id string) []string {
	t.mu.Lock()
	defer t.mu.Unlock()
	if s, ok := t.shares[id]; ok {
		return s.mgr.LogsSnapshot()
	}
	return nil
}

func (t *Tunnels) pendingTokens() int {
	t.mu.Lock()
	defer t.mu.Unlock()
	return len(t.tokens)
}
