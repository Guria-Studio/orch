package main

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"path"
	"path/filepath"
	"slices"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
)

// Browser is the service behind the window's browser tab (a preview of the
// project's running app and local pages): which local servers belong to a
// project, the recent and hidden entries of its start page, the system
// browser, and the route that serves a project's page into the frame. It is
// not a general web browser: only http, https and about:blank are ever
// loaded.
type Browser struct {
	projects *Projects
	// run runs a command and returns its stdout; tests replace it so no real
	// lsof ever runs.
	run func(ctx context.Context, name string, args ...string) ([]byte, error)
	// open hands an http(s) URL to the system browser; main sets it.
	open func(url string) error
	// terminate asks a process to end; tests replace it so nothing is signalled.
	terminate func(pid int) error
}

func newBrowser(p *Projects) *Browser {
	return &Browser{
		projects: p,
		run:      runCapture,
		open:     func(string) error { return errors.New("the system browser is not available") },
		terminate: func(pid int) error {
			p, err := os.FindProcess(pid)
			if err != nil {
				return err
			}
			return p.Signal(syscall.SIGTERM)
		},
	}
}

func (b *Browser) files() *Files { return &Files{projects: b.projects} }

// runCapture is the real command runner. lsof exits 1 with no output when
// nothing matches, which is an empty answer, not a failure.
func runCapture(ctx context.Context, name string, args ...string) ([]byte, error) {
	out, err := exec.CommandContext(ctx, name, args...).Output() // #nosec G204 -- fixed binary, every argument one argv element, no shell
	var ee *exec.ExitError
	if errors.As(err, &ee) && ee.ExitCode() == 1 && len(out) == 0 && len(ee.Stderr) == 0 {
		return nil, nil
	}
	return out, err
}

const (
	maxBrowserRecent = 12
	maxBrowserHidden = 100
	maxBrowserURL    = 2048
)

// cleanBrowserURL is raw as a URL the browser tab may load: http or https
// with a host and no credentials, or (allowBlank) exactly about:blank. file:,
// javascript:, data:, wails: and everything else are refused.
func cleanBrowserURL(raw string, allowBlank bool) (string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return "", errors.New("the address is empty")
	}
	if len(raw) > maxBrowserURL {
		return "", errors.New("the address is too long")
	}
	for _, r := range raw {
		if r < 0x20 || r == 0x7f {
			return "", errors.New("the address has control characters")
		}
	}
	if strings.EqualFold(raw, "about:blank") {
		if allowBlank {
			return "about:blank", nil
		}
		return "", errors.New("about:blank is not an address here")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", fmt.Errorf("not a valid address: %w", err)
	}
	if u.Scheme != "http" && u.Scheme != "https" {
		return "", fmt.Errorf("only http and https addresses open here, not %q", u.Scheme)
	}
	if u.Opaque != "" || u.Hostname() == "" {
		return "", errors.New("the address has no host")
	}
	if u.User != nil {
		return "", errors.New("addresses with a user name or password are not opened")
	}
	return u.String(), nil
}

// Listener is a TCP port some process listens on, on this machine only.
type Listener struct {
	Port    int    `json:"port"`
	URL     string `json:"url"`
	Process string `json:"process"`
	// Matched: the process's working directory is inside the project.
	Matched bool `json:"matched"`
}

type rawListener struct {
	PID     int
	Command string
	Port    int
	Host    string // "*", "[::]", "0.0.0.0", "127.x.x.x" or "[::1]"
}

func localHost(h string) bool {
	return h == "*" || h == "[::]" || h == "0.0.0.0" || h == "[::1]" || strings.HasPrefix(h, "127.")
}

// parseLsofListeners reads `lsof -F pcn`: a p line starts a process, c is its
// command, n a socket name (host:port). Only loopback and wildcard listeners
// are kept.
func parseLsofListeners(out string) []rawListener {
	var res []rawListener
	pid, cmd := 0, ""
	for _, line := range strings.Split(out, "\n") {
		if line == "" {
			continue
		}
		val := line[1:]
		switch line[0] {
		case 'p':
			pid, cmd = 0, ""
			if n, err := strconv.Atoi(val); err == nil {
				pid = n
			}
		case 'c':
			cmd = val
		case 'n':
			i := strings.LastIndex(val, ":")
			if pid == 0 || i < 0 {
				continue
			}
			port, err := strconv.Atoi(val[i+1:])
			host := val[:i]
			if err != nil || port < 1 || port > 65535 || !localHost(host) {
				continue
			}
			res = append(res, rawListener{PID: pid, Command: cmd, Port: port, Host: host})
		}
	}
	return res
}

