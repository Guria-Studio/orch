package main

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The window's page is wails://localhost (wails://localhost:<vite port> under
// `wails3 dev`). A page in the browser tab's frame (http://localhost:3000, a
// project's own dev server) is another origin, but its scripts can still send
// requests to wails://localhost: /wails/runtime runs any bound method (write to
// a terminal, start an agent) and /api, /p and /r are the dashboard's operator
// writes. The guard lets only the window's own page through.
func TestGuardRefusesOtherOrigins(t *testing.T) {
	reached := false
	h := guardApp(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		reached = true
		w.WriteHeader(http.StatusOK)
	}), false)
	type req struct {
		name, method, path string
		header             map[string]string
		pass               bool
	}
	call := `{"object":0,"method":0,"args":{"call-id":"x","methodID":1,"args":[]}}`
	jsonCT := map[string]string{"Content-Type": "application/json"}
	with := func(kv ...string) map[string]string {
		m := map[string]string{}
		for i := 0; i+1 < len(kv); i += 2 {
			m[kv[i]] = kv[i+1]
		}
		return m
	}
	cases := []req{
		// The window's own runtime calls: POST, JSON, its own origin (or none:
		// the guard does not depend on WebKit sending it).
		{"app runtime call", "POST", "/wails/runtime", with("Origin", "wails://localhost", "Content-Type", "application/json"), true},
		{"app runtime call in dev", "POST", "/wails/runtime", with("Origin", "wails://localhost:9245", "Content-Type", "application/json"), true},
		{"runtime call without Origin", "POST", "/wails/runtime", jsonCT, true},
		{"chunked runtime call", "POST", "/wails/runtime", with("Origin", "wails://localhost", "Content-Type", "application/json; charset=utf-8", "X-Wails-Chunk-Id", "a"), true},
		{"same-origin fetch metadata", "POST", "/wails/runtime", with("Sec-Fetch-Site", "same-origin", "Content-Type", "application/json"), true},

		// What a framed page can send.
		{"bodiless GET (img, script, link)", "GET", "/wails/runtime?object=0&method=0&args=%7B%7D", nil, false},
		{"HEAD", "HEAD", "/wails/runtime", nil, false},
		{"preflight", "OPTIONS", "/wails/runtime", with("Origin", "http://localhost:3000"), false},
		{"cross-origin fetch", "POST", "/wails/runtime", with("Origin", "http://localhost:3000", "Content-Type", "application/json"), false},
		{"https page", "POST", "/wails/runtime", with("Origin", "https://example.com", "Content-Type", "application/json"), false},
		{"sandboxed or opaque page", "POST", "/wails/runtime", with("Origin", "null", "Content-Type", "application/json"), false},
		{"another wails host", "POST", "/wails/runtime", with("Origin", "wails://evil", "Content-Type", "application/json"), false},
		{"lookalike host", "POST", "/wails/runtime", with("Origin", "wails://localhost.evil.com", "Content-Type", "application/json"), false},
		{"http localhost without a port", "POST", "/wails/runtime", with("Origin", "http://localhost", "Content-Type", "application/json"), false},
		{"form POST without Origin", "POST", "/wails/runtime", with("Content-Type", "text/plain"), false},
		{"urlencoded POST without Origin", "POST", "/wails/runtime", with("Content-Type", "application/x-www-form-urlencoded"), false},
		{"no content type, no Origin", "POST", "/wails/runtime", nil, false},
		{"cross-site fetch metadata", "POST", "/wails/runtime", with("Sec-Fetch-Site", "cross-site", "Content-Type", "application/json"), false},
		{"same-site fetch metadata", "POST", "/wails/runtime", with("Origin", "wails://localhost", "Sec-Fetch-Site", "same-site", "Content-Type", "application/json"), false},
		{"stream from a page", "POST", "/wails/stream/send", with("Origin", "http://localhost:3000"), false},
		{"event payload from a page", "GET", "/wails/eventpayload/0123456789abcdef0123456789abcdef", with("Origin", "http://localhost:3000"), false},

		// The dashboard's API, served in this process.
		{"app reads the API", "GET", "/api/portfolio", nil, true},
		{"app reads a project", "GET", "/p/alpha/api/tasks", with("Origin", "wails://localhost"), true},
		{"app writes a note", "POST", "/p/alpha/api/task/T1/note", with("Origin", "wails://localhost", "Content-Type", "application/json"), true},
		{"app writes to a server", "POST", "/r/s1/p/alpha/api/task/T1/note", with("Origin", "wails://localhost", "Content-Type", "application/json"), true},
		{"page writes a note", "POST", "/p/alpha/api/task/T1/note", with("Origin", "http://localhost:3000", "Content-Type", "application/json"), false},
		{"page form-posts a note", "POST", "/p/alpha/api/task/T1/note", with("Content-Type", "text/plain"), false},
		{"page writes to a server", "POST", "/r/s1/p/alpha/api/task/T1/stop", with("Origin", "http://127.0.0.1:5173", "Content-Type", "application/json"), false},
		{"page writes the portfolio", "DELETE", "/api/anything", with("Origin", "null"), false},
		{"page reads the API with fetch", "GET", "/api/portfolio", with("Origin", "http://localhost:3000"), false},

		// A path that only cleans to a privileged one (ServeMux redirects it there).
		{"dotted runtime path", "GET", "/x/../wails/runtime", nil, false},
		{"dotted API write", "POST", "/assets/../p/alpha/api/task/T1/note", with("Origin", "http://localhost:3000", "Content-Type", "application/json"), false},
		{"API root without slash", "POST", "/api", with("Origin", "http://localhost:3000", "Content-Type", "application/json"), false},

		// An escaped separator decodes and cleans to an unprivileged path, but
		// ServeMux and the dashboard route on the escaped one: this reaches
		// POST /p/proj/api/task/{id}/stop.
		{"%2F traversal to a dashboard write", "POST", "/p/proj/api/task/T1%2F..%2F..%2F..%2F..%2F..%2F..%2Fx/stop", with("Origin", "http://localhost:3000", "Content-Type", "application/json"), false},
		{"%2F traversal from the window", "POST", "/p/proj/api/task/T1%2F..%2F..%2F..%2F..%2F..%2F..%2Fx/stop", with("Origin", "wails://localhost", "Content-Type", "application/json"), false},
		{"%2f lower case", "POST", "/p/proj/api/task/T1%2f..%2f..%2f..%2f..%2f..%2f..%2fx/stop", with("Origin", "http://localhost:3000", "Content-Type", "application/json"), false},
		{"%2F traversal of the event payload prefix", "GET", "/wails/eventpayload/abc%2F..%2F..%2F..%2Fx", with("Origin", "http://localhost:3000"), false},
		{"%5C under the API", "POST", "/p/proj/api/task/T1%5C..%5Cx/stop", with("Content-Type", "application/json", "Origin", "wails://localhost"), false},
		{"encoded dots under the API", "POST", "/p/proj/api/task/%2E%2E/x", with("Content-Type", "application/json", "Origin", "wails://localhost"), false},
		{"escaped API path from a page", "GET", "/%70/proj/api/tasks", with("Origin", "http://localhost:3000"), false},

		// Static files are the page's own and public: anything may load them.
		{"runtime.js", "GET", "/wails/runtime.js", with("Origin", "http://localhost:3000"), true},
		{"the page", "GET", "/", nil, true},
		{"an asset", "GET", "/assets/index.js", with("Origin", "wails://localhost"), true},
		{"a project file in the frame", "GET", "/_file/abc/index.html", nil, true},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			reached = false
			var body *strings.Reader
			if c.method == "POST" {
				body = strings.NewReader(call)
			} else {
				body = strings.NewReader("")
			}
			r := httptest.NewRequest(c.method, c.path, body)
			for k, v := range c.header {
				r.Header.Set(k, v)
			}
			rec := httptest.NewRecorder()
			h.ServeHTTP(rec, r)
			if reached != c.pass {
				t.Fatalf("%s %s %v: reached the app = %v, want %v (status %d)", c.method, c.path, c.header, reached, c.pass, rec.Code)
			}
			if !c.pass && rec.Code != http.StatusForbidden && rec.Code != http.StatusMethodNotAllowed && rec.Code != http.StatusBadRequest {
				t.Errorf("refused with %d, want 400, 403 or 405", rec.Code)
			}
		})
	}
}

