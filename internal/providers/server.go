package providers

// A route's model server (F29): where it is, whether it answers, and how to
// name it without showing what its address may hold.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/Guria-Studio/orch/internal/model"
)

const (
	probeTimeout = 5 * time.Second
	// maxProbeReason bounds the text a probe's error takes from the answer:
	// the transport quotes what a broken server sent.
	maxProbeReason = 200
	// minSecretPiece is the shortest path segment or query value removed on
	// its own: a shorter one ("v1", "1") is an ordinary word of the text.
	minSecretPiece = 8
)

var httpURL = regexp.MustCompile("(?i)https?://[^\\s\"<>]+")

// ServerURL is the address of the route's model server, "" when it has none.
// What the route writes wins, and "none" means there is none. A pi route that
// writes nothing takes its provider's baseUrl from models.json in piDir, which
// is PiAgentDir() outside the tests.
func ServerURL(route model.RouteEntry, piDir string) string {
	if route.Server != nil {
		if *route.Server == model.ServerNone {
			return ""
		}
		return *route.Server
	}
	if route.Backend != model.BackendPi || piDir == "" {
		return ""
	}
	// cli_model is <provider>/<model>.
	name, _, found := strings.Cut(route.CLIModel, "/")
	if !found {
		return ""
	}
	p := piModels.providers(filepath.Join(piDir, "models.json"))[name]
	// Only the OpenAI apis have /models under the base. A $ is a value pi
	// would have to fill in, and orch does not.
	if (p.API != "" && !strings.HasPrefix(p.API, "openai")) || strings.Contains(p.BaseURL, "$") {
		return ""
	}
	// The same addresses `server` accepts.
	u, err := url.Parse(p.BaseURL)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Hostname() == "" || u.User != nil {
		return ""
	}
	return p.BaseURL
}

// ServerKey is ServerURL as a server is told from another: a final slash of
// its path is not one.
func ServerKey(route model.RouteEntry, piDir string) string {
	server := ServerURL(route, piDir)
	u, err := url.Parse(server)
	if err != nil {
		return server
	}
	u.Path, u.RawPath = strings.TrimRight(u.Path, "/"), strings.TrimRight(u.RawPath, "/")
	return u.String()
}

// PiAgentDir is the directory pi reads models.json from, as pi resolves it
// (getAgentDir and normalizePath of pi's coding-agent): PI_CODING_AGENT_DIR,
// with "~" and file:// expanded, else ~/.pi/agent. "" when it cannot be told:
// pi resolves a relative path against the directory it runs in, which is the
// task's worktree.
func PiAgentDir() string {
	dir := os.Getenv("PI_CODING_AGENT_DIR")
	home, err := os.UserHomeDir()
	switch {
	case dir == "":
		if err != nil {
			return ""
		}
		return filepath.Join(home, ".pi", "agent")
	case dir == "~" || strings.HasPrefix(dir, "~/"):
		if err != nil {
			return ""
		}
		return filepath.Join(home, strings.TrimPrefix(dir, "~"))
	case strings.HasPrefix(dir, "file://"):
		u, err := url.Parse(dir)
		if err != nil || u.Host != "" {
			return ""
		}
		dir = u.Path
	}
	if !filepath.IsAbs(dir) {
		return ""
	}
	return filepath.Clean(dir)
}

// piProvider is all orch takes from a provider of pi's models.json. The file
// also holds keys: nothing else of it is decoded.
type piProvider struct {
	BaseURL string `json:"baseUrl"`
	API     string `json:"api"`
}

// maxPiModels bounds the file read: a larger one gives no server.
const maxPiModels = 4 << 20

// piModels remembers what each models.json said, so that asking on every tick
// costs a stat. A tunnel's address changes while a run lives: a file that is
// another one, or has another size or time, is read again.
var piModels = &piCache{files: map[string]piFile{}}

type piCache struct {
	mu    sync.Mutex
	files map[string]piFile
}

type piFile struct {
	info      os.FileInfo
	providers map[string]piProvider
}

func (c *piCache) providers(path string) map[string]piProvider {
	c.mu.Lock()
	defer c.mu.Unlock()
	// Before opening: a directory or a pipe is not read at all.
	info, err := os.Stat(path)
	if err != nil || !info.Mode().IsRegular() || info.Size() > maxPiModels {
		delete(c.files, path)
		return nil
	}
	if f, ok := c.files[path]; ok && os.SameFile(f.info, info) &&
		f.info.Size() == info.Size() && f.info.ModTime().Equal(info.ModTime()) {
		return f.providers
	}
	providers, err := readPiProviders(path)
	if err != nil {
		delete(c.files, path) // asked again next time
		return nil
	}
	c.files[path] = piFile{info: info, providers: providers}
	return providers
}

