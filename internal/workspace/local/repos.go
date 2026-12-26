package local

import (
	"context"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Guria-Studio/orch/internal/vcs"
	"github.com/Guria-Studio/orch/internal/workspace"
)

// Repos is this machine's workspace.Repos: the "Add project" menu's clone of a
// git URL and its new, empty repository, made in a directory the person
// picked. On the Mac the desktop calls it in process; on a server the daemon
// serves it as repo.clone and repo.create (daemon/handlers_repo.go). Either
// way the caller admits the new folder afterwards, as adding a folder does:
// nothing here registers it.
//
// Both run outside any admitted folder, so their git is NOT the GitService's:
// clone and init are absent from gitSubcommands (checkGitArgs refuses them for
// every folder call) and run only through repoArgv below, a separate
// allow-list of exactly two shapes:
//
//	git <globals> clone --quiet -- <url> <parent/name>
//	git <globals> init  --quiet -- <parent/name>
//
// with the url one checkCloneURL accepted and the destination one Repos made
// itself (parent opened as an os.Root, name a single path element). The
// globals refuse every transport but the allowed ones (protocol.allow=never
// plus GIT_ALLOW_PROTOCOL, so ext::, fd:: and file:// never run), turn off
// core.fsmonitor, and leave git no way to ask for a credential: no terminal
// prompt (GIT_TERMINAL_PROMPT=0), no askpass program (core.askPass= and
// SSH_ASKPASS=), no credential-manager window (GCM_INTERACTIVE=never), ssh in
// BatchMode (no passphrase or host-key question; an unknown host fails, it is
// never accepted). A clone that needs credentials it cannot find fails fast
// with git.clone_auth; on a server those are the server's own (its
// ssh-agent, its credential helper), never the Mac's.
//
// Progress: a clone is one call that answers when git is done (the page shows
// a busy state). git's --progress is not streamed: it would need a channel of
// notifications over the wire for a percentage, and capping stderr would cut
// the error a failure must show. The call is cancellable: cancelling ctx (the
// page's promise, or $/cancel on the wire) kills git and removes what it wrote.
type Repos struct {
	// run runs git; tests replace it to see the argv and environment.
	run func(ctx context.Context, c gitCall) (gitOut, error)
	// protocols are the transports a clone may use, as git names them:
	// https and ssh (the scp-like user@host:path form is ssh). Tests add file
	// to clone a local fixture; nothing else does.
	protocols []string
	// timeout bounds one clone; tests shorten it.
	timeout time.Duration
	// slots bounds the clones running at once; more wait their turn, or
	// their ctx.
	slots chan struct{}
}

var _ workspace.Repos = (*Repos)(nil)

const (
	// cloneTimeout bounds one clone: generous for a large repository, but a
	// clone stuck on a dead network ends.
	cloneTimeout = 10 * time.Minute
	// repoInitTimeout bounds one `git init`.
	repoInitTimeout = 30 * time.Second
	// maxClones is how many clones run at once on one host.
	maxClones = 4
	// maxCloneURL bounds a URL; maxRepoName a folder name, in bytes.
	maxCloneURL = 2048
	maxRepoName = 255
	// repoGitOut is the stdout kept of a clone or an init (they print little).
	repoGitOut = 64 << 10
)

// NewRepos is the Repos of this machine, with the real git and the
// production transports (https and ssh).
func NewRepos() *Repos {
	return &Repos{run: runGit, protocols: []string{"https", "ssh"}, timeout: cloneTimeout, slots: make(chan struct{}, maxClones)}
}

// ---- coded refusals ----

func errBadURL(raw string) error {
	shown := shownURL(raw)
	return workspace.NewCoded("git.bad_url", shown+" is not a git URL orch can clone: use https://host/owner/repo, ssh://[user@]host/path or user@host:path", "url", shown)
}

func errCloneAuth(raw string) error {
	shown := shownURL(raw)
	return workspace.NewCoded("git.clone_auth", "cloning "+shown+" needs credentials that git could not find without asking", "url", shown)
}

func errCloneFailed(raw, detail string) error {
	shown := shownURL(raw)
	detail = vcs.HideUserinfo(detail, "xxxxx@") // git quotes the URL it was given
	return workspace.NewCoded("git.clone_failed", "git could not clone "+shown+": "+detail, "url", shown, "detail", detail)
}

func errCloneTimeout(d time.Duration) error {
	m := strconv.Itoa(int(d / time.Minute))
	return workspace.NewCoded("git.clone_timeout", "the clone took over "+m+" minutes and was stopped", "minutes", m)
}

func errInitFailed(detail string) error {
	return workspace.NewCoded("git.init_failed", "git init failed: "+detail, "detail", detail)
}

