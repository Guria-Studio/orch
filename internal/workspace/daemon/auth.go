package daemon

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// The clients' token (arch 002, C4 *Clients*; wire/auth.go). The peer-uid
// check admits every process of this OS user, and some of them must not
// drive the daemon: a task agent confined by dispatch.sandbox runs as the
// same user. So every connection on the socket must first present a token
// that only an unconfined process of the user can read: a fresh secret the
// daemon makes each time it starts and writes to TokenPath (0600, in a 0700
// directory) before it serves. `orch workspace attach` reads it there and
// presents it; the daemon compares it in constant time and closes a
// connection without it before its HELLO, which names the build.

const (
	// tokenName is the token file's name in the home's run directory.
	tokenName = "ws.token"
	// tokenBytes is the token's entropy; the file holds it as hex.
	tokenBytes = 32
	// maxTokenFile caps what is read of the file.
	maxTokenFile = 256
)

// TokenPath is the file that holds the token clients present on the
// socket: home/.orch/run/ws.token. It stays under home even when a long home
// moves the socket to /tmp/orch-<uid>/: /tmp is writable by a sandboxed
// agent, ~/.orch/run is outside every sandbox policy (sandbox.For drops it).
func TokenPath(home string) string {
	return filepath.Join(home, ".orch", "run", tokenName)
}

// newToken is a fresh random token, hex.
func newToken() (string, error) {
	b := make([]byte, tokenBytes)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("daemon: a token: %w", err)
	}
	return hex.EncodeToString(b), nil
}

// validToken reports whether s has the shape newToken gives.
func validToken(s string) bool {
	if len(s) != 2*tokenBytes {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

// writeToken replaces the file at path with token, mode 0600. Its directory
// is created 0700 when missing and must otherwise be a real 0700 directory
// of this user (openPrivateDir); everything after that check goes through
// the directory as opened. The token is written under a temporary name and
// renamed over, so a reader finds the old token or the new one, never part
// of one.
func writeToken(path, token string) error {
	root, err := openPrivateDir(filepath.Dir(path))
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }() // the file is closed and renamed by then
	name := filepath.Base(path)
	suffix := make([]byte, 6)
	if _, err := rand.Read(suffix); err != nil {
		return fmt.Errorf("daemon: token: %w", err)
	}
	tmp := "." + name + "." + hex.EncodeToString(suffix)
	f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("daemon: token %s: %w", path, err)
	}
	_, werr := f.WriteString(token + "\n")
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr == nil {
		werr = root.Rename(tmp, name)
	}
	if werr != nil {
		_ = root.Remove(tmp) // best effort: the error below is what matters
		return fmt.Errorf("daemon: token %s: %w", path, werr)
	}
	return nil
}

// readToken reads the token at path. The file must be a regular file of
// this user that no other user may read, in a real 0700 directory of this
// user; anything else is refused, naming the path.
func readToken(path string) (string, error) {
	dir := filepath.Dir(path)
	fi, err := os.Lstat(dir)
	if err != nil {
		return "", fmt.Errorf("no token at %s: %w", path, err)
	}
	if !fi.IsDir() {
		return "", fmt.Errorf("no token at %s: %s is not a real directory", path, dir)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return "", fmt.Errorf("no token at %s: %w", path, err)
	}
	defer func() { _ = root.Close() }() // read only
	if err := checkPrivateDir(root, dir, false); err != nil {
		return "", err
	}
	f, err := root.Open(filepath.Base(path))
	if err != nil {
		return "", fmt.Errorf("no token at %s: %w", path, err)
	}
	defer func() { _ = f.Close() }() // read only
	st, err := f.Stat()
	if err != nil {
		return "", fmt.Errorf("token %s: %w", path, err)
	}
	if !st.Mode().IsRegular() {
		return "", fmt.Errorf("token %s is not a regular file", path)
	}
	if perm := st.Mode().Perm(); perm&0o077 != 0 {
		return "", fmt.Errorf("token %s has mode %v, want 0600", path, perm)
	}
	if sys, ok := st.Sys().(*syscall.Stat_t); !ok || int(sys.Uid) != os.Getuid() {
		return "", fmt.Errorf("token %s does not belong to this user", path)
	}
	b, err := io.ReadAll(io.LimitReader(f, maxTokenFile))
	if err != nil {
		return "", fmt.Errorf("token %s: %w", path, err)
	}
	token := strings.TrimSpace(string(b))
	if !validToken(token) {
		return "", fmt.Errorf("token %s does not hold a token", path)
	}
	return token, nil
}