// As pi does before parsing: // comments and trailing commas go, what is
// inside a string stays.
var (
	jsonComment = regexp.MustCompile(`"(?:\\.|[^"\\])*"|//[^\n]*`)
	jsonComma   = regexp.MustCompile(`"(?:\\.|[^"\\])*"|,\s*[}\]]`)
)

// readPiProviders reads models.json. A decoder's error may quote the file:
// callers must not print it.
func readPiProviders(path string) (map[string]piProvider, error) {
	// O_NONBLOCK: a pipe put there after the stat does not block the open.
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_NONBLOCK, 0) //nolint:gosec // pi's own models.json
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	if info, err := f.Stat(); err != nil || !info.Mode().IsRegular() {
		return nil, errors.New("not a regular file")
	}
	data, err := io.ReadAll(io.LimitReader(f, maxPiModels+1))
	if err != nil {
		return nil, err
	}
	if len(data) > maxPiModels {
		return nil, errors.New("too large")
	}
	data = bytes.TrimPrefix(data, []byte("\ufeff"))
	data = jsonComment.ReplaceAllFunc(data, func(m []byte) []byte {
		if m[0] == '"' {
			return m
		}
		return nil
	})
	data = jsonComma.ReplaceAllFunc(data, func(m []byte) []byte {
		if m[0] == '"' {
			return m
		}
		return m[1:]
	})
	var file struct {
		Providers map[string]piProvider `json:"providers"`
	}
	if err := json.Unmarshal(data, &file); err != nil {
		return nil, err
	}
	return file.Providers, nil
}

// Probe asks the server for /models; nil is up. Down is no answer (refused,
// timeout, DNS, TLS), an answer with Ngrok-Error-Code (ngrok's, not the
// server's), or a 502, 503, 504, 520 to 527 or 530: a proxy or a tunnel with
// nothing behind it. Any other status is up: something answered, and a route
// nobody asked to have checked is not held for how it answers /models.
//
// It follows the environment's proxy, which pi may not, so a server down
// through one is asked again without it, within the same probeTimeout; up if
// either answers. It sends no credential, follows no redirect and reads no
// body. A nil client is http.DefaultClient. The error names the server only as
// RedactServer does, and never a proxy.
func Probe(ctx context.Context, client *http.Client, server string) error {
	u, err := url.Parse(server)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return errors.New("model server: not an http or https URL")
	}
	name := RedactServer(server)
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	c, req, err := modelsRequest(ctx, client, u)
	if err != nil {
		return fmt.Errorf("model server %s: the request cannot be built", name)
	}

	direct := withoutProxy(c.Transport, req)
	if direct == nil {
		return ask(c, req, name, server, false)
	}
	first, done := context.WithTimeout(ctx, probeTimeout/2)
	defer done()
	err = ask(c, req.WithContext(first), name, server, true)
	if err == nil {
		return nil
	}
	c.Transport = direct
	if ask(c, req, name, server, false) == nil {
		return nil
	}
	return err
}

// ServesWithoutKey is whether the server lists its models to a request with no
// credential: a 2xx. A 401 asks for a key, and the rest do not tell.
func ServesWithoutKey(ctx context.Context, client *http.Client, server string) bool {
	u, err := url.Parse(server)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return false
	}
	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	c, req, err := modelsRequest(ctx, client, u)
	if err != nil {
		return false
	}
	resp, err := c.Do(req)
	if err != nil {
		return false
	}
	_ = resp.Body.Close() // only the status counts
	return resp.Header.Get("Ngrok-Error-Code") == "" && resp.StatusCode >= 200 && resp.StatusCode < 300
}

// modelsRequest is the GET of u's /models and the client to send it with: no
// credential, no redirect followed.
func modelsRequest(ctx context.Context, client *http.Client, u *url.URL) (*http.Client, *http.Request, error) {
	u.User = nil // the client would send it as Basic auth
	u.Fragment, u.RawFragment = "", ""
	if u.RawPath != "" {
		u.RawPath = strings.TrimRight(u.RawPath, "/") + "/models"
	}
	u.Path = strings.TrimRight(u.Path, "/") + "/models"

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return nil, nil, err
	}
	if client == nil {
		client = http.DefaultClient
	}
	c := *client
	c.Jar = nil
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	return &c, req, nil
}