// dedupeListeners keeps the first of each (process, port): a server listening
// on IPv4 and IPv6 shows twice.
func dedupeListeners(in []rawListener) []rawListener {
	type key struct{ pid, port int }
	seen := map[key]bool{}
	var out []rawListener
	for _, l := range in {
		k := key{l.PID, l.Port}
		if !seen[k] {
			seen[k] = true
			out = append(out, l)
		}
	}
	return out
}

// parseLsofCwds reads `lsof -d cwd -F pn`: process id to working directory.
func parseLsofCwds(out string) map[int]string {
	res := map[int]string{}
	pid := 0
	for _, line := range strings.Split(out, "\n") {
		if line == "" {
			continue
		}
		switch line[0] {
		case 'p':
			pid, _ = strconv.Atoi(line[1:])
		case 'n':
			if _, ok := res[pid]; !ok && pid != 0 && strings.HasPrefix(line[1:], "/") {
				res[pid] = line[1:]
			}
		}
	}
	return res
}

func cwdInside(root, dir string) bool {
	rel, err := filepath.Rel(root, dir)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func resolvedPath(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return p
}

// Listening is bound: the loopback ports this user's processes listen on, the
// ones whose working directory is inside root marked Matched. root must be a
// folder the person added.
func (b *Browser) Listening(root string) ([]Listener, error) {
	ls, _, err := b.listening(root)
	return ls, err
}

// StopServer is bound: asks the process of root's server on port to end
// (SIGTERM), found by the same detection Listening lists. A port that is not
// one of this project's servers is refused, so nothing outside the folder is
// ever signalled.
func (b *Browser) StopServer(root string, port int) error {
	ls, pids, err := b.listening(root)
	if err != nil {
		return err
	}
	for i, l := range ls {
		if l.Port == port && l.Matched {
			if err := b.terminate(pids[i]); err != nil {
				return fmt.Errorf("stopping the server on port %d (process %d): %w", port, pids[i], err)
			}
			return nil
		}
	}
	return fmt.Errorf("port %d is not a server of this project", port)
}

// listening is Listening with each listener's process id beside it.
func (b *Browser) listening(root string) ([]Listener, []int, error) {
	r, err := b.files().openAdded(root)
	if err != nil {
		return nil, nil, err
	}
	_ = r.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := b.run(ctx, "lsof", "-nP", "+c0", "-a", "-u", strconv.Itoa(os.Getuid()), "-iTCP", "-sTCP:LISTEN", "-F", "pcn")
	if err != nil {
		return nil, nil, fmt.Errorf("listing the local servers (lsof): %w", err)
	}
	raws := dedupeListeners(parseLsofListeners(string(out)))
	sort.SliceStable(raws, func(i, j int) bool { return raws[i].Port < raws[j].Port })
	if len(raws) > 100 {
		raws = raws[:100]
	}
	cwds := map[int]string{}
	if len(raws) > 0 {
		var pids []string
		for _, l := range raws {
			if s := strconv.Itoa(l.PID); !slices.Contains(pids, s) {
				pids = append(pids, s)
			}
		}
		// A process that ended in between makes lsof exit 1 with the rest
		// still listed; a failed lookup only leaves listeners unmatched.
		if o, _ := b.run(ctx, "lsof", "-nP", "-a", "-p", strings.Join(pids, ","), "-d", "cwd", "-F", "pn"); len(o) > 0 {
			cwds = parseLsofCwds(string(o))
		}
	}
	base := resolvedPath(root)
	res := make([]Listener, 0, len(raws))
	pids := make([]int, 0, len(raws))
	for _, l := range raws {
		pids = append(pids, l.PID)
		host := "127.0.0.1"
		if l.Host == "[::1]" {
			host = "[::1]"
		}
		cwd, known := cwds[l.PID]
		res = append(res, Listener{
			Port:    l.Port,
			URL:     "http://" + host + ":" + strconv.Itoa(l.Port),
			Process: l.Command,
			Matched: known && cwdInside(base, resolvedPath(cwd)),
		})
	}
	return res, pids, nil
}

// BrowserState is the start page's lists.
type BrowserState struct {
	Recent []string `json:"recent"`
	Hidden []string `json:"hidden"`
}

// State is bound: the recent and hidden entries, with any that is not an
// http(s) URL (a hand-edited file) left out.
func (b *Browser) State() BrowserState {
	b.projects.mu.RLock()
	pr := b.projects.settings.Prefs
	b.projects.mu.RUnlock()
	keep := func(in []string) []string {
		out := []string{}
		for _, u := range in {
			if c, err := cleanBrowserURL(u, false); err == nil {
				out = append(out, c)
			}
		}
		return out
	}
	return BrowserState{Recent: keep(pr.BrowserRecent), Hidden: keep(pr.BrowserHidden)}
}

// update changes the browser lists under the same lock Add, Remove and
// SetPrefs use, and saves.
func (b *Browser) update(f func(p *Prefs)) error {
	p := b.projects
	p.change.Lock()
	defer p.change.Unlock()
	p.mu.Lock()
	f(&p.settings.Prefs)
	s := p.settings
	p.mu.Unlock()
	return saveSettings(p.path, s)
}

// pushFront puts u first in list, once, keeping at most max.
func pushFront(list []string, u string, max int) []string {
	out := append([]string{u}, slices.DeleteFunc(slices.Clone(list), func(x string) bool { return x == u })...)
	return out[:min(len(out), max)]
}

// Remember is bound: an address the person visited, first among the recents.
func (b *Browser) Remember(u string) error {
	c, err := cleanBrowserURL(u, false)
	if err != nil {
		return err
	}
	return b.update(func(p *Prefs) { p.BrowserRecent = pushFront(p.BrowserRecent, c, maxBrowserRecent) })
}

// Forget is bound: takes u off the recents.
func (b *Browser) Forget(u string) error {
	c, err := cleanBrowserURL(u, false)
	if err != nil {
		return err
	}
	return b.update(func(p *Prefs) {
		p.BrowserRecent = slices.DeleteFunc(slices.Clone(p.BrowserRecent), func(x string) bool { return x == c })
	})
}

// Hide is bound: keeps a local server off the start page's workspace list.
func (b *Browser) Hide(u string) error {
	c, err := cleanBrowserURL(u, false)
	if err != nil {
		return err
	}
	return b.update(func(p *Prefs) { p.BrowserHidden = pushFront(p.BrowserHidden, c, maxBrowserHidden) })
}

// ClearHidden is bound: shows every hidden server again.
func (b *Browser) ClearHidden() error {
	return b.update(func(p *Prefs) { p.BrowserHidden = nil })
}

// OpenExternal is bound: u in the system browser, http and https only.
func (b *Browser) OpenExternal(u string) error {
	c, err := cleanBrowserURL(u, false)
	if err != nil {
		return err
	}
	return b.open(c)
}

// ---- local pages ----

// filePrefix is where a project's files are served, as /_file/<token>/<path>.
const filePrefix = "/_file/"

// fileTypes are what the route serves (a page and what it loads), by
// extension. Everything else, and every script-less type's sniffing, is off.
var fileTypes = map[string]string{
	".html": "text/html; charset=utf-8", ".htm": "text/html; charset=utf-8",
	".svg": "image/svg+xml", ".css": "text/css; charset=utf-8",
	".js": "text/javascript; charset=utf-8", ".mjs": "text/javascript; charset=utf-8",
	".json": "application/json", ".txt": "text/plain; charset=utf-8",
	".png": "image/png", ".jpg": "image/jpeg", ".jpeg": "image/jpeg", ".gif": "image/gif",
	".webp": "image/webp", ".ico": "image/x-icon", ".bmp": "image/bmp",
	".woff": "font/woff", ".woff2": "font/woff2",
}

// fileToken stands for a folder in a URL, so no absolute path is in one. It is
// not a secret: a token opens a folder only while the folder is one the person
// added.
func fileToken(root string) string {
	sum := sha256.Sum256([]byte("orch-file:" + root))
	return hex.EncodeToString(sum[:8])
}

// routeRel checks a path inside a folder: slash-separated, no empty, "." or
// ".." element, no backslash, no NUL.
func routeRel(rel string) ([]string, error) {
	if rel == "" || strings.ContainsAny(rel, "\\\x00") {
		return nil, fmt.Errorf("%q is not a file path", rel)
	}
	parts := strings.Split(rel, "/")
	for _, p := range parts {
		if p == "" || p == "." || p == ".." {
			return nil, fmt.Errorf("%q is not a file path", rel)
		}
	}
	return parts, nil
}

// servable opens rel in r when every element is a real folder or file (no
// symlink, inside or out) and the last is a regular file of a served type.
func servable(r *os.Root, parts []string) (*os.File, os.FileInfo, string, error) {
	ct, ok := fileTypes[strings.ToLower(path.Ext(parts[len(parts)-1]))]
	if !ok {
		return nil, nil, "", errors.New("this type of file is not shown in the browser")
	}
	for i := range parts {
		fi, err := r.Lstat(path.Join(parts[:i+1]...))
		if err != nil {
			return nil, nil, "", err
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			return nil, nil, "", errors.New("symbolic links are not followed")
		}
		if i == len(parts)-1 && !fi.Mode().IsRegular() {
			return nil, nil, "", errors.New("not a file")
		}
	}
	f, err := r.Open(path.Join(parts...))
	if err != nil {
		return nil, nil, "", err
	}
	fi, err := f.Stat()
	if err != nil || !fi.Mode().IsRegular() {
		_ = f.Close()
		return nil, nil, "", errors.New("not a file")
	}
	return f, fi, ct, nil
}

// FileURL is bound: the path (/_file/<token>/<file>) the frame loads to show
// rel of root, a folder the person added. The window prefixes its own origin.
// Refused when the route would not serve it.
func (b *Browser) FileURL(root, rel string) (string, error) {
	parts, err := routeRel(rel)
	if err != nil {
		return "", err
	}
	r, err := b.files().openAdded(root)
	if err != nil {
		return "", err
	}
	defer func() { _ = r.Close() }()
	f, _, _, err := servable(r, parts)
	if err != nil {
		return "", err
	}
	_ = f.Close()
	esc := make([]string, len(parts))
	for i, p := range parts {
		esc[i] = url.PathEscape(p)
	}
	return filePrefix + fileToken(root) + "/" + strings.Join(esc, "/"), nil
}

// fileCSP is what keeps a served page from touching the app. `sandbox`
// without allow-same-origin gives the document an opaque origin whatever the
// iframe's own sandbox says (the browser applies both), so its scripts cannot
// reach the window's bindings, its storage, or another file of the project
// through the DOM; forms and fetches are off so it cannot post to the app's
// own /api either. Scripts still run, which a page preview needs.
const fileCSP = "sandbox allow-scripts; form-action 'none'; connect-src 'none'"

// fileHandler serves /_file/<token>/<path>: GET only, one folder the person
// added, no symlinks, a few web types, always sandboxed.
func (b *Browser) fileHandler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, req *http.Request) {
		if req.Method != http.MethodGet {
			w.Header().Set("Allow", http.MethodGet)
			http.Error(w, "GET only", http.StatusMethodNotAllowed)
			return
		}
		rest, ok := strings.CutPrefix(req.URL.Path, filePrefix)
		tok, rel, found := strings.Cut(rest, "/")
		if !ok || !found || tok == "" {
			http.NotFound(w, req)
			return
		}
		parts, err := routeRel(rel)
		if err != nil {
			http.NotFound(w, req)
			return
		}
		var root string
		for _, f := range b.projects.folders() {
			if fileToken(f) == tok {
				root = f
				break
			}
		}
		if root == "" {
			http.NotFound(w, req)
			return
		}
		r, err := b.files().openAdded(root)
		if err != nil {
			http.NotFound(w, req)
			return
		}
		defer func() { _ = r.Close() }()
		f, info, ct, err := servable(r, parts)
		if err != nil {
			http.NotFound(w, req)
			return
		}
		defer func() { _ = f.Close() }()
		h := w.Header()
		h.Set("Content-Type", ct)
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Content-Security-Policy", fileCSP)
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Cache-Control", "no-cache")
		http.ServeContent(w, req, info.Name(), info.ModTime(), f)
	})
}

// withLocalFiles serves the file route and leaves everything else to next.
func withLocalFiles(next, files http.Handler) http.Handler {
	mux := http.NewServeMux()
	mux.Handle(filePrefix, files)
	mux.Handle("/", next)
	return mux
}
