package guard

import (
	"os"
	"sync/atomic"
)

var sandboxed atomic.Bool

// Sandbox marks this process as working on a project with dispatch.sandbox,
// whose refs and task folders an agent writes: its git reads objects as stored,
// a child process's too, and ReadOnly allows no transport.
func Sandbox(on bool) {
	sandboxed.Store(on)
	if on {
		_ = os.Setenv("GIT_NO_REPLACE_OBJECTS", "1")
	}
}

// ReadOnly is env (nil: the process's own) for a git that only reads. Under the sandbox a ref can name
// an object a partial clone lacks, and fetching it starts whatever the
// repository's settings say: such a read fails instead.
func ReadOnly(env []string) []string {
	if !sandboxed.Load() {
		return env
	}
	if env == nil {
		env = os.Environ()
	}
	return GitConfig(append(env, "GIT_ALLOW_PROTOCOL=none"), "core.fsmonitor", "false", "log.showSignature", "false")
}
