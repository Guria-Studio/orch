package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
)

// Only http, https and about:blank are ever loaded in the browser tab or
// handed to the system browser; everything else is refused.
func TestCleanBrowserURL(t *testing.T) {
	good := map[string]string{
		"http://localhost:5173":          "http://localhost:5173",
		"  https://example.com/a?b=1#c ": "https://example.com/a?b=1#c",
		"HTTP://127.0.0.1:8080/x":        "http://127.0.0.1:8080/x",
		"http://[::1]:3000/":             "http://[::1]:3000/",
	}
	for in, want := range good {
		if got, err := cleanBrowserURL(in, false); err != nil || got != want {
			t.Errorf("cleanBrowserURL(%q) = %q, %v; want %q", in, got, err, want)
		}
	}
	bad := []string{
		"", "   ", "file:///etc/passwd", "javascript:alert(1)", "data:text/html,<script>1</script>",
		"wails://localhost/api/portfolio", "ftp://example.com", "mailto:a@b.c", "localhost:3000",
		"//example.com", "example.com", "http://", "http:///x", "https://user:pw@example.com/",
		"http://exa mple.com", "http://a.com/\x00", "about:blank", "about:srcdoc", "vbscript:x",
		"http://" + strings.Repeat("a", 3000) + ".com",
	}
	for _, in := range bad {
		if got, err := cleanBrowserURL(in, false); err == nil {
			t.Errorf("cleanBrowserURL(%q) accepted as %q", in, got)
		}
	}
	// about:blank is allowed where a blank page makes sense, and only exactly.
	if got, err := cleanBrowserURL("About:Blank", true); err != nil || got != "about:blank" {
		t.Errorf("about:blank = %q, %v", got, err)
	}
	if _, err := cleanBrowserURL("about:blank#x", true); err == nil {
		t.Error("about:blank#x accepted")
	}
}

const lsofListen = `p647
cControlCenter
f10
n*:7000
f11
n*:7000
p100
cnode
f12
n*:5173
f13
n[::1]:5173
p200
cpostgres
f5
n10.0.0.5:5432
p300
cpython3.14
f11
n127.0.0.1:8000
f12
n[::]:9000
p400
cmystery
f3
n*:*
f4
n127.0.0.1:notaport
`

