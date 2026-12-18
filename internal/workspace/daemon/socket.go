package daemon

import (
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"strconv"
)

// maxSocketPath is the longest socket path the daemon binds at home. A unix
// socket's path must fit sun_path, 104 bytes on macOS (108 on Linux); past
// 100 the socket goes to the short fallback directory instead (arch 002, C4).
const maxSocketPath = 100

// fallbackBase is where the fallback directory orch-<uid> is made. Tests
// point it at a temp directory so they never touch the real /tmp/orch-<uid>.
var fallbackBase = "/tmp"

// SocketPath is this user's daemon socket for home: home/.orch/run/ws.sock,
// or /tmp/orch-<uid>/ws.sock when that path is longer than 100 bytes. Serve
// listens on it and attach dials it; Listen checks whichever directory it
// names (created 0700, a real directory of this uid, never a link).
func SocketPath(home string) string {
	return socketPath(home, fallbackBase, os.Getuid())
}

func socketPath(home, base string, uid int) string {
	p := filepath.Join(home, ".orch", "run", "ws.sock")
	if len(p) <= maxSocketPath {
		return p
	}
	return filepath.Join(base, "orch-"+strconv.Itoa(uid), "ws.sock")
}

// peerUID is the uid of the process on the other end of an accepted
// connection (SO_PEERCRED on Linux, LOCAL_PEERCRED on macOS). It is a seam:
// a test swaps it to present another user's uid without root.
var peerUID func(net.Conn) (int, error) = socketPeerUID

// resolveHome is home, or the OS user's home when it is "".
func resolveHome(home string) (string, error) {
	if home != "" {
		return home, nil
	}
	h, err := os.UserHomeDir()
	if err != nil {
		return "", fmt.Errorf("daemon: home: %w", err)
	}
	return h, nil
}

// admitting is a listener that hands on only connections from this OS user:
// one whose peer uid is another user's, or cannot be read, is closed before
// the daemon writes a byte to it (NFR-2). The socket's 0600 mode already
// keeps other users out; this is the check that does not depend on it.
type admitting struct {
	net.Listener
	uid     int
	peerUID func(net.Conn) (int, error)
	logf    func(format string, args ...any)
}

func (a admitting) Accept() (net.Conn, error) {
	for {
		nc, err := a.Listener.Accept()
		if err != nil {
			return nil, err
		}
		uid, err := a.peerUID(nc)
		if err == nil && uid == a.uid {
			return nc, nil
		}
		if err == nil {
			err = errors.New("uid " + strconv.Itoa(uid) + " is not this user's (" + strconv.Itoa(a.uid) + ")")
		}
		// Logged before the close, so whoever sees the connection end can
		// already find why in the log.
		a.logf("refused a connection: %v", err)
		_ = nc.Close() // refused: nothing was said on it, nothing to report
	}
}
