package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/testenv"
	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/remote"
	"github.com/Guria-Studio/orch/internal/workspace/sshx"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// serversTimeout bounds every wait of these tests, so a regression fails
// instead of hanging; nothing here sleeps or asserts how long something took.
const serversTimeout = 15 * time.Second

// serverEvents keeps every "server" event the service emits.
type serverEvents struct {
	mu     sync.Mutex
	events []ServerInfo
	signal chan struct{} // cap 1: an event arrived
}

func newServerEvents() *serverEvents { return &serverEvents{signal: make(chan struct{}, 1)} }

func (r *serverEvents) emit(name string, data any) {
	if name != "server" {
		return
	}
	r.mu.Lock()
	r.events = append(r.events, data.(ServerInfo))
	r.mu.Unlock()
	select {
	case r.signal <- struct{}{}:
	default:
	}
}

func (r *serverEvents) all() []ServerInfo {
	r.mu.Lock()
	defer r.mu.Unlock()
	return slices.Clone(r.events)
}

// until waits for an event of server id that satisfies ok and returns every
// event of that server so far, failing the test past serversTimeout.
func (r *serverEvents) until(t *testing.T, id, what string, ok func(ServerInfo) bool) []ServerInfo {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), serversTimeout)
	defer cancel()
	for {
		var mine []ServerInfo
		for _, e := range r.all() {
			if e.ID == id {
				mine = append(mine, e)
			}
		}
		if len(mine) > 0 && ok(mine[len(mine)-1]) {
			return mine
		}
		select {
		case <-r.signal:
		case <-ctx.Done():
			t.Fatalf("timed out waiting for %s; events of %s: %+v", what, id, mine)
		}
	}
}

func stateIs(state string) func(ServerInfo) bool {
	return func(e ServerInfo) bool { return e.State == state }
}

// serversEnv is a temp HOME (the daemons' terminals inherit this process's
// environment), a desktop.json in it and the Projects that own it.
func serversEnv(t *testing.T) (*Projects, string) {
	t.Helper()
	home := t.TempDir()
	t.Setenv("HOME", home)
	// Not /bin/sh: the daemon asks a login shell for its PATH, and on macOS
	// that puts /usr/local/bin before a test's fake CLI, so the real one ran.
	t.Setenv("SHELL", testenv.Shell(t))
	t.Setenv("HISTFILE", "")
	path := filepath.Join(home, "desktop.json")
	return &Projects{path: path}, path
}

// pipeDialer is an in-process daemon per target on temp homes, closed when
// the test ends (after the service, which t.Cleanup runs first).
func pipeDialer(t *testing.T) *sshx.PipeDialer {
	t.Helper()
	d := sshx.NewPipeDialer(sshx.PipeOptions{Dir: t.TempDir(), Version: "v0.0.0-test", Logf: t.Logf})
	t.Cleanup(func() {
		if err := d.Close(); err != nil {
			t.Errorf("PipeDialer.Close: %v", err)
		}
	})
	return d
}

// startServers is the service over p with dialer d, shut down when the test ends.
func startServers(t *testing.T, p *Projects, d sshx.Dialer, opts serversOptions) (*Servers, *serverEvents) {
	t.Helper()
	ev := newServerEvents()
	opts.emit = ev.emit
	s := newServers(p, d, opts)
	t.Cleanup(func() {
		if err := s.ServiceShutdown(); err != nil {
			t.Errorf("ServiceShutdown: %v", err)
		}
	})
	return s, ev
}

func names(list []ServerInfo) []string {
	out := make([]string, len(list))
	for i, s := range list {
		out[i] = s.Name
	}
	return out
}

