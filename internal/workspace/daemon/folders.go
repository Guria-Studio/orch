package daemon

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"sort"
	"sync"

	"github.com/Guria-Studio/orch/internal/telemetry/capture"
	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/local"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// The folder registry of arch 002 (C4 *Folder registry*, D13, FR-22, FR-29,
// NFR-5): ~/.orch/workspace/folders.json holds, per client id (one per Mac),
// the folders that Mac added on this server. The union of every client's list
// is what the daemon admits (local.Options.Roots, hostopts.go): files, git,
// search, terminals and agents go through local.Admit over it, so the check is
// made here, on the server, whatever the Mac believes. Removing a server on the
// Mac does not touch it (FR-2): a stale client's entry stays, harmless.
//
// fs.browse is the folder picker's view of the server: directories only, from
// anywhere the SSH user can read, outside the confinement (it opens nothing
// but a directory listing, and returns no file name).

const (
	foldersFile = "folders.json"
	// browseCap bounds one fs.browse answer; past it the list says Truncated.
	browseCap = 2000
	// clientIDMax bounds a client id: it is a key of the file, not content.
	clientIDMax = 128
)

// foldersDoc is folders.json.
type foldersDoc struct {
	Clients map[string][]string `json:"clients"`
}

// registry is the daemon's folder registry: the file's content in memory,
// written back on every sync.
type registry struct {
	dir  string // ~/.orch/workspace
	home string // the SSH user's home: it, and what holds it, is never a folder (broad.go)

	mu      sync.Mutex
	clients map[string][]string
}

// openRegistry loads home/.orch/workspace/folders.json. A missing file is an
// empty registry; one that cannot be read or parsed is too, and the error
// says why (the daemon logs it): the server then admits nothing until a
// client syncs again, rather than admitting what it cannot vouch for. A
// folder too broad to register (tooBroad), which a registry written before
// #815 may hold, is dropped.
func openRegistry(home string) (*registry, error) {
	r := &registry{dir: filepath.Join(home, ".orch", "workspace"), home: home, clients: map[string][]string{}}
	b, err := os.ReadFile(filepath.Join(r.dir, foldersFile)) // #nosec G304 -- the user's own registry under ~/.orch
	if errors.Is(err, fs.ErrNotExist) {
		return r, nil
	}
	if err != nil {
		return r, fmt.Errorf("folder registry: %w", err)
	}
	var doc foldersDoc
	if err := json.Unmarshal(b, &doc); err != nil {
		return r, fmt.Errorf("folder registry %s: %w", filepath.Join(r.dir, foldersFile), err)
	}
	for client, folders := range doc.Clients {
		var keep []string
		for _, f := range folders {
			if validFolderPath(f) && !tooBroad(f, home) {
				keep = append(keep, f)
			}
		}
		if validClientID(client) && len(keep) > 0 {
			r.clients[client] = keep
		}
	}
	return r, nil
}

// roots is the registry as local.Roots: the union of every client's folders.
// They go as projects, so a task worktree under a registered orch project is
// admitted too (local.TaskWorktree); a plain folder matches exactly either way.
// Every admission of every method asks for it, so the breadth check of union
// is made again at each one, after symlinks.
func (r *registry) roots(context.Context) (projects, others []string, err error) {
	return r.union(), nil, nil
}

// union is every client's folders, sorted, once each, less any that is too
// broad now: a folder registered when it was a plain directory and since
// replaced by a link to "/" or to home stops being admitted (tooBroad
// resolves it at every call, not only at folders.sync).
func (r *registry) union() []string {
	r.mu.Lock()
	var all []string
	for _, folders := range r.clients {
		all = append(all, folders...)
	}
	r.mu.Unlock()
	sort.Strings(all)
	all = slices.Compact(all)
	return slices.DeleteFunc(all, func(f string) bool { return tooBroad(f, r.home) })
}

