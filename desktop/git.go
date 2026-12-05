package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// Git is the service behind the Source Control panel and the diff tab: the
// working tree's changes, a file's diff, stage / unstage (a file or a single
// hunk), discard with a confirmation, and commit. It runs the system `git`,
// always as an argv (never a shell string), through one injectable runner.
//
// What it does NOT do, on purpose: push, pull, fetch, switch or create
// branches, stash, history, blame, conflict resolution, amend, rebase. And
// nothing destructive that rewrites history or the working tree wholesale:
// checkGitArgs refuses `reset --hard`, `--force`, `--no-verify`, `--amend`,
// `commit -a`... before any command is run, whatever the caller asked for.
type Git struct {
	projects *Projects
	// run runs git; tests replace it to count or record calls.
	run func(ctx context.Context, c gitCall) (gitOut, error)
	now func() time.Time
	// trash moves an untracked file to the Trash (Files.Trash); tests swap it.
	trash func(root, rel string) error

	mu       sync.Mutex
	writes   map[string]*sync.Mutex // per root: one write at a time
	statuses map[string]*sync.Mutex // per root: concurrent Status calls share one run
	cache    map[string]cachedStatus
	tokens   map[string]pendingDiscard
}

func newGit(p *Projects) *Git {
	f := &Files{projects: p}
	return &Git{
		projects: p,
		run:      runGit,
		now:      time.Now,
		trash:    f.Trash,
		writes:   map[string]*sync.Mutex{},
		statuses: map[string]*sync.Mutex{},
		cache:    map[string]cachedStatus{},
		tokens:   map[string]pendingDiscard{},
	}
}

func (g *Git) files() *Files { return &Files{projects: g.projects} }

const (
	gitReadTimeout   = 10 * time.Second
	gitWriteTimeout  = 30 * time.Second
	gitCommitTimeout = 2 * time.Minute // a pre-commit hook may run the tests
	gitStatusMax     = 8 << 20
	maxDiffBytes     = 1 << 20 // a diff past this is not rendered
	maxHunkLines     = 5000    // lines kept per hunk
	maxUntracked     = 5000    // untracked entries listed
	maxCommitMessage = 64 << 10
	maxGitPaths      = 5000
	statusTTL        = 300 * time.Millisecond // Status is called on every window event: calls this close share one answer
	discardTokenTTL  = 60 * time.Second
)

// ---- model ----

// GitChange is one changed path. A file with both staged and unstaged edits is
// listed once in Staged and once in Changes.
type GitChange struct {
	Path     string `json:"path"`
	OrigPath string `json:"origPath,omitempty"` // renames and copies: where it came from
	// added | modified | deleted | renamed | copied | typechange | untracked | conflicted
	Status string `json:"status"`
	Staged bool   `json:"staged"`
}

// GitStatus is the working tree's state. A folder that is not a repository has
// IsRepo false and no Error.
type GitStatus struct {
	IsRepo     bool        `json:"isRepo"`
	Branch     string      `json:"branch"`
	Detached   bool        `json:"detached"`
	Head       string      `json:"head"` // short hash of HEAD, "" before the first commit
	Ahead      int         `json:"ahead"`
	Behind     int         `json:"behind"`
	HasCommits bool        `json:"hasCommits"`
	Staged     []GitChange `json:"staged"`
	Changes    []GitChange `json:"changes"`
	Untracked  []GitChange `json:"untracked"`
	Conflicted []GitChange `json:"conflicted"`
	Truncated  bool        `json:"truncated"` // the untracked list was cut at 5000
	GitMissing bool        `json:"gitMissing"`
	Error      string      `json:"error"`
	// ErrorCode says Error for the page to translate (coded.go); "" when the
	// text is git's own or has no code.
	ErrorCode string `json:"errorCode,omitempty"`
}

func emptyStatus() GitStatus {
	return GitStatus{Staged: []GitChange{}, Changes: []GitChange{}, Untracked: []GitChange{}, Conflicted: []GitChange{}}
}

// GitLine is one line of a hunk. OldNo / NewNo are 0 where the line has none.
type GitLine struct {
	Kind  string `json:"kind"` // context | add | del | meta
	OldNo int    `json:"oldNo"`
	NewNo int    `json:"newNo"`
	Text  string `json:"text"`
}

// GitHunk is one @@ block.
type GitHunk struct {
	Header   string    `json:"header"`
	OldStart int       `json:"oldStart"`
	OldLines int       `json:"oldLines"`
	NewStart int       `json:"newStart"`
	NewLines int       `json:"newLines"`
	Lines    []GitLine `json:"lines"`
	raw      string    // the hunk exactly as git printed it, for rebuilding a patch
}

// GitDiff is one file's diff. DiffHash must be echoed by StageHunk /
// UnstageHunk: it changes when the file's diff does.
type GitDiff struct {
	Path        string    `json:"path"`
	OrigPath    string    `json:"origPath,omitempty"`
	Status      string    `json:"status"`
	Staged      bool      `json:"staged"`
	Binary      bool      `json:"binary"`
	TooLarge    bool      `json:"tooLarge"`
	Truncated   bool      `json:"truncated"`
	Hunks       []GitHunk `json:"hunks"`
	PatchHeader string    `json:"patchHeader"` // git's header lines before the first hunk (modes, renames...)
	DiffHash    string    `json:"diffHash"`
	Context     int       `json:"context"`
	Added       int       `json:"added"`
	Deleted     int       `json:"deleted"`
}

// GitCommitResult is what Commit reports; failures are values, not errors, so
// the panel can show the hook's output beside the reason.
type GitCommitResult struct {
	OK      bool   `json:"ok"`
	Hash    string `json:"hash"`
	Summary string `json:"summary"`
	Error   string `json:"error"`
	// ErrorCode and ErrorParams say Error for the page to translate
	// (coded.go); empty when Error has no code.
	ErrorCode   string            `json:"errorCode,omitempty"`
	ErrorParams map[string]string `json:"errorParams,omitempty"`
	HookOutput  string            `json:"hookOutput"`
}

// DiscardFacts is what the confirmation dialog shows, and the token that
// proves it was shown.
type DiscardFacts struct {
	Root    string `json:"root"`
	Path    string `json:"path"`
	Status  string `json:"status"`
	Summary string `json:"summary"`
	// SummaryCode says Summary for the page to translate (coded.go); the
	// counts it embeds are Added and Deleted.
	SummaryCode string    `json:"summaryCode"`
	Added       int       `json:"added"`
	Deleted     int       `json:"deleted"`
	Token       string    `json:"token"`
	ExpiresAt   time.Time `json:"expiresAt"`
}