// Saved servers are listed by display name (the target when none is given)
// and survive a reload of desktop.json; adding a target twice keeps it once;
// Remove drops it.
func TestServersAddListRemove(t *testing.T) {
	p, path := serversEnv(t)
	s, _ := startServers(t, p, nil, serversOptions{})

	devbox, err := s.Add("devbox", "")
	if err != nil {
		t.Fatal(err)
	}
	if devbox.Name != "devbox" || devbox.Target != "devbox" || !regexp.MustCompile(`^[0-9a-f]{8}$`).MatchString(devbox.ID) || devbox.State != "offline" {
		t.Errorf("Add(devbox) = %+v", devbox)
	}
	box, err := s.Add("me@100.64.0.7:2222", "  Box ")
	if err != nil {
		t.Fatal(err)
	}
	if box.Name != "Box" || box.Target != "me@100.64.0.7:2222" || box.ID == devbox.ID {
		t.Errorf("Add(me@100.64.0.7:2222, Box) = %+v", box)
	}
	if again, err := s.Add("devbox", "other"); err != nil || again.ID != devbox.ID || again.Name != "devbox" {
		t.Errorf("Add(devbox) again = %+v, %v; want the saved one", again, err)
	}
	if got := names(s.List()); !slices.Equal(got, []string{"Box", "devbox"}) {
		t.Errorf("List names = %v, want [Box devbox]", got)
	}

	settings, err := loadSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	reloaded, _ := startServers(t, &Projects{path: path, settings: settings}, nil, serversOptions{})
	list := reloaded.List()
	if got := names(list); !slices.Equal(got, []string{"Box", "devbox"}) {
		t.Fatalf("after a reload List names = %v, want [Box devbox]", got)
	}
	if list[0].ID != box.ID || list[0].Target != box.Target || list[1].ID != devbox.ID {
		t.Errorf("after a reload List = %+v", list)
	}

	if err := reloaded.Remove(box.ID); err != nil {
		t.Fatal(err)
	}
	if got := names(reloaded.List()); !slices.Equal(got, []string{"devbox"}) {
		t.Errorf("after Remove List names = %v, want [devbox]", got)
	}
	if settings, err := loadSettings(path); err != nil || len(settings.Servers) != 1 || settings.Servers[0].ID != devbox.ID {
		t.Errorf("after Remove desktop.json servers = %+v, %v", settings.Servers, err)
	}
	if err := reloaded.Remove(box.ID); err != nil {
		t.Errorf("a second Remove = %v, want nothing to do", err)
	}
}

// A target is syntax only: an alias, a host, user@host and an optional
// :port 1-65535; anything ssh could read as an option or a shell could read
// as more than a name is remote.bad_target {target}, and nothing is saved.
func TestServersAddRefusesBadTargets(t *testing.T) {
	p, path := serversEnv(t)
	s, _ := startServers(t, p, nil, serversOptions{})
	for _, ok := range []string{"devbox", "box.example.com", "me@100.64.0.7", "me@100.64.0.7:2222", "h:1", "h:65535", "my_box-2"} {
		if _, err := s.Add(ok, ""); err != nil {
			t.Errorf("Add(%q) = %v, want it saved", ok, err)
		}
	}
	saved := len(s.List())
	for _, bad := range []string{
		"-oProxyCommand=x", "a b", "a;b", "host:0", "host:70000",
		"", "a\tb", "a\nb", "a\x00b", "a\x7fb", "a$(id)", "a`id`", "a'b", `a"b`, `a\b`,
		"host:", "host:-1", "host:+22", "host:22x", "host:022222", ":22", "me@", "@host", "a@b@c", "me@-oX",
		"[::1]:22", "a:b:22", strings.Repeat("h", 256), "a b", "\xff",
	} {
		_, err := s.Add(bad, "")
		code, params := codeOf(err)
		if code != "remote.bad_target" || params["target"] != bad {
			t.Errorf("Add(%q) = %v (code %q, params %v), want remote.bad_target {target}", bad, err, code, params)
		}
	}
	if got := len(s.List()); got != saved {
		t.Errorf("refused targets changed the list from %d to %d", saved, got)
	}
	settings, err := loadSettings(path)
	if err != nil || len(settings.Servers) != saved {
		t.Errorf("desktop.json has %d servers (%v), want %d", len(settings.Servers), err, saved)
	}
}

// Connect returns at once and emits "server" events from connecting to
// connected, with what the server's host.info says; Disconnect ends it with
// an offline event and no error.
func TestServersConnectOverPipe(t *testing.T) {
	p, _ := serversEnv(t)
	d := pipeDialer(t)
	s, ev := startServers(t, p, d, serversOptions{})
	info, err := s.Add("devbox", "Dev")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Connect(info.ID); err != nil {
		t.Fatal(err)
	}
	got := ev.until(t, info.ID, "connected", stateIs("connected"))
	for _, e := range got[:len(got)-1] {
		if e.State != "connecting" {
			t.Errorf("before connected: %+v, want connecting", e)
		}
	}
	last := got[len(got)-1]
	home, _ := d.Home("devbox")
	if last.Name != "Dev" || last.Target != "devbox" || last.Home != home || last.OS == "" || last.Arch == "" || last.LastContact == "" || last.ErrorCode != "" {
		t.Errorf("connected event = %+v, want the daemon's home %s", last, home)
	}
	if l := s.List(); len(l) != 1 || l[0].State != "connected" || l[0].Home != home {
		t.Errorf("List while connected = %+v", l)
	}
	// The server's orch version (host.info), shown in its row: the pipe
	// dialer's daemon runs v0.0.0-test.
	if last.Version != "v0.0.0-test" {
		t.Errorf("connected event Version = %q, want the daemon's v0.0.0-test", last.Version)
	}
	if err := s.Connect(info.ID); err != nil {
		t.Errorf("Connect while connected = %v, want nothing to do", err)
	}

	if err := s.Disconnect(info.ID); err != nil {
		t.Fatal(err)
	}
	off := ev.until(t, info.ID, "offline", stateIs("offline"))
	if e := off[len(off)-1]; e.ErrorCode != "" || e.Error != "" {
		t.Errorf("offline after Disconnect = %+v, want no error", e)
	}
	if l := s.List(); l[0].State != "offline" {
		t.Errorf("List after Disconnect = %+v", l)
	}

	// It connects again to the same daemon.
	if err := s.Connect(info.ID); err != nil {
		t.Fatal(err)
	}
	ev.until(t, info.ID, "connected again", stateIs("connected"))
}

