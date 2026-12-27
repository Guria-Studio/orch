package daemon

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"sync"
	"syscall"
	"time"

	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

const (
	// helloTimeout bounds the handshake: a client that connects and says
	// nothing does not hold a connection forever.
	helloTimeout = 10 * time.Second
	// probeTimeout bounds the connect that tells a dead daemon's socket from
	// a live one.
	probeTimeout = time.Second
	// acceptBackoffMax caps the wait between accepts that keep failing (a
	// full file table): the daemon keeps its sessions and tries again.
	acceptBackoffMax = time.Second
)

// ErrRunning is what Listen returns when another daemon holds the socket's
// lock, or already answers on it: one daemon per OS user (arch 002, C4).
// F5.3.T1 makes `orch workspace serve` exit 0 on it.
var ErrRunning = errors.New("daemon: another daemon is running")

// testHookBeforeBind, when set, runs between the checks on the socket's
// directory and the bind (tests swap the directory there).
var testHookBeforeBind func()

// Serve runs a daemon for opts on the unix socket opts.Socket (SocketPath of
// the home when it is "") until ctx ends, then ends its sessions. There is no
// TCP listener (NFR-2). When another daemon already holds the socket's lock,
// Serve logs it and returns nil without listening: one daemon per OS user,
// and a second `orch workspace serve` exits 0 (arch 002, C4). It logs
// "serving on <socket>" once the socket accepts and the clients' token is
// written (auth.go).
func Serve(ctx context.Context, opts Options) error {
	logf := opts.Logf
	if logf == nil {
		logf = log.Printf
	}
	if opts.Socket == "" {
		home, err := resolveHome(opts.Home)
		if err != nil {
			return err
		}
		opts.Home, opts.Socket = home, SocketPath(home)
	}
	ln, err := Listen(opts.Socket)
	if errors.Is(err, ErrRunning) {
		logf("not serving: %v", err)
		return nil
	}
	if err != nil {
		return err
	}
	d, err := New(opts)
	if err != nil {
		return errors.Join(err, ln.Close())
	}
	return d.serveListener(ctx, ln, func() { logf("serving on %s", opts.Socket) })
}

// Listener is the daemon's unix socket. While it is open it holds an
// exclusive flock on the lock file beside the socket (ws.sock → ws.lock), so
// a second daemon of the same user cannot start, and only the lock's holder
// ever removes a socket there.
type Listener struct {
	path  string
	root  *os.Root // the socket's directory, as verified
	name  string   // the socket's name in root
	lock  *os.File // flocked for the listener's life
	ul    *net.UnixListener
	bound os.FileInfo // the socket node bound and verified in root

	stopOnce  sync.Once
	stopErr   error
	closeOnce sync.Once
	closeErr  error
}

// Listen listens on the unix socket path. Its directory is created 0700, or
// must already be a real directory of this user with mode 0700; everything
// after that check (the lock, a stale socket's removal, the socket's mode)
// goes through the directory as opened, never through the path again.
//
// Startup is serialized by the lock: with it held, a socket left at path is
// removed only when a connect to it is refused (its daemon is dead); any
// other answer leaves it and fails. The bind itself takes a path (the
// sockets API has no bind relative to a directory on macOS), so the socket is
// looked up in the verified directory afterwards: a bind that a swapped
// ancestor sent elsewhere is refused before any connection is served, and
// what it left there is not touched.
func Listen(path string) (*Listener, error) {
	if path == "" {
		return nil, errors.New("daemon: no socket path")
	}
	dir := filepath.Dir(path)
	root, err := openPrivateDir(dir)
	if err != nil {
		return nil, err
	}
	l := &Listener{path: path, root: root, name: filepath.Base(path)}
	if err := l.listen(); err != nil {
		return nil, errors.Join(err, l.abort())
	}
	return l, nil
}

