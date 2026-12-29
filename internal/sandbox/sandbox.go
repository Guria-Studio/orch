// Package sandbox confines a dispatched agent's filesystem access to what its
// task needs (dispatch.sandbox, #481): read-write its worktree, the project's
// database directory, the git directory its commits land in, /tmp and its own
// CLI's config; read-only the system and the toolchains on PATH; nothing else
// in $HOME — not ~/.ssh, not another project, not another task's worktree,
// never ~/.orch/run (the workspace daemon's token).
//
// The mechanism is Landlock, Linux only. A Landlock ruleset binds the process
// that applies it and every child it forks, and cannot be lifted, so it is
// applied in a launcher rather than in orch: the engine spawns
// `orch sandbox-exec --rw … --ro … -- <cli> <args>`, which restricts itself
// and then execs the CLI in its place (Wrap, Exec). The process group, the
// log file descriptors and the timeout the engine set up all carry over the
// exec unchanged.
//
// Policy building (For) is pure, so the path list is pinned by unit tests;
// applying it is in sandbox_linux.go.
package sandbox

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/Guria-Studio/orch/internal/model"
)

// Command is the hidden subcommand the launcher runs as.
const Command = "sandbox-exec"

// MinABI is the oldest Landlock ABI the sandbox runs on. ABI 1 (Linux 5.13 to
// 5.18) cannot grant renaming a file across directories, which git does on
// every commit (an object moves from a temporary name into objects/xx/);
// go-landlock's best-effort mode then turns the whole ruleset into a no-op
// rather than break that. A sandbox that silently confines nothing is worse
// than none, so ABI 1 is refused like a kernel without Landlock.
const MinABI = 2

// Policy is what a sandboxed agent may touch. A path covers everything
// beneath it; a file path covers that file. Paths that do not exist when the
// launcher starts are skipped.
type Policy struct {
	RW []string
	RO []string
	// NoLink are writable folders where no symbolic link may be made: the
	// parts of the git directory a commit writes.
	NoLink []string
	// Covering are the writable paths left out because they would have made
	// the rest of the git directory writable. It is not passed on.
	Covering []string
}

// Options are the facts For needs about one dispatch.
type Options struct {
	// Backend picks which CLI's config directories are writable.
	Backend model.Backend
	// Workdir is the task's worktree (the project root without worktree mode).
	Workdir string
	// GitDir is the repository's common git directory, read-only but for what
	// a commit writes; WorktreeDir is the task's own folder under it.
	GitDir, WorktreeDir string
	// Writable are other directories the agent must write: the database
	// directory `orch done` writes.
	Writable []string
	// Readable are other paths it must read: the project root (config.yaml,
	// .claude/settings.json), the prompt's directory, orch's own binary.
	Readable []string
	// Home is $HOME; PathEnv is $PATH; TempDir is os.TempDir().
	Home, PathEnv, TempDir string
}

// systemRO is the base system every CLI and toolchain reads. /run holds the
// resolver's resolv.conf on systemd hosts; /sys is read by node and go.
var systemRO = []string{
	"/usr", "/bin", "/sbin", "/lib", "/lib32", "/lib64", "/libx32", "/etc", "/opt",
	"/sys", "/run", "/dev", "/nix", "/snap", "/home/linuxbrew",
}

// systemRW is scratch space and the device files programs open for writing.
// /proc is writable because codex's own bwrap sandbox writes its uid_map
// there; Landlock still refuses /proc/<pid> of any process outside the
// sandbox (it goes through the ptrace check), so another process's environ
// stays unreadable.
var systemRW = []string{
	"/tmp", "/var/tmp", "/proc", "/dev/null", "/dev/zero", "/dev/full", "/dev/tty", "/dev/pts", "/dev/shm",
}

// homeRO are $HOME paths every agent reads: git's identity for its commits,
// the shared skills directory (~/.agents/skills), and the usual per-user
// toolchain roots (~/.local/bin and the installs it links to, ~/go's module
// cache).
var homeRO = []string{".gitconfig", ".config/git", ".agents", ".local", "go"}

// homeRW are $HOME caches every toolchain writes (go build, npm, pnpm, pip).
var homeRW = []string{".cache", ".npm"}

// cliRW is each CLI's own config, credentials and session state, relative to
// $HOME. Only the dispatched CLI's are opened, so a claude agent cannot read
// codex's auth.json.
var cliRW = map[model.Backend][]string{
	model.BackendClaude:   {".claude", ".claude.json"},
	model.BackendCodex:    {".codex"},
	model.BackendOpencode: {".config/opencode", ".local/share/opencode", ".local/state/opencode"},
	model.BackendGemini:   {".gemini"},
	// agy keeps its settings under ~/.gemini/antigravity-cli.
	model.BackendAgy:  {".gemini"},
	model.BackendMuse: {".local/share/muse", ".config/muse"},
	model.BackendPi:   {".pi"},
}

