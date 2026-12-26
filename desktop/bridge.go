package main

import (
	"container/list"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/Guria-Studio/orch/internal/workspace"
)

// The HTTP bridge (arch 002, C10, D16): the window's page asks a server's
// dashboard at /r/<sid>/… (/r/<sid>/api/portfolio, /r/<sid>/p/<id>/api/…),
// and the bridge carries each request to that server's daemon as orch.http
// {method, path, header, body, ifNoneMatch}, where the portfolio handler
// serves it in process. No port is opened on the Mac or on the server
// (NFR-2): the bridge is a handler of the window's asset server, and
// orch.http rides the SSH connection.
//
// It keeps the last body of every GET URL, per server, bounded by
// bridgeCacheEntries and bridgeCacheBytes (oldest used first out), and sends
// its ETag as ifNoneMatch: an unchanged poll comes back NotModified, with no
// body on the wire (NFR-11). While the server is not connected a GET answers
// the body it keeps, marked X-Orch-Offline: <since>, so the page shows the
// last state it saw (FR-35); anything else answers 503 remote.offline.

const (
	// bridgeCacheEntries is how many GET URLs the bridge keeps a body of, per
	// server.
	bridgeCacheEntries = 200
	// bridgeCacheBytes bounds the bodies the bridge keeps, per server.
	bridgeCacheBytes = 8 << 20
	// offlineHeader marks an answer served from the cache while the server
	// is not connected; its value is when it went offline (RFC 3339).
	offlineHeader = "X-Orch-Offline"
)

// hopHeaders are the page's headers orch.http never carries: hop-by-hop or
// set by the far side's net/http, and If-None-Match, which the bridge sends
// from what it keeps.
var hopHeaders = map[string]bool{
	"Connection": true, "Keep-Alive": true, "Proxy-Connection": true, "Proxy-Authorization": true,
	"Te": true, "Trailer": true, "Transfer-Encoding": true, "Upgrade": true,
	"Host": true, "Content-Length": true, "If-None-Match": true,
}

// bridge serves /r/<sid>/… through each server's Orch.
type bridge struct {
	// orch is server sid's Orch: known false for no such server, err
	// remote.offline while it is not connected.
	orch func(sid string) (o workspace.Orch, known bool, err error)
	now  func() time.Time
	// wire, when set, sees every answer orch.http carried, as it arrived
	// (tests: a 304 carried no body).
	wire func(sid string, resp workspace.HTTPResponse)

	mu     sync.Mutex
	caches map[string]*bodyCache // by server id
}

// newBridge is the bridge over the servers' links.
func newBridge(s *Servers) *bridge {
	return &bridge{
		orch: func(sid string) (workspace.Orch, bool, error) {
			h, known, err := s.client(sid)
			if h == nil {
				return nil, known, err
			}
			return h.Orch(), true, nil
		},
		now:    time.Now,
		caches: map[string]*bodyCache{},
	}
}

// ServeHTTP carries one /r/<sid>/… request to server sid.
func (b *bridge) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	// The path as the page escaped it: the server parses it again, and an id
	// is a folder's name, with any "%", "?" or "#" in it.
	sid, rest, ok := splitBridgePath(r.URL.EscapedPath())
	if !ok {
		writeCoded(w, http.StatusNotFound, badTarget(r.URL.Path))
		return
	}
	url := rest
	if r.URL.RawQuery != "" {
		url += "?" + r.URL.RawQuery
	}
	body, err := bridgeBody(r.Body)
	if err != nil {
		writeCoded(w, bridgeStatus(err), err)
		return
	}
	get := r.Method == http.MethodGet || r.Method == ""

	o, known, err := b.orch(sid)
	if !known {
		writeCoded(w, http.StatusNotFound, badTarget(r.URL.Path))
		return
	}
	if err != nil {
		b.offline(w, sid, url, get, err)
		return
	}
	req := workspace.HTTPRequest{Method: r.Method, Path: url, Header: forwardHeader(r.Header), Body: body}
	var held *cachedBody
	if get {
		if held = b.cached(sid, url); held != nil {
			req.IfNoneMatch = held.etag
		}
	}
	resp, err := o.HTTP(r.Context(), req)
	if err == nil && b.wire != nil {
		b.wire(sid, resp)
	}
	if err == nil && resp.NotModified && held == nil {
		// Evicted between the lookup and the answer: ask again for the body.
		req.IfNoneMatch = ""
		resp, err = o.HTTP(r.Context(), req)
		if err == nil && b.wire != nil {
			b.wire(sid, resp)
		}
	}
	if err != nil {
		if code, _ := codeOf(err); code == "remote.offline" {
			b.offline(w, sid, url, get, err)
			return
		}
		writeCoded(w, bridgeStatus(err), err)
		return
	}
	if resp.NotModified {
		writeBody(w, held.status, held.header, held.etag, held.body)
		return
	}
	if get && resp.Status == http.StatusOK {
		b.keep(sid, &cachedBody{url: url, status: resp.Status, header: resp.Header, etag: resp.ETag, body: resp.Body})
	}
	writeBody(w, resp.Status, resp.Header, resp.ETag, resp.Body)
}

// offline answers while server sid is not connected (err is its
// remote.offline): a GET the body kept for its URL, marked with when the
// server went offline; anything else, or a GET with nothing kept, 503.
func (b *bridge) offline(w http.ResponseWriter, sid, url string, get bool, err error) {
	if get {
		if held := b.cached(sid, url); held != nil {
			_, params := codeOf(err)
			since := params["since"]
			if since == "" {
				since = b.now().UTC().Format(time.RFC3339)
			}
			w.Header().Set(offlineHeader, since)
			writeBody(w, held.status, held.header, held.etag, held.body)
			return
		}
	}
	writeCoded(w, http.StatusServiceUnavailable, err)
}