func (l *Listener) listen() error {
	lockPath := filepath.Join(filepath.Dir(l.path), lockName(l.name))
	lock, err := takeLock(l.root, lockName(l.name), lockPath)
	if err != nil {
		return err
	}
	l.lock = lock
	if err := l.clearStale(); err != nil {
		return err
	}
	if testHookBeforeBind != nil {
		testHookBeforeBind()
	}
	ul, err := net.ListenUnix("unix", &net.UnixAddr{Name: l.path, Net: "unix"})
	if err != nil {
		return fmt.Errorf("daemon: listen on %s: %w", l.path, err)
	}
	// The socket is removed through root, never by path (Close).
	ul.SetUnlinkOnClose(false)
	l.ul = ul
	return l.verifyBound()
}

// clearStale removes a dead daemon's socket at path. It runs with the lock
// held, so no daemon that takes the lock can be serving it; a connect that
// is not refused (it answers, it times out, it is not allowed) still leaves
// it in place.
func (l *Listener) clearStale() error {
	fi, err := l.root.Lstat(l.name)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	}
	if err != nil {
		return fmt.Errorf("daemon: socket %s: %w", l.path, err)
	}
	if fi.Mode().Type() != fs.ModeSocket {
		return fmt.Errorf("daemon: %s exists and is not a socket", l.path)
	}
	c, err := net.DialTimeout("unix", l.path, probeTimeout)
	if err == nil {
		_ = c.Close() // the probe's own connection: it carried nothing
		return fmt.Errorf("%w: something already answers on %s", ErrRunning, l.path)
	}
	if !errors.Is(err, syscall.ECONNREFUSED) {
		return fmt.Errorf("daemon: %s may still be served, leaving it: %w", l.path, err)
	}
	if err := l.root.Remove(l.name); err != nil {
		return fmt.Errorf("daemon: removing the dead socket %s: %w", l.path, err)
	}
	return nil
}

// verifyBound checks that the bind created the socket inside the verified
// directory, then sets its mode 0600 there. Nobody but this user can create
// an entry in that directory (0700, ours), it had no socket of that name
// before the bind (clearStale, under the lock), so a socket found there now
// is the one just bound.
func (l *Listener) verifyBound() error {
	fi, err := l.root.Lstat(l.name)
	if errors.Is(err, fs.ErrNotExist) || (err == nil && fi.Mode().Type() != fs.ModeSocket) {
		return fmt.Errorf("daemon: the socket bound at %s is not in the directory checked for it; refusing to serve", l.path)
	}
	if err != nil {
		return fmt.Errorf("daemon: socket %s: %w", l.path, err)
	}
	if err := l.root.Chmod(l.name, 0o600); err != nil {
		return fmt.Errorf("daemon: socket mode: %w", err)
	}
	after, err := l.root.Lstat(l.name)
	if err != nil {
		return fmt.Errorf("daemon: socket %s: %w", l.path, err)
	}
	if !os.SameFile(fi, after) || after.Mode().Perm() != 0o600 {
		return fmt.Errorf("daemon: socket %s changed while its mode was set", l.path)
	}
	l.bound = after
	return nil
}

// Accept waits for the next connection.
func (l *Listener) Accept() (net.Conn, error) { return l.ul.Accept() }

// Addr is the socket's address.
func (l *Listener) Addr() net.Addr { return l.ul.Addr() }

// stopAccepting closes the socket to new connections; the socket file and
// the lock stay until Close.
func (l *Listener) stopAccepting() error {
	l.stopOnce.Do(func() {
		if l.ul != nil {
			l.stopErr = l.ul.Close()
		}
	})
	return l.stopErr
}

// Close stops accepting, removes the socket (only the one it bound, through
// the verified directory) and then releases the lock, so the next daemon
// starts on a clean directory. Every call returns what the first one did.
func (l *Listener) Close() error {
	l.closeOnce.Do(func() {
		errs := []error{l.stopAccepting()}
		if l.bound != nil {
			fi, err := l.root.Lstat(l.name)
			switch {
			case err == nil && os.SameFile(fi, l.bound):
				if err := l.root.Remove(l.name); err != nil {
					errs = append(errs, fmt.Errorf("daemon: removing %s: %w", l.path, err))
				}
			case err != nil && !errors.Is(err, fs.ErrNotExist):
				errs = append(errs, fmt.Errorf("daemon: socket %s: %w", l.path, err))
			}
		}
		errs = append(errs, l.release())
		l.closeErr = errors.Join(errs...)
	})
	return l.closeErr
}

