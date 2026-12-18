package daemon

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"sync"

	"github.com/Guria-Studio/orch/internal/workspace/local"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// upload.begin / upload.commit / upload.cancel (F6.3.T1, FR-28, C9).
//
// upload.begin admits the folder (confinement is local.BeginUpload's, over the
// folder registry) and opens a hidden temporary in it; the answer carries the
// DATA channel the bytes go up on, under the wire's credit. A goroutine per
// upload writes them to the temporary and hands each chunk's credit back.
// upload.commit takes what is queued, checks the digest and gives the file
// its final name; upload.cancel, a failed commit, a write that fails and the
// connection ending all remove the temporary, so nothing partial is left.

// maxUploadsPerConn bounds the uploads one connection holds open at once.
const maxUploadsPerConn = 4

type uploadBeginParams struct {
	Root string `json:"root"`
	Rel  string `json:"rel"`
	Size int64  `json:"size"`
}

type uploadBeginResult struct {
	Channel uint32 `json:"channel"`
	Upload  string `json:"upload"`
}

type uploadCommitParams struct {
	Upload string `json:"upload"`
	Sha256 string `json:"sha256"`
}

type uploadIDParams struct {
	Upload string `json:"upload"`
}

type uploadCommitResult struct {
	Path    string `json:"path"`
	Renamed bool   `json:"renamed"`
}

// upSession is one upload's daemon side.
type upSession struct {
	c      *conn
	id     string
	up     *local.Upload
	st     *wire.Stream
	finish context.CancelFunc // asks the pump to take what is queued and stop
	pumped chan struct{}      // closed when the pump has returned

	mu  sync.Mutex
	err error // the first write failure: the commit reports it
}

var (
	// upSessions are the uploads in progress, by id. Ids are random and a
	// session answers only to the connection that began it.
	upMu       sync.Mutex
	upSessions = map[string]*upSession{}
	// upPumps counts the running pumps; WaitUploads waits on it.
	upPumps sync.WaitGroup
)

// WaitUploads returns once every upload's pump has ended and its temporary is
// gone: after a connection ends, that is the moment the daemon holds nothing
// of its uploads. Tests use it to observe the cleanup without polling.
func WaitUploads() { upPumps.Wait() }

func (c *conn) uploadHandlers() map[string]wire.Handler {
	return map[string]wire.Handler{
		wire.MethodUploadBegin:  c.uploadBegin,
		wire.MethodUploadCommit: c.uploadCommit,
		wire.MethodUploadCancel: c.uploadCancel,
	}
}

func (c *conn) uploadBegin(ctx context.Context, params json.RawMessage) (any, error) {
	var p uploadBeginParams
	if err := decode(params, &p); err != nil {
		return nil, err
	}
	if err := c.d.checkRegistered(p.Root); err != nil {
		return nil, err
	}
	if c.openUploads() >= maxUploadsPerConn {
		return nil, &wire.Error{Code: wire.CodeInvalidParams, Message: "too many uploads in progress"}
	}
	var roots local.Roots
	if c.d.folders != nil {
		roots = c.d.folders.roots
	}
	up, err := local.BeginUpload(ctx, roots, p.Root, p.Rel, p.Size)
	if err != nil {
		return nil, err
	}
	st, err := c.w.OpenStream()
	if err != nil {
		up.Cancel()
		return nil, err
	}
	idStr, err := newUploadID()
	if err != nil {
		up.Cancel()
		return nil, err
	}
	pumpCtx, finish := context.WithCancel(context.Background())
	s := &upSession{c: c, id: idStr, up: up, st: st, finish: finish, pumped: make(chan struct{})}
	upMu.Lock()
	upSessions[idStr] = s
	upMu.Unlock()
	upPumps.Add(1)
	go s.pump(pumpCtx)
	return uploadBeginResult{Channel: st.ID(), Upload: idStr}, nil
}

// newUploadID is a random id: a connection answers only to ids it was given.
func newUploadID() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

// session is the upload id names, if this connection began it.
func (c *conn) session(id string) (*upSession, error) {
	upMu.Lock()
	s := upSessions[id]
	upMu.Unlock()
	if s == nil || s.c != c {
		return nil, &wire.Error{Code: wire.CodeInvalidParams, Message: "no upload " + id}
	}
	return s, nil
}

func (c *conn) openUploads() int {
	upMu.Lock()
	defer upMu.Unlock()
	n := 0
	for _, s := range upSessions {
		if s.c == c {
			n++
		}
	}
	return n
}

// pump writes the channel's DATA to the temporary until it is told to finish
// (it then takes what is queued) or the channel fails, which means the
// connection is gone: the upload is dropped.
func (s *upSession) pump(ctx context.Context) {
	defer upPumps.Done()
	defer close(s.pumped)
	for {
		ch, err := s.st.Recv(ctx)
		if err != nil {
			if ctx.Err() == nil { // the connection or the stream failed
				s.drop()
				return
			}
			break
		}
		s.take(ch.Data)
	}
	// finish was asked: the client sent its DATA before the request that
	// finishes, so it is queued already; Recv hands it over, then fails.
	for {
		ch, err := s.st.Recv(ctx)
		if err != nil {
			return
		}
		s.take(ch.Data)
	}
}

// take writes one chunk and returns its credit. After a failed write the
// upload is gone, and what still arrives is dropped.
func (s *upSession) take(p []byte) {
	s.mu.Lock()
	failed := s.err != nil
	s.mu.Unlock()
	if !failed {
		if err := s.up.Write(p); err != nil {
			s.mu.Lock()
			s.err = err
			s.mu.Unlock()
		}
	}
	_ = s.st.Consumed(len(p)) // Recv's count: it never fails
}

// drop forgets the session and removes its temporary.
func (s *upSession) drop() {
	s.up.Cancel()
	_ = s.st.Close() // Stream.Close never fails
	upMu.Lock()
	if upSessions[s.id] == s {
		delete(upSessions, s.id)
	}
	upMu.Unlock()
}

// end stops the pump, waiting until it has taken the queued bytes.
func (s *upSession) end() {
	s.finish()
	<-s.pumped
}

func (c *conn) uploadCommit(_ context.Context, params json.RawMessage) (any, error) {
	var p uploadCommitParams
	if err := decode(params, &p); err != nil {
		return nil, err
	}
	s, err := c.session(p.Upload)
	if err != nil {
		return nil, err
	}
	s.end()
	defer s.drop() // whatever the outcome, the upload is over
	s.mu.Lock()
	werr := s.err
	s.mu.Unlock()
	if werr != nil {
		return nil, werr
	}
	rel, renamed, err := s.up.Commit(p.Sha256)
	if err != nil {
		if errors.Is(err, local.ErrUploadClosed) {
			return nil, &wire.Error{Code: wire.CodeInvalidParams, Message: "no upload " + p.Upload}
		}
		return nil, err
	}
	return uploadCommitResult{Path: rel, Renamed: renamed}, nil
}

func (c *conn) uploadCancel(_ context.Context, params json.RawMessage) (any, error) {
	var p uploadIDParams
	if err := decode(params, &p); err != nil {
		return nil, err
	}
	s, err := c.session(p.Upload)
	if err != nil {
		return nil, err
	}
	s.end()
	s.drop()
	return nil, nil
}
