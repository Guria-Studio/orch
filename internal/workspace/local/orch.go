package local

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"strconv"
	"strings"

	"github.com/Guria-Studio/orch/internal/router"
	"github.com/Guria-Studio/orch/internal/workspace"
)

// The Orch part of the local host (arch 002, C10). HTTP serves a dashboard
// request with the injected portfolio handler (Options.Portfolio: on the
// server, cli.PortfolioHandler over the folder registry, so orch.db is opened
// there and only there, NFR-6) in process: no listener, no port (NFR-2).
//
// The request is stamped as the operator's own machine talking to the
// dashboard directly: RemoteAddr 127.0.0.1:0 and Host localhost:0. Port 0 is
// no listener's, so no browser page has the origin http://localhost:0 and only
// the desktop window's own (wails://localhost) or none passes sameOriginLocal;
// a page at http://localhost (port 80) would match a bare localhost. Nothing else
// is added, so the operator gate (internal/dashboard steerroutes.go
// operatorWrite, tunnelroutes.go isLocalRequest and sameOriginLocal) admits
// the IDE's writes as it does locally (FR-41). The caller's headers pass as
// they are, Origin and the relay headers included: one forged in is judged by
// that gate, and refused, exactly as it would be on a local listener.
//
// Every answer carries an ETag, a hash of its body; a GET whose IfNoneMatch
// names it comes back NotModified with no body, so an unchanged poll costs a
// few hundred bytes (NFR-11). Bodies are at most workspace.MaxHTTPBody both
// ways.

// stampedRemoteAddr and stampedHost are what every orch.http request carries.
const (
	stampedRemoteAddr = "127.0.0.1:0"
	stampedHost       = "localhost:0"
)

// droppedHeaders are set by the stamping or by net/http itself, never taken
// from the caller.
var droppedHeaders = map[string]bool{"Host": true, "Content-Length": true}

// Orch is the local Orch over opts.Portfolio.
type Orch struct {
	portfolio func() (http.Handler, error)
	runs      *Runs // nil: run.start is not implemented here
	// Init's: the admission, the binary and its environment (init.go).
	init    initAdmit
	bin     string
	binFunc func() string // Options.OrchBinFunc
	env     []string
}

// NewOrch is the local Orch; portfolio nil serves no project.
func NewOrch(portfolio func() (http.Handler, error)) *Orch {
	return &Orch{portfolio: portfolio}
}

var _ workspace.Orch = (*Orch)(nil)

// ErrTooLarge is remote.too_large {cap} for an orch.http body past
// workspace.MaxHTTPBody.
func ErrTooLarge(what string) error {
	return workspace.NewCoded("remote.too_large", what+" is at most "+sizeText(int64(workspace.MaxHTTPBody)),
		"cap", strconv.Itoa(workspace.MaxHTTPBody))
}

// HTTP serves r with the portfolio handler.
func (o *Orch) HTTP(ctx context.Context, r workspace.HTTPRequest) (workspace.HTTPResponse, error) {
	if len(r.Body) > workspace.MaxHTTPBody {
		return workspace.HTTPResponse{}, ErrTooLarge("a request's body")
	}
	if !strings.HasPrefix(r.Path, "/") {
		return workspace.HTTPResponse{}, workspace.NewCoded("remote.protocol", "orch.http: the path must start with /", "detail", "path")
	}
	method := r.Method
	if method == "" {
		method = http.MethodGet
	}
	var h http.Handler
	var openErr error
	if o.portfolio != nil {
		h, openErr = o.portfolio()
	}
	if h == nil {
		detail := "no orch project in the folders added on this machine"
		if openErr != nil {
			detail = openErr.Error()
		}
		rec := &bodyRecorder{status: http.StatusServiceUnavailable, header: http.Header{
			"Content-Type": {"text/plain; charset=utf-8"},
		}}
		rec.body.WriteString(detail + "\n")
		return finish(r, method, rec)
	}

	// What the handler looks up is for the host's runs.
	if o.env != nil {
		ctx = router.WithEnv(ctx, o.env)
	}
	req, err := http.NewRequestWithContext(ctx, method, "http://"+stampedHost+r.Path, bytes.NewReader(r.Body))
	if err != nil {
		return workspace.HTTPResponse{}, workspace.NewCoded("remote.protocol", "orch.http: "+err.Error(), "detail", "request")
	}
	for k, v := range r.Header {
		if droppedHeaders[http.CanonicalHeaderKey(k)] {
			continue
		}
		req.Header.Set(k, v)
	}
	req.RemoteAddr = stampedRemoteAddr
	req.Host = stampedHost

	rec := &bodyRecorder{header: http.Header{}}
	h.ServeHTTP(rec, req)
	if rec.overflow {
		return workspace.HTTPResponse{}, ErrTooLarge("a response's body")
	}
	return finish(r, method, rec)
}

