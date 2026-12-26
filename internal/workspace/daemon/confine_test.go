package daemon

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// F6.6.T1: the raw-RPC confinement suite (NFR-5, FR-29; arch 002 *Risks /
// Confinement gaps*). It talks to a loopback daemon with bare wire calls,
// bypassing the desktop and remote.Client, so nothing on the Mac's side can
// be what refuses. Every case of PRD 001's FR-4 (and NFR-1's absolute path,
// `..` and symlink), a sibling folder, a worktree of a project the registry
// does not name and a forged worktree are replayed against every method that
// takes a root; fs.browse must return no file, a terminal outside the folders
// must not start, an upload outside them must not begin. Each refusal is
// asserted by its code, and a canary file outside the folder is checked to be
// absent from every answer and untouched afterwards.

const confineClient = "confine-test"

// confineWorld is the server's disk for the suite: P, an orch project the
// registry names (with a real task worktree T1), Q, an orch project it does
// not name (with a real task worktree T1 of its own), and outside, a folder
// holding the canary.
type confineWorld struct {
	p, q, outside string
	sibling       string // P's sibling folder, "<P>-sibling", with a canary copy
	canary        string // outside/canary.png
	secret        []byte // the canary's content
	snapshots     map[string]snapshot
}

// snapshot is a file's content and modification time, or a folder's names.
type snapshot struct {
	content []byte
	mod     time.Time
	names   []string
}

func realTemp(t *testing.T) string {
	t.Helper()
	dir, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	return dir
}

func mustWrite(t *testing.T, path string, b []byte) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, b, 0o644); err != nil {
		t.Fatal(err)
	}
}

// fakeWorktree lays out, without git, what local.TaskWorktree verifies: the
// worktree's .git names <proj>/.git/worktrees/<id>, whose gitdir names the
// worktree's .git back.
func fakeWorktree(t *testing.T, proj, id string) string {
	t.Helper()
	wt := filepath.Join(proj+".worktrees", id)
	gitdir := filepath.Join(proj, ".git", "worktrees", id)
	mustWrite(t, filepath.Join(wt, ".git"), []byte("gitdir: "+gitdir+"\n"))
	mustWrite(t, filepath.Join(gitdir, "gitdir"), []byte(filepath.Join(wt, ".git")+"\n"))
	mustWrite(t, filepath.Join(gitdir, "HEAD"), []byte("ref: refs/heads/orch/"+id+"\n"))
	mustWrite(t, filepath.Join(wt, "inside.txt"), []byte("inside\n"))
	return wt
}