func TestIsAppOrigin(t *testing.T) {
	for origin, want := range map[string]bool{
		"wails://localhost":             true,
		"wails://localhost:9245":        true,
		"WAILS://LOCALHOST":             true,
		"":                              false,
		"null":                          false,
		"wails://localhost/":            false,
		"wails://user@localhost":        false,
		"wails://localhost:":            false,
		"wails://localhost:abc":         false,
		"wails://127.0.0.1":             false,
		"wails://localhost.evil":        false,
		"http://localhost":              false,
		"http://wails.localhost":        false,
		"https://localhost:9245":        false,
		"wails:localhost":               false,
		"wails://localhost?x=1":         false,
		"wails://localhost#x":           false,
		"wails://localhost:9245/path":   false,
		"wails://localhost:99999999999": false,
	} {
		if got := isAppOrigin(origin); got != want {
			t.Errorf("isAppOrigin(%q) = %v, want %v", origin, got, want)
		}
	}
}

// The window's page carries a Content-Security-Policy: scripts only from the
// app (no inline script, no eval; WebAssembly for shiki's highlighter),
// nothing of the app framed by anything, no plugins, no <base>, no form
// posts. A project file in the frame keeps its own, stricter policy (browser.go).
func TestAppPageCSP(t *testing.T) {
	page := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case strings.HasPrefix(r.URL.Path, filePrefix):
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			w.Header().Set("Content-Security-Policy", fileCSP)
		case strings.HasSuffix(r.URL.Path, ".js"):
			w.Header().Set("Content-Type", "text/javascript")
		default:
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
		}
		_, _ = w.Write([]byte("x"))
	})
	get := func(dev bool, path string) http.Header {
		rec := httptest.NewRecorder()
		guardApp(page, dev).ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		return rec.Header()
	}

	csp := get(false, "/").Get("Content-Security-Policy")
	if csp == "" {
		t.Fatal("the window's page has no Content-Security-Policy")
	}
	if csp != appCSP(false) {
		t.Errorf("the page's policy %q is not appCSP(false)", csp)
	}
	dirs := directives(csp)
	want := map[string][]string{
		"default-src":     {"'self'"},
		"script-src":      {"'self'", "'wasm-unsafe-eval'"},
		"object-src":      {"'none'"},
		"base-uri":        {"'none'"},
		"form-action":     {"'none'"},
		"frame-ancestors": {"'none'"},
		"connect-src":     {"'self'", "data:"},
		"worker-src":      {"'self'"},
		"frame-src":       {"'self'", "blob:", "http:", "https:"},
		"img-src":         {"'self'", "data:", "blob:"},
	}
	for d, sources := range want {
		got, ok := dirs[d]
		if !ok {
			t.Errorf("policy has no %s: %q", d, csp)
			continue
		}
		for _, s := range sources {
			if !contains(got, s) {
				t.Errorf("%s = %v, want it to allow %s", d, got, s)
			}
		}
	}
	for _, bad := range []string{"'unsafe-inline'", "'unsafe-eval'", "*"} {
		if contains(dirs["script-src"], bad) {
			t.Errorf("script-src allows %s: %v", bad, dirs["script-src"])
		}
	}
	for _, d := range []string{"connect-src", "img-src", "default-src", "script-src"} {
		for _, s := range dirs[d] {
			if s == "http:" || s == "https:" || s == "*" || strings.HasPrefix(s, "ws") {
				t.Errorf("%s allows %s in a release build", d, s)
			}
		}
	}

	// Under `wails3 dev` the page is Vite's: React Refresh's inline preamble
	// and the HMR socket must work.
	dev := directives(get(true, "/").Get("Content-Security-Policy"))
	if !contains(dev["script-src"], "'unsafe-inline'") {
		t.Errorf("dev script-src = %v, want 'unsafe-inline' for React Refresh's preamble", dev["script-src"])
	}
	if !contains(dev["connect-src"], "ws://localhost:*") || !contains(dev["connect-src"], "ws://127.0.0.1:*") {
		t.Errorf("dev connect-src = %v, want Vite's HMR socket", dev["connect-src"])
	}
	if !contains(dev["frame-ancestors"], "'none'") {
		t.Errorf("dev frame-ancestors = %v, want 'none' as in a release", dev["frame-ancestors"])
	}

	// Not a document: no page policy needed. A project file keeps its own.
	if got := get(false, "/assets/index.js").Get("Content-Security-Policy"); got != "" {
		t.Errorf("a script got the page's policy %q", got)
	}
	if got := get(false, "/_file/abc/index.html").Values("Content-Security-Policy"); len(got) != 1 || got[0] != fileCSP {
		t.Errorf("a project file's policy = %q, want only its own %q", got, fileCSP)
	}
}