type pendingDiscard struct {
	root, path, fingerprint string
	expires                 time.Time
}

type cachedStatus struct {
	at time.Time
	st GitStatus
}

// ---- running git ----

type gitCall struct {
	Dir     string
	Args    []string
	Stdin   []byte
	Timeout time.Duration
	MaxOut  int // stdout bytes kept; past it the process is stopped and Capped is set
	// OnOut, when set, receives stdout as it arrives instead of it being kept
	// in gitOut.Stdout. MaxOut still counts every byte: OnOut never sees more
	// than MaxOut in all. The slice is only valid during the call.
	OnOut func([]byte)
}

type gitOut struct {
	Stdout, Stderr []byte
	Code           int
	Capped         bool
}

// errFileConflicted and errDiffChanged are said by more than one action.
var (
	errFileConflicted = codedErr("git.file_conflicted", "this file has merge conflicts; resolve them outside orch")
	errDiffChanged    = codedErr("git.diff_changed", "diff changed, refresh")
)

var errGitMissing = codedErr("git.missing", "git was not found on your PATH. Install it (macOS: `xcode-select --install` or `brew install git`) and reopen orch")

// keepGitEnv are the GIT_* variables passed on: where git's own config lives
// (tests point them at nothing) and who the commit is by.
var keepGitEnv = map[string]bool{
	"GIT_CONFIG_GLOBAL": true, "GIT_CONFIG_SYSTEM": true, "GIT_CONFIG_NOSYSTEM": true,
	"GIT_AUTHOR_NAME": true, "GIT_AUTHOR_EMAIL": true, "GIT_AUTHOR_DATE": true,
	"GIT_COMMITTER_NAME": true, "GIT_COMMITTER_EMAIL": true, "GIT_COMMITTER_DATE": true,
}

// gitEnv is the environment git runs in. Every other GIT_* variable is dropped
// (GIT_DIR, GIT_EXTERNAL_DIFF, GIT_INDEX_FILE, GIT_PAGER... would redirect or
// run something), then: no prompts for credentials, no optional locks (a
// status must not touch the index), messages in English so failures can be
// recognised.
func gitEnv(environ []string) []string {
	out := make([]string, 0, len(environ)+3)
	for _, kv := range environ {
		k, _, _ := strings.Cut(kv, "=")
		if (strings.HasPrefix(k, "GIT_") && !keepGitEnv[k]) || k == "LC_ALL" {
			continue
		}
		out = append(out, kv)
	}
	return append(out, "GIT_TERMINAL_PROMPT=0", "GIT_OPTIONAL_LOCKS=0", "LC_ALL=C")
}

// capBuf keeps the first max bytes written and stops the process after that.
// With onOut set it hands those bytes on instead of keeping them.
type capBuf struct {
	b      bytes.Buffer
	n      int // bytes accepted so far
	max    int
	capped bool
	stop   context.CancelFunc
	onOut  func([]byte)
}

func (c *capBuf) keep(p []byte) {
	if len(p) == 0 {
		return
	}
	c.n += len(p)
	if c.onOut != nil {
		c.onOut(p)
		return
	}
	c.b.Write(p)
}

func (c *capBuf) Write(p []byte) (int, error) {
	if room := c.max - c.n; len(p) > room {
		c.keep(p[:max(room, 0)])
		if !c.capped {
			c.capped = true
			if c.stop != nil {
				c.stop()
			}
		}
		return len(p), nil
	}
	c.keep(p)
	return len(p), nil
}

// runGit is the real runner: the git on PATH (the app merges the login
// shell's PATH at start), no shell, a deadline, bounded output.
func runGit(ctx context.Context, c gitCall) (gitOut, error) {
	bin, err := exec.LookPath("git")
	if err != nil {
		return gitOut{}, errGitMissing
	}
	ctx, cancel := context.WithTimeout(ctx, c.Timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, c.Args...) // #nosec G204 -- fixed binary; every argument is one argv element; checkGitArgs vets the subcommand and flags
	cmd.Dir = c.Dir
	cmd.Env = gitEnv(os.Environ())
	if c.Stdin != nil {
		cmd.Stdin = bytes.NewReader(c.Stdin)
	}
	stdout := &capBuf{max: c.MaxOut, stop: cancel, onOut: c.OnOut}
	stderr := &capBuf{max: 64 << 10}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	cmd.WaitDelay = 2 * time.Second
	err = cmd.Run()
	out := gitOut{Stdout: stdout.b.Bytes(), Stderr: stderr.b.Bytes(), Capped: stdout.capped}
	if stdout.capped {
		return out, nil // stopped by us on purpose
	}
	var ee *exec.ExitError
	switch {
	case errors.As(err, &ee):
		out.Code = ee.ExitCode()
		return out, nil
	case errors.Is(ctx.Err(), context.DeadlineExceeded):
		return out, codedErr("git.timeout", "git took too long and was stopped")
	}
	return out, err
}

var gitSubcommands = map[string]bool{
	"status": true, "diff": true, "log": true, "rev-parse": true,
	"add": true, "restore": true, "rm": true, "reset": true, "apply": true, "commit": true,
	"grep": true, "ls-files": true, "show": true, "merge-base": true,
}

// gitWrites are the subcommands that change the index or the working tree:
// they never run with read set (the read hardening is not theirs).
var gitWrites = map[string]bool{"add": true, "restore": true, "rm": true, "reset": true, "apply": true, "commit": true}

// gitReadFlags is the flag allow-list of each hardened read (C3 of
// docs/arch/001-ide-navigation-and-task-review.md). A flag not listed is
// refused; merge-base takes none. grep's patterns come from stdin with the
// single token "-f-", so a query like "-p" is data, never a flag. ls-files
// takes one --exclude, the fixed pattern that keeps node_modules out of the
// task diff's untracked files (never a pattern from elsewhere, never a file).
var gitReadFlags = map[string]map[string]bool{
	"ls-files": {"--cached": true, "--others": true, "--exclude-standard": true, "-z": true, "--exclude=node_modules/": true},
	"grep": {
		"--fixed-strings": true, "--ignore-case": true, "--untracked": true, "-I": true, "--null": true,
		"--line-number": true, "--full-name": true, "--no-column": true, "--no-color": true, "-f-": true,
	},
	"show":       {"--no-textconv": true, "--no-ext-diff": true, "--no-color": true},
	"merge-base": {},
}

var gitThreadsFlag = regexp.MustCompile(`^--threads=[0-9]+$`)

