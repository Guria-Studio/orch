package providers

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/model"
)

// writeModels writes a models.json into dir.
func writeModels(t *testing.T, dir, content string) string {
	t.Helper()
	path := filepath.Join(dir, "models.json")
	if err := os.WriteFile(path, []byte(content), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func piRoute(cliModel string) model.RouteEntry {
	return model.RouteEntry{Backend: model.BackendPi, CLIModel: cliModel}
}

func TestServerURL(t *testing.T) {
	written, none := "http://127.0.0.1:8080/v1", model.ServerNone
	dir := t.TempDir()
	// Comments, trailing commas and a BOM are what pi accepts too.
	writeModels(t, dir, "\ufeff"+`{
  // a comment
  "providers": {
    "box": {"baseUrl": "http://box.test:8080/v1", "apiKey": "invented", "models": [{"id": "m",},],},
    "compat": {"baseUrl": "https://c.test/v1", "api": "openai-completions"},
    "claude": {"baseUrl": "https://a.test", "api": "anthropic-messages"},
    "nourl": {"apiKey": "invented"},
    "env": {"baseUrl": "http://$HOST:8080/v1"},
    "login": {"baseUrl": "http://someone:`+`invented@box.test/v1"},
    "ftp": {"baseUrl": "ftp://box.test/v1"},
    "bare": {"baseUrl": "box.test:8080/v1"},
  },
}`)
	with := func(server *string) model.RouteEntry {
		r := piRoute("box/m")
		r.Server = server
		return r
	}
	for _, c := range []struct {
		name  string
		route model.RouteEntry
		want  string
	}{
		{"written wins", with(&written), written},
		{"none wins", with(&none), ""},
		{"from the file", piRoute("box/m"), "http://box.test:8080/v1"},
		{"the model keeps its own slashes", piRoute("box/org/m"), "http://box.test:8080/v1"},
		{"an openai api", piRoute("compat/m"), "https://c.test/v1"},
		{"another api", piRoute("claude/m"), ""},
		{"no baseUrl", piRoute("nourl/m"), ""},
		{"a $ value", piRoute("env/m"), ""},
		{"a user in the address", piRoute("login/m"), ""},
		{"not http", piRoute("ftp/m"), ""},
		{"no scheme", piRoute("bare/m"), ""},
		{"no such provider", piRoute("other/m"), ""},
		{"no provider in cli_model", piRoute("box"), ""},
		{"another backend", model.RouteEntry{Backend: "claude", CLIModel: "box/m"}, ""},
	} {
		if got := ServerURL(c.route, dir); got != c.want {
			t.Errorf("%s: ServerURL = %q, want %q", c.name, got, c.want)
		}
	}
	if got := ServerURL(piRoute("box/m"), ""); got != "" {
		t.Errorf("no directory: ServerURL = %q", got)
	}
}

func TestServerURLWithNoUsableFile(t *testing.T) {
	const good = `{"providers":{"box":{"baseUrl":"http://box.test/v1"}}}`
	for _, c := range []struct {
		name  string
		setUp func(t *testing.T, dir string)
	}{
		{"no file", func(*testing.T, string) {}},
		{"not JSON", func(t *testing.T, dir string) { writeModels(t, dir, "{") }},
		{"a block comment", func(t *testing.T, dir string) { writeModels(t, dir, "/* x */"+good) }},
		{"a number for an address", func(t *testing.T, dir string) {
			writeModels(t, dir, `{"providers":{"box":{"baseUrl":1}}}`)
		}},
		{"a huge file", func(t *testing.T, dir string) {
			writeModels(t, dir, good+strings.Repeat(" ", 5<<20))
		}},
		{"a directory", func(t *testing.T, dir string) {
			if err := os.Mkdir(filepath.Join(dir, "models.json"), 0o700); err != nil {
				t.Fatal(err)
			}
		}},
		// Nothing writes to it: opening it for reading would hang.
		{"a pipe", func(t *testing.T, dir string) {
			if err := syscall.Mkfifo(filepath.Join(dir, "models.json"), 0o600); err != nil {
				t.Fatal(err)
			}
		}},
	} {
		dir := t.TempDir()
		c.setUp(t, dir)
		if got := ServerURL(piRoute("box/m"), dir); got != "" {
			t.Errorf("%s: ServerURL = %q, want none", c.name, got)
		}
	}
}

func TestServerURLSeesAChangedFile(t *testing.T) {
	dir := t.TempDir()
	at := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	ask := func(host string, mtime time.Time, want string) {
		t.Helper()
		if host != "" {
			path := writeModels(t, dir, `{"providers":{"box":{"baseUrl":"http://`+host+`/v1"}}}`)
			if err := os.Chtimes(path, mtime, mtime); err != nil {
				t.Fatal(err)
			}
		}
		if got := ServerURL(piRoute("box/m"), dir); got != want {
			t.Errorf("ServerURL = %q, want %q", got, want)
		}
	}
	ask("a.test", at, "http://a.test/v1")
	// The same file, size and time is not read again.
	ask("b.test", at, "http://a.test/v1")
	ask("c.test", at.Add(time.Second), "http://c.test/v1")
	ask("longer.test", at.Add(time.Second), "http://longer.test/v1")
	if err := os.Remove(filepath.Join(dir, "models.json")); err != nil {
		t.Fatal(err)
	}
	ask("", at, "")
}

func TestPiAgentDir(t *testing.T) {
	home := t.TempDir()
	t.Setenv("HOME", home)
	abs := t.TempDir()
	for _, c := range []struct{ env, want string }{
		{"", filepath.Join(home, ".pi", "agent")},
		{abs, abs},
		{abs + "/", abs},
		{"~", home},
		{"~/elsewhere", filepath.Join(home, "elsewhere")},
		{"file://" + abs, abs},
		// pi would resolve these against the directory it runs in, the
		// task's worktree: orch cannot know which file that is.
		{"relative/dir", ""},
		{"~someone/dir", ""},
	} {
		t.Setenv("PI_CODING_AGENT_DIR", c.env)
		if got := PiAgentDir(); got != c.want {
			t.Errorf("PI_CODING_AGENT_DIR=%q: PiAgentDir = %q, want %q", c.env, got, c.want)
		}
	}
}

func TestProbeAnswers(t *testing.T) {
	for _, c := range []struct {
		status int
		ngrok  string // Ngrok-Error-Code of the answer
		up     bool
	}{
		{200, "", true}, {204, "", true}, {299, "", true}, {401, "", true}, {403, "", true},
		// Something answered and has no /models.
		{404, "", true}, {405, "", true}, {501, "", true},
		// ngrok answering for an agent that is gone.
		{404, "ERR_NGROK_3200", false}, {200, "ERR_NGROK_3200", false},
		// Any other answer is something that answered.
		{301, "", true}, {302, "", true}, {400, "", true}, {410, "", true}, {429, "", true},
		{500, "", true}, {505, "", true}, {519, "", true}, {528, "", true},
		// A proxy or a tunnel with nothing behind it.
		{502, "", false}, {503, "", false}, {504, "", false}, {520, "", false}, {524, "", false},
		{527, "", false}, {530, "", false},
	} {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			if c.ngrok != "" {
				w.Header().Set("Ngrok-Error-Code", c.ngrok)
			}
			w.WriteHeader(c.status)
		}))
		err := Probe(context.Background(), s.Client(), s.URL+"/v1")
		s.Close()
		if (err == nil) != c.up {
			t.Errorf("status %d %s: Probe = %v, want up %v", c.status, c.ngrok, err, c.up)
		}
	}
}

