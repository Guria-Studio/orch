package daemon

import (
	"os"
	"time"

	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/local"
)

// hostOptions is the daemon's local.Options: the one place they are built.
// Env stays nil (the daemon's own environment) until F5.4.T3 and F6 fill it;
// Roots stays nil until F6.1's folder registry, so the server admits nothing
// but home (handlers_term.go). onExit hears of every terminal whose command
// ended, attached or not, so the daemon's registry follows the processes.
func hostOptions(home string, onExit func(term string, exit workspace.TermExit)) local.Options {
	hostname, _ := os.Hostname()
	return local.Options{
		Home:     home,
		Hostname: hostname,
		Env:      nil,
		Clock:    time.Now,
		OnExit:   onExit,
	}
}