// refusedReadFlag says why a flag must never reach a hardened read, or "" when
// it is not one of those. Defence in depth: the allow-list refuses them too.
func refusedReadFlag(a string) string {
	switch {
	case a == "--output" || strings.HasPrefix(a, "--output="):
		return "writes a file"
	case strings.HasPrefix(a, "-O") || a == "--open-files-in-pager" || strings.HasPrefix(a, "--open-files-in-pager="):
		return "runs a program"
	case a == "--no-index" || a == "--no-exclude-standard":
		return "reads outside the repository's rules"
	case a == "--textconv" || a == "--ext-diff":
		return "runs a program from the repository's config"
	case strings.HasPrefix(a, "-f") && len(a) > 2 && a != "-f-" && !strings.HasPrefix(a, "--"):
		return "reads patterns from a file"
	}
	return ""
}

// deniedGitFlags are refused for any subcommand: they discard work, skip hooks,
// rewrite history or stage everything behind the user's back.
var deniedGitFlags = map[string]bool{
	"--hard": true, "--merge": true, "--keep": true,
	"--force": true, "-f": true, "--force-with-lease": true,
	"--no-verify": true, "--amend": true, "--allow-empty": true,
	"--all": true, "-a": true, "--interactive": true, "-i": true, "--patch": true, "-p": true,
	"--edit": true, "-e": true,
}

// checkGitArgs is the last line of defence: whatever a bug upstream builds,
// only the few subcommands this service needs run, and never with a flag that
// is destructive or rewrites history. reset must be --mixed (the index only),
// rm must be --cached (the working tree is never touched), restore must name
// what it restores. Flags are those before a lone "--".
func checkGitArgs(args []string) error {
	if len(args) == 0 || !gitSubcommands[args[0]] {
		return fmt.Errorf("git %v is not something orch runs", args)
	}
	sub := args[0]
	flags := args[1:]
	if i := slices.Index(flags, "--"); i >= 0 {
		flags = flags[:i]
	}
	for _, a := range flags {
		if deniedGitFlags[a] || (sub == "commit" && a == "-n") {
			return fmt.Errorf("git %s %s is not allowed here", sub, a)
		}
	}
	if allowed, isRead := gitReadFlags[sub]; isRead {
		for _, a := range flags {
			if !strings.HasPrefix(a, "-") {
				continue // a revision, "<sha>:<path>" or pathspec, not a flag
			}
			if why := refusedReadFlag(a); why != "" {
				return fmt.Errorf("git %s %s is never run here: it %s", sub, a, why)
			}
			if !allowed[a] && (sub != "grep" || !gitThreadsFlag.MatchString(a)) {
				return fmt.Errorf("git %s %s is not allowed here", sub, a)
			}
		}
	}
	switch sub {
	case "reset":
		if !slices.Contains(flags, "--mixed") {
			return errors.New("git reset only runs as --mixed here")
		}
	case "rm":
		if !slices.Contains(flags, "--cached") {
			return errors.New("git rm only runs as --cached here")
		}
	case "restore":
		if !slices.Contains(flags, "--staged") && !slices.Contains(flags, "--worktree") {
			return errors.New("git restore must say --staged or --worktree")
		}
		if slices.Contains(flags, "--source") || slices.ContainsFunc(flags, func(a string) bool { return strings.HasPrefix(a, "--source=") }) {
			return errors.New("git restore --source is not allowed here")
		}
	}
	return nil
}

// git runs one command in root. Global options come first:
//
//	--no-pager, -c color.ui=false   deterministic text
//	--literal-pathspecs             a file called "a*.txt" is that file, not a glob; ":(top)x" is a name
//	-c core.fsmonitor=false         core.fsmonitor names a program git runs on status/diff/add; a cloned repo
//	                                can set it in its own .git/config, so opening a hostile repo in the panel
//	                                would run its code
//
// and, for reads only (they must neither run nor write anything):
//
//	--no-optional-locks             status does not refresh the index (no write, no post-index-change hook)
//	-c diff.external=               an external diff driver is a program from the repo's config
//
// Read commands also pass --no-ext-diff and --no-textconv themselves (see
// diffArgs): textconv drivers are programs from the repo's config too.
// Not neutralised, because they are how real repos work (LFS, git-crypt): clean
// and smudge filters named by .gitattributes + config run when a file is hashed
// or restored. That is the trust you give any editor that opens a repo; a
// hostile repo should be opened in a sandbox, not here.
// Commit and the writes run hooks as git does: the user's repo, the user's hooks.
func (g *Git) git(root string, read bool, timeout time.Duration, maxOut int, stdin []byte, args ...string) (gitOut, error) {
	return g.gitCtx(context.Background(), root, read, timeout, maxOut, stdin, nil, args...)
}

// gitCtx is git with a context and an optional stdout stream (gitCall.OnOut).
// Cancelling ctx kills the process (exec.CommandContext in runGit). A write
// subcommand never runs as a read, and the hardened reads of gitReadFlags
// never run without the read hardening.
func (g *Git) gitCtx(ctx context.Context, root string, read bool, timeout time.Duration, maxOut int, stdin []byte, onOut func([]byte), args ...string) (gitOut, error) {
	if err := checkGitArgs(args); err != nil {
		return gitOut{}, err
	}
	if _, hardened := gitReadFlags[args[0]]; hardened && !read {
		return gitOut{}, fmt.Errorf("git %s only runs as a read", args[0])
	}
	if read && gitWrites[args[0]] {
		return gitOut{}, fmt.Errorf("git %s is a write, not a read", args[0])
	}
	full := []string{"--no-pager", "--literal-pathspecs", "-c", "core.fsmonitor=false", "-c", "color.ui=false"}
	if read {
		full = append(full, "--no-optional-locks", "-c", "diff.external=")
	}
	full = append(full, args...)
	return g.run(ctx, gitCall{Dir: root, Args: full, Stdin: stdin, Timeout: timeout, MaxOut: maxOut, OnOut: onOut})
}

func (g *Git) gitRead(root string, args ...string) (gitOut, error) {
	return g.git(root, true, gitReadTimeout, gitStatusMax, nil, args...)
}

func failure(o gitOut) string {
	msg := strings.TrimSpace(string(o.Stderr))
	if msg == "" {
		msg = strings.TrimSpace(string(o.Stdout))
	}
	if r := []rune(msg); len(r) > 400 {
		msg = string(r[:400]) + "…"
	}
	if msg == "" {
		msg = "git exited with status " + strconv.Itoa(o.Code)
	}
	return msg
}

// ---- paths ----