// funcDialer dials with a function.
type funcDialer func(ctx context.Context, target string) (io.ReadWriteCloser, error)

func (f funcDialer) Dial(ctx context.Context, target string) (io.ReadWriteCloser, error) {
	return f(ctx, target)
}

// Every way a connect can fail ends offline with a coded error the page can
// translate: the dialer's own code, ssh.failed with the last line of an
// uncoded error, and remote.timeout past the connect deadline.
func TestServersConnectFailures(t *testing.T) {
	p, _ := serversEnv(t)
	coded := newCoded("ssh.dns", "could not resolve devbox", "host", "devbox")
	dials := map[string]funcDialer{
		"coded": func(context.Context, string) (io.ReadWriteCloser, error) { return nil, coded },
		"plain": func(context.Context, string) (io.ReadWriteCloser, error) {
			return nil, errors.New("first line\nkex_exchange_identification: Connection closed by remote host")
		},
		"hang": func(ctx context.Context, _ string) (io.ReadWriteCloser, error) {
			<-ctx.Done()
			return nil, ctx.Err()
		},
	}
	// The deadline of the hanging dial already passed when it starts, and
	// no test waits for a real 30 s; the other two run under the default
	// deadline, which they never reach.
	for target, want := range map[string]struct {
		code    string
		params  map[string]string
		timeout time.Duration
	}{
		"coded": {"ssh.dns", map[string]string{"host": "devbox"}, 0},
		"plain": {"ssh.failed", map[string]string{"detail": "kex_exchange_identification: Connection closed by remote host"}, 0},
		"hang":  {"remote.timeout", nil, time.Nanosecond},
	} {
		s, ev := startServers(t, p, dials[target], serversOptions{connectTimeout: want.timeout})
		info, err := s.Add(target, "")
		if err != nil {
			t.Fatal(err)
		}
		if err := s.Connect(info.ID); err != nil {
			t.Fatal(err)
		}
		got := ev.until(t, info.ID, target+" offline", stateIs("offline"))
		e := got[len(got)-1]
		if e.ErrorCode != want.code || e.Error == "" || !mapsEqual(e.Params, want.params) {
			t.Errorf("%s: offline event = %+v, want %s %v", target, e, want.code, want.params)
		}
	}
}

func mapsEqual(a, b map[string]string) bool {
	if len(a) != len(b) {
		return false
	}
	for k, v := range a {
		if b[k] != v {
			return false
		}
	}
	return true
}