// Whatever the dashboard's API answers inside the window, a document it
// returns (a test's HTML artifact, say) never runs script at the app's
// origin: it is sandboxed and cannot be framed.
func TestAPIAnswersAreSandboxed(t *testing.T) {
	api := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html")
		_, _ = w.Write([]byte("<script>alert(1)</script>"))
	})
	for _, path := range []string{"/p/alpha/api/tests/r/T1/1/files/report.html", "/api/portfolio", "/r/s1/p/alpha/api/tests/r/T1/1/files/x.svg"} {
		rec := httptest.NewRecorder()
		guardApp(api, false).ServeHTTP(rec, httptest.NewRequest("GET", path, nil))
		csp := directives(strings.Join(rec.Header().Values("Content-Security-Policy"), "; "))
		if _, ok := csp["sandbox"]; !ok {
			t.Errorf("%s: policy %v has no sandbox", path, csp)
		}
		if !contains(csp["frame-ancestors"], "'none'") {
			t.Errorf("%s: policy %v does not forbid framing", path, csp)
		}
		if rec.Header().Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s: no nosniff", path)
		}
	}
}

func directives(csp string) map[string][]string {
	out := map[string][]string{}
	for _, d := range strings.Split(csp, ";") {
		f := strings.Fields(d)
		if len(f) == 0 {
			continue
		}
		out[strings.ToLower(f[0])] = append(out[strings.ToLower(f[0])], f[1:]...)
	}
	return out
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// main hands Wails appAssets, so the guard is the asset server's middleware:
// Wails runs it before its own /wails/runtime handler.
func TestAppAssetsAreGuarded(t *testing.T) {
	reached := false
	opts := appAssets(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true }))
	if opts.Middleware == nil {
		t.Fatal("the asset options have no middleware: /wails/runtime is unguarded")
	}
	runtime := http.HandlerFunc(func(http.ResponseWriter, *http.Request) { reached = true })
	rec := httptest.NewRecorder()
	opts.Middleware(runtime).ServeHTTP(rec, httptest.NewRequest("GET", "/wails/runtime?object=0&method=0", nil))
	if reached {
		t.Errorf("a bodiless GET reached the runtime (status %d)", rec.Code)
	}
}