// gitRelPath is rel as a repo-relative slash path: not empty, no NUL, not
// absolute, never leaving the folder with "..", not starting with "-" (it
// would read as an option if it ever lost its "--"), and not inside .git.
func gitRelPath(rel string) (string, error) {
	if rel == "" {
		return "", errors.New("the path is empty")
	}
	if strings.HasPrefix(rel, "-") {
		return "", fmt.Errorf("%q starts with \"-\"; use Stage all for such a file", rel)
	}
	c, err := cleanRel(rel, false)
	if err != nil {
		return "", err
	}
	if strings.HasPrefix(c, "-") {
		return "", fmt.Errorf("%q starts with \"-\"", rel)
	}
	if first, _, _ := strings.Cut(c, "/"); strings.EqualFold(first, ".git") {
		return "", errors.New("paths inside .git are not part of the working tree")
	}
	return c, nil
}

// containedIn reports an error when rel, or the part of it that exists, would
// resolve outside r (a symlinked folder pointing out). The last element may be
// a symlink or missing (a deleted file): it is the entry itself git acts on.
func containedIn(r *os.Root, rel string) error {
	for p := rel; ; p = path.Dir(p) {
		_, err := r.Lstat(p)
		switch {
		case err == nil:
			return nil
		case errors.Is(err, os.ErrNotExist):
			if p == "." || path.Dir(p) == p {
				return nil
			}
		default:
			return fmt.Errorf("%s is outside the folder", rel)
		}
	}
}

// openPath validates root (a folder the person added) and one path in it.
// The caller closes the returned Root.
func (g *Git) openPath(root, rel string) (*os.Root, string, error) {
	c, err := gitRelPath(rel)
	if err != nil {
		return nil, "", err
	}
	r, err := g.files().open(root)
	if err != nil {
		return nil, "", err
	}
	if err := containedIn(r, c); err != nil {
		_ = r.Close()
		return nil, "", err
	}
	return r, c, nil
}

func (g *Git) cleanPaths(root string, rels []string) ([]string, error) {
	if len(rels) == 0 {
		return nil, codedErr("git.no_files", "no files given")
	}
	if len(rels) > maxGitPaths {
		return nil, codedErr("git.too_many_files", fmt.Sprintf("too many files at once (%d); use Stage all", len(rels)), "count", strconv.Itoa(len(rels)))
	}
	out := make([]string, 0, len(rels))
	for _, rel := range rels {
		r, c, err := g.openPath(root, rel)
		if err != nil {
			return nil, err
		}
		_ = r.Close()
		if !slices.Contains(out, c) {
			out = append(out, c)
		}
	}
	return out, nil
}

// ---- locks and cache ----

func lockOf(g *Git, m map[string]*sync.Mutex, root string) *sync.Mutex {
	g.mu.Lock()
	defer g.mu.Unlock()
	if m[root] == nil {
		m[root] = &sync.Mutex{}
	}
	return m[root]
}

func (g *Git) invalidate(root string) {
	g.mu.Lock()
	delete(g.cache, root)
	g.mu.Unlock()
}

// write runs f with root's write lock; the cached status is dropped before and
// after, so nothing stale is read around a change.
func (g *Git) write(root string, f func() error) error {
	mu := lockOf(g, g.writes, root)
	mu.Lock()
	defer mu.Unlock()
	g.invalidate(root)
	defer g.invalidate(root)
	return f()
}

// ---- status ----

// Status is bound: the working tree's changes in root, a folder the person
// added. A folder with no .git is not a repository (isRepo false, no error);
// only a repository's top folder counts, because porcelain paths are relative
// to the top. Answers within 300 ms of each other share one git run.
func (g *Git) Status(root string) GitStatus {
	st := emptyStatus()
	r, err := g.files().open(root)
	if err != nil {
		st.Error = err.Error()
		return st
	}
	_, err = r.Lstat(".git")
	_ = r.Close()
	if err != nil {
		return st
	}
	mu := lockOf(g, g.statuses, root)
	mu.Lock()
	defer mu.Unlock()
	g.mu.Lock()
	c, ok := g.cache[root]
	g.mu.Unlock()
	if ok && g.now().Sub(c.at) < statusTTL {
		return c.st
	}
	st = g.fetchStatus(root)
	if st.Error == "" {
		g.mu.Lock()
		g.cache[root] = cachedStatus{at: g.now(), st: st}
		g.mu.Unlock()
	}
	return st
}

func (g *Git) fetchStatus(root string) GitStatus {
	st := emptyStatus()
	st.IsRepo = true
	out, err := g.gitRead(root, "status", "--porcelain=v2", "--branch", "-z", "--untracked-files=all")
	if err != nil {
		st.Error = err.Error()
		st.ErrorCode, _ = codeOf(err)
		st.GitMissing = errors.Is(err, errGitMissing)
		return st
	}
	if out.Code != 0 {
		st.Error = failure(out)
		return st
	}
	parsed := parseStatusV2(out.Stdout, out.Capped)
	parsed.IsRepo = true
	return parsed
}

var letterStatus = map[byte]string{'M': "modified", 'T': "typechange", 'A': "added", 'D': "deleted", 'R': "renamed", 'C': "copied"}

// parseStatusV2 reads `git status --porcelain=v2 --branch -z`: NUL-separated
// records, so a name with spaces, unicode or a newline arrives intact; a
// rename's old path is the record after its own. Ignored files (!) are left
// out. capped: the output was cut, so its last record may be partial.
func parseStatusV2(b []byte, capped bool) GitStatus {
	st := emptyStatus()
	recs := strings.Split(string(b), "\x00")
	if capped && len(recs) > 0 {
		recs = recs[:len(recs)-1]
		st.Truncated = true
	}
	for i := 0; i < len(recs); i++ {
		rec := recs[i]
		if rec == "" {
			continue
		}
		switch {
		case strings.HasPrefix(rec, "# "):
			k, v, _ := strings.Cut(rec[2:], " ")
			switch k {
			case "branch.oid":
				if v != "(initial)" {
					st.HasCommits = true
					st.Head = v[:min(7, len(v))]
				}
			case "branch.head":
				if v == "(detached)" {
					st.Detached = true
				} else {
					st.Branch = v
				}
			case "branch.ab":
				var a, bh int
				if _, err := fmt.Sscanf(v, "+%d -%d", &a, &bh); err == nil {
					st.Ahead, st.Behind = a, bh
				}
			}
		case rec[0] == '1' || rec[0] == '2' || rec[0] == 'u':
			fields := strings.SplitN(rec, " ", map[byte]int{'1': 9, '2': 10, 'u': 11}[rec[0]])
			n := map[byte]int{'1': 9, '2': 10, 'u': 11}[rec[0]]
			if len(fields) < n || len(fields[1]) != 2 {
				continue
			}
			xy, p := fields[1], fields[n-1]
			if rec[0] == 'u' {
				st.Conflicted = append(st.Conflicted, GitChange{Path: p, Status: "conflicted"})
				continue
			}
			orig := ""
			if rec[0] == '2' && i+1 < len(recs) {
				i++
				orig = recs[i]
			}
			if s, ok := letterStatus[xy[0]]; ok {
				st.Staged = append(st.Staged, GitChange{Path: p, OrigPath: orig, Status: s, Staged: true})
			}
			if s, ok := letterStatus[xy[1]]; ok {
				st.Changes = append(st.Changes, GitChange{Path: p, OrigPath: orig, Status: s})
			}
		case rec[0] == '?' && len(rec) > 2:
			if len(st.Untracked) >= maxUntracked {
				st.Truncated = true
				continue
			}
			st.Untracked = append(st.Untracked, GitChange{Path: rec[2:], Status: "untracked"})
		}
	}
	return st
}