func TestProbeRequest(t *testing.T) {
	var got []*http.Request
	s := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		got = append(got, r)
	}))
	defer s.Close()
	host := strings.TrimPrefix(s.URL, "http://")
	for _, c := range []struct{ server, uri string }{
		{s.URL + "/v1", "/v1/models"},
		{s.URL + "/v1/", "/v1/models"},
		{s.URL, "/models"},
		{s.URL + "/v1?zone=a", "/v1/models?zone=a"},
		{"http://someone:" + "pw@" + host + "/v1", "/v1/models"},
	} {
		got = nil
		if err := Probe(context.Background(), nil, c.server); err != nil {
			t.Fatalf("%s: %v", c.uri, err)
		}
		if len(got) != 1 {
			t.Fatalf("%s: %d requests, want 1", c.uri, len(got))
		}
		r := got[0]
		if r.Method != http.MethodGet || r.URL.RequestURI() != c.uri {
			t.Errorf("request = %s %s, want GET %s", r.Method, r.URL.RequestURI(), c.uri)
		}
		for _, h := range []string{"Authorization", "Cookie"} {
			if r.Header.Get(h) != "" {
				t.Errorf("%s: a %s header arrived", c.uri, h)
			}
		}
	}
}

func TestProbeFollowsNoRedirect(t *testing.T) {
	followed := 0
	target := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { followed++ }))
	defer target.Close()
	s := httptest.NewServer(http.RedirectHandler(target.URL+"/models", http.StatusFound))
	defer s.Close()
	client := s.Client()
	if err := Probe(context.Background(), client, s.URL); err != nil {
		t.Errorf("a redirect is an answer: %v", err)
	}
	if followed != 0 {
		t.Errorf("the redirect was followed %d times", followed)
	}
	if client.CheckRedirect != nil {
		t.Error("the caller's client was changed")
	}
}