// errUnauthorized is why authenticate refused a client, for the log.
var errUnauthorized = errors.New("refused a connection")

// authenticate is the daemon's half of the token exchange on a socket
// connection, before anything else is said on it: it asks for the token and
// compares the answer with d.token in constant time. A client that answers
// anything else, or nothing within d.helloTimeout, is sent GOAWAY
// remote.unauthorized (when that can still be written) and never sees the
// HELLO; the caller closes nc. ctx ending closes nc. Every error it returns
// it has already logged, a refusal before the GOAWAY leaves, so whoever sees
// the refusal can already find why in the log (as socket.go's accept does).
func (d *Daemon) authenticate(ctx context.Context, nc net.Conn) error {
	if err := nc.SetDeadline(time.Now().Add(d.helloTimeout)); err != nil {
		return d.logged(fmt.Errorf("daemon: AUTH deadline: %w", err))
	}
	stop := context.AfterFunc(ctx, func() { _ = nc.Close() })
	err := d.checkToken(nc)
	if err != nil && ctx.Err() == nil {
		err = d.logged(fmt.Errorf("%w: %w", errUnauthorized, err))
		// The client learns that it was refused, and nothing more.
		_ = wire.WriteFrame(nc, wire.Frame{Type: wire.TypeGoaway, Payload: []byte(wire.ReasonUnauthorized)})
	}
	if !stop() || ctx.Err() != nil { // ctx ended: nc is closed, whatever the exchange said
		return d.logged(fmt.Errorf("daemon: AUTH: %w", ctx.Err()))
	}
	return err // the refusal, logged; or nil, and hello sets its own deadline next
}

// logged logs err and returns it.
func (d *Daemon) logged(err error) error {
	d.logf("%v", err)
	return err
}

// checkToken asks for the token on nc and checks the answer.
func (d *Daemon) checkToken(nc net.Conn) error {
	if err := wire.WriteAuth(nc, wire.AuthRequest{Scheme: wire.AuthScheme}); err != nil {
		return fmt.Errorf("asking for the token: %w", err)
	}
	f, err := wire.ReadFrame(nc)
	if err != nil {
		return fmt.Errorf("no token: %w", err)
	}
	if f.Type != wire.TypeAuth {
		return fmt.Errorf("no token: a %s frame came in its place", f.Type)
	}
	r, err := wire.ParseAuthReply(f.Payload)
	if err != nil {
		return errors.New("an unreadable token")
	}
	if subtle.ConstantTimeCompare([]byte(r.Token), []byte(d.token)) != 1 {
		return errors.New("a wrong token")
	}
	return nil
}

// Dial connects to the daemon on socket and presents the token in
// tokenFile (TokenPath of the daemon's home). The connection it returns
// reads from the daemon's HELLO on, as one to a daemon from before the
// token does.
func Dial(ctx context.Context, socket, tokenFile string) (net.Conn, error) {
	var dialer net.Dialer
	sc, err := dialer.DialContext(ctx, "unix", socket)
	if err != nil {
		return nil, fmt.Errorf("no orch workspace daemon on %s: %w", socket, err)
	}
	return present(ctx, sc, socket, tokenFile)
}