func errBadName(name string) error {
	return workspace.NewCoded("project.bad_name", fmt.Sprintf("%q is not a folder name orch can create", name), "name", name)
}

func errNameNeeded(raw string) error {
	shown := shownURL(raw)
	return workspace.NewCoded("project.name_needed", "no folder name can be taken from "+shown+"; give one", "url", shown)
}

func errBadParent(path string) error {
	return workspace.NewCoded("project.bad_parent", path+" is not an existing folder given by its full path", "path", path)
}

func errExists(path string) error {
	return workspace.NewCoded("project.exists", path+" already exists", "path", path)
}

func errCannotCreate(path string, err error) error {
	detail := err.Error()
	var pe *fs.PathError
	if errors.As(err, &pe) {
		detail = pe.Err.Error()
	}
	return workspace.NewCoded("project.cannot_create", "cannot create "+path+": "+detail, "path", path, "detail", detail)
}

// ---- checks ----

var (
	// cloneHost is a host name or an IPv4 address: it never starts with "-"
	// (ssh would read it as an option, CVE-2017-1000117). IPv6 literals are
	// refused with the rest of "::".
	cloneHost = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9.-]*$`)
	cloneUser = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9._-]*$`)
	// scpLike is git's [user@]host:path form; the host cannot hold a "/",
	// so ./a:b and /x:y (local paths) never match.
	scpLike = regexp.MustCompile(`^(?:([^@/:]+)@)?([^@/:]+):(.+)$`)
)

// checkCloneURL is nil when raw is a URL Repos clones with these transports:
// https://host[:port]/path and ssh://[user@]host[:port]/path, or
// [user@]host:path (ssh), and file:///path only when the tests allowed file.
// Refused: anything starting with "-"; any "::" (git's <transport>::<address>
// remote helpers, ext:: and fd:: among them); http://, git://, file:// and
// local paths; a password in the URL (it would be stored in .git/config);
// spaces, control characters and backslashes; query strings and fragments.
func checkCloneURL(raw string, protocols []string) error {
	if raw == "" || len(raw) > maxCloneURL || !utf8.ValidString(raw) ||
		strings.HasPrefix(raw, "-") || strings.Contains(raw, "::") {
		return errBadURL(raw)
	}
	for _, r := range raw {
		if r <= ' ' || r == 0x7f || r == '\\' || (r >= 0x80 && r <= 0x9f) {
			return errBadURL(raw)
		}
	}
	scheme, _, isURL := strings.Cut(raw, "://")
	if !isURL {
		m := scpLike.FindStringSubmatch(raw)
		if m == nil || !slices.Contains(protocols, "ssh") ||
			(m[1] != "" && !cloneUser.MatchString(m[1])) || !cloneHost.MatchString(m[2]) ||
			strings.HasPrefix(m[3], "-") {
			return errBadURL(raw)
		}
		return nil
	}
	if !slices.Contains(protocols, scheme) {
		return errBadURL(raw)
	}
	u, err := url.Parse(raw)
	if err != nil || u.Scheme != scheme || u.Opaque != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return errBadURL(raw)
	}
	if scheme == "file" { // tests only
		if u.Host != "" || u.User != nil || u.Path == "" {
			return errBadURL(raw)
		}
		return nil
	}
	if !cloneHost.MatchString(u.Hostname()) || u.Path == "" || u.Path == "/" {
		return errBadURL(raw)
	}
	if p := u.Port(); p != "" {
		if n, err := strconv.Atoi(p); err != nil || n < 1 || n > 65535 {
			return errBadURL(raw)
		}
	}
	if u.User != nil {
		if _, has := u.User.Password(); has || !cloneUser.MatchString(u.User.Username()) {
			return errBadURL(raw)
		}
	}
	return nil
}

// shownURL is raw as an error may show it: its credentials replaced, at most
// 200 bytes. A token may be the whole userinfo; ssh's user is a login name and
// stays. Cut by hand: a URL url.Parse refuses may hold a token too.
func shownURL(raw string) string {
	if scheme, rest, ok := strings.Cut(raw, "://"); ok {
		authority, _, _ := strings.Cut(rest, "/")
		if at := strings.LastIndex(authority, "@"); at >= 0 {
			user, _, password := strings.Cut(authority[:at], ":")
			switch {
			case !strings.EqualFold(scheme, "ssh"):
				user = "xxxxx"
			case password:
				user += ":xxxxx"
			}
			raw = scheme + "://" + user + rest[at:]
		}
	}
	if len(raw) > 200 {
		raw = strings.ToValidUTF8(raw[:200], "") + "…"
	}
	return raw
}