// A Disconnect during the dial cancels it and ends offline with no error.
func TestServersDisconnectWhileDialing(t *testing.T) {
	p, _ := serversEnv(t)
	dialing := make(chan struct{})
	d := funcDialer(func(ctx context.Context, _ string) (io.ReadWriteCloser, error) {
		close(dialing)
		<-ctx.Done()
		return nil, ctx.Err()
	})
	s, ev := startServers(t, p, d, serversOptions{})
	info, err := s.Add("devbox", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Connect(info.ID); err != nil {
		t.Fatal(err)
	}
	<-dialing
	if err := s.Disconnect(info.ID); err != nil {
		t.Fatal(err)
	}
	if l := s.List(); l[0].State != "offline" || l[0].ErrorCode != "" {
		t.Errorf("List after Disconnect while dialing = %+v, want offline, no error", l)
	}
	ev.until(t, info.ID, "offline", func(e ServerInfo) bool { return e.State == "offline" && e.ErrorCode == "" })
}

// An unknown id is refused by every method that takes one; a build without a
// dialer refuses Connect with remote.protocol; the folder methods F6.1.T5
// fills still answer remote.protocol; Tabs is never nil.
func TestServersRefusalsAndStubs(t *testing.T) {
	p, _ := serversEnv(t)
	s, _ := startServers(t, p, nil, serversOptions{})
	_, sessErr := s.Sessions("ab12cd34")
	for name, err := range map[string]error{
		"Connect":       s.Connect("ab12cd34"),
		"Disconnect":    s.Disconnect("ab12cd34"),
		"Rename":        s.Rename("ab12cd34", "x"),
		"RetryNow":      s.RetryNow("ab12cd34"),
		"StopRetrying":  s.StopRetrying("ab12cd34"),
		"AnswerUpgrade": s.AnswerUpgrade("ab12cd34", true),
		"Sessions":      sessErr,
		"EndSession":    s.EndSession("ab12cd34", "abc"),
	} {
		if code, params := codeOf(err); code != "remote.bad_target" || params["target"] != "ab12cd34" {
			t.Errorf("%s(unknown) = %v, want remote.bad_target", name, err)
		}
	}
	info, err := s.Add("devbox", "")
	if err != nil {
		t.Fatal(err)
	}
	if code, _ := codeOf(s.Connect(info.ID)); code != "remote.protocol" {
		t.Errorf("Connect without a dialer: code %q, want remote.protocol", code)
	}
	if code, _ := codeOf(s.AnswerUpgrade(info.ID, true)); code != "remote.protocol" {
		t.Errorf("AnswerUpgrade with no question: code %q, want remote.protocol", code)
	}
	if err := s.StopRetrying(info.ID); err != nil {
		t.Errorf("StopRetrying of a server not connected = %v, want nothing to do", err)
	}
	if _, err := s.Sessions(info.ID); err == nil {
		t.Error("Sessions of a server not connected was answered")
	} else if code, _ := codeOf(err); code != "remote.offline" {
		t.Errorf("Sessions of a server not connected: code %q, want remote.offline", code)
	}
	_, browseErr := s.Browse(info.ID, "/")
	_, folderErr := s.AddFolder(info.ID, "/srv")
	// A server not connected answers remote.offline; a folder nothing saved is
	// nothing to remove.
	for name, err := range map[string]error{"Browse": browseErr, "AddFolder": folderErr} {
		if code, _ := codeOf(err); code != "remote.offline" {
			t.Errorf("%s of a server not connected = %v, want remote.offline", name, err)
		}
	}
	if err := s.RemoveFolder("remote://" + info.ID + "/srv"); err != nil {
		t.Errorf("RemoveFolder of a folder not saved = %v, want nothing to do", err)
	}
	if code, _ := codeOf(s.RemoveFolder("/srv")); code != "remote.bad_target" {
		t.Errorf("RemoveFolder of a local root: code %q, want remote.bad_target", code)
	}
	if tabs := s.Tabs(); tabs == nil || len(tabs) != 0 {
		t.Errorf("Tabs = %#v, want an empty list", tabs)
	}
	if l := s.List(); l == nil {
		t.Error("List is nil")
	}
}

// Every code servers.go, router.go and askpass.go emit has a message in en,
// es and pt (rule: user-facing messages are Coded, in en, es and pt).
func TestServersCodesAreTranslated(t *testing.T) {
	emit := regexp.MustCompile(`(?:codedErr|newCoded|NewCoded)\(\s*"([a-z]+\.[a-z_.]+)"`)
	codes := map[string]bool{}
	for _, f := range []string{"servers.go", "router.go", "askpass.go"} {
		b, err := os.ReadFile(f) // #nosec G304 -- this package's own sources
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range emit.FindAllStringSubmatch(string(b), -1) {
			codes[m[1]] = true
		}
	}
	if !codes["remote.bad_target"] { // the regexp still finds what the sources emit
		t.Fatalf("found no remote.bad_target among %v", codes)
	}
	b, err := os.ReadFile(filepath.Join("frontend", "src", "i18n", "parts", "remote.ts"))
	if err != nil {
		t.Fatal(err)
	}
	part := string(b)
	for _, lang := range []string{"en", "es", "pt"} {
		start := strings.Index(part, "export const "+lang+" = {")
		if start < 0 {
			t.Fatalf("remote.ts has no %s dictionary", lang)
		}
		block := part[start:]
		if end := strings.Index(block, "\n}"); end >= 0 {
			block = block[:end]
		}
		for code := range codes {
			if !strings.Contains(block, `"code.`+code+`":`) {
				t.Errorf("%s has no message for %s", lang, code)
			}
		}
	}
}

// manualClock is a remote.Clock whose timers never fire and which never
// ticks: the deadline of a connect and the backoff of a reconnect wait for
// the test (RetryNow, StopRetrying) instead of the wall.
type manualClock struct{}

type manualTimer struct{}

func (manualTimer) Stop() bool { return true }

func (manualClock) Now() time.Time                               { return time.Now() }
func (manualClock) AfterFunc(time.Duration, func()) remote.Timer { return manualTimer{} }
func (manualClock) Ticker(time.Duration) (<-chan time.Time, func()) {
	return make(chan time.Time), func() {}
}

// seq waits until the events of server id hold states in this order (other
// events may lie between them) and returns the last event of that server.
func (r *serverEvents) seq(t *testing.T, id, what string, states ...string) ServerInfo {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), serversTimeout)
	defer cancel()
	for {
		var mine []ServerInfo
		next := 0
		for _, e := range r.all() {
			if e.ID != id {
				continue
			}
			mine = append(mine, e)
			if next < len(states) && e.State == states[next] {
				next++
			}
		}
		if next == len(states) {
			return mine[len(mine)-1]
		}
		select {
		case <-r.signal:
		case <-ctx.Done():
			var got []string
			for _, e := range mine {
				got = append(got, e.State)
			}
			t.Fatalf("timed out waiting for %s (%v in order); states of %s so far: %v", what, states, id, got)
		}
	}
}