// For builds the policy of one dispatch.
//
// Every directory on PATH is readable, and so is the parent of one named bin
// (~/.nvm/versions/node/vX/bin's node_modules live beside it). A path that is
// $HOME itself or above it is dropped whatever asked for it — a PATH entry
// like ~/bin must not open the whole home directory — and so is anything
// relative.
func For(o Options) Policy {
	home := filepath.Clean(o.Home)
	var rw, ro []string
	rw = append(rw, o.Workdir)
	rw = append(rw, o.Writable...)
	rw = append(rw, systemRW...)
	if o.TempDir != "" {
		rw = append(rw, o.TempDir)
	}
	ro = append(ro, systemRO...)
	ro = append(ro, o.Readable...)
	if o.Home != "" {
		for _, p := range homeRW {
			rw = append(rw, filepath.Join(home, p))
		}
		for _, p := range cliRW[o.Backend] {
			rw = append(rw, filepath.Join(home, p))
		}
		for _, p := range homeRO {
			ro = append(ro, filepath.Join(home, p))
		}
	}
	for _, dir := range filepath.SplitList(o.PathEnv) {
		ro = append(ro, dir)
		if filepath.Base(dir) == "bin" {
			ro = append(ro, filepath.Dir(dir))
		}
	}
	if o.GitDir == "" {
		return Policy{RW: clean(rw, home), RO: clean(ro, home)}
	}
	ro = append(ro, o.GitDir)
	p := Policy{RO: clean(ro, home)}
	git := resolve(o.GitDir)
	for _, path := range clean(rw, home) {
		if at := resolve(path); isWithin(at, git) || isWithin(git, at) {
			p.Covering = append(p.Covering, path)
		} else {
			p.RW = append(p.RW, path)
		}
	}
	var own []string
	for _, name := range GitWrites {
		own = append(own, filepath.Join(o.GitDir, name))
	}
	p.NoLink = clean(append(own, o.WorktreeDir), home)
	return p
}

// GitWrites are the folders of the common git directory an agent writes.
var GitWrites = []string{"objects", "refs", "logs", "lfs", "reftable"}

// privateHome are $HOME paths no policy may open, whatever asked for them
// (a PATH entry, sandbox_allow): ~/.orch/run holds the token that lets a
// process drive the remote workspace daemon, which runs unconfined
// (internal/workspace/daemon, TokenPath), and the two personal files say what
// may be sent or run in the person's name (internal/approvals). ~/.orch/ocr is
// orch's own OCR_HOME: its key, or the command that gives it, and the code of a
// review under way. ~/.orch/judge.json holds the judge's keys, and
// ~/.orch/credentials orch cloud's. ~/.orch/telemetry.json is the person's
// telemetry choice and ~/.orch/telemetry what waits to be sent. A rule on one,
// on anything inside it or on a directory above it (~/.orch) is dropped;
// Landlock has no deny rule, so it must never be covered at all.
var privateHome = []string{".orch/run", ".orch/approvals.json", ".orch/claude-grants.json", ".orch/hooks.yaml", ".orch/ocr", ".orch/judge.json", ".orch/credentials", ".orch/telemetry.json", ".orch/telemetry"}

// shared are $HOME folders a policy may open what is inside of, one by one,
// and never themselves: ~/.orch/acp-run holds the folder each attempt's
// package runner starts in, and one attempt must not write another's.
var shared = []string{".orch/acp-run"}

// clean drops empty, relative and too-wide paths and duplicates, keeping the
// first occurrence's order so the argv is stable.
func clean(paths []string, home string) []string {
	seen := map[string]bool{}
	var out []string
	for _, p := range paths {
		if p == "" || !filepath.IsAbs(p) {
			continue
		}
		p = filepath.Clean(p)
		// The launcher follows a symlink when it opens a rule's path, so
		// where it leads counts as much as its name.
		if seen[p] || forbidden(p, home) || forbidden(resolve(p), resolve(home)) {
			continue
		}
		seen[p] = true
		out = append(out, p)
	}
	return out
}

// forbidden reports whether no policy may hold a rule on p.
func forbidden(p, home string) bool {
	return p == "/" || (home != "" && home != "/" && isWithin(home, p)) || private(p, home)
}

// resolve follows the symlinks of p, including those of the folders above a
// part that does not exist yet and a symlink that leads nowhere yet.
func resolve(p string) string { return follow(p, 40) }

func follow(p string, links int) string {
	if real, err := filepath.EvalSymlinks(p); err == nil {
		return real
	}
	parent := filepath.Dir(p)
	if parent == p || links == 0 {
		return p
	}
	if to, err := os.Readlink(p); err == nil {
		if !filepath.IsAbs(to) {
			to = filepath.Join(follow(parent, links-1), to)
		}
		return follow(to, links-1)
	}
	return filepath.Join(follow(parent, links-1), filepath.Base(p))
}

// private reports whether a rule on p would reach one of privateHome: p is
// one of them, inside one, or above one, by the name they have under home or
// by where that leads (a dotfiles folder behind ~/.orch).
func private(p, home string) bool {
	if home == "" || home == "/" {
		return false
	}
	for _, rel := range shared {
		named := filepath.Join(home, rel)
		if isWithin(named, p) || isWithin(resolve(named), p) {
			return true
		}
	}
	for _, rel := range privateHome {
		named := filepath.Join(home, rel)
		for _, dir := range []string{named, resolve(named)} {
			if isWithin(p, dir) || isWithin(dir, p) {
				return true
			}
		}
	}
	return false
}

// isWithin reports whether path is dir or below it.
func isWithin(path, dir string) bool {
	return path == dir || strings.HasPrefix(path, dir+string(filepath.Separator))
}

// Wrap is argv run through the launcher at self (orch's own binary).
func Wrap(self string, p Policy, argv []string) []string {
	out := []string{self, Command}
	for _, d := range p.RW {
		out = append(out, "--rw", d)
	}
	for _, d := range p.NoLink {
		out = append(out, "--rw-nolink", d)
	}
	for _, d := range p.RO {
		out = append(out, "--ro", d)
	}
	out = append(out, "--")
	return append(out, argv...)
}