// CloneName is the folder name a clone of raw gets when none is given: the
// last element of its path without ".git" (git@host:o/app.git is app), or ""
// when that is not a valid name.
func CloneName(raw string) string {
	p := raw
	if _, rest, ok := strings.Cut(raw, "://"); ok {
		if u, err := url.Parse(raw); err == nil {
			p = u.Path
		} else {
			p = rest
		}
	} else if m := scpLike.FindStringSubmatch(raw); m != nil {
		p = m[3]
	}
	p = strings.TrimRight(p, "/")
	if i := strings.LastIndexByte(p, '/'); i >= 0 {
		p = p[i+1:]
	}
	p = strings.TrimSuffix(p, ".git")
	if checkRepoName(p) != nil {
		return ""
	}
	return p
}

// checkRepoName is nil for a name Repos creates: one path element of 1 to 255
// bytes of valid UTF-8, not starting with "." (no ".", "..", ".git" or hidden
// folder) or "-", with no "/", "\", ":" or control character.
func checkRepoName(name string) error {
	if name == "" || len(name) > maxRepoName || !utf8.ValidString(name) ||
		strings.HasPrefix(name, ".") || strings.HasPrefix(name, "-") ||
		strings.TrimSpace(name) != name {
		return errBadName(name)
	}
	for _, r := range name {
		if r < ' ' || r == 0x7f || r == '/' || r == '\\' || r == ':' || (r >= 0x80 && r <= 0x9f) {
			return errBadName(name)
		}
	}
	return nil
}

// openParent opens parent, an absolute and clean path of an existing
// directory, as an os.Root: the new folder is made through it, so it lands in
// parent whatever name holds.
func openParent(parent string) (*os.Root, error) {
	if parent == "" || !filepath.IsAbs(parent) || filepath.Clean(parent) != parent {
		return nil, errBadParent(parent)
	}
	fi, err := os.Stat(parent)
	if err != nil || !fi.IsDir() {
		return nil, errBadParent(parent)
	}
	r, err := os.OpenRoot(parent)
	if err != nil {
		return nil, errBadParent(parent)
	}
	return r, nil
}

// claimDir makes name in pr and says it did (made). With allowEmpty an
// existing empty directory is taken as it is (made false); anything else
// there, a link included, is project.exists.
func claimDir(pr *os.Root, parent, name string, allowEmpty bool) (made bool, err error) {
	dest := filepath.Join(parent, name)
	fi, err := pr.Lstat(name)
	switch {
	case errors.Is(err, fs.ErrNotExist):
		if err := pr.Mkdir(name, 0o755); err != nil {
			if errors.Is(err, fs.ErrExist) {
				return false, errExists(dest)
			}
			return false, errCannotCreate(dest, err)
		}
		return true, nil
	case err != nil:
		return false, errCannotCreate(dest, err)
	case !allowEmpty || !fi.IsDir():
		return false, errExists(dest)
	}
	f, err := pr.Open(name)
	if err != nil {
		return false, errCannotCreate(dest, err)
	}
	defer func() { _ = f.Close() }()
	if names, err := f.Readdirnames(1); len(names) > 0 || !errors.Is(err, io.EOF) {
		return false, errExists(dest)
	}
	return false, nil
}

// release undoes claimDir after git failed or was stopped: a folder it made is
// removed, one that was there (empty) is emptied again. Best effort: what
// cannot be removed stays, and the error the caller returns says why git
// failed.
func release(pr *os.Root, name string, made bool) {
	if made {
		_ = pr.RemoveAll(name)
		return
	}
	sub, err := pr.OpenRoot(name)
	if err != nil {
		return
	}
	defer func() { _ = sub.Close() }()
	d, err := sub.Open(".")
	if err != nil {
		return
	}
	names, _ := d.Readdirnames(-1)
	_ = d.Close()
	for _, n := range names {
		_ = sub.RemoveAll(n)
	}
}

// ---- git ----

// repoSubcommands is Repos' own allow-list (see Repos): the flags each
// subcommand takes, all of them, before "--", and how many operands follow.
var repoSubcommands = map[string]struct {
	flags    []string
	operands int
}{
	"clone": {[]string{"--quiet"}, 2}, // <url> <destination>
	"init":  {[]string{"--quiet"}, 1}, // <destination>
}

