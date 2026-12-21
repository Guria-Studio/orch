package daemon

import (
	"os"
	"path/filepath"
	"time"

	"github.com/Guria-Studio/orch/internal/vcs"
	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/local"
)

// hostOptions is the daemon's local.Options: the one place they are built.
// Env is the login environment, probed once here (D22, FR-43): the daemon's
// own environment with the login shell's PATH and ~/.orch/bin/current first,
// plus ORCH_BIN; a shell that fails or hangs leaves the inherited PATH.
// Roots is the folder registry (folders.go): the only source of what the
// server admits, so files, git, search and terminals in a folder go through
// local.Admit over the folders the clients synced. onExit hears of every
// terminal whose command ended, attached or not, and onForget of every one
// the host no longer holds, so the daemon's registry follows the processes
// and the host's retention of ended sessions; onChatEnd hears of every
// conversation whose agent ended on its own (#819), as onExit does of a
// terminal.
func hostOptions(home string, roots local.Roots, onExit func(term string, exit workspace.TermExit), onForget func(term string), onChatEnd func(chat string)) local.Options {
	hostname, _ := os.Hostname()
	env := local.ProbeEnv(local.ProbeOptions{Home: home})
	return local.Options{
		Home:     home,
		Hostname: hostname,
		Env:      env,
		PRs:      local.NewPRLister(local.PRListerOptions{List: vcs.ListOpenPRs, Env: env, Clock: time.Now}),
		Roots:    roots,
		Clock:    time.Now,
		OnExit:   onExit,
		OnForget: onForget,
		// A conversation whose agent died leaves sessions.list and the idle
		// count (Daemon.chatEnded).
		OnChatEnd: onChatEnd,
		// An exit handed to an attachment is let go only once its term.exit
		// was sent (attachment.exited); until then it stays attachable.
		KeepHanded: true,
		// D18: the server trash is per filesystem, always a rename, indexed
		// in ~/.orch/trash/index.jsonl (local/trash.go).
		TrashDir:       filepath.Join(home, ".orch", "trash"),
		PerVolumeTrash: true,
	}
}