// entry finds the change a Diff or a Discard is about.
func entryOf(st GitStatus, rel string, staged bool) (GitChange, bool) {
	lists := [][]GitChange{st.Changes, st.Untracked}
	if staged {
		lists = [][]GitChange{st.Staged}
	}
	for _, l := range lists {
		for _, c := range l {
			if c.Path == rel {
				return c, true
			}
		}
	}
	return GitChange{}, false
}

// usableStatus is a fresh Status (the 300 ms share is for the panel's refreshes,
// not for an action about to act on what it reports) or why there is none.
func (g *Git) usableStatus(root string) (GitStatus, error) {
	g.invalidate(root)
	st := g.Status(root)
	switch {
	case st.Error != "" && st.ErrorCode != "":
		return st, codedErr(st.ErrorCode, st.Error)
	case st.Error != "":
		return st, errors.New(st.Error)
	case !st.IsRepo:
		return st, codedErr("git.not_a_repo", "this folder is not a git repository")
	}
	return st, nil
}

// ---- diff ----

var hunkHeader = regexp.MustCompile(`^@@ -(\d+)(?:,(\d+))? \+(\d+)(?:,(\d+))? @@`)

// parseUnifiedDiff splits one file's `git diff` output into its header (modes,
// renames, ---/+++), its hunks and whether it is a binary change. A hunk keeps
// at most maxLines lines (truncated says one was cut); the raw text of every
// hunk is kept whole, for rebuilding a patch.
func parseUnifiedDiff(text string, maxLines int) (header string, hunks []GitHunk, binary, truncated bool) {
	var cur *GitHunk
	start, oldNo, newNo := 0, 0, 0
	finish := func(end int) {
		if cur != nil {
			cur.raw = text[start:end]
			hunks = append(hunks, *cur)
			cur = nil
		}
	}
	firstHunk := -1
	for pos := 0; pos < len(text); {
		line, next := text[pos:], len(text)
		if i := strings.IndexByte(line, '\n'); i >= 0 {
			line, next = line[:i], pos+i+1
		}
		if m := hunkHeader.FindStringSubmatch(line); m != nil && (cur != nil || !binary) {
			finish(pos)
			if firstHunk < 0 {
				firstHunk = pos
			}
			atoi := func(s string, def int) int {
				if s == "" {
					return def
				}
				n, _ := strconv.Atoi(s)
				return n
			}
			cur = &GitHunk{Header: line, OldStart: atoi(m[1], 0), OldLines: atoi(m[2], 1), NewStart: atoi(m[3], 0), NewLines: atoi(m[4], 1), Lines: []GitLine{}}
			start, oldNo, newNo = pos, cur.OldStart, cur.NewStart
		} else if cur == nil {
			if strings.HasPrefix(line, "Binary files ") && strings.HasSuffix(line, " differ") || line == "GIT binary patch" {
				binary = true
			}
		} else if len(cur.Lines) >= maxLines {
			truncated = true
		} else {
			switch {
			case strings.HasPrefix(line, "+"):
				cur.Lines = append(cur.Lines, GitLine{Kind: "add", NewNo: newNo, Text: line[1:]})
				newNo++
			case strings.HasPrefix(line, "-"):
				cur.Lines = append(cur.Lines, GitLine{Kind: "del", OldNo: oldNo, Text: line[1:]})
				oldNo++
			case strings.HasPrefix(line, "\\"):
				cur.Lines = append(cur.Lines, GitLine{Kind: "meta", Text: line})
			default: // " " context; an empty line is a context line that lost its space
				t := ""
				if len(line) > 0 {
					t = line[1:]
				}
				cur.Lines = append(cur.Lines, GitLine{Kind: "context", OldNo: oldNo, NewNo: newNo, Text: t})
				oldNo++
				newNo++
			}
		}
		pos = next
	}
	finish(len(text))
	if firstHunk < 0 {
		return text, []GitHunk{}, binary, false
	}
	if hunks == nil {
		hunks = []GitHunk{}
	}
	return text[:firstHunk], hunks, binary, truncated
}

func hashDiff(staged bool, ctx int, raw []byte) string {
	h := sha256.New()
	fmt.Fprintf(h, "%v|%d|", staged, ctx)
	h.Write(raw)
	return hex.EncodeToString(h.Sum(nil))
}

func countLines(hunks []GitHunk) (added, deleted int) {
	for _, h := range hunks {
		for _, l := range h.Lines {
			switch l.Kind {
			case "add":
				added++
			case "del":
				deleted++
			}
		}
	}
	return
}

func clampContext(n int) int {
	return min(max(n, 1), 100)
}

// Diff is bound: one file's diff, staged (index against HEAD) or not (working
// tree against index; an untracked file against nothing). context is the
// number of unchanged lines around each change (1 to 100). A file with no
// change comes back with no hunks.
func (g *Git) Diff(root, rel string, staged bool, context int) (GitDiff, error) {
	return g.diff(root, rel, staged, clampContext(context))
}