// cached is the body kept for url of server sid, or nil.
func (b *bridge) cached(sid, url string) *cachedBody {
	b.mu.Lock()
	defer b.mu.Unlock()
	if c := b.caches[sid]; c != nil {
		return c.get(url)
	}
	return nil
}

// keep records e as the last body of its URL on server sid.
func (b *bridge) keep(sid string, e *cachedBody) {
	b.mu.Lock()
	defer b.mu.Unlock()
	c := b.caches[sid]
	if c == nil {
		c = newBodyCache(bridgeCacheEntries, bridgeCacheBytes)
		b.caches[sid] = c
	}
	c.put(e)
}

// splitBridgePath is /r/<sid><rest> split, rest a dashboard path
// (/api/… or /p/…).
func splitBridgePath(path string) (sid, rest string, ok bool) {
	tail, found := strings.CutPrefix(path, "/r/")
	if !found {
		return "", "", false
	}
	sid, rest, found = strings.Cut(tail, "/")
	if !found || !isServerID(sid) {
		return "", "", false
	}
	rest = "/" + rest
	if !strings.HasPrefix(rest, "/api/") && !strings.HasPrefix(rest, "/p/") {
		return "", "", false
	}
	return sid, rest, true
}

// bridgeBody is the request's body, or remote.too_large past
// workspace.MaxHTTPBody: what orch.http may carry.
func bridgeBody(body io.Reader) ([]byte, error) {
	if body == nil {
		return nil, nil
	}
	data, err := io.ReadAll(io.LimitReader(body, workspace.MaxHTTPBody+1))
	if err != nil {
		return nil, err
	}
	if len(data) > workspace.MaxHTTPBody {
		return nil, codedErr("remote.too_large", "a request's body is at most 8 MiB", "cap", "8388608")
	}
	return data, nil
}

// forwardHeader is the page's header for orch.http, one value per key.
func forwardHeader(h http.Header) map[string]string {
	out := map[string]string{}
	for k, v := range h {
		if hopHeaders[http.CanonicalHeaderKey(k)] || len(v) == 0 {
			continue
		}
		out[k] = strings.Join(v, ", ")
	}
	if len(out) == 0 {
		return nil
	}
	return out
}

// writeBody writes a dashboard answer.
func writeBody(w http.ResponseWriter, status int, header map[string]string, etag string, body []byte) {
	for k, v := range header {
		if http.CanonicalHeaderKey(k) == "Content-Length" {
			continue
		}
		w.Header().Set(k, v)
	}
	if etag != "" {
		w.Header().Set("ETag", etag)
	}
	w.WriteHeader(status)
	_, _ = w.Write(body) // the page went away: nothing to tell it
}

// bridgeStatus is the HTTP status the bridge answers a failed call with.
func bridgeStatus(err error) int {
	switch code, _ := codeOf(err); code {
	case "remote.too_large":
		return http.StatusRequestEntityTooLarge
	case "remote.timeout":
		return http.StatusGatewayTimeout
	case "remote.offline":
		return http.StatusServiceUnavailable
	case "remote.bad_target":
		return http.StatusNotFound
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return http.StatusGatewayTimeout
	}
	return http.StatusBadGateway
}

// codedBody is how a refusal reaches the page: the Coded's code and params,
// which the page translates (en, es, pt), and its English text.
type codedBody struct {
	Error  string            `json:"error"`
	Code   string            `json:"code,omitempty"`
	Params map[string]string `json:"params,omitempty"`
}

// writeCoded writes err as a codedBody with status.
func writeCoded(w http.ResponseWriter, status int, err error) {
	code, params := codeOf(err)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(codedBody{Error: err.Error(), Code: code, Params: params}) // the page went away
}

// cachedBody is the last 200 answer to a GET URL.
type cachedBody struct {
	url    string
	status int
	header map[string]string
	etag   string
	body   []byte
}

// bodyCache keeps the last body per URL of one server, at most maxEntries
// of them and maxBytes of bodies, evicting the least recently used.
type bodyCache struct {
	maxEntries, maxBytes int
	order                *list.List // of *cachedBody, most recently used first
	byURL                map[string]*list.Element
	bytes                int
}

func newBodyCache(maxEntries, maxBytes int) *bodyCache {
	return &bodyCache{maxEntries: maxEntries, maxBytes: maxBytes, order: list.New(), byURL: map[string]*list.Element{}}
}

// get is url's body, now the most recently used, or nil.
func (c *bodyCache) get(url string) *cachedBody {
	el := c.byURL[url]
	if el == nil {
		return nil
	}
	c.order.MoveToFront(el)
	return el.Value.(*cachedBody)
}

// put keeps e in place of what its URL held, then evicts past the caps. A
// body over maxBytes on its own is not kept.
func (c *bodyCache) put(e *cachedBody) {
	if el := c.byURL[e.url]; el != nil {
		c.bytes -= len(el.Value.(*cachedBody).body)
		c.order.Remove(el)
		delete(c.byURL, e.url)
	}
	if len(e.body) > c.maxBytes {
		return
	}
	c.byURL[e.url] = c.order.PushFront(e)
	c.bytes += len(e.body)
	for c.order.Len() > c.maxEntries || c.bytes > c.maxBytes {
		old := c.order.Back()
		ob := old.Value.(*cachedBody)
		c.order.Remove(old)
		delete(c.byURL, ob.url)
		c.bytes -= len(ob.body)
	}
}

// len is how many URLs the cache keeps a body of.
func (c *bodyCache) len() int { return c.order.Len() }