// abort undoes a Listen that failed: the listener (left in place: a socket
// that is not where it was checked is not ours to remove), the lock, root.
func (l *Listener) abort() error {
	return errors.Join(l.stopAccepting(), l.release())
}

// release lets go of the lock and the directory.
func (l *Listener) release() error {
	var errs []error
	if l.lock != nil {
		if err := l.lock.Close(); err != nil { // closing it releases the flock
			errs = append(errs, fmt.Errorf("daemon: lock: %w", err))
		}
	}
	if err := l.root.Close(); err != nil {
		errs = append(errs, fmt.Errorf("daemon: socket directory: %w", err))
	}
	return errors.Join(errs...)
}

// openPrivateDir creates dir 0700 (its parent as needed) and opens it. The
// directory opened must be the real directory at dir (not a link: Lstat and
// the open name the same inode), owned by this user, with mode 0700. An
// existing directory is never chmodded: one that another user made in a
// writable parent between our look and our Mkdir fails the owner check, and
// one of ours with a wider mode is refused, not fixed. Only a directory this
// call created gets its mode fixed (the umask), through the opened handle.
func openPrivateDir(dir string) (*os.Root, error) {
	if err := os.MkdirAll(filepath.Dir(dir), 0o700); err != nil {
		return nil, fmt.Errorf("daemon: socket directory: %w", err)
	}
	created := true
	if err := os.Mkdir(dir, 0o700); err != nil {
		if !errors.Is(err, fs.ErrExist) {
			return nil, fmt.Errorf("daemon: socket directory: %w", err)
		}
		created = false
	}
	// A link there (a planted /tmp/orch-<uid>, say) is refused before it is
	// opened, so it is never followed; checkPrivateDir's same-inode check
	// catches one swapped in between this look and the open.
	if fi, err := os.Lstat(dir); err != nil {
		return nil, fmt.Errorf("daemon: socket directory: %w", err)
	} else if !fi.IsDir() {
		return nil, fmt.Errorf("daemon: socket directory %s is not a real directory", dir)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("daemon: socket directory: %w", err)
	}
	if err := checkPrivateDir(root, dir, created); err != nil {
		return nil, errors.Join(err, root.Close())
	}
	return root, nil
}

func checkPrivateDir(root *os.Root, dir string, created bool) error {
	opened, err := root.Stat(".")
	if err != nil {
		return fmt.Errorf("daemon: socket directory: %w", err)
	}
	named, err := os.Lstat(dir)
	if err != nil {
		return fmt.Errorf("daemon: socket directory: %w", err)
	}
	if !named.IsDir() || !os.SameFile(named, opened) {
		return fmt.Errorf("daemon: socket directory %s is not a real directory", dir)
	}
	st, ok := opened.Sys().(*syscall.Stat_t)
	if !ok {
		return fmt.Errorf("daemon: socket directory %s: no owner to check", dir)
	}
	if int(st.Uid) != os.Getuid() {
		return fmt.Errorf("daemon: socket directory %s belongs to another user", dir)
	}
	if perm := opened.Mode().Perm(); created && perm != 0o700 {
		if err := root.Chmod(".", 0o700); err != nil {
			return fmt.Errorf("daemon: socket directory mode: %w", err)
		}
		if opened, err = root.Stat("."); err != nil {
			return fmt.Errorf("daemon: socket directory: %w", err)
		}
	}
	if perm := opened.Mode().Perm(); perm != 0o700 {
		return fmt.Errorf("daemon: socket directory %s has mode %v, want 0700", dir, perm)
	}
	return nil
}

