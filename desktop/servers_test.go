package main

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/workspace/sshx"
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
	t.Setenv("SHELL", "/bin/sh")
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
// uncoded error, remote.timeout past the connect deadline, and remote.offline
// when the connection drops.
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
	var picked sync.Map
	d := funcDialer(func(ctx context.Context, target string) (io.ReadWriteCloser, error) {
		f, _ := picked.Load(target)
		return f.(funcDialer)(ctx, target)
	})
	// The deadline already passed when the dial starts: the hanging dial
	// ends on it, and no test waits for a real 30 s.
	s, ev := startServers(t, p, d, serversOptions{connectTimeout: time.Nanosecond})
	for target, want := range map[string]struct {
		code   string
		params map[string]string
	}{
		"coded": {"ssh.dns", map[string]string{"host": "devbox"}},
		"plain": {"ssh.failed", map[string]string{"detail": "kex_exchange_identification: Connection closed by remote host"}},
		"hang":  {"remote.timeout", nil},
	} {
		picked.Store(target, dials[target])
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

// A connection the server drops ends offline with remote.offline.
func TestServersConnectionDrops(t *testing.T) {
	p, _ := serversEnv(t)
	pipe := pipeDialer(t)
	dialed := make(chan io.ReadWriteCloser, 1)
	d := funcDialer(func(ctx context.Context, target string) (io.ReadWriteCloser, error) {
		rwc, err := pipe.Dial(ctx, target)
		if err == nil {
			dialed <- rwc
		}
		return rwc, err
	})
	s, ev := startServers(t, p, d, serversOptions{})
	info, err := s.Add("devbox", "")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Connect(info.ID); err != nil {
		t.Fatal(err)
	}
	ev.until(t, info.ID, "connected", stateIs("connected"))
	rwc := <-dialed
	if err := rwc.Close(); err != nil {
		t.Fatal(err)
	}
	got := ev.until(t, info.ID, "offline", stateIs("offline"))
	if e := got[len(got)-1]; e.ErrorCode != "remote.offline" || e.Params["server"] != "devbox" || e.Params["state"] != "offline" || e.Params["since"] == "" {
		t.Errorf("after the link dropped: %+v, want remote.offline {server, state, since}", e)
	}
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

// An unknown id is refused; this build without a dialer refuses Connect with
// remote.protocol; the methods F5.7.T4 and F6.1.T5 fill answer
// remote.protocol; Tabs is never nil.
func TestServersRefusalsAndStubs(t *testing.T) {
	p, _ := serversEnv(t)
	s, _ := startServers(t, p, nil, serversOptions{})
	for name, err := range map[string]error{
		"Connect":    s.Connect("ab12cd34"),
		"Disconnect": s.Disconnect("ab12cd34"),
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
	_, sessErr := s.Sessions(info.ID)
	_, browseErr := s.Browse(info.ID, "/")
	_, folderErr := s.AddFolder(info.ID, "/srv")
	for name, err := range map[string]error{
		"Rename":        s.Rename(info.ID, "x"),
		"RetryNow":      s.RetryNow(info.ID),
		"StopRetrying":  s.StopRetrying(info.ID),
		"AnswerUpgrade": s.AnswerUpgrade(info.ID, false),
		"Sessions":      sessErr,
		"EndSession":    s.EndSession(info.ID, "abc"),
		"Browse":        browseErr,
		"AddFolder":     folderErr,
		"RemoveFolder":  s.RemoveFolder("remote://" + info.ID + "/srv"),
	} {
		if code, _ := codeOf(err); code != "remote.protocol" {
			t.Errorf("%s = %v, want remote.protocol", name, err)
		}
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