// finish turns what the handler wrote into the answer: its ETag, and
// NotModified when a GET's IfNoneMatch names it.
func finish(r workspace.HTTPRequest, method string, rec *bodyRecorder) (workspace.HTTPResponse, error) {
	if rec.status == 0 {
		rec.status = http.StatusOK
	}
	body := rec.body.Bytes()
	resp := workspace.HTTPResponse{Status: rec.status, Header: flatten(rec.header), Body: body, ETag: etag(body)}
	if (method == http.MethodGet || method == http.MethodHead) && rec.status == http.StatusOK &&
		r.IfNoneMatch != "" && r.IfNoneMatch == resp.ETag {
		resp.Status = http.StatusNotModified
		resp.Body = nil
		resp.NotModified = true
	}
	return resp, nil
}

// etag is the quoted hex of the body's SHA-256, first 16 bytes.
func etag(body []byte) string {
	sum := sha256.Sum256(body)
	return `"` + hex.EncodeToString(sum[:16]) + `"`
}

// flatten is h with one value per key, several joined by ", ".
func flatten(h http.Header) map[string]string {
	if len(h) == 0 {
		return nil
	}
	out := make(map[string]string, len(h))
	for k, v := range h {
		out[k] = strings.Join(v, ", ")
	}
	return out
}

// bodyRecorder is the http.ResponseWriter a portfolio request writes to: it
// keeps at most workspace.MaxHTTPBody of body and refuses the rest.
type bodyRecorder struct {
	header   http.Header
	status   int
	body     bytes.Buffer
	overflow bool
}

func (b *bodyRecorder) Header() http.Header { return b.header }

func (b *bodyRecorder) WriteHeader(status int) {
	if b.status == 0 {
		b.status = status
	}
}

func (b *bodyRecorder) Write(p []byte) (int, error) {
	if b.status == 0 {
		b.status = http.StatusOK
	}
	if b.body.Len()+len(p) > workspace.MaxHTTPBody {
		b.overflow = true
		return 0, ErrTooLarge("a response's body")
	}
	return b.body.Write(p)
}

// RunStart starts a detached `orch run` (runs.go); a host built without
// Runs answers "not implemented".
func (o *Orch) RunStart(ctx context.Context, root string) (workspace.RunState, error) {
	if o.runs == nil {
		return workspace.RunState{}, ErrNotImplemented()
	}
	return o.runs.Start(ctx, root)
}

// RunStartWith is RunStart with options.
func (o *Orch) RunStartWith(ctx context.Context, root string, opts workspace.RunOptions) (workspace.RunState, error) {
	if o.runs == nil {
		return workspace.RunState{}, ErrNotImplemented()
	}
	return o.runs.StartWith(ctx, root, opts)
}

// RunStop signals the run holding a project's lock (runstop.go); a host
// built without Runs answers "not implemented".
func (o *Orch) RunStop(ctx context.Context, root string, now bool) (workspace.RunState, error) {
	if o.runs == nil {
		return workspace.RunState{}, ErrNotImplemented()
	}
	return o.runs.Stop(ctx, root, now)
}

// RunAttach tails the newest log of a project's runs (runs.go); a host built
// without Runs answers "not implemented".
func (o *Orch) RunAttach(ctx context.Context, root string, from int64, sink func(workspace.OutChunk)) (func(), error) {
	if o.runs == nil {
		return nil, ErrNotImplemented()
	}
	return o.runs.Attach(ctx, root, from, sink)
}