// cuttable is a dialer over a pipe dialer that keeps each stream it hands out,
// so a test can cut the connection the way a dropped network does.
type cuttable struct {
	pipe   *sshx.PipeDialer
	dialed chan io.ReadWriteCloser
}

func newCuttable(pipe *sshx.PipeDialer) *cuttable {
	return &cuttable{pipe: pipe, dialed: make(chan io.ReadWriteCloser, 16)}
}

func (c *cuttable) Dial(ctx context.Context, target string) (io.ReadWriteCloser, error) {
	rwc, err := c.pipe.Dial(ctx, target)
	if err == nil {
		c.dialed <- rwc
	}
	return rwc, err
}

// cut closes the oldest stream not cut yet.
func (c *cuttable) cut(t *testing.T) {
	t.Helper()
	select {
	case rwc := <-c.dialed:
		if err := rwc.Close(); err != nil {
			t.Fatal(err)
		}
	default:
		t.Fatal("no connection to cut")
	}
}

// Connect, a cut and a restore emit connecting, connected, reconnecting,
// connected, in that order, and the server's home is there again at the end.
func TestServersCutAndRestore(t *testing.T) {
	p, _ := serversEnv(t)
	pipe := pipeDialer(t)
	d := newCuttable(pipe)
	s, ev := startServers(t, p, d, serversOptions{clock: manualClock{}})
	info, err := s.Add("devbox", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Connect(info.ID); err != nil {
		t.Fatal(err)
	}
	ev.seq(t, info.ID, "connected", "connecting", "connected")
	d.cut(t)
	ev.seq(t, info.ID, "reconnecting", "connecting", "connected", "reconnecting")
	if l := s.List(); l[0].State != "reconnecting" {
		t.Errorf("List while the link is down = %+v, want reconnecting", l[0])
	}
	if err := s.RetryNow(info.ID); err != nil {
		t.Fatal(err)
	}
	last := ev.seq(t, info.ID, "connected again", "connecting", "connected", "reconnecting", "connected")
	home, _ := pipe.Home("devbox")
	if last.Home != home || last.ErrorCode != "" || last.LastContact == "" {
		t.Errorf("after the restore: %+v, want the daemon's home %s and no error", last, home)
	}
}

// StopRetrying leaves a reconnecting server offline and dials nothing more;
// RetryNow then connects it again.
func TestServersStopRetrying(t *testing.T) {
	p, _ := serversEnv(t)
	d := newCuttable(pipeDialer(t))
	s, ev := startServers(t, p, d, serversOptions{clock: manualClock{}})
	info, err := s.Add("devbox", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Connect(info.ID); err != nil {
		t.Fatal(err)
	}
	ev.seq(t, info.ID, "connected", "connected")
	d.cut(t)
	ev.seq(t, info.ID, "reconnecting", "connected", "reconnecting")
	if err := s.StopRetrying(info.ID); err != nil {
		t.Fatal(err)
	}
	ev.seq(t, info.ID, "offline", "connected", "reconnecting", "offline")
	if l := s.List(); l[0].State != "offline" {
		t.Errorf("List after StopRetrying = %+v, want offline", l[0])
	}
	if n := len(d.dialed); n != 0 {
		t.Errorf("%d connection(s) were dialed after the cut", n)
	}
	if err := s.RetryNow(info.ID); err != nil {
		t.Fatal(err)
	}
	ev.seq(t, info.ID, "connected again", "connected", "reconnecting", "offline", "connected")
}

// onTerms is Terminals over s, sending its events to a recorder.
func onTerms(t *testing.T, p *Projects, s *Servers) *Terminals {
	t.Helper()
	terms := &Terminals{projects: p, servers: s, emit: newTermEvents().emit}
	t.Cleanup(func() { _ = terms.ServiceShutdown() })
	return terms
}

// sessionIDs are the ids of the terminals among sessions.
func sessionIDs(sessions []workspace.Session) []string {
	var ids []string
	for _, s := range sessions {
		if s.Kind == "terminal" {
			ids = append(ids, s.ID)
		}
	}
	return ids
}

// A terminal opened before a relaunch of the app is listed by Sessions of the
// new run, its tab is read back from desktop.json, and EndSession ends it and
// forgets the tab. Both dialers reach a daemon that outlives the connections.
func TestServersSessionsAfterARelaunch(t *testing.T) {
	scenarios := map[string]func(t *testing.T) sshx.Dialer{
		"pipe": func(t *testing.T) sshx.Dialer { return pipeDialer(t) },
		"exec": execDialer,
	}
	for name, mk := range scenarios {
		t.Run(name, func(t *testing.T) {
			d := mk(t) // before serversEnv: go build keeps the real HOME's caches
			p, path := serversEnv(t)
			s1, ev1 := startServers(t, p, d, serversOptions{})
			info, err := s1.Add("devbox", "")
			if err != nil {
				t.Fatal(err)
			}
			if err := s1.Connect(info.ID); err != nil {
				t.Fatal(err)
			}
			ev1.until(t, info.ID, "connected", stateIs("connected"))
			id, err := onTerms(t, p, s1).OpenHome(info.ID, 80, 24)
			if err != nil {
				t.Fatal(err)
			}
			plain := strings.TrimPrefix(id, info.ID+":")

			// The app quits: connections end, the daemon and its shell go on.
			if err := s1.ServiceShutdown(); err != nil {
				t.Fatal(err)
			}
			settings, err := loadSettings(path)
			if err != nil {
				t.Fatal(err)
			}
			s2, ev2 := startServers(t, &Projects{path: path, settings: settings}, d, serversOptions{})
			if tabs := s2.Tabs(); len(tabs) != 1 || tabs[0].Server != info.ID || tabs[0].Session != plain || tabs[0].Kind != "terminal" {
				t.Fatalf("Tabs after a relaunch = %+v, want the terminal %s", tabs, plain)
			}
			if err := s2.Connect(info.ID); err != nil {
				t.Fatal(err)
			}
			ev2.until(t, info.ID, "connected", stateIs("connected"))
			sessions, err := s2.Sessions(info.ID)
			if err != nil {
				t.Fatal(err)
			}
			if got := sessionIDs(sessions); !slices.Equal(got, []string{plain}) {
				t.Fatalf("Sessions = %+v, want the terminal %s", sessions, plain)
			}

			if err := s2.EndSession(info.ID, plain); err != nil {
				t.Fatal(err)
			}
			if tabs := s2.Tabs(); len(tabs) != 0 {
				t.Errorf("Tabs after EndSession = %+v, want none", tabs)
			}
			if saved, err := loadSettings(path); err != nil || len(saved.RemoteTabs) != 0 {
				t.Errorf("desktop.json after EndSession: %+v, %v", saved.RemoteTabs, err)
			}
			sessions, err = s2.Sessions(info.ID)
			if err != nil {
				t.Fatal(err)
			}
			if got := sessionIDs(sessions); len(got) != 0 {
				t.Errorf("Sessions after EndSession = %v, want none", got)
			}
		})
	}
}

// execDialer builds orch and reaches the daemon of a home of its own through
// `orch workspace attach --stdio`, the command an ssh session runs on a
// server. The daemon is told to exit when the test ends.
func execDialer(t *testing.T) sshx.Dialer {
	t.Helper()
	if _, err := exec.LookPath("go"); err != nil {
		t.Skip("no go toolchain to build orch with")
	}
	bin := filepath.Join(t.TempDir(), "orch")
	build := exec.Command("go", "build", "-o", bin, "github.com/Guria-Studio/orch/cmd/orch")
	if out, err := build.CombinedOutput(); err != nil {
		t.Fatalf("building orch: %v\n%s", err, out)
	}
	// A short path: the daemon's socket must fit sun_path (104 bytes on macOS).
	home, err := os.MkdirTemp("", "dsk")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.RemoveAll(home) })
	env := append(os.Environ(), "HOME="+home, "SHELL=/bin/sh", "HISTFILE=")
	d := sshx.NewExecDialer(sshx.ExecOptions{Path: bin, Env: env})
	t.Cleanup(func() { // runs after the services, which were started later
		ctx, cancel := context.WithTimeout(context.Background(), serversTimeout)
		defer cancel()
		rwc, err := d.Dial(ctx, "stop")
		if err != nil {
			t.Errorf("reaching the daemon to stop it: %v", err)
			return
		}
		c, err := remote.Connect(ctx, rwc, "stopper", wire.ClientHello{Proto: wire.ProtoV1, Client: "stopper"})
		if err != nil {
			t.Errorf("connecting to the daemon to stop it: %v", err)
			return
		}
		live, err := c.Sessions(ctx)
		if err != nil {
			t.Errorf("listing the daemon's sessions to stop it: %v", err)
		}
		var ids []string
		for _, s := range live {
			ids = append(ids, s.ID)
		}
		if err := c.Shutdown(ctx, ids); err != nil {
			t.Errorf("stopping the daemon: %v", err)
		}
		_ = c.Close()
	})
	return d
}