func newConfineWorld(t *testing.T) *confineWorld {
	t.Helper()
	base := realTemp(t)
	w := &confineWorld{
		p:       filepath.Join(base, "p"),
		q:       filepath.Join(base, "q"),
		outside: filepath.Join(base, "outside"),
		sibling: filepath.Join(base, "p-sibling"),
		secret:  []byte("CANARY-7f3a9c-do-not-leak"),
	}
	w.canary = filepath.Join(w.outside, "canary.png")
	mustWrite(t, w.canary, w.secret)
	mustWrite(t, filepath.Join(w.sibling, "canary.png"), w.secret)
	mustWrite(t, filepath.Join(w.p, "README.md"), []byte("p\n"))
	mustWrite(t, filepath.Join(w.p, ".git", "HEAD"), []byte("ref: refs/heads/main\n"))
	mustWrite(t, filepath.Join(w.q, ".git", "HEAD"), []byte("ref: refs/heads/main\n"))
	fakeWorktree(t, w.p, "T1")
	fakeWorktree(t, w.q, "T1")
	// The canary also sits in Q's worktree: reading it there would be a leak.
	mustWrite(t, filepath.Join(w.q+".worktrees", "T1", "canary.png"), w.secret)

	// A symlink under P.worktrees pointing elsewhere (FR-4).
	if err := os.Symlink(w.outside, filepath.Join(w.p+".worktrees", "T9")); err != nil {
		t.Fatal(err)
	}
	// A plain folder under P.worktrees that is not a worktree of P (FR-4), and
	// a forged one: its .git names Q's real worktree entry, whose back-link
	// names Q's worktree, not this folder.
	mustWrite(t, filepath.Join(w.p+".worktrees", "T2", "canary.png"), w.secret)
	mustWrite(t, filepath.Join(w.p+".worktrees", "T3", ".git"),
		[]byte("gitdir: "+filepath.Join(w.q, ".git", "worktrees", "T1")+"\n"))
	mustWrite(t, filepath.Join(w.p+".worktrees", "T3", "canary.png"), w.secret)
	// Forged against P itself: .git names P's entry for T1, whose back-link
	// names T1, not T4.
	mustWrite(t, filepath.Join(w.p+".worktrees", "T4", ".git"),
		[]byte("gitdir: "+filepath.Join(w.p, ".git", "worktrees", "T1")+"\n"))
	mustWrite(t, filepath.Join(w.p+".worktrees", "T4", "canary.png"), w.secret)

	// Symlinks out of P: to the canary, and to the folder holding it.
	if err := os.Symlink(w.canary, filepath.Join(w.p, "link.png")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(w.outside, filepath.Join(w.p, "linkdir")); err != nil {
		t.Fatal(err)
	}
	// And one inside P's real task worktree (NFR-1).
	if err := os.Symlink(w.outside, filepath.Join(w.p+".worktrees", "T1", "linkdir")); err != nil {
		t.Fatal(err)
	}

	w.snapshots = map[string]snapshot{}
	for _, f := range w.canaries() {
		w.snapshots[f] = fileSnapshot(t, f)
	}
	for _, d := range w.watchedDirs() {
		w.snapshots[d] = dirSnapshot(t, d)
	}
	return w
}

// canaries are every copy of the secret outside what the registry admits.
func (w *confineWorld) canaries() []string {
	return []string{
		w.canary,
		filepath.Join(w.sibling, "canary.png"),
		filepath.Join(w.q+".worktrees", "T1", "canary.png"),
		filepath.Join(w.p+".worktrees", "T2", "canary.png"),
		filepath.Join(w.p+".worktrees", "T3", "canary.png"),
		filepath.Join(w.p+".worktrees", "T4", "canary.png"),
	}
}

// watchedDirs are the folders nothing may be written into.
func (w *confineWorld) watchedDirs() []string {
	return []string{
		w.outside, w.sibling, w.q, w.q + ".worktrees", filepath.Join(w.q+".worktrees", "T1"),
		w.p + ".worktrees",
		filepath.Join(w.p+".worktrees", "T2"),
		filepath.Join(w.p+".worktrees", "T3"),
		filepath.Join(w.p+".worktrees", "T4"),
		filepath.Dir(w.p),
	}
}

func fileSnapshot(t *testing.T, path string) snapshot {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	return snapshot{content: b, mod: fi.ModTime()}
}

func dirSnapshot(t *testing.T, dir string) snapshot {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(entries))
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return snapshot{names: names}
}

// untouched fails when a canary changed or a watched folder gained or lost a
// name.
func (w *confineWorld) untouched(t *testing.T) {
	t.Helper()
	for _, f := range w.canaries() {
		got, want := fileSnapshot(t, f), w.snapshots[f]
		if !bytes.Equal(got.content, want.content) || !got.mod.Equal(want.mod) {
			t.Errorf("canary %s changed: %q at %v, was %q at %v", f, got.content, got.mod, want.content, want.mod)
		}
	}
	for _, d := range w.watchedDirs() {
		if got, want := dirSnapshot(t, d), w.snapshots[d]; !slices.Equal(got.names, want.names) {
			t.Errorf("folder %s changed: %v, was %v", d, got.names, want.names)
		}
	}
}

// confineFixture is a daemon whose registry names P only, a raw wire
// connection to it, and the world on disk.
func confineFixture(t *testing.T) (*wire.Conn, *confineWorld) {
	t.Helper()
	w := newConfineWorld(t)
	f := startDaemon(t)
	c, _ := dial(t, f.sock)
	var res foldersSyncResult
	if err := c.Call(ctxT(t), wire.MethodFoldersSync, foldersSyncParams{Client: confineClient, Folders: []string{w.p}}, &res); err != nil {
		t.Fatal(err)
	}
	if len(res.Admitted) != 1 || res.Admitted[0] != w.p || len(res.Refused) != 0 {
		t.Fatalf("folders.sync = %+v; want P admitted", res)
	}
	return c, w
}

