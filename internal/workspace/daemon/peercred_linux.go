package daemon

import (
	"fmt"
	"net"

	"golang.org/x/sys/unix"
)

// socketPeerUID is the uid of the process on the other end of the unix
// socket c, from SO_PEERCRED (the credentials the kernel recorded when the
// peer connected).
func socketPeerUID(c net.Conn) (int, error) {
	uc, ok := c.(*net.UnixConn)
	if !ok {
		return -1, fmt.Errorf("daemon: peer uid: %T is not a unix socket", c)
	}
	raw, err := uc.SyscallConn()
	if err != nil {
		return -1, fmt.Errorf("daemon: peer uid: %w", err)
	}
	var cred *unix.Ucred
	var serr error
	if err := raw.Control(func(fd uintptr) {
		// #nosec G115 -- a file descriptor fits an int
		cred, serr = unix.GetsockoptUcred(int(fd), unix.SOL_SOCKET, unix.SO_PEERCRED)
	}); err != nil {
		return -1, fmt.Errorf("daemon: peer uid: %w", err)
	}
	if serr != nil {
		return -1, fmt.Errorf("daemon: peer uid (SO_PEERCRED): %w", serr)
	}
	return int(cred.Uid), nil
}