// Rename is kept in desktop.json, sent as an event, and a blank name is the
// target.
func TestServersRename(t *testing.T) {
	p, path := serversEnv(t)
	s, ev := startServers(t, p, nil, serversOptions{})
	info, err := s.Add("devbox", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Rename(info.ID, "  Build box\n"); err != nil {
		t.Fatal(err)
	}
	if got := names(s.List()); !slices.Equal(got, []string{"Build box"}) {
		t.Errorf("List after Rename = %v", got)
	}
	ev.until(t, info.ID, "the renamed event", func(e ServerInfo) bool { return e.Name == "Build box" })
	settings, err := loadSettings(path)
	if err != nil || len(settings.Servers) != 1 || settings.Servers[0].Name != "Build box" || settings.Servers[0].Target != "devbox" {
		t.Errorf("desktop.json after Rename = %+v, %v", settings.Servers, err)
	}
	if err := s.Rename(info.ID, " \t"); err != nil {
		t.Fatal(err)
	}
	if got := names(s.List()); !slices.Equal(got, []string{"devbox"}) {
		t.Errorf("List after a blank Rename = %v, want the target", got)
	}
}

// Remove drops the server's tabs and folders and closes its connection, and
// calls nothing on the server: the terminal it had open runs on.
func TestServersRemoveLeavesTheServerAlone(t *testing.T) {
	p, path := serversEnv(t)
	d := pipeDialer(t)
	s, ev := startServers(t, p, d, serversOptions{})
	info, err := s.Add("devbox", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Connect(info.ID); err != nil {
		t.Fatal(err)
	}
	ev.until(t, info.ID, "connected", stateIs("connected"))
	id, err := onTerms(t, p, s).OpenHome(info.ID, 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	plain := strings.TrimPrefix(id, info.ID+":")
	// A folder of the server, as F6.1.T5 will add them.
	p.change.Lock()
	r := p.remote()
	r.RemoteFolders = append(r.RemoteFolders, RemoteFolder{Server: info.ID, Path: "/srv/app"})
	err = p.saveRemote(r)
	p.change.Unlock()
	if err != nil {
		t.Fatal(err)
	}

	if err := s.Remove(info.ID); err != nil {
		t.Fatal(err)
	}
	settings, err := loadSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	if len(settings.Servers) != 0 || len(settings.RemoteFolders) != 0 || len(settings.RemoteTabs) != 0 {
		t.Errorf("desktop.json after Remove = %+v, want no servers, folders or tabs", settings.Remote)
	}
	if tabs := s.Tabs(); len(tabs) != 0 {
		t.Errorf("Tabs after Remove = %+v", tabs)
	}

	// The daemon's terminal is still there: save the server again and list.
	again, err := s.Add("devbox", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Connect(again.ID); err != nil {
		t.Fatal(err)
	}
	ev.until(t, again.ID, "connected again", stateIs("connected"))
	sessions, err := s.Sessions(again.ID)
	if err != nil {
		t.Fatal(err)
	}
	if got := sessionIDs(sessions); !slices.Equal(got, []string{plain}) {
		t.Errorf("Sessions after Remove = %+v, want the terminal %s still running", sessions, plain)
	}
}

// A terminal opened and then detached stays in Tabs, and in desktop.json
// after a reload; Close forgets it.
func TestTerminalTabsSurviveDetachAndEndOnClose(t *testing.T) {
	p, path := serversEnv(t)
	d := pipeDialer(t)
	s, ev := startServers(t, p, d, serversOptions{})
	info, err := s.Add("devbox", "Dev")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Connect(info.ID); err != nil {
		t.Fatal(err)
	}
	ev.until(t, info.ID, "connected", stateIs("connected"))
	terms := onTerms(t, p, s)
	id, err := terms.OpenHome(info.ID, 80, 24)
	if err != nil {
		t.Fatal(err)
	}
	if err := terms.Attach(id, 0); err != nil {
		t.Fatal(err)
	}
	if err := terms.Detach(id); err != nil {
		t.Fatal(err)
	}
	want := RemoteTab{Server: info.ID, Kind: "terminal", Session: strings.TrimPrefix(id, info.ID+":"), Title: "Dev"}
	if tabs := s.Tabs(); !slices.Equal(tabs, []RemoteTab{want}) {
		t.Fatalf("Tabs after Detach = %+v, want %+v", tabs, want)
	}
	settings, err := loadSettings(path)
	if err != nil {
		t.Fatal(err)
	}
	reloaded, _ := startServers(t, &Projects{path: path, settings: settings}, nil, serversOptions{})
	if tabs := reloaded.Tabs(); !slices.Equal(tabs, []RemoteTab{want}) {
		t.Errorf("Tabs after a reload of desktop.json = %+v, want %+v", tabs, want)
	}

	// Attaching it again (after a relaunch the page does) records nothing new.
	if err := terms.Attach(id, 0); err != nil {
		t.Fatal(err)
	}
	if tabs := s.Tabs(); !slices.Equal(tabs, []RemoteTab{want}) {
		t.Errorf("Tabs after a second Attach = %+v, want one tab", tabs)
	}

	if err := terms.Close(id); err != nil {
		t.Fatal(err)
	}
	if tabs := s.Tabs(); len(tabs) != 0 {
		t.Errorf("Tabs after Close = %+v, want none", tabs)
	}
	if saved, err := loadSettings(path); err != nil || len(saved.RemoteTabs) != 0 {
		t.Errorf("desktop.json after Close: %+v, %v", saved.RemoteTabs, err)
	}
}

// gated is a stream whose reads wait until a test has set the handlers of the
// connection it feeds.
type gated struct {
	io.ReadWriteCloser
	ready chan struct{}
}

func (g gated) Read(b []byte) (int, error) {
	<-g.ready
	return g.ReadWriteCloser.Read(b)
}

// noticeDialer is a daemon that says what host.info holds: HELLO, then a
// host.info answer with notices.
type noticeDialer struct {
	t       *testing.T
	notices []workspace.Notice
}

func (n noticeDialer) Dial(context.Context, string) (io.ReadWriteCloser, error) {
	client, server := net.Pipe()
	n.t.Cleanup(func() { _ = server.Close() })
	go func() {
		hello := wire.ServerHello{Proto: wire.ProtoV1, Orch: "v9.9.9", OS: "linux", Arch: "amd64", Home: "/home/me"}
		if err := wire.WriteHello(server, hello); err != nil {
			return
		}
		if _, err := wire.ReadClientHello(server); err != nil {
			return
		}
		ready := make(chan struct{})
		conn := wire.NewConn(gated{server, ready}, wire.Daemon)
		conn.Handle(wire.MethodHostInfo, func(context.Context, json.RawMessage) (any, error) {
			return workspace.HostInfo{Hostname: "devbox", Notices: n.notices}, nil
		})
		close(ready)
	}()
	return client, nil
}

// The notices host.info carries (a linger_needed, for one) are in the
// server's ServerInfo, in the event and in List.
func TestServersNoticesFromHostInfo(t *testing.T) {
	p, _ := serversEnv(t)
	notice := workspace.Notice{Code: "remote.linger_needed", Params: map[string]string{"user": "me"}}
	s, ev := startServers(t, p, noticeDialer{t, []workspace.Notice{notice}}, serversOptions{})
	info, err := s.Add("devbox", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Connect(info.ID); err != nil {
		t.Fatal(err)
	}
	got := ev.until(t, info.ID, "connected", stateIs("connected"))
	last := got[len(got)-1]
	if len(last.Notices) != 1 || last.Notices[0].Code != "remote.linger_needed" || last.Notices[0].Params["user"] != "me" {
		t.Errorf("connected event notices = %+v, want %+v", last.Notices, notice)
	}
	if last.Home != "/home/me" || last.OS != "linux" {
		t.Errorf("connected event = %+v, want the HELLO's home and os", last)
	}
	if l := s.List(); len(l) != 1 || len(l[0].Notices) != 1 || l[0].Notices[0].Code != "remote.linger_needed" {
		t.Errorf("List notices = %+v", l)
	}
}