type roundTrip func(*http.Request) (*http.Response, error)

func (f roundTrip) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func TestProbeIsBounded(t *testing.T) {
	var left time.Duration
	client := &http.Client{Transport: roundTrip(func(r *http.Request) (*http.Response, error) {
		if d, ok := r.Context().Deadline(); ok {
			left = time.Until(d)
		}
		return nil, context.DeadlineExceeded
	})}
	err := Probe(context.Background(), client, "http://127.0.0.1:1/v1")
	if !errors.Is(err, context.DeadlineExceeded) {
		t.Errorf("Probe = %v, want a deadline error", err)
	}
	if left <= 0 || left > 5*time.Second {
		t.Errorf("deadline in %v, want at most 5s", left)
	}
}

func TestProbeNothingListening(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	addr := l.Addr().String()
	if err := l.Close(); err != nil {
		t.Fatal(err)
	}
	if err := Probe(context.Background(), nil, "http://"+addr+"/v1"); err == nil {
		t.Error("a closed port counted as up")
	}
}

// Invented values, assembled so no scanner takes them for credentials.
var (
	fakeUser  = "usr-" + "invented"
	fakePass  = "pw-" + "invented%40x"
	fakePath  = "path-" + "invented"
	fakeQuery = "query-" + "invented"
	// The credentials of a proxy of the environment, not of the server.
	proxySecret = "someone:" + "proxy-invented"
)

func secretServer(host string) string {
	return "http://" + fakeUser + ":" + fakePass + "@" + host + "/" + fakePath + "/v1?key=" + fakeQuery
}

func assertClean(t *testing.T, what, got string) {
	t.Helper()
	for _, secret := range []string{fakeUser, fakePass, "pw-invented", fakePath, fakeQuery} {
		if strings.Contains(got, secret) {
			t.Errorf("%s shows %q: %s", what, secret, got)
		}
	}
}

func TestRedactServer(t *testing.T) {
	for _, c := range []struct{ in, want string }{
		{secretServer("box.test:8080"), "http://box.test:8080"},
		{"HTTPS://box.test/v1/", "https://box.test"},
		{" http://[::1]:9/v1 \nmore", "http://[::1]:9"},
		{"ftp://box.test/v1", ""},
		{"box.test:8080/v1", ""},
		{"http://%zz", ""},
		{model.ServerNone, ""},
		{"", ""},
	} {
		if got := RedactServer(c.in); got != c.want {
			t.Errorf("RedactServer(%q) = %q, want %q", c.in, got, c.want)
		}
	}
}

func TestScrubServer(t *testing.T) {
	server := secretServer("box.test:8080")
	urlErr := &url.Error{Op: "Get", URL: server, Err: errors.New("connection refused")}
	for _, c := range []struct{ name, text, want string }{
		{"url.Error", urlErr.Error(), `Get "http://box.test:8080": connection refused`},
		{"parts", "user " + fakeUser + " pass " + fakePass + " decoded pw-invented@x path /" + fakePath +
			"/v1 segment " + fakePath + " query key=" + fakeQuery + " value " + fakeQuery, ""},
		{"a URL then punctuation", "cannot reach " + server + ": refused", "cannot reach http://box.test:8080: refused"},
		{"a quote in the userinfo", "at http://" + fakeUser + ":a'" + fakeQuery + "@box.test/x.", "at http://box.test."},
		{"another URL", "see https://other.test/" + fakeQuery + " now", "see https://other.test now"},
		{"a URL that does not parse", "see http://[" + fakeQuery + " now", "see <url> now"},
	} {
		got := ScrubServer(c.text, server)
		assertClean(t, c.name, got)
		if c.want != "" && got != c.want {
			t.Errorf("%s: ScrubServer = %q, want %q", c.name, got, c.want)
		}
	}
	// A bare slash is no path: it is not cut out of the whole text.
	if got := ScrubServer("a/b", "http://box.test/"); got != "a/b" {
		t.Errorf("ScrubServer = %q, want a/b", got)
	}
	// A server that does not parse is still cut out.
	bad := "http://" + fakeUser + ":%zz@box.test"
	assertClean(t, "an unparsable server", ScrubServer("dial "+bad+" and "+fakeUser+":%zz", bad))
}