// withoutProxy is transport with no proxy, nil when none applies to req.
func withoutProxy(transport http.RoundTripper, req *http.Request) *http.Transport {
	if transport == nil {
		transport = http.DefaultTransport
	}
	t, ok := transport.(*http.Transport)
	if !ok || t.Proxy == nil {
		return nil
	}
	if proxy, err := t.Proxy(req); err == nil && proxy == nil {
		return nil
	}
	direct := t.Clone()
	direct.Proxy = nil
	direct.DisableKeepAlives = true // this one is used once
	return direct
}

// ask sends the request once; nil is up.
func ask(c *http.Client, req *http.Request, name, server string, proxied bool) error {
	resp, err := c.Do(req)
	if err != nil {
		if proxied && !errors.Is(err, context.DeadlineExceeded) && !errors.Is(err, context.Canceled) {
			// The transport's words may hold the proxy's address.
			return fmt.Errorf("model server %s: no answer through the proxy", name)
		}
		return probeError(name, server, err)
	}
	_ = resp.Body.Close() // only the status counts
	code := resp.StatusCode
	gateway := code >= 502 && code <= 504 || code >= 520 && code <= 527 || code == 530
	if !gateway && resp.Header.Get("Ngrok-Error-Code") == "" {
		return nil
	}
	return fmt.Errorf("model server %s: answered %d", name, code)
}

// probeError words a failed request. It wraps only the context's own errors:
// the transport's error holds the address, and it would come back by Unwrap.
func probeError(name, server string, err error) error {
	for _, sentinel := range []error{context.DeadlineExceeded, context.Canceled} {
		if errors.Is(err, sentinel) {
			return fmt.Errorf("model server %s: %w", name, sentinel)
		}
	}
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		err = urlErr.Err
	}
	reason := err.Error()
	// An error about a proxy may quote its address, credentials included,
	// with no scheme to find it by.
	if strings.Contains(strings.ToLower(reason), "proxy") {
		reason = "the proxy failed"
	}
	reason = ScrubServer(reason, server)
	if r := []rune(reason); len(r) > maxProbeReason {
		reason = string(r[:maxProbeReason])
	}
	return fmt.Errorf("model server %s: %s", name, reason)
}

// RedactServer is scheme://host[:port] of the address and nothing else, "" for
// what is not an http or https URL. notify's quotedServer cuts the same way.
func RedactServer(server string) string {
	server, _, _ = strings.Cut(strings.TrimSpace(server), "\n")
	u, err := url.Parse(strings.TrimSpace(server))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

// ScrubServer makes a text from elsewhere safe to print: every http(s) URL in
// it is redacted, and the server's userinfo, path and query are removed
// wherever they appear.
func ScrubServer(text, server string) string {
	text = httpURL.ReplaceAllStringFunc(text, func(found string) string {
		// Punctuation after a URL belongs to the sentence.
		trimmed := strings.TrimRight(found, ".,:;)}'`")
		redacted := RedactServer(trimmed)
		if redacted == "" {
			redacted = "<url>"
		}
		return redacted + found[len(trimmed):]
	})
	for _, secret := range serverSecrets(server) {
		text = strings.ReplaceAll(text, secret, "")
	}
	return text
}

// serverSecrets are the spellings of the address's userinfo, path and query,
// the longest first. The address is cut by hand so that one url.Parse refuses
// is covered too.
func serverSecrets(server string) []string {
	_, rest, found := strings.Cut(strings.TrimSpace(server), "://")
	if !found {
		return nil
	}
	rest, _, _ = strings.Cut(rest, "#")
	rest, query, _ := strings.Cut(rest, "?")
	authority, path, _ := strings.Cut(rest, "/")

	var secrets []string
	add := func(s string) {
		if s == "" {
			return
		}
		secrets = append(secrets, s)
		if decoded, err := url.PathUnescape(s); err == nil && decoded != s {
			secrets = append(secrets, decoded)
		}
	}
	piece := func(s string) {
		if len(s) >= minSecretPiece {
			add(s)
		}
	}
	if at := strings.LastIndex(authority, "@"); at >= 0 {
		userinfo := authority[:at]
		user, password, _ := strings.Cut(userinfo, ":")
		add(userinfo)
		add(user)
		add(password)
	}
	if strings.Trim(path, "/") != "" { // a bare slash is every slash of the text
		add("/" + strings.TrimRight(path, "/"))
		for _, segment := range strings.Split(path, "/") {
			piece(segment)
		}
	}
	add(query)
	for _, pair := range strings.Split(query, "&") {
		_, value, _ := strings.Cut(pair, "=")
		piece(value)
	}
	slices.SortStableFunc(secrets, func(a, b string) int { return len(b) - len(a) })
	return secrets
}