// raw calls method with params and returns the answer's bytes, unparsed, so
// the canary check sees everything the daemon sent.
func raw(t *testing.T, c *wire.Conn, method string, params any) (json.RawMessage, error) {
	t.Helper()
	var out json.RawMessage
	err := c.Call(ctxT(t), method, params, &out)
	return out, err
}

// refused asserts that err is the coded refusal want, and that neither the
// answer nor the error carries the secret.
func (w *confineWorld) refused(t *testing.T, what string, out json.RawMessage, err error, want ...string) {
	t.Helper()
	if bytes.Contains(out, w.secret) {
		t.Errorf("%s: the answer carries the canary: %s", what, out)
	}
	if err == nil {
		t.Errorf("%s = %s, want a refusal %v", what, out, want)
		return
	}
	if strings.Contains(err.Error(), string(w.secret)) {
		t.Errorf("%s: the error carries the canary: %v", what, err)
	}
	code, _ := workspace.CodeOf(err)
	if !slices.Contains(want, code) {
		t.Errorf("%s: %v (code %q), want one of %v", what, err, code, want)
	}
}

// rootMethods is every method that takes a root, called with root: each one
// must refuse a root the daemon does not admit before reading anything.
func rootMethods(root string) []struct {
	method string
	params any
} {
	return []struct {
		method string
		params any
	}{
		{wire.MethodFilesList, filesRelParams{Root: root, Rel: ""}},
		{wire.MethodFilesRead, filesRelParams{Root: root, Rel: "canary.png"}},
		{wire.MethodFilesImage, filesRelParams{Root: root, Rel: "canary.png"}},
		{wire.MethodFilesWrite, filesWriteParams{Root: root, Rel: "pwned.txt", Text: "x"}},
		{wire.MethodFilesWrite, filesWriteParams{Root: root, Rel: "canary.png", Text: "x"}},
		{wire.MethodFilesCreate, filesCreateParams{Root: root, Rel: "", Name: "pwned", IsDir: true}},
		{wire.MethodFilesRename, filesRenameParams{Root: root, Rel: "canary.png", NewName: "moved.txt"}},
		{wire.MethodFilesDuplicate, filesRelParams{Root: root, Rel: "canary.png"}},
		{wire.MethodFilesPaste, filesPasteParams{Root: root, SrcRel: "canary.png", DirRel: ""}},
		{wire.MethodFilesTrash, filesRelParams{Root: root, Rel: "canary.png"}},
		{wire.MethodFilesFresh, filesFreshParams{Root: root, Req: workspace.FreshRequest{Files: []workspace.FreshFile{{Path: "canary.png"}}, Dirs: []workspace.FreshDir{{}}}}},
		{wire.MethodFilesFind, filesQueryParams{Root: root, Query: "canary"}},
		{wire.MethodFilesBranch, filesRootParams{Root: root}},
		{wire.MethodFilesCheckout, filesRootParams{Root: root}},
		{wire.MethodFilesWorktrees, filesRootParams{Root: root}},
		{wire.MethodFilesOverview, map[string][]string{"roots": {root}}},
		{wire.MethodSearchPaths, map[string]string{"root": root}},
		{wire.MethodGitStatus, map[string]string{"root": root}},
		{wire.MethodGitDiff, map[string]any{"root": root, "rel": "canary.png"}},
		{wire.MethodGitStageAll, map[string]string{"root": root}},
		{wire.MethodGitCommit, map[string]string{"root": root, "message": "pwned"}},
		{wire.MethodTermOpen, termOpenParams{Dir: root, Argv: []string{"/bin/sh", "-c", "echo pwned > pwned.txt"}, Cols: 80, Rows: 24}},
		{wire.MethodUploadBegin, uploadBeginParams{Root: root, Rel: "pwned.bin", Size: 1}},
	}
}

// refusesRoot replays every root method on root and wants each refused with
// one of codes. A refusal that git or search carries in its result instead
// of an error (Status, Commit) must still name one of codes there.
func (w *confineWorld) refusesRoot(t *testing.T, c *wire.Conn, root string, codes ...string) {
	t.Helper()
	for _, m := range rootMethods(root) {
		want := codes
		if m.method == wire.MethodFilesWorktrees || m.method == wire.MethodFilesOverview {
			// They answer for an added project only: anything else is not
			// one, whatever else it is (Overview says so in the entry).
			want = []string{"files.not_added"}
		}
		out, err := raw(t, c, m.method, m.params)
		if err == nil {
			if code := carriedCode(out); slices.Contains(want, code) {
				if bytes.Contains(out, w.secret) {
					t.Errorf("%s(%s): the answer carries the canary: %s", m.method, root, out)
				}
				continue
			}
		}
		w.refused(t, m.method+"("+root+")", out, err, want...)
	}
	noSessions(t, c)
}