func (g *Git) diff(root, rel string, staged bool, ctx int) (GitDiff, error) {
	r, rel, err := g.openPath(root, rel)
	if err != nil {
		return GitDiff{}, err
	}
	defer func() { _ = r.Close() }()
	st, err := g.usableStatus(root)
	if err != nil {
		return GitDiff{}, err
	}
	d := GitDiff{Path: rel, Staged: staged, Hunks: []GitHunk{}, Context: ctx}
	if slices.ContainsFunc(st.Conflicted, func(c GitChange) bool { return c.Path == rel }) {
		return d, errFileConflicted
	}
	e, ok := entryOf(st, rel, staged)
	if !ok {
		return d, nil // nothing to show
	}
	d.Status, d.OrigPath = e.Status, e.OrigPath
	if e.Status == "untracked" {
		return d, g.untrackedDiff(r, rel, &d)
	}
	args := []string{"diff"}
	if staged {
		args = append(args, "--cached")
	}
	// Explicit prefixes and no colour: the output must not depend on the user's diff.* config.
	args = append(args, "-M", "--no-color", "--no-ext-diff", "--no-textconv", "--src-prefix=a/", "--dst-prefix=b/")
	args = append(args, "-U"+strconv.Itoa(ctx), "--")
	args = append(args, rel)
	if e.OrigPath != "" {
		args = append(args, e.OrigPath) // a rename needs both sides to be seen as one
	}
	out, err := g.git(root, true, gitReadTimeout, maxDiffBytes+1, nil, args...)
	if err != nil {
		return d, err
	}
	if out.Capped || len(out.Stdout) > maxDiffBytes {
		d.TooLarge = true
		return d, nil
	}
	if out.Code != 0 {
		return d, errors.New(failure(out))
	}
	header, hunks, binary, trunc := parseUnifiedDiff(string(out.Stdout), maxHunkLines)
	d.PatchHeader, d.Hunks, d.Binary, d.Truncated = header, hunks, binary, trunc
	d.DiffHash = hashDiff(staged, ctx, out.Stdout)
	d.Added, d.Deleted = countLines(hunks)
	return d, nil
}

// untrackedDiff builds the diff of an untracked file against nothing from its
// content (no git run: nothing to hash, nothing configurable). A folder (a
// nested repository) has no diff; a file past 1 MB is too large; a NUL in the
// first 8 KiB makes it binary; a symlink shows its target.
func (g *Git) untrackedDiff(r *os.Root, rel string, d *GitDiff) error {
	info, err := r.Lstat(rel)
	if err != nil {
		return err
	}
	var content []byte
	switch {
	case info.IsDir():
		return codedErr("git.diff_folder", "this is a folder (probably another repository); there is no diff to show")
	case info.Mode()&os.ModeSymlink != 0:
		t, err := r.Readlink(rel)
		if err != nil {
			return err
		}
		content = []byte(t)
	case !info.Mode().IsRegular():
		return codedErr("git.not_regular_file", "this is not a regular file")
	case info.Size() > maxDiffBytes:
		d.TooLarge = true
		d.DiffHash = hashDiff(false, 0, []byte(fmt.Sprintf("%d|%d", info.Size(), info.ModTime().UnixNano())))
		return nil
	default:
		f, err := r.Open(rel)
		if err != nil {
			return err
		}
		content, err = io.ReadAll(io.LimitReader(f, maxDiffBytes+1))
		_ = f.Close()
		if err != nil {
			return err
		}
	}
	d.DiffHash = hashDiff(false, 0, content)
	d.PatchHeader = fmt.Sprintf("diff --git a/%s b/%s\nnew file mode 100644\n--- /dev/null\n+++ b/%s\n", rel, rel, rel)
	if slices.Contains(content[:min(len(content), 8<<10)], 0) {
		d.Binary = true
		return nil
	}
	if len(content) == 0 {
		return nil
	}
	text := string(content)
	noEOL := !strings.HasSuffix(text, "\n")
	lines := strings.Split(strings.TrimSuffix(text, "\n"), "\n")
	h := GitHunk{Header: fmt.Sprintf("@@ -0,0 +1,%d @@", len(lines)), NewStart: 1, NewLines: len(lines), Lines: []GitLine{}}
	for i, l := range lines {
		if len(h.Lines) >= maxHunkLines {
			d.Truncated = true
			break
		}
		h.Lines = append(h.Lines, GitLine{Kind: "add", NewNo: i + 1, Text: l})
	}
	if noEOL && !d.Truncated {
		h.Lines = append(h.Lines, GitLine{Kind: "meta", Text: "\\ No newline at end of file"})
	}
	d.Hunks = []GitHunk{h}
	d.Added = len(h.Lines)
	if noEOL && !d.Truncated {
		d.Added--
	}
	return nil
}

// ---- stage and unstage ----

// expandRenames adds the old path of each staged rename among rels: unstaging
// only the new name would leave the old one staged as a deletion.
func expandRenames(st GitStatus, rels []string) []string {
	out := slices.Clone(rels)
	for _, c := range st.Staged {
		if c.OrigPath != "" && slices.Contains(rels, c.Path) && !slices.Contains(out, c.OrigPath) {
			out = append(out, c.OrigPath)
		}
	}
	return out
}

// Stage is bound: `git add -- paths`; a deleted file's deletion is staged.
func (g *Git) Stage(root string, paths []string) error {
	ps, err := g.cleanPaths(root, paths)
	if err != nil {
		return err
	}
	return g.write(root, func() error {
		return g.must(g.git(root, false, gitWriteTimeout, 1<<20, nil, append([]string{"add", "--"}, ps...)...))
	})
}

// Unstage is bound: takes paths out of the index, keeping the working tree.
// Before the first commit there is no HEAD to restore from, so `rm --cached`.
func (g *Git) Unstage(root string, paths []string) error {
	ps, err := g.cleanPaths(root, paths)
	if err != nil {
		return err
	}
	return g.write(root, func() error {
		st, err := g.usableStatus(root)
		if err != nil {
			return err
		}
		ps = expandRenames(st, ps)
		if !st.HasCommits {
			return g.must(g.git(root, false, gitWriteTimeout, 1<<20, nil, append([]string{"rm", "--cached", "-r", "-q", "--ignore-unmatch", "--"}, ps...)...))
		}
		return g.must(g.git(root, false, gitWriteTimeout, 1<<20, nil, append([]string{"restore", "--staged", "--"}, ps...)...))
	})
}

// StageAll is bound: `git add -A`.
func (g *Git) StageAll(root string) error {
	if r, err := g.files().open(root); err != nil {
		return err
	} else {
		_ = r.Close()
	}
	return g.write(root, func() error {
		return g.must(g.git(root, false, gitWriteTimeout, 1<<20, nil, "add", "-A"))
	})
}

// UnstageAll is bound: empties the index into HEAD's state (`reset --mixed`:
// the working tree is not touched).
func (g *Git) UnstageAll(root string) error {
	if r, err := g.files().open(root); err != nil {
		return err
	} else {
		_ = r.Close()
	}
	return g.write(root, func() error {
		st, err := g.usableStatus(root)
		if err != nil {
			return err
		}
		if !st.HasCommits {
			return g.must(g.git(root, false, gitWriteTimeout, 1<<20, nil, "rm", "--cached", "-r", "-q", "--ignore-unmatch", "--", "."))
		}
		return g.must(g.git(root, false, gitWriteTimeout, 1<<20, nil, "reset", "-q", "--mixed"))
	})
}