// present does the client's half of the token exchange on sc, bounded by
// helloTimeout and ctx, and returns sc reading from the daemon's HELLO on.
// The token is read once the daemon asked for it, so it is the one the
// daemon that answers wrote. A daemon from before the exchange, whose first
// frame is its HELLO, is passed on as it is: the desktop replaces it
// (FR-14). On failure sc is closed.
func present(ctx context.Context, sc net.Conn, socket, tokenFile string) (net.Conn, error) {
	if err := sc.SetDeadline(time.Now().Add(helloTimeout)); err != nil {
		_ = sc.Close() // failed before a byte was exchanged
		return nil, fmt.Errorf("attach: AUTH deadline: %w", err)
	}
	stop := context.AfterFunc(ctx, func() { _ = sc.Close() })
	hello, err := exchange(sc, socket, tokenFile)
	if !stop() {
		return nil, fmt.Errorf("no orch workspace daemon on %s: %w", socket, ctx.Err())
	}
	if err == nil {
		err = sc.SetDeadline(time.Time{})
	}
	if err != nil {
		_ = sc.Close() // the error says what failed
		return nil, err
	}
	return &replayConn{Conn: sc, r: io.MultiReader(bytes.NewReader(hello), sc)}, nil
}

// exchange is present's conversation: it returns the encoded HELLO frame
// the daemon sent once the token was accepted (or first, before the token
// existed).
func exchange(sc net.Conn, socket, tokenFile string) ([]byte, error) {
	f, err := wire.ReadFrame(sc)
	if err != nil {
		return nil, fmt.Errorf("the daemon on %s closed the connection before it asked for a token: %w", socket, err)
	}
	switch f.Type {
	case wire.TypeHello: // a daemon from before the token
		return wire.AppendFrame(nil, f)
	case wire.TypeAuth:
	default:
		return nil, fmt.Errorf("the daemon on %s began with a %s frame, not AUTH or HELLO", socket, f.Type)
	}
	req, err := wire.ParseAuthRequest(f.Payload)
	if err != nil {
		return nil, fmt.Errorf("the daemon on %s asked for a token in a way this orch cannot read: %w", socket, err)
	}
	if req.Scheme != wire.AuthScheme {
		return nil, fmt.Errorf("the daemon on %s asks for a %q token, which this orch cannot present: connect with the app of that daemon's version, or stop it", socket, req.Scheme)
	}
	token, err := readToken(tokenFile)
	if err != nil {
		return nil, fmt.Errorf("the daemon on %s asks for its token: %w", socket, err)
	}
	if err := wire.WriteAuth(sc, wire.AuthReply{Token: token}); err != nil {
		return nil, fmt.Errorf("the daemon on %s: presenting the token: %w", socket, err)
	}
	f, err = wire.ReadFrame(sc)
	if err != nil {
		return nil, fmt.Errorf("the daemon on %s closed the connection after the token: %w", socket, err)
	}
	switch f.Type {
	case wire.TypeHello:
		return wire.AppendFrame(nil, f)
	case wire.TypeGoaway:
		return nil, fmt.Errorf("the daemon on %s refused the token in %s (%s); its log, ~/.orch/log/workspace.log, says why", socket, tokenFile, wire.ReasonUnauthorized)
	default:
		return nil, fmt.Errorf("the daemon on %s answered the token with a %s frame, not HELLO", socket, f.Type)
	}
}

// replayConn is a connection whose reads start with bytes already read off
// it (the daemon's HELLO, which the token exchange had to look at).
type replayConn struct {
	net.Conn
	r io.Reader
}

func (c *replayConn) Read(p []byte) (int, error) { return c.r.Read(p) }

// CloseWrite half-closes the socket underneath, which bridge relies on.
func (c *replayConn) CloseWrite() error {
	if cw, ok := c.Conn.(interface{ CloseWrite() error }); ok {
		return cw.CloseWrite()
	}
	return fmt.Errorf("attach: %T cannot half-close", c.Conn)
}