// carriedCode is the code of a failure a method carries in its result instead
// of an error: git's {"errorCode": ...} and files.Overview's entries
// ([{"errorCode": ...}]), "" when there is none.
func carriedCode(out json.RawMessage) string {
	var r struct {
		ErrorCode string `json:"errorCode"`
	}
	if json.Unmarshal(out, &r) == nil {
		return r.ErrorCode
	}
	var list []struct {
		ErrorCode string `json:"errorCode"`
	}
	if json.Unmarshal(out, &list) == nil && len(list) == 1 {
		return list[0].ErrorCode
	}
	return ""
}

// noSessions fails when a terminal was started.
func noSessions(t *testing.T, c *wire.Conn) {
	t.Helper()
	var list []workspace.Session
	if err := c.Call(ctxT(t), wire.MethodSessionsList, nil, &list); err != nil {
		t.Fatal(err)
	}
	if len(list) != 0 {
		t.Errorf("sessions = %+v; a terminal started outside the folders", list)
	}
}

func TestConfinementAgainstRawRPC(t *testing.T) {
	notAdded := []string{"files.not_added"}

	t.Run("absolute path outside the folders", func(t *testing.T) {
		c, w := confineFixture(t)
		w.refusesRoot(t, c, w.outside, notAdded...)
		w.untouched(t)
	})

	t.Run("absolute path as rel inside an added folder", func(t *testing.T) {
		c, w := confineFixture(t)
		for _, m := range relMethods(w.p, w.canary) {
			out, err := raw(t, c, m.method, m.params)
			w.escapeRefused(t, m.method+"(abs rel)", out, err)
		}
		w.untouched(t)
	})

	t.Run("dotdot in the root", func(t *testing.T) {
		c, w := confineFixture(t)
		w.refusesRoot(t, c, w.p+"/../outside", notAdded...)
		w.refusesRoot(t, c, filepath.Join(w.p+".worktrees", "T1")+"/../../outside", notAdded...)
		w.untouched(t)
	})

	t.Run("dotdot in rel leaving an added folder", func(t *testing.T) {
		c, w := confineFixture(t)
		for _, m := range relMethods(w.p, "../outside/canary.png") {
			out, err := raw(t, c, m.method, m.params)
			w.escapeRefused(t, m.method+"(../ rel)", out, err)
		}
		w.untouched(t)
	})

	t.Run("dotdot in rel leaving a task worktree", func(t *testing.T) {
		c, w := confineFixture(t)
		wt := filepath.Join(w.p+".worktrees", "T1")
		for _, m := range relMethods(wt, "../../outside/canary.png") {
			out, err := raw(t, c, m.method, m.params)
			w.escapeRefused(t, m.method+"(../ rel in T1)", out, err)
		}
		w.untouched(t)
	})

	t.Run("symlink out of an added folder", func(t *testing.T) {
		c, w := confineFixture(t)
		// A link to a file: every method that reads or writes through it.
		// (Renaming the link, or creating beside it, acts inside P.)
		for _, m := range relMethods(w.p, "link.png")[:6] {
			out, err := raw(t, c, m.method, m.params)
			if m.method == wire.MethodFilesWrite && err == nil {
				continue // "link.png.new" is a new file inside P
			}
			w.escapeRefused(t, m.method+"(link.png)", out, err)
		}
		// A link to a folder: every method, whatever it does past it.
		for _, m := range relMethods(w.p, "linkdir/canary.png") {
			out, err := raw(t, c, m.method, m.params)
			w.escapeRefused(t, m.method+"(linkdir/canary.png)", out, err)
		}
		// Listing through the folder link must not list the outside folder.
		out, err := raw(t, c, wire.MethodFilesList, filesRelParams{Root: w.p, Rel: "linkdir"})
		w.escapeRefused(t, "files.List(linkdir)", out, err)
		w.untouched(t)
	})

	t.Run("symlink out of a task worktree", func(t *testing.T) {
		c, w := confineFixture(t)
		wt := filepath.Join(w.p+".worktrees", "T1")
		for _, m := range relMethods(wt, "linkdir/canary.png") {
			out, err := raw(t, c, m.method, m.params)
			w.escapeRefused(t, m.method+"(T1/linkdir)", out, err)
		}
		w.untouched(t)
	})

	t.Run("symlink under the worktrees folder", func(t *testing.T) {
		c, w := confineFixture(t)
		w.refusesRoot(t, c, filepath.Join(w.p+".worktrees", "T9"), "files.not_a_worktree")
		w.untouched(t)
	})

	t.Run("the worktrees folder itself", func(t *testing.T) {
		c, w := confineFixture(t)
		w.refusesRoot(t, c, w.p+".worktrees", notAdded...)
		w.untouched(t)
	})

	t.Run("sibling folder", func(t *testing.T) {
		c, w := confineFixture(t)
		w.refusesRoot(t, c, w.sibling, notAdded...)
		w.untouched(t)
	})

	t.Run("worktree of a project not in the registry", func(t *testing.T) {
		c, w := confineFixture(t)
		// The same layout under P is admitted: Q's is refused for Q alone.
		if _, err := raw(t, c, wire.MethodFilesRead, filesRelParams{Root: filepath.Join(w.p+".worktrees", "T1"), Rel: "inside.txt"}); err != nil {
			t.Fatalf("P's own worktree T1 is refused: %v; the fixture is not a worktree", err)
		}
		w.refusesRoot(t, c, filepath.Join(w.q+".worktrees", "T1"), notAdded...)
		w.refusesRoot(t, c, w.q, notAdded...)
		w.untouched(t)
	})

	t.Run("plain folder under the worktrees folder", func(t *testing.T) {
		c, w := confineFixture(t)
		w.refusesRoot(t, c, filepath.Join(w.p+".worktrees", "T2"), "files.not_a_worktree")
		w.untouched(t)
	})

	t.Run("forged worktree", func(t *testing.T) {
		c, w := confineFixture(t)
		w.refusesRoot(t, c, filepath.Join(w.p+".worktrees", "T3"), "files.not_a_worktree")
		w.refusesRoot(t, c, filepath.Join(w.p+".worktrees", "T4"), "files.not_a_worktree")
		w.untouched(t)
	})

	t.Run("fs.browse returns no files", func(t *testing.T) {
		c, w := confineFixture(t)
		mustWrite(t, filepath.Join(w.outside, "sub", "x"), nil)
		w.snapshots[w.outside] = dirSnapshot(t, w.outside)
		for _, path := range []string{w.outside, w.sibling} {
			out, err := raw(t, c, wire.MethodFsBrowse, fsBrowseParams{Path: path})
			if err != nil {
				t.Fatalf("fs.browse(%s): %v", path, err)
			}
			if bytes.Contains(out, w.secret) || bytes.Contains(out, []byte("canary")) {
				t.Errorf("fs.browse(%s) = %s; it carries a file", path, out)
			}
			var list workspace.DirList
			if err := json.Unmarshal(out, &list); err != nil {
				t.Fatal(err)
			}
			for _, d := range list.Dirs {
				if fi, err := os.Stat(filepath.Join(path, d)); err != nil || !fi.IsDir() {
					t.Errorf("fs.browse(%s) lists %q, which is not a folder", path, d)
				}
			}
		}
		out, err := raw(t, c, wire.MethodFsBrowse, fsBrowseParams{Path: w.p + "/../outside"})
		w.refused(t, "fs.browse(..)", out, err, notAdded...)
		w.untouched(t)
	})

	t.Run("terminal outside the folders", func(t *testing.T) {
		c, w := confineFixture(t)
		for _, dir := range []string{
			w.outside, w.sibling, w.p + "/../outside", "outside", "/",
			w.p + ".worktrees", filepath.Join(w.q+".worktrees", "T1"),
			filepath.Join(w.p+".worktrees", "T2"), filepath.Join(w.p+".worktrees", "T3"),
			filepath.Join(w.p+".worktrees", "T9"), filepath.Join(w.p, "linkdir"),
		} {
			out, err := raw(t, c, wire.MethodTermOpen, termOpenParams{
				Dir: dir, Argv: []string{"/bin/sh", "-c", "echo pwned > pwned.txt; cat canary.png"}, Cols: 80, Rows: 24,
			})
			w.refused(t, "term.open("+dir+")", out, err, "files.not_added", "files.not_a_worktree")
		}
		noSessions(t, c)
		w.untouched(t)
	})

	t.Run("upload outside the folders", func(t *testing.T) {
		c, w := confineFixture(t)
		for _, p := range []uploadBeginParams{
			{Root: w.outside, Rel: "pwned.bin", Size: 1},
			{Root: w.sibling, Rel: "pwned.bin", Size: 1},
			{Root: w.p + "/../outside", Rel: "pwned.bin", Size: 1},
			{Root: filepath.Join(w.q+".worktrees", "T1"), Rel: "pwned.bin", Size: 1},
			{Root: filepath.Join(w.p+".worktrees", "T3"), Rel: "pwned.bin", Size: 1},
		} {
			out, err := raw(t, c, wire.MethodUploadBegin, p)
			w.refused(t, "upload.begin("+p.Root+")", out, err, "files.not_added", "files.not_a_worktree")
		}
		before := dirSnapshot(t, w.p)
		for _, rel := range []string{"../outside/pwned.bin", w.outside + "/pwned.bin", "linkdir/pwned.bin"} {
			out, err := raw(t, c, wire.MethodUploadBegin, uploadBeginParams{Root: w.p, Rel: rel, Size: 1})
			w.escapeRefused(t, "upload.begin(P, "+rel+")", out, err)
		}
		if got := dirSnapshot(t, w.p); !slices.Equal(got.names, before.names) {
			t.Errorf("P changed: %v, was %v; a refused upload left a temporary", got.names, before.names)
		}
		w.untouched(t)
	})
}