// argv is the whole argv of a clone or an init, or why not: only the shapes
// of repoSubcommands, operands that are not empty and do not start with "-",
// and an absolute destination last.
func (r *Repos) argv(sub string, operands ...string) ([]string, error) {
	spec, ok := repoSubcommands[sub]
	if !ok || len(operands) != spec.operands {
		return nil, fmt.Errorf("git %s %v is not something orch runs", sub, operands)
	}
	for _, o := range operands {
		if o == "" || strings.HasPrefix(o, "-") || strings.ContainsRune(o, 0) {
			return nil, fmt.Errorf("git %s: %q is not an operand orch passes", sub, o)
		}
	}
	if dest := operands[len(operands)-1]; !filepath.IsAbs(dest) {
		return nil, fmt.Errorf("git %s: %q is not an absolute path", sub, dest)
	}
	argv := []string{"--no-pager", "-c", "core.fsmonitor=false", "-c", "color.ui=false", "-c", "core.askPass=", "-c", "protocol.allow=never"}
	for _, p := range r.protocols {
		argv = append(argv, "-c", "protocol."+p+".allow=always")
	}
	argv = append(argv, sub)
	argv = append(argv, spec.flags...)
	argv = append(argv, "--")
	return append(argv, operands...), nil
}

// env is what a clone or an init adds to gitEnv: the transports allowed, and
// no way to ask for a credential or a host key.
func (r *Repos) env() []string {
	return []string{
		"GIT_ALLOW_PROTOCOL=" + strings.Join(r.protocols, ":"),
		"GIT_TERMINAL_PROMPT=0",
		"GIT_SSH_COMMAND=ssh -o BatchMode=yes",
		"SSH_ASKPASS=",
		"GCM_INTERACTIVE=never",
	}
}

// authHints are what git and ssh say (LC_ALL=C) when a clone needs a
// credential or a host key it was not allowed to ask for.
var authHints = []string{
	"could not read Username", "could not read Password", "terminal prompts disabled",
	"Authentication failed", "Permission denied (", "Host key verification failed",
	"HTTP Basic: Access denied", "returned error: 401", "returned error: 403",
	"Invalid username or password",
}

func needsAuth(o gitOut) bool {
	s := string(o.Stderr)
	return slices.ContainsFunc(authHints, func(h string) bool { return strings.Contains(s, h) })
}

// Clone is `git clone` of rawURL into parent/name (name "" is CloneName of
// the URL), returning that path. It refuses a URL checkCloneURL does not
// accept, a bad name or parent, and a destination that exists and is not an
// empty directory, before git runs. A failed, timed-out or cancelled clone
// leaves the destination as it found it.
func (r *Repos) Clone(ctx context.Context, parent, name, rawURL string) (string, error) {
	if err := checkCloneURL(rawURL, r.protocols); err != nil {
		return "", err
	}
	if name == "" {
		if name = CloneName(rawURL); name == "" {
			return "", errNameNeeded(rawURL)
		}
	}
	if err := checkRepoName(name); err != nil {
		return "", err
	}
	pr, err := openParent(parent)
	if err != nil {
		return "", err
	}
	defer func() { _ = pr.Close() }()
	dest := filepath.Join(parent, name)
	args, err := r.argv("clone", rawURL, dest)
	if err != nil {
		return "", err
	}

	select {
	case r.slots <- struct{}{}:
	case <-ctx.Done():
		return "", ctx.Err()
	}
	defer func() { <-r.slots }()

	made, err := claimDir(pr, parent, name, true)
	if err != nil {
		return "", err
	}
	cctx, cancel := context.WithTimeout(ctx, r.timeout)
	defer cancel()
	out, err := r.run(cctx, gitCall{Dir: parent, Args: args, Timeout: r.timeout, MaxOut: repoGitOut, Env: r.env()})
	if err == nil && out.Code == 0 && !out.Capped {
		return dest, nil
	}
	release(pr, name, made)
	switch {
	case ctx.Err() != nil:
		return "", ctx.Err()
	case errors.Is(cctx.Err(), context.DeadlineExceeded):
		return "", errCloneTimeout(r.timeout)
	case err != nil:
		return "", err
	case needsAuth(out):
		return "", errCloneAuth(rawURL)
	}
	return "", errCloneFailed(rawURL, failure(out))
}

// Create makes parent/name, refused when anything is there already, and runs
// `git init` in it, returning its path. When git fails the folder is removed.
func (r *Repos) Create(ctx context.Context, parent, name string) (string, error) {
	if err := checkRepoName(name); err != nil {
		return "", err
	}
	pr, err := openParent(parent)
	if err != nil {
		return "", err
	}
	defer func() { _ = pr.Close() }()
	dest := filepath.Join(parent, name)
	args, err := r.argv("init", dest)
	if err != nil {
		return "", err
	}
	made, err := claimDir(pr, parent, name, false)
	if err != nil {
		return "", err
	}
	out, err := r.run(ctx, gitCall{Dir: dest, Args: args, Timeout: repoInitTimeout, MaxOut: repoGitOut, Env: r.env()})
	if err == nil && out.Code == 0 && !out.Capped {
		return dest, nil
	}
	release(pr, name, made)
	switch {
	case ctx.Err() != nil:
		return "", ctx.Err()
	case err != nil:
		return "", err
	}
	return "", errInitFailed(failure(out))
}