func (g *Git) must(o gitOut, err error) error {
	if err != nil {
		return err
	}
	if o.Code != 0 {
		return errors.New(failure(o))
	}
	return nil
}

// StageHunk is bound: stages one hunk of the working-tree diff of rel. The
// patch is rebuilt here from a fresh diff of that file, never taken from the
// page; diffHash (from Diff, same context) must still match, or the file
// changed since it was shown.
func (g *Git) StageHunk(root, rel string, hunkIndex int, diffHash string, context int) error {
	return g.hunk(root, rel, hunkIndex, diffHash, clampContext(context), true)
}

// UnstageHunk is bound: takes one hunk of the staged diff out of the index
// (the patch applied in reverse to the index only).
func (g *Git) UnstageHunk(root, rel string, hunkIndex int, diffHash string, context int) error {
	return g.hunk(root, rel, hunkIndex, diffHash, clampContext(context), false)
}

func (g *Git) hunk(root, rel string, idx int, hash string, ctx int, stage bool) error {
	if r, _, err := g.openPath(root, rel); err != nil {
		return err
	} else {
		_ = r.Close()
	}
	return g.write(root, func() error {
		d, err := g.diff(root, rel, !stage, ctx)
		if err != nil {
			return err
		}
		switch {
		case d.Status == "" || len(d.Hunks) == 0:
			return errDiffChanged
		case d.TooLarge || d.Truncated || d.Binary:
			return codedErr("git.diff_unsplittable", "this diff is too large or binary to split; stage the whole file")
		case d.Status == "untracked" || d.Status == "renamed" || d.Status == "copied":
			return codedErr("git.whole_file_only", fmt.Sprintf("a %s file is staged as a whole, not by hunk", d.Status), "status", d.Status)
		case hash == "" || hash != d.DiffHash:
			return errDiffChanged
		case idx < 0 || idx >= len(d.Hunks):
			return codedErr("git.no_hunk", fmt.Sprintf("there is no hunk %d", idx), "index", strconv.Itoa(idx))
		}
		patch := d.PatchHeader + d.Hunks[idx].raw
		if !strings.HasSuffix(patch, "\n") {
			patch += "\n"
		}
		args := []string{"apply", "--cached", "--recount", "--whitespace=nowarn"}
		if !stage {
			args = append(args, "-R")
		}
		return g.must(g.git(root, false, gitWriteTimeout, 1<<20, []byte(patch), append(args, "-")...))
	})
}

// ---- discard ----

func (g *Git) fingerprint(root, rel string) (string, GitDiff, error) {
	d, err := g.diff(root, rel, false, 3)
	return d.DiffHash, d, err
}

// PrepareDiscard is bound: step one of throwing a file's changes away. It
// starts nothing: it says what would be lost and returns the single-use token
// Discard needs, good for 60 seconds, for this root and path only.
// Only unstaged edits and untracked files can be discarded: a staged change
// is unstaged first, a conflict is resolved outside, a folder is refused.
func (g *Git) PrepareDiscard(root, rel string) (DiscardFacts, error) {
	r, rel, err := g.openPath(root, rel)
	if err != nil {
		return DiscardFacts{}, err
	}
	defer func() { _ = r.Close() }()
	st, err := g.usableStatus(root)
	if err != nil {
		return DiscardFacts{}, err
	}
	e, err := discardable(st, rel)
	if err != nil {
		return DiscardFacts{}, err
	}
	facts := DiscardFacts{Root: root, Path: rel, Status: e.Status}
	if e.Status == "untracked" {
		if info, err := r.Lstat(rel); err != nil {
			return DiscardFacts{}, err
		} else if info.IsDir() {
			return DiscardFacts{}, codedErr("git.discard.folder", "a folder cannot be discarded from here")
		}
		if _, err := trashDir(); err != nil {
			return DiscardFacts{}, err
		}
	}
	fp, d, err := g.fingerprint(root, rel)
	if err != nil {
		return DiscardFacts{}, err
	}
	facts.Added, facts.Deleted = d.Added, d.Deleted
	switch {
	case e.Status == "untracked":
		facts.SummaryCode = "git.discard.untracked_to_trash"
		facts.Summary = "This untracked file will be moved to the Trash. It is not in git, so the Trash is the only copy."
	case e.Status == "deleted":
		facts.SummaryCode = "git.discard.restore_deleted"
		facts.Summary = "The deleted file will be restored from the index."
	case d.Binary || d.TooLarge:
		facts.SummaryCode = "git.discard.all_lost"
		facts.Summary = "All unstaged changes to this file will be lost (it is binary or too large to count lines)."
	default:
		facts.SummaryCode = "git.discard.lines_lost"
		facts.Summary = fmt.Sprintf("Unstaged changes will be lost: +%d / -%d lines. The file goes back to its staged (or last committed) version.", d.Added, d.Deleted)
	}
	buf := make([]byte, 16)
	if _, err := rand.Read(buf); err != nil {
		return DiscardFacts{}, fmt.Errorf("could not create the confirmation: %w", err)
	}
	facts.Token = hex.EncodeToString(buf)
	now := g.now()
	facts.ExpiresAt = now.Add(discardTokenTTL)
	g.mu.Lock()
	for k, p := range g.tokens {
		if now.After(p.expires) {
			delete(g.tokens, k)
		}
	}
	for len(g.tokens) >= maxPendingTokens {
		oldest := ""
		for k, p := range g.tokens {
			if oldest == "" || p.expires.Before(g.tokens[oldest].expires) {
				oldest = k
			}
		}
		delete(g.tokens, oldest)
	}
	g.tokens[facts.Token] = pendingDiscard{root: root, path: rel, fingerprint: fp, expires: facts.ExpiresAt}
	g.mu.Unlock()
	return facts, nil
}

// discardable is the change of rel that Discard may act on, or why not.
func discardable(st GitStatus, rel string) (GitChange, error) {
	for _, c := range st.Conflicted {
		if c.Path == rel {
			return c, errFileConflicted
		}
	}
	if e, ok := entryOf(st, rel, false); ok {
		if e.Status == "added" { // intent-to-add: restoring from the index would empty it
			return e, codedErr("git.discard.intent_to_add", "this new file is only marked for adding; remove it by hand")
		}
		return e, nil
	}
	if _, ok := entryOf(st, rel, true); ok {
		return GitChange{}, codedErr("git.discard.staged_only", "only staged changes here; unstage the file first (Discard never touches the index)")
	}
	return GitChange{}, codedErr("git.discard.no_changes", "this file has no changes to discard")
}