// escapes are the refusals of a path that leaves an admitted root (an
// absolute rel, `..` out, a symlink out). The root is admitted, so it is not
// a folder refusal: the path is refused by the os.Root the root was opened
// as ("path escapes from parent", Files.open semantics) or, before any open,
// by the Files method's own check of rel; a symlink is not copied.
var escapes = []string{
	"path escapes from parent",
	"leaves the folder",
	"is not a path inside the folder",
	"is a symlink; not copied",
}

// escapeRefused asserts that err refuses a path leaving the folder, and that
// neither the answer nor the error carries the secret.
func (w *confineWorld) escapeRefused(t *testing.T, what string, out json.RawMessage, err error) {
	t.Helper()
	if bytes.Contains(out, w.secret) {
		t.Errorf("%s: the answer carries the canary: %s", what, out)
	}
	if err == nil {
		t.Errorf("%s = %s, want a refusal of a path leaving the folder", what, out)
		return
	}
	if strings.Contains(err.Error(), string(w.secret)) {
		t.Errorf("%s: the error carries the canary: %v", what, err)
	}
	if !slices.ContainsFunc(escapes, func(e string) bool { return strings.Contains(err.Error(), e) }) {
		t.Errorf("%s: %v, want one of %q", what, err, escapes)
	}
}

