package providers

import (
	"context"
	"errors"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/model"
)

func TestServerURL(t *testing.T) {
	written, none := "http://127.0.0.1:8080/v1", model.ServerNone
	for _, c := range []struct {
		name  string
		route model.RouteEntry
		want  string
	}{
		{"written", model.RouteEntry{Backend: "pi", Server: &written}, written},
		{"none", model.RouteEntry{Backend: "pi", Server: &none}, ""},
		{"pi with nothing written", model.RouteEntry{Backend: "pi"}, ""},
		{"another backend with nothing written", model.RouteEntry{Backend: "claude"}, ""},
	} {
		if got := ServerURL(c.route); got != c.want {
			t.Errorf("%s: ServerURL = %q, want %q", c.name, got, c.want)
		}
	}
}

func TestProbeAnswers(t *testing.T) {
	for _, c := range []struct {
		status int
		up     bool
	}{
		{200, true}, {204, true}, {299, true}, {401, true}, {403, true},
		{301, false}, {302, false}, {400, false}, {404, false}, {429, false}, {500, false}, {503, false},
	} {
		s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			w.WriteHeader(c.status)
		}))
		err := Probe(context.Background(), s.Client(), s.URL+"/v1")
		s.Close()
		if (err == nil) != c.up {
			t.Errorf("status %d: Probe = %v, want up %v", c.status, err, c.up)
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
	if err := Probe(context.Background(), client, s.URL); err == nil {
		t.Error("a redirect counted as up")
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