// ServeListener serves every connection l accepts until ctx ends or l fails,
// then, in this order: stops accepting, waits for the connections, ends the
// daemon's sessions, and closes l (which removes the socket and releases the
// lock last, so no second daemon starts while sessions are being ended). A
// session that cannot be ended, and a close that fails, are in the error.
//
// Every connection is checked by its peer's uid before anything is written
// to it: one from another OS user is closed (NFR-2). Before it accepts, the
// daemon writes its token to TokenPath of its home (auth.go), and each
// connection must present it before the HELLO: l holds the lock, so no
// other daemon writes that file meanwhile, and any client the daemon asks
// for the token reads this daemon's.
func (d *Daemon) ServeListener(ctx context.Context, l *Listener) error {
	return d.serveListener(ctx, l, func() {})
}

// serveListener is ServeListener that calls ready once the token is written,
// right before the first accept.
func (d *Daemon) serveListener(ctx context.Context, l *Listener, ready func()) error {
	if err := writeToken(TokenPath(d.home), d.token); err != nil {
		return errors.Join(fmt.Errorf("daemon: the clients' token: %w", err), d.Close(), l.Close())
	}
	d.startTelemetry()
	ready()
	err := d.serve(ctx, admitting{Listener: acceptOnly{l}, uid: os.Getuid(), peerUID: peerUID, logf: d.logf})
	return errors.Join(err, d.Close(), l.Close())
}

// acceptOnly is a Listener whose Close only stops accepting.
type acceptOnly struct{ *Listener }

func (a acceptOnly) Close() error { return a.stopAccepting() }

// serve accepts on ln until ctx ends, serving each connection that
// presents the token (authenticate) with ServeConn. An accept that fails is tried again after a backoff (a full
// file table must not end every session); only a listener closed under it
// ends the loop with an error. It closes ln and waits for every connection
// before it returns.
//
// It also ends, returning nil, once the daemon has been idle for
// d.idleAfter: no connection and no live session (arch 002, C4 *Lifetime*),
// and once daemon.shutdown has ended the sessions (C4 *Upgrade*).
func (d *Daemon) serve(ctx context.Context, ln net.Listener) error {
	var wg sync.WaitGroup
	defer wg.Wait()
	ctx, cancel := context.WithCancel(ctx) // ends every connection on return
	defer cancel()
	stop := context.AfterFunc(ctx, func() { _ = ln.Close() }) // its error is the caller's Close's
	defer stop()
	d.idle.start(d.clock, d.idleAfter, func() {
		d.logf("idle for %v with no client and no session: exiting", d.idleAfter)
		cancel()
	})
	defer d.idle.stop()
	// daemon.shutdown stops the accepts here; each connection ends itself
	// (ServeConn), so the one that asked still gets its answer.
	go func() {
		select {
		case <-d.shutdownCh:
			d.logf("daemon.shutdown: sessions ended, exiting")
			_ = ln.Close() // its error is the caller's Close's
		case <-ctx.Done():
		}
	}()
	var delay time.Duration
	for {
		nc, err := ln.Accept()
		if err != nil {
			if ctx.Err() != nil {
				return nil
			}
			if d.shuttingDown() {
				// Each connection ends itself (ServeConn); ending ctx now
				// would cut the answer to daemon.shutdown short.
				wg.Wait()
				return nil
			}
			if errors.Is(err, net.ErrClosed) {
				return fmt.Errorf("daemon: accept: %w", err)
			}
			delay = min(max(2*delay, 5*time.Millisecond), acceptBackoffMax)
			d.logf("accept: %v (trying again in %v)", err, delay)
			select {
			case <-d.after(delay):
				continue
			case <-ctx.Done():
				return nil
			}
		}
		delay = 0
		d.idle.addClients(1)
		wg.Add(1)
		go func() {
			defer wg.Done()
			defer d.idle.addClients(-1)
			if err := d.authenticate(ctx, nc); err != nil {
				_ = nc.Close() // refused: authenticate logged why
				return
			}
			if err := d.ServeConn(ctx, nc); err != nil {
				d.logf("%v", err)
			}
		}()
	}
}