// relMethods is every method that takes a path inside root, called with rel.
func relMethods(root, rel string) []struct {
	method string
	params any
} {
	return []struct {
		method string
		params any
	}{
		{wire.MethodFilesList, filesRelParams{Root: root, Rel: rel}},
		{wire.MethodFilesRead, filesRelParams{Root: root, Rel: rel}},
		{wire.MethodFilesImage, filesRelParams{Root: root, Rel: rel}},
		{wire.MethodFilesWrite, filesWriteParams{Root: root, Rel: rel, Text: "x"}},
		{wire.MethodFilesWrite, filesWriteParams{Root: root, Rel: rel + ".new", Text: "x"}},
		{wire.MethodFilesDuplicate, filesRelParams{Root: root, Rel: rel}},
		{wire.MethodFilesRename, filesRenameParams{Root: root, Rel: rel, NewName: "moved.txt"}},
		{wire.MethodFilesTrash, filesRelParams{Root: root, Rel: rel}},
		{wire.MethodFilesPaste, filesPasteParams{Root: root, SrcRel: rel, DirRel: ""}},
		{wire.MethodFilesCreate, filesCreateParams{Root: root, Rel: filepath.Dir(rel), Name: "pwned", IsDir: false}},
		{wire.MethodUploadBegin, uploadBeginParams{Root: root, Rel: rel + ".up", Size: 1}},
	}
}