// The window's CSP is the build's, not the environment's: a release run with
// FRONTEND_DEVSERVER_URL set (by a launcher, a shell profile, another app)
// keeps the strict policy, and a dev build keeps the dev one without it.
// Run with -tags production too to check the release side.
func TestAppCSPFollowsTheBuild(t *testing.T) {
	page := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("<html></html>")) })
	for _, env := range []string{"", "http://localhost:9245"} {
		t.Setenv("FRONTEND_DEVSERVER_URL", env)
		opts := appAssets(page)
		rec := httptest.NewRecorder()
		opts.Middleware(page).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/", nil))
		if got, want := rec.Header().Get("Content-Security-Policy"), appCSP(devBuild); got != want {
			t.Errorf("FRONTEND_DEVSERVER_URL=%q, devBuild=%v: CSP\n got %s\nwant %s", env, devBuild, got, want)
		}
	}
}

// The same traversal through the real routing: the guard in front of a
// ServeMux that strips /p/proj into a dashboard mux, as main wires it.
func TestGuardEscapedTraversalThroughTheMuxes(t *testing.T) {
	reached := ""
	dash := http.NewServeMux()
	dash.HandleFunc("POST /api/task/{id}/stop", func(w http.ResponseWriter, r *http.Request) { reached = r.PathValue("id") })
	portfolio := http.NewServeMux()
	portfolio.Handle("/p/proj/", http.StripPrefix("/p/proj", dash))
	h := guardApp(assets(http.NotFoundHandler(), portfolio, nil), false)
	for _, target := range []string{
		"/p/proj/api/task/T1%2F..%2F..%2F..%2F..%2F..%2F..%2Fx/stop",
		"/p/proj/api/task/T1%2f..%2f..%2f..%2f..%2f..%2f..%2fx/stop",
	} {
		reached = ""
		r := httptest.NewRequest(http.MethodPost, target, strings.NewReader("{}"))
		r.Header.Set("Origin", "http://localhost:3000")
		r.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, r)
		if reached != "" {
			t.Errorf("%s reached the dashboard's stop of %q (status %d)", target, reached, rec.Code)
		}
	}
}
