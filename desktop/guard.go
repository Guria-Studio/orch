package main

import (
	"mime"
	"net/http"
	"os"
	"path"
	"strconv"
	"strings"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// The guard in front of everything the window's asset server serves
// (application.Options.Assets.Middleware, so it sees /wails/runtime too).
//
// The window's page is wails://localhost on macOS (wails://localhost:<vite
// port> under `wails3 dev`: Wails keeps the scheme and takes the dev server's
// port). Outside its server mode Wails v3.1.0 checks nothing about who calls
// /wails/runtime (transport_http_notserver.go), and its HTTP transport even
// takes a bodiless GET with the call in the query (the WebKitGTK fallback).
// The browser tab's frame runs a project's own pages with their scripts: one
// of them could load wails://localhost/wails/runtime?object=0&… with an
// <img>, post a form to it, or post to /p/<id>/api/… (the dashboard's operator
// writes). So, for the privileged paths:
//
//   - a request that says it comes from another site (Origin other than
//     wails://localhost[:port], "null" included, or Sec-Fetch-Site cross-site
//     or same-site) is refused;
//   - /wails/runtime takes POST only: what WebKit sends without an Origin
//     (img, script, link, an iframe's src) are GETs;
//   - a write (any method but GET and HEAD) with no Origin must be
//     application/json, which no form and no no-cors fetch can send: WebKit
//     puts an Origin on every POST it makes (FrameLoader::addHTTPOriginIfNeeded),
//     so this only matters if that ever changed, and the window's own calls are
//     JSON (the runtime's and taskApi.ts's).
//
// The page itself gets appCSP, and every answer of the dashboard's API a
// sandboxing policy, so no document served at the app's origin other than the
// page runs script there or is framed.

// The runtime's own scripts: public, and loaded by the page with no Origin.
var guardStatic = map[string]bool{"/wails/runtime.js": true, "/wails/transport.js": true, "/wails/custom.js": true}

const runtimePath = "/wails/runtime"

// apiCSP is added to every answer of /api, /p and /r: JSON, a test's
// screenshot or video, and nothing that should ever run as a page.
const apiCSP = "sandbox; default-src 'none'; img-src 'self' data:; media-src 'self'; style-src 'unsafe-inline'; frame-ancestors 'none'"

// devMode reports whether the app runs under `wails3 dev`, which sets
// FRONTEND_DEVSERVER_URL (Wails' own GetDevServerURL reads the same).
func devMode() bool { return os.Getenv("FRONTEND_DEVSERVER_URL") != "" }

// appCSP is the window's page's Content-Security-Policy. What the page loads,
// all from the app (wails://localhost, 'self'; the wails: scheme-source is the
// same server, named so a port Vite adds in dev is covered too): its scripts
// and Monaco's and the highlighter's workers; styles inline too (Monaco, xterm
// and shiki inject them); images, fonts and media from the app, data: (Vite
// inlines small assets, Files.Image answers data: URLs, a chat's pasted
// images) and blob: (a PDF, a test's video); fetches to the app and of data:
// URLs (the PDF view fetches one). WebAssembly for shiki's Oniguruma engine,
// never eval. The browser tab frames http(s), the app's /_file/ route and a
// PDF's blob:. Nothing frames the page (frame-ancestors), so a page in that
// frame cannot load the app inside itself.
//
// Under `wails3 dev` (dev true) the page is Vite's: React Refresh's inline
// preamble needs 'unsafe-inline' scripts and HMR a socket to Vite.
func appCSP(dev bool) string {
	self := "'self' wails:"
	script := self + " 'wasm-unsafe-eval'"
	connect := self + " data:"
	if dev {
		script += " 'unsafe-inline'"
		connect += " ws://localhost:* ws://127.0.0.1:* http://localhost:* http://127.0.0.1:*"
	}
	return strings.Join([]string{
		"default-src " + self,
		"script-src " + script,
		"style-src " + self + " 'unsafe-inline'",
		"img-src " + self + " data: blob:",
		"font-src " + self + " data:",
		"media-src " + self + " data: blob:",
		"connect-src " + connect,
		"worker-src " + self + " blob:",
		"frame-src " + self + " blob: http: https:",
		"object-src 'none'",
		"base-uri 'none'",
		"form-action 'none'",
		"frame-ancestors 'none'",
	}, "; ")
}

// isAppOrigin reports whether an Origin header is the window's own page:
// exactly wails://localhost, or wails://localhost:<port> under `wails3 dev`.
func isAppOrigin(origin string) bool {
	rest, ok := strings.CutPrefix(strings.ToLower(origin), "wails://localhost")
	if !ok {
		return false
	}
	if rest == "" {
		return true
	}
	port, ok := strings.CutPrefix(rest, ":")
	if !ok || port == "" || len(port) > 5 {
		return false
	}
	n, err := strconv.Atoi(port)
	return err == nil && n > 0 && n <= 65535 && strconv.Itoa(n) == port
}

// privileged is a path only the window's page may call: the runtime (bound
// methods), Wails' other endpoints, and the dashboard's API (/api, /p, and a
// server's through the bridge, /r). It takes a cleaned path (cleanPath).
func privileged(path string) bool {
	if guardStatic[path] {
		return false
	}
	switch path {
	case "/wails", "/api", "/p", "/r":
		return true
	}
	return strings.HasPrefix(path, "/wails/") || isAPI(path)
}

// cleanPath is the path a request names once "." and ".." are resolved, as
// ServeMux redirects to it, so /x/../api/… is judged as /api/….
func cleanPath(p string) string {
	c := path.Clean("/" + p)
	if strings.HasSuffix(p, "/") && c != "/" {
		c += "/"
	}
	return c
}

func isAPI(path string) bool {
	return strings.HasPrefix(path, "/api/") || strings.HasPrefix(path, "/p/") || strings.HasPrefix(path, "/r/")
}

// requestPaths are the spellings of r's path a handler may route on: the
// decoded one Wails' transport compares, the escaped one ServeMux and the
// dashboard's mux match (a %2F stays inside one segment there), and both
// cleaned. A request is privileged, or an API one, when any of them is.
func requestPaths(r *http.Request) []string {
	dec, esc := r.URL.Path, r.URL.EscapedPath()
	return []string{dec, esc, cleanPath(dec), cleanPath(esc)}
}

// encodedSeparator reports whether an escaped path hides a separator or a
// dot (%2F, %5C, %2E): the decoded path then names somewhere else than the
// one routed on. The window never sends one (encodeURIComponent leaves dots
// alone and every id it puts in a path is one segment).
func encodedSeparator(esc string) bool {
	l := strings.ToLower(esc)
	return strings.Contains(l, "%2f") || strings.Contains(l, "%5c") || strings.Contains(l, "%2e")
}

func anyOf(paths []string, f func(string) bool) bool {
	for _, p := range paths {
		if f(p) {
			return true
		}
	}
	return false
}

// guardRefusal is why r may not reach a privileged path, with its status; 0
// when it may.
func guardRefusal(r *http.Request, paths []string) (int, string) {
	if encodedSeparator(r.URL.EscapedPath()) {
		return http.StatusBadRequest, "an escaped separator in the path is refused"
	}
	switch r.Header.Get("Sec-Fetch-Site") {
	case "cross-site", "same-site":
		return http.StatusForbidden, "cross-origin request refused"
	}
	origin := r.Header.Get("Origin")
	if origin != "" && !isAppOrigin(origin) {
		return http.StatusForbidden, "cross-origin request refused"
	}
	if anyOf(paths, func(p string) bool { return p == runtimePath }) && r.Method != http.MethodPost {
		return http.StatusMethodNotAllowed, "POST only"
	}
	if origin == "" && r.Method != http.MethodGet && r.Method != http.MethodHead {
		ct, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
		if ct != "application/json" {
			return http.StatusForbidden, "cross-origin request refused"
		}
	}
	return 0, ""
}

// guardApp wraps the window's asset handler: it refuses what guardRefusal
// refuses, puts appCSP on the page (any HTML answer without a policy of its
// own: a project file in the frame keeps its sandbox) and apiCSP on every API
// answer.
func guardApp(next http.Handler, dev bool) http.Handler {
	page := appCSP(dev)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		paths := requestPaths(r)
		if anyOf(paths, privileged) {
			if code, why := guardRefusal(r, paths); code != 0 {
				if code == http.StatusMethodNotAllowed {
					w.Header().Set("Allow", http.MethodPost)
				}
				http.Error(w, why, code)
				return
			}
		}
		api := anyOf(paths, isAPI)
		next.ServeHTTP(&policyWriter{ResponseWriter: w, before: func(h http.Header, sniff []byte) {
			if api {
				h.Add("Content-Security-Policy", apiCSP)
				h.Set("X-Content-Type-Options", "nosniff")
				return
			}
			if h.Get("Content-Security-Policy") != "" {
				return
			}
			ct := h.Get("Content-Type")
			if ct == "" && sniff != nil {
				ct = http.DetectContentType(sniff)
				h.Set("Content-Type", ct)
			}
			if mt, _, _ := mime.ParseMediaType(ct); mt == "text/html" {
				h.Set("Content-Security-Policy", page)
			}
		}}, r)
	})
}

// policyWriter calls before once, just before the header is written.
type policyWriter struct {
	http.ResponseWriter
	before func(h http.Header, sniff []byte)
	done   bool
}

func (p *policyWriter) hook(sniff []byte) {
	if !p.done {
		p.done = true
		p.before(p.Header(), sniff)
	}
}

func (p *policyWriter) WriteHeader(code int) {
	p.hook(nil)
	p.ResponseWriter.WriteHeader(code)
}

func (p *policyWriter) Write(b []byte) (int, error) {
	p.hook(b)
	return p.ResponseWriter.Write(b)
}

// Flush keeps the dashboard's event streams streaming.
func (p *policyWriter) Flush() {
	p.hook(nil)
	if f, ok := p.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

// Unwrap lets http.ResponseController reach the writer underneath.
func (p *policyWriter) Unwrap() http.ResponseWriter { return p.ResponseWriter }

// appAssets is the window's asset options: h, with the guard as the asset
// server's middleware, which Wails runs before its own /wails/ handlers.
func appAssets(h http.Handler) application.AssetOptions {
	dev := devMode()
	return application.AssetOptions{
		Handler:    h,
		Middleware: func(next http.Handler) http.Handler { return guardApp(next, dev) },
	}
}