func TestProbeErrorShowsNoSecret(t *testing.T) {
	const host = "127.0.0.1:1"
	for _, c := range []struct {
		name, server string
		err          error
	}{
		{"refused", secretServer(host), errors.New("connection refused")},
		{"the parts repeated", secretServer(host), errors.New("bad answer " + fakePath + " " + fakeQuery)},
		{"a proxy address", secretServer(host),
			errors.New(`invalid proxy address "` + proxySecret + `@proxy.test"`)},
		{"an unparsable server", "http://" + fakeUser + ":" + fakeQuery + "@%zz", nil},
		{"another scheme", "ftp://" + fakeUser + "@box.test/" + fakePath, nil},
	} {
		client := &http.Client{Transport: roundTrip(func(*http.Request) (*http.Response, error) {
			return nil, c.err
		})}
		err := Probe(context.Background(), client, c.server)
		if err == nil {
			t.Fatalf("%s: up", c.name)
		}
		assertClean(t, c.name, err.Error())
		if strings.Contains(err.Error(), proxySecret) {
			t.Errorf("%s shows the proxy's credentials: %v", c.name, err)
		}
		for e := errors.Unwrap(err); e != nil; e = errors.Unwrap(e) {
			assertClean(t, c.name+" (unwrapped)", e.Error())
		}
	}
}

// pi may not follow the environment's proxy: down through it is asked again
// without.
func TestProbeAsksAgainWithoutTheProxy(t *testing.T) {
	up := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer up.Close()
	gateway := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusBadGateway)
	}))
	defer gateway.Close()
	closed := httptest.NewServer(http.NotFoundHandler())
	closed.Close()
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	through := func(proxy string) *http.Client {
		u, err := url.Parse(strings.Replace(proxy, "://", "://"+proxySecret+"@", 1))
		if err != nil {
			t.Fatal(err)
		}
		return &http.Client{Transport: &http.Transport{Proxy: http.ProxyURL(u)}}
	}

	for name, proxy := range map[string]string{"a 502 of the proxy": gateway.URL, "no proxy there": gone.URL} {
		if err := Probe(context.Background(), through(proxy), up.URL); err != nil {
			t.Errorf("%s, server up: %v", name, err)
		}
		err := Probe(context.Background(), through(proxy), closed.URL)
		if err == nil {
			t.Errorf("%s, server down: up", name)
			continue
		}
		for _, secret := range []string{proxySecret, "proxy-invented", strings.TrimPrefix(proxy, "http://")} {
			if strings.Contains(err.Error(), secret) {
				t.Errorf("%s: the error shows %q: %v", name, secret, err)
			}
		}
	}
	// The proxy reaches what orch cannot: its answer is enough.
	answers := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	defer answers.Close()
	if err := Probe(context.Background(), through(answers.URL), closed.URL); err != nil {
		t.Errorf("up through the proxy: %v", err)
	}
}

// Both asks fit in the one timeout.
func TestProbeSplitsItsTimeoutWithAProxy(t *testing.T) {
	var left []time.Duration
	transport := &http.Transport{Proxy: func(r *http.Request) (*url.URL, error) {
		if d, ok := r.Context().Deadline(); ok {
			left = append(left, time.Until(d))
		}
		return url.Parse("http://127.0.0.1:1")
	}}
	_ = Probe(context.Background(), &http.Client{Transport: transport}, "http://127.0.0.1:1/v1")
	if len(left) == 0 || left[len(left)-1] > probeTimeout/2 {
		t.Errorf("deadlines = %v, want the ask through the proxy at most half", left)
	}
}

// Open is a server that serves a request with no key.
func TestServesUnasked(t *testing.T) {
	for status, want := range map[int]bool{200: true, 204: true, 401: false, 403: false, 404: false, 500: false} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(status) }))
		if got := ServesWithoutKey(context.Background(), nil, srv.URL+"/v1"); got != want {
			t.Errorf("%d: %v, want %v", status, got, want)
		}
		srv.Close()
	}
	// ngrok's answer is not the server's.
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Ngrok-Error-Code", "ERR_NGROK_3200")
	}))
	defer srv.Close()
	if ServesWithoutKey(context.Background(), nil, srv.URL) {
		t.Error("an ngrok error page counts as the server")
	}
}