// ServeConn serves one client on nc until either side closes it or ctx ends.
// The daemon sends its HELLO first, then reads the client's; only then do
// RPC and DATA frames flow. nc is trusted: a socket connection reaches it
// only after it presented the token (serve, authenticate); an in-process
// pipe (tests, sshx.PipeDialer) has no other end to check. It returns an error for a handshake that failed
// and for a connection that ended because the client broke the protocol.
func (d *Daemon) ServeConn(ctx context.Context, nc net.Conn) error {
	ch, err := d.hello(ctx, nc)
	if err != nil {
		_ = nc.Close() // the handshake failed; what closing says adds nothing
		return err
	}
	// A client of this build: the versions it does not need can go (gc.go).
	d.maybeCollectVersions(ch.Build)

	// The reader starts in NewConn; the gate holds it until the method table
	// is in place, so the client's first request never finds it empty.
	g := &gate{Conn: nc, open: make(chan struct{})}
	c := &conn{d: d, w: wire.NewConn(g, wire.Daemon), client: ch.Client, attached: map[string]*attachment{}}
	c.search = newConnSearch(c)
	table := c.handlers()
	if ch.Build != d.opts.Build {
		// Another build: only the frozen control set (control.go).
		table = c.mismatched(table, ch.Build)
	}
	for method, h := range table {
		c.w.Handle(method, h)
	}
	close(g.open)

	select {
	case <-c.w.Done():
	case <-ctx.Done():
		_ = c.w.Close() // shutting down: the transport's close error has no reader
	case <-d.shutdownCh:
		if c.asked() { // let its answer leave: the client hangs up on it
			select {
			case <-c.w.Done():
			case <-ctx.Done():
			case <-d.after(shutdownGrace):
			}
		}
		_ = c.w.Close() // the daemon is exiting: the close error has no reader
	}
	c.stopAll()
	c.search.end()
	d.leave(c.client, c.w)
	if err := c.w.Err(); err != nil && !wire.IsOffline(err) {
		return fmt.Errorf("daemon: connection: %w", err)
	}
	return nil
}

// hello exchanges HELLO on nc within d.helloTimeout. ctx ending closes nc,
// so a client that connects and says nothing never holds up a shutdown. It
// returns the client's HELLO.
func (d *Daemon) hello(ctx context.Context, nc net.Conn) (wire.ClientHello, error) {
	var ch wire.ClientHello
	if err := nc.SetDeadline(time.Now().Add(d.helloTimeout)); err != nil {
		return ch, fmt.Errorf("daemon: HELLO deadline: %w", err)
	}
	stop := context.AfterFunc(ctx, func() { _ = nc.Close() })
	err := wire.WriteHello(nc, d.serverHello())
	if err != nil {
		err = fmt.Errorf("daemon: HELLO: %w", err)
	} else if got, rerr := wire.ReadClientHello(nc); rerr != nil {
		err = fmt.Errorf("daemon: client HELLO: %w", rerr)
	} else {
		ch = got
	}
	if !stop() { // ctx ended: nc is closed, whatever the exchange said
		return ch, fmt.Errorf("daemon: HELLO: %w", ctx.Err())
	}
	if err != nil {
		return ch, err
	}
	if err := nc.SetDeadline(time.Time{}); err != nil {
		return ch, fmt.Errorf("daemon: HELLO deadline: %w", err)
	}
	return ch, nil
}

func (d *Daemon) serverHello() wire.ServerHello {
	return wire.ServerHello{
		Proto:   wire.ProtoV1,
		Orch:    d.opts.Version,
		Build:   d.opts.Build,
		PID:     os.Getpid(),
		Started: d.started.UTC().Format(time.RFC3339),
		Boot:    d.boot,
		OS:      runtime.GOOS,
		Arch:    runtime.GOARCH,
		Home:    d.home,
	}
}

// gate is a net.Conn whose reads wait until open is closed.
type gate struct {
	net.Conn
	open chan struct{}
}

func (g *gate) Read(p []byte) (int, error) {
	<-g.open
	return g.Conn.Read(p)
}