func TestParseLsofListeners(t *testing.T) {
	// A listener bound to one specific non-loopback address, one with no port
	// and a mangled one are dropped; the same port on IPv4 and IPv6 of one
	// process is one listener.
	got := dedupeListeners(parseLsofListeners(lsofListen))
	want := []rawListener{
		{PID: 647, Command: "ControlCenter", Port: 7000, Host: "*"},
		{PID: 100, Command: "node", Port: 5173, Host: "*"},
		{PID: 300, Command: "python3.14", Port: 8000, Host: "127.0.0.1"},
		{PID: 300, Command: "python3.14", Port: 9000, Host: "[::]"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("listeners = %+v\nwant %+v", got, want)
	}
}

func TestParseLsofCwds(t *testing.T) {
	got := parseLsofCwds("p100\nfcwd\nn/Users/me/app\np200\nfcwd\nn/\np300\nfcwd\n")
	want := map[int]string{100: "/Users/me/app", 200: "/"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("cwds = %v, want %v", got, want)
	}
}

// browserFixture is a Browser over one added folder, with no real lsof.
func browserFixture(t *testing.T) (*Browser, string) {
	t.Helper()
	t.Setenv("HOME", t.TempDir())
	t.Setenv("XDG_CONFIG_HOME", filepath.Join(os.Getenv("HOME"), ".config"))
	root := filepath.Join(t.TempDir(), "app")
	if err := os.MkdirAll(root, 0o750); err != nil {
		t.Fatal(err)
	}
	p := newProjects(Settings{})
	t.Cleanup(func() { _ = p.ServiceShutdown() })
	if err := p.Add(root); err != nil {
		t.Fatal(err)
	}
	b := newBrowser(p)
	b.run = func(context.Context, string, ...string) ([]byte, error) {
		t.Error("the real command runner was reached")
		return nil, nil
	}
	return b, root
}

func TestListening(t *testing.T) {
	b, root := browserFixture(t)
	outside := t.TempDir()
	sub := filepath.Join(root, "web")
	if err := os.MkdirAll(sub, 0o750); err != nil {
		t.Fatal(err)
	}
	var calls [][]string
	b.run = func(_ context.Context, name string, args ...string) ([]byte, error) {
		calls = append(calls, append([]string{name}, args...))
		if slices.Contains(args, "cwd") {
			return []byte("p100\nfcwd\nn" + sub + "\np300\nfcwd\nn" + outside + "\n"), nil
		}
		return []byte(lsofListen), nil
	}
	got, err := b.Listening(root)
	if err != nil {
		t.Fatal(err)
	}
	want := []Listener{
		{Port: 5173, URL: "http://127.0.0.1:5173", Process: "node", Matched: true},
		{Port: 7000, URL: "http://127.0.0.1:7000", Process: "ControlCenter"},
		{Port: 8000, URL: "http://127.0.0.1:8000", Process: "python3.14"},
		{Port: 9000, URL: "http://127.0.0.1:9000", Process: "python3.14"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Listening = %+v\nwant %+v", got, want)
	}
	if len(calls) != 2 || calls[0][0] != "lsof" || !slices.Contains(calls[0], "-iTCP") || !slices.Contains(calls[0], "-sTCP:LISTEN") ||
		!slices.Contains(calls[0], "-F") || !slices.Contains(calls[1], "-d") {
		t.Errorf("argv = %v", calls)
	}
	for _, c := range calls {
		for _, a := range c {
			if strings.ContainsAny(a, " ;|&$`") && a != "" && !strings.HasPrefix(a, "/") {
				t.Errorf("argument %q looks like a shell string", a)
			}
		}
	}

	// A folder the person did not add is refused before anything runs.
	calls = nil
	if _, err := b.Listening(outside); err == nil {
		t.Error("Listening accepted a folder that was not added")
	}
	if len(calls) != 0 {
		t.Errorf("ran %v for a refused folder", calls)
	}
}

// StopServer signals the process of the project's own server and nothing else:
// a port of another folder's process, or one nobody listens on, is refused.
func TestStopServer(t *testing.T) {
	b, root := browserFixture(t)
	outside := t.TempDir()
	b.run = func(_ context.Context, _ string, args ...string) ([]byte, error) {
		if slices.Contains(args, "cwd") {
			return []byte("p100\nfcwd\nn" + root + "\np300\nfcwd\nn" + outside + "\n"), nil
		}
		return []byte(lsofListen), nil
	}
	var killed []int
	b.terminate = func(pid int) error {
		killed = append(killed, pid)
		return nil
	}
	if err := b.StopServer(root, 5173); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(killed, []int{100}) {
		t.Errorf("signalled %v, want only the project's server (100)", killed)
	}
	for _, port := range []int{8000, 1} {
		if err := b.StopServer(root, port); err == nil {
			t.Errorf("StopServer(%d) stopped a port that is not this project's", port)
		}
	}
	if len(killed) != 1 {
		t.Errorf("signalled %v for refused ports", killed)
	}
	if err := b.StopServer(outside, 5173); err == nil || len(killed) != 1 {
		t.Errorf("StopServer accepted a folder that was not added (err %v, signalled %v)", err, killed)
	}
}

func TestListeningNothingListening(t *testing.T) {
	b, root := browserFixture(t)
	b.run = func(context.Context, string, ...string) ([]byte, error) { return nil, nil }
	got, err := b.Listening(root)
	if err != nil || got == nil || len(got) != 0 {
		t.Errorf("Listening = %#v, %v; want an empty, non-nil list", got, err)
	}
}

func TestBrowserRecents(t *testing.T) {
	b, _ := browserFixture(t)
	for _, bad := range []string{"file:///etc/passwd", "javascript:1", "about:blank", ""} {
		if err := b.Remember(bad); err == nil {
			t.Errorf("Remember(%q) accepted", bad)
		}
	}
	for i := range 20 {
		if err := b.Remember("http://localhost:" + string(rune('0'+i%10)) + "000/" + string(rune('a'+i))); err != nil {
			t.Fatal(err)
		}
	}
	st := b.State()
	if len(st.Recent) != maxBrowserRecent || st.Recent[0] != "http://localhost:9000/t" {
		t.Errorf("recent = %v; want %d, newest first", st.Recent, maxBrowserRecent)
	}
	// Again moves it to the front instead of adding a twin.
	if err := b.Remember(st.Recent[3]); err != nil {
		t.Fatal(err)
	}
	again := b.State().Recent
	if again[0] != st.Recent[3] || len(again) != maxBrowserRecent {
		t.Errorf("recent after repeat = %v", again)
	}
	if err := b.Forget(again[0]); err != nil {
		t.Fatal(err)
	}
	if slices.Contains(b.State().Recent, again[0]) {
		t.Error("Forget kept the entry")
	}

	if err := b.Hide("http://127.0.0.1:5173"); err != nil {
		t.Fatal(err)
	}
	if err := b.Hide("javascript:1"); err == nil {
		t.Error("Hide accepted javascript:")
	}
	if got := b.State().Hidden; !slices.Equal(got, []string{"http://127.0.0.1:5173"}) {
		t.Errorf("hidden = %v", got)
	}

	// Saved in desktop.json, read back, and not wiped by the Settings page.
	if err := b.projects.SetPrefs(Prefs{FontSize: 12}); err != nil {
		t.Fatal(err)
	}
	s, err := loadSettings(b.projects.path)
	if err != nil {
		t.Fatal(err)
	}
	if len(s.BrowserRecent) != maxBrowserRecent-1 || !slices.Equal(s.BrowserHidden, []string{"http://127.0.0.1:5173"}) || s.FontSize != 12 {
		t.Errorf("settings on disk = %+v", s.Prefs)
	}
	if err := b.ClearHidden(); err != nil {
		t.Fatal(err)
	}
	if len(b.State().Hidden) != 0 {
		t.Error("ClearHidden kept entries")
	}
}

// An old desktop.json has neither list; one hand-edited with a bad URL drops it.
func TestBrowserStateFromOldFiles(t *testing.T) {
	b, _ := browserFixture(t)
	if st := b.State(); st.Recent == nil || st.Hidden == nil || len(st.Recent)+len(st.Hidden) != 0 {
		t.Errorf("state of a fresh file = %#v", st)
	}
	b.projects.mu.Lock()
	b.projects.settings.BrowserRecent = []string{"file:///etc/passwd", "https://ok.dev/", "javascript:1"}
	b.projects.mu.Unlock()
	if got := b.State().Recent; !slices.Equal(got, []string{"https://ok.dev/"}) {
		t.Errorf("recent = %v; want only the valid one", got)
	}
}

func TestOpenExternal(t *testing.T) {
	b, _ := browserFixture(t)
	var opened []string
	b.open = func(u string) error { opened = append(opened, u); return nil }
	for _, bad := range []string{"file:///etc/passwd", "javascript:1", "about:blank", "wails://localhost/", "/_file/x/y.html"} {
		if err := b.OpenExternal(bad); err == nil {
			t.Errorf("OpenExternal(%q) accepted", bad)
		}
	}
	if err := b.OpenExternal("https://example.com/a"); err != nil || !slices.Equal(opened, []string{"https://example.com/a"}) {
		t.Errorf("opened %v, %v", opened, err)
	}
}

// fileFixture is a folder with pages, an outside secret and symlinks.
func fileFixture(t *testing.T) (*Browser, string, http.Handler) {
	t.Helper()
	b, root := browserFixture(t)
	secret := filepath.Join(filepath.Dir(root), "secret.html")
	for path, body := range map[string]string{
		filepath.Join(root, "index.html"):      "<h1>hi</h1>",
		filepath.Join(root, "docs", "a.htm"):   "<p>a</p>",
		filepath.Join(root, "docs", "x.svg"):   "<svg/>",
		filepath.Join(root, "css", "site.css"): "body{}",
		filepath.Join(root, "notes.exe"):       "MZ",
		filepath.Join(root, "docs", "b.png"):   "\x89PNG",
		secret:                                 "<h1>secret</h1>",
	} {
		if err := os.MkdirAll(filepath.Dir(path), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	for link, target := range map[string]string{
		"leak.html": secret,               // a file outside
		"outdir":    filepath.Dir(secret), // a folder outside
		"inside":    "docs",               // a folder inside
		"alias.htm": "index.html",         // a file inside
	} {
		if err := os.Symlink(target, filepath.Join(root, link)); err != nil {
			t.Fatal(err)
		}
	}
	return b, root, b.fileHandler()
}

func fileGet(h http.Handler, method, target string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequest(method, target, nil))
	return rec
}

func TestFileRoute(t *testing.T) {
	b, root, h := fileFixture(t)
	url, err := b.FileURL(root, "docs/a.htm")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(url, "/_file/") || !strings.HasSuffix(url, "/docs/a.htm") || strings.Contains(url, root) || strings.Contains(url, filepath.Base(root)) {
		t.Errorf("FileURL = %q; want /_file/<token>/docs/a.htm with no absolute path", url)
	}
	rec := fileGet(h, http.MethodGet, url)
	if rec.Code != 200 || rec.Body.String() != "<p>a</p>" {
		t.Fatalf("GET %s = %d %q", url, rec.Code, rec.Body.String())
	}
	hdr := rec.Header()
	if hdr.Get("X-Content-Type-Options") != "nosniff" {
		t.Errorf("nosniff missing: %v", hdr)
	}
	csp := hdr.Get("Content-Security-Policy")
	if !strings.HasPrefix(csp, "sandbox") || strings.Contains(csp, "allow-same-origin") || !strings.Contains(csp, "form-action 'none'") || !strings.Contains(csp, "connect-src 'none'") {
		t.Errorf("CSP = %q; want a sandbox with no same-origin, forms or fetches", csp)
	}
	if ct := hdr.Get("Content-Type"); ct != "text/html; charset=utf-8" {
		t.Errorf("Content-Type = %q", ct)
	}

	tok := strings.Split(url, "/")[2]
	for path, ct := range map[string]string{
		"/docs/x.svg":   "image/svg+xml",
		"/css/site.css": "text/css; charset=utf-8",
		"/docs/b.png":   "image/png",
		"/index.html":   "text/html; charset=utf-8",
	} {
		if r := fileGet(h, http.MethodGet, "/_file/"+tok+path); r.Code != 200 || r.Header().Get("Content-Type") != ct || r.Header().Get("Content-Security-Policy") == "" {
			t.Errorf("GET %s = %d %q, CSP %q", path, r.Code, r.Header().Get("Content-Type"), r.Header().Get("Content-Security-Policy"))
		}
	}

	notOK := map[string]string{
		"dot-dot":            "/_file/" + tok + "/../secret.html",
		"dot-dot deep":       "/_file/" + tok + "/docs/../../secret.html",
		"encoded dot-dot":    "/_file/" + tok + "/..%2fsecret.html",
		"encoded dot-dot 2":  "/_file/" + tok + "/%2e%2e/secret.html",
		"backslash":          "/_file/" + tok + "/..%5csecret.html",
		"nul":                "/_file/" + tok + "/index.html%00.png",
		"symlink to outside": "/_file/" + tok + "/leak.html",
		"through a symlink":  "/_file/" + tok + "/outdir/secret.html",
		"inside symlink dir": "/_file/" + tok + "/inside/a.htm",
		"inside symlink":     "/_file/" + tok + "/alias.htm",
		"a folder":           "/_file/" + tok + "/docs",
		"the root":           "/_file/" + tok + "/",
		"no path":            "/_file/" + tok,
		"unknown token":      "/_file/0000000000000000/index.html",
		"empty token":        "/_file//index.html",
		"absolute":           "/_file/" + tok + "//etc/passwd",
		"type not served":    "/_file/" + tok + "/notes.exe",
		"missing":            "/_file/" + tok + "/nope.html",
		"not the route":      "/other/" + tok + "/index.html",
	}
	for name, target := range notOK {
		r := fileGet(h, http.MethodGet, target)
		if r.Code == 200 || strings.Contains(r.Body.String(), "secret") || strings.Contains(r.Body.String(), "<h1>hi") {
			t.Errorf("%s: GET %s = %d %q", name, target, r.Code, r.Body.String())
		}
	}

	for _, m := range []string{http.MethodPost, http.MethodPut, http.MethodDelete, http.MethodHead, http.MethodOptions} {
		if r := fileGet(h, m, url); r.Code != http.StatusMethodNotAllowed || r.Header().Get("Allow") != "GET" {
			t.Errorf("%s = %d, Allow %q; want 405 GET", m, r.Code, r.Header().Get("Allow"))
		}
	}
}

// The token only opens folders that are still added; FileURL refuses what the
// route would not serve.
func TestFileURLRefusals(t *testing.T) {
	b, root, h := fileFixture(t)
	url, err := b.FileURL(root, "index.html")
	if err != nil {
		t.Fatal(err)
	}
	for _, rel := range []string{"", "..", "../secret.html", "/etc/passwd", "leak.html", "outdir/secret.html", "docs", "notes.exe", "nope.html", "a\\b.html"} {
		if u, err := b.FileURL(root, rel); err == nil {
			t.Errorf("FileURL(%q) = %q; want a refusal", rel, u)
		}
	}
	u, err := b.FileURL(filepath.Dir(root), "secret.html")
	if code, params := codeOf(err); code != "files.not_added" || params["root"] != filepath.Dir(root) {
		t.Errorf("FileURL for a folder not added = %q, %v (code %q); want files.not_added", u, err, code)
	}
	if err := b.projects.Remove(root); err != nil {
		t.Fatal(err)
	}
	if r := fileGet(h, http.MethodGet, url); r.Code == 200 {
		t.Error("a removed folder is still served")
	}
}

func TestFileRouteMounted(t *testing.T) {
	b, root, _ := fileFixture(t)
	url, err := b.FileURL(root, "index.html")
	if err != nil {
		t.Fatal(err)
	}
	h := withLocalFiles(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("page")) }), b.fileHandler())
	if r := fileGet(h, http.MethodGet, url); r.Code != 200 || r.Body.String() != "<h1>hi</h1>" {
		t.Errorf("route = %d %q", r.Code, r.Body.String())
	}
	if r := fileGet(h, http.MethodGet, "/"); r.Body.String() != "page" {
		t.Errorf("everything else = %q", r.Body.String())
	}
}