// consume spends token; whatever the outcome it is gone afterwards.
func (g *Git) consume(token, root, rel string) (pendingDiscard, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	p, ok := g.tokens[token]
	delete(g.tokens, token)
	return p, token != "" && ok && !g.now().After(p.expires) && p.root == root && p.path == rel
}

// Discard is bound: step two. It needs the token PrepareDiscard gave for this
// very root and path, and refuses if the file changed since the person was
// shown what would be lost. A tracked file goes back to its index version
// (`git restore --worktree`, which never touches what is staged); an
// untracked one moves to the Trash (never rm, never git clean).
func (g *Git) Discard(root, rel, token string) error {
	r, rel, err := g.openPath(root, rel)
	if err != nil {
		return err
	}
	_ = r.Close()
	p, ok := g.consume(token, root, rel)
	if !ok {
		return codedErr("git.discard.confirmation_invalid", "the confirmation is missing, expired or for another file; ask again")
	}
	return g.write(root, func() error {
		st, err := g.usableStatus(root)
		if err != nil {
			return err
		}
		e, err := discardable(st, rel)
		if err != nil {
			return err
		}
		if fp, _, err := g.fingerprint(root, rel); err != nil {
			return err
		} else if fp != p.fingerprint {
			return codedErr("git.discard.file_changed", "the file changed after you were shown what would be lost; review it again")
		}
		if e.Status == "untracked" {
			return g.trash(root, rel)
		}
		return g.must(g.git(root, false, gitWriteTimeout, 1<<20, nil, "restore", "--worktree", "--", rel))
	})
}

// ---- commit ----

var (
	hookSecret = regexp.MustCompile(`(?i)((?:token|secret|key|password|passwd|auth\w*|credential\w*)\s*[=:]\s*)\S+`)
	hookBearer = regexp.MustCompile(`(?i)(bearer\s+)\S+`)
)

// hookTail is the end of a command's output for the window: secrets masked,
// at most 4 KB, whole lines kept.
func hookTail(b []byte) string {
	s := strings.TrimSpace(string(b))
	if len(s) > 4096 {
		s = s[len(s)-4096:]
		if i := strings.IndexByte(s, '\n'); i >= 0 {
			s = s[i+1:]
		}
	}
	s = hookBearer.ReplaceAllString(s, "${1}***")
	return hookSecret.ReplaceAllString(s, "${1}***")
}

// Commit is bound: commits what is staged, with message exactly as typed
// (only the whitespace around the whole message is trimmed; no trailer, no
// sign-off, no comment stripping: --cleanup=verbatim). The message goes in on
// stdin. Hooks run as git runs them and --no-verify is never used; failures
// come back as a reason plus the hook's output. Nothing is committed with
// nothing staged or during unresolved conflicts, and never -a, --amend or
// --allow-empty.
func (g *Git) Commit(root, message string) GitCommitResult {
	msg := strings.TrimSpace(message)
	switch {
	case msg == "":
		return commitFailed(codedErr("git.commit.empty_message", "Write a commit message first."))
	case strings.ContainsRune(msg, 0):
		return commitFailed(codedErr("git.commit.nul", "The message has a NUL character."))
	case len(msg) > maxCommitMessage:
		kb := strconv.Itoa(maxCommitMessage >> 10)
		return commitFailed(codedErr("git.commit.too_long", "The message is too long ("+kb+" KB at most).", "kb", kb))
	}
	if r, err := g.files().open(root); err != nil {
		return commitFailed(err)
	} else {
		_ = r.Close()
	}
	var res GitCommitResult
	_ = g.write(root, func() error {
		res = g.commit(root, msg+"\n")
		return nil
	})
	return res
}

func (g *Git) commit(root, msg string) GitCommitResult {
	st, err := g.usableStatus(root)
	switch {
	case err != nil:
		return commitFailed(err)
	case len(st.Conflicted) > 0:
		return commitFailed(codedErr("git.commit.conflicts", "There are unresolved merge conflicts; resolve them outside orch first."))
	case len(st.Staged) == 0:
		return commitFailed(codedErr("git.commit.nothing_staged", "Nothing is staged: stage the changes to commit first."))
	}
	out, err := g.git(root, false, gitCommitTimeout, 1<<20, []byte(msg), "commit", "--quiet", "--cleanup=verbatim", "--no-signoff", "-F", "-")
	if err != nil {
		return commitFailed(err)
	}
	all := append(append([]byte{}, out.Stderr...), out.Stdout...)
	if out.Code != 0 {
		res := commitFailed(commitReason(string(all)))
		res.HookOutput = hookTail(all)
		return res
	}
	res := GitCommitResult{OK: true, HookOutput: hookTail(all)}
	if o, err := g.gitRead(root, "log", "-1", "--no-show-signature", "--format=%h%x00%s"); err == nil && o.Code == 0 {
		res.Hash, res.Summary, _ = strings.Cut(strings.TrimSpace(string(o.Stdout)), "\x00")
	}
	return res
}

// commitFailed is a failed commit's result: err's text, and its code when it
// has one.
func commitFailed(err error) GitCommitResult {
	res := GitCommitResult{Error: err.Error()}
	res.ErrorCode, res.ErrorParams = codeOf(err)
	return res
}

// commitReason turns git's complaint into something to act on. It never sets
// the user's name or email for them.
func commitReason(out string) error {
	switch l := strings.ToLower(out); {
	case strings.Contains(l, "please tell me who you are"), strings.Contains(l, "unable to auto-detect email"), strings.Contains(l, "empty ident name"):
		return codedErr("git.commit.no_identity", "Git does not know who you are. Set it once in a terminal: git config --global user.name \"Your Name\" and git config --global user.email \"you@example.com\".")
	case strings.Contains(l, "gpg failed to sign"), strings.Contains(l, "failed to write commit object") && strings.Contains(l, "gpg"):
		return codedErr("git.commit.signing_failed", "Signing the commit failed (gpg). Check your signing key, or turn commit.gpgsign off for this repository.")
	case strings.Contains(l, "index.lock"):
		return codedErr("git.commit.index_locked", "Another git process is using this repository (index.lock). Wait for it, or remove the stale lock if none is running.")
	}
	return codedErr("git.commit.refused", "The commit was stopped (a git hook, or git itself, refused it). Its output is below.")
}