// refusal is one folder folders.sync did not admit.
type refusal struct {
	Path string `json:"path"`
	Code string `json:"code"`
}

// sync replaces client's list with the folders that pass checkFolder, writes
// the file, and returns what it admitted and refused. When the write fails
// nothing changes, in memory or on disk.
func (r *registry) sync(client string, folders []string) (admitted []string, refused []refusal, err error) {
	admitted = []string{}
	refused = []refusal{}
	for _, f := range folders {
		if code := checkFolder(f, r.home); code != "" {
			refused = append(refused, refusal{Path: f, Code: code})
			continue
		}
		if !slices.Contains(admitted, f) {
			admitted = append(admitted, f)
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	next := make(map[string][]string, len(r.clients)+1)
	for c, list := range r.clients {
		next[c] = list
	}
	if len(admitted) == 0 {
		delete(next, client)
	} else {
		next[client] = slices.Clone(admitted)
	}
	if err := r.write(next); err != nil {
		return nil, nil, err
	}
	r.clients = next
	return admitted, refused, nil
}

// write puts clients in folders.json atomically: a temporary file 0600 in
// ~/.orch/workspace (0700), synced, then renamed over the old one, all through
// the directory opened as an os.Root.
func (r *registry) write(clients map[string][]string) error {
	b, err := json.MarshalIndent(foldersDoc{Clients: clients}, "", "  ")
	if err != nil {
		return fmt.Errorf("folder registry: %w", err)
	}
	root, err := privateDir(r.dir)
	if err != nil {
		return err
	}
	defer func() { _ = root.Close() }()
	var rnd [8]byte
	if _, err := rand.Read(rnd[:]); err != nil {
		return fmt.Errorf("folder registry: %w", err)
	}
	tmp := "." + foldersFile + "." + hex.EncodeToString(rnd[:])
	f, err := root.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return fmt.Errorf("folder registry: %w", err)
	}
	_, werr := f.Write(append(b, '\n'))
	if werr == nil {
		werr = f.Sync()
	}
	if cerr := f.Close(); werr == nil {
		werr = cerr
	}
	if werr == nil {
		werr = root.Rename(tmp, foldersFile)
	}
	if werr != nil {
		_ = root.Remove(tmp)
		return fmt.Errorf("folder registry: %w", werr)
	}
	return nil
}

// privateDir makes dir (and ~/.orch above it) when missing, mode 0700, and
// opens it as an os.Root. An existing ~/.orch/workspace that is not 0700 is
// set to it: it is orch's own directory; one that is not a directory, or is a
// link, is refused.
func privateDir(dir string) (*os.Root, error) {
	for _, d := range []string{filepath.Dir(dir), dir} {
		if err := os.Mkdir(d, 0o700); err != nil && !errors.Is(err, fs.ErrExist) {
			return nil, fmt.Errorf("folder registry: %w", err)
		}
	}
	fi, err := os.Lstat(dir)
	if err != nil {
		return nil, fmt.Errorf("folder registry: %w", err)
	}
	if !fi.IsDir() {
		return nil, fmt.Errorf("folder registry: %s is not a directory", dir)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, fmt.Errorf("folder registry: %w", err)
	}
	if fi.Mode().Perm() != 0o700 {
		if err := root.Chmod(".", 0o700); err != nil {
			_ = root.Close()
			return nil, fmt.Errorf("folder registry: %w", err)
		}
	}
	return root, nil
}

// validFolderPath is the shape a registered folder must have: absolute and
// clean (no "..", no trailing slash, no doubled separator).
func validFolderPath(p string) bool {
	return p != "" && filepath.IsAbs(p) && filepath.Clean(p) == p
}

func validClientID(id string) bool {
	return id != "" && len(id) <= clientIDMax
}

// checkFolder is "" when p can be registered, else the refusal's code:
// files.not_added for a path that is not absolute and clean (as
// local.TaskWorktree's step 1 refuses it), remote.folder_too_broad for one
// that is, or resolves to, "/", home, an ancestor of home or a system root
// (tooBroad), remote.not_a_folder for one that is missing, unreadable or not
// a directory.
func checkFolder(p, home string) string {
	if !validFolderPath(p) {
		return codeNotAdded
	}
	if tooBroad(p, home) {
		return codeTooBroad
	}
	fi, err := os.Stat(p)
	if err != nil || !fi.IsDir() {
		return codeNotAFolder
	}
	return ""
}

const (
	codeNotAdded   = "files.not_added"
	codeNotAFolder = "remote.not_a_folder"
	codeTooBroad   = "remote.folder_too_broad"
)

func errNotAFolder(path string) error {
	return workspace.NewCoded("remote.not_a_folder", "the folder "+path+" does not exist on the server or cannot be read", "path", path)
}

// --- Wire methods ---

type foldersSyncParams struct {
	Client  string   `json:"client"`
	Folders []string `json:"folders"`
}

type foldersSyncResult struct {
	Admitted []string  `json:"admitted"`
	Refused  []refusal `json:"refused"`
}

type fsBrowseParams struct {
	Path string `json:"path"`
}

// foldersSync replaces the calling Mac's list (folders.sync).
func (c *conn) foldersSync(_ context.Context, params json.RawMessage) (any, error) {
	var p foldersSyncParams
	if err := decode(params, &p); err != nil {
		return nil, err
	}
	if !validClientID(p.Client) {
		return nil, &wire.Error{Code: wire.CodeInvalidParams, Message: "folders.sync: a client id of 1 to 128 bytes is required"}
	}
	admitted, refused, err := c.d.folders.sync(p.Client, p.Folders)
	if err != nil {
		return nil, err
	}
	// The portfolio follows the registry: a project folder added here shows
	// in /api/portfolio, one removed is released (a no-op when the union did
	// not change).
	capture.Serves(c.d.folders.union()...) // each may turn error reports off
	c.d.portfolio.reopen(c.d.folders.union())
	return foldersSyncResult{Admitted: admitted, Refused: refused}, nil
}

// fsBrowse lists the subdirectories of path ("" is the SSH user's home), for
// the folder picker (fs.browse). It never returns a file's name or content.
func (c *conn) fsBrowse(ctx context.Context, params json.RawMessage) (any, error) {
	var p fsBrowseParams
	if len(params) > 0 {
		if err := decode(params, &p); err != nil {
			return nil, err
		}
	}
	return browse(ctx, c.d.home, p.Path)
}

// browse is fs.browse: the directories directly under path (home when ""),
// sorted by name, at most browseCap. A link to a directory counts as one; a
// file, a link to a file and a broken link are left out.
func browse(ctx context.Context, home, path string) (workspace.DirList, error) {
	if path == "" {
		path = home
	}
	if !validFolderPath(path) {
		return workspace.DirList{}, local.ErrNotAdded(path)
	}
	entries, err := os.ReadDir(path)
	if err != nil {
		return workspace.DirList{}, errNotAFolder(path)
	}
	list := workspace.DirList{Path: path, Dirs: []string{}}
	for _, e := range entries { // ReadDir sorts by name
		if err := ctx.Err(); err != nil {
			return workspace.DirList{}, err
		}
		if !isDir(path, e) {
			continue
		}
		if len(list.Dirs) == browseCap {
			list.Truncated = true
			break
		}
		list.Dirs = append(list.Dirs, e.Name())
	}
	return list, nil
}

// isDir is whether e, an entry of dir, is a directory or a link to one.
func isDir(dir string, e fs.DirEntry) bool {
	if e.IsDir() {
		return true
	}
	if e.Type()&fs.ModeSymlink == 0 {
		return false
	}
	fi, err := os.Stat(filepath.Join(dir, e.Name()))
	return err == nil && fi.IsDir()
}
