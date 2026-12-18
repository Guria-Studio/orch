package daemon

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"testing"

	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// #815: the server sets a boundary of its own (NFR-5, FR-29, G5), not only
// the one the folder list the Mac sends draws. folders.sync refuses a folder
// that covers too much of the server ("/", the SSH user's home, an ancestor
// of it, a system root), whatever path or symlink names it; a terminal starts
// in home only when the request asks for home explicitly. The rest of the
// raw-RPC suite (confine_test.go) is replayed after such a sync, so the
// escapes it refuses are still refused once a client tried to widen the
// boundary.

// broadFolders are paths naming a folder too broad to register: the root,
// home, an ancestor of home, system roots, and links to the root and to home.
func broadFolders(t *testing.T, home string) []string {
	t.Helper()
	links := realTemp(t)
	toRoot, toHome := filepath.Join(links, "to-root"), filepath.Join(links, "to-home")
	if err := os.Symlink("/", toRoot); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(home, toHome); err != nil {
		t.Fatal(err)
	}
	// /tmp is /private/tmp on macOS, /etc /private/etc: both spellings must
	// be refused, the alias by what it resolves to.
	return []string{"/", home, filepath.Dir(home), toRoot, toHome, "/etc", "/usr", "/bin", "/var", "/tmp", "/dev"}
}

func TestFoldersSyncRefusesTooBroadFoldersAndAdmitsTheRestOfTheBatch(t *testing.T) {
	c, w := confineFixture(t)
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(home, "work", "app")
	mustWrite(t, filepath.Join(sub, "README.md"), []byte("app\n"))
	mustWrite(t, filepath.Join(home, "canary.png"), w.secret)

	broad := broadFolders(t, home)
	var res foldersSyncResult
	if err := c.Call(ctxT(t), wire.MethodFoldersSync, foldersSyncParams{Client: confineClient, Folders: append(slices.Clone(broad), sub, w.p)}, &res); err != nil {
		t.Fatalf("folders.sync of a mixed batch failed as a whole: %v; want only the broad folders refused", err)
	}
	if !slices.Equal(res.Admitted, []string{sub, w.p}) {
		t.Errorf("admitted = %v, want [%s %s]: a subfolder of home and a project are fine", res.Admitted, sub, w.p)
	}
	refused := map[string]string{}
	for _, r := range res.Refused {
		refused[r.Path] = r.Code
	}
	for _, p := range broad {
		if refused[p] != codeTooBroad {
			t.Errorf("folders.sync(%s) refused with %q, want %s", p, refused[p], codeTooBroad)
		}
	}
	if len(res.Refused) != len(broad) {
		t.Errorf("refused = %+v, want the %d broad folders only", res.Refused, len(broad))
	}

	// None of them is admitted by any method that takes a root, and the
	// escapes the suite tries are still refused after the attempt.
	notAdded := []string{"files.not_added"}
	for _, p := range broad {
		w.refusesRoot(t, c, p, notAdded...)
	}
	w.refusesRoot(t, c, w.outside, notAdded...)
	w.refusesRoot(t, c, w.sibling, notAdded...)
	w.refusesRoot(t, c, w.p+"/../outside", notAdded...)
	for _, m := range relMethods(w.p, "linkdir/canary.png") {
		out, err := raw(t, c, m.method, m.params)
		w.escapeRefused(t, m.method+"(linkdir/canary.png)", out, err)
	}
	if _, err := raw(t, c, wire.MethodFilesList, filesRelParams{Root: sub}); err != nil {
		t.Errorf("files.list in the admitted subfolder of home: %v", err)
	}
	w.untouched(t)
}

func TestAFolderSwappedForALinkToTheRootAfterTheSyncIsNoLongerAdmitted(t *testing.T) {
	c, w := confineFixture(t)
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	sub := filepath.Join(home, "app")
	mustWrite(t, filepath.Join(sub, "README.md"), []byte("app\n"))
	syncFolders(t, c, confineClient, sub, w.p)
	if _, err := raw(t, c, wire.MethodFilesList, filesRelParams{Root: sub}); err != nil {
		t.Fatalf("files.list in the synced folder: %v", err)
	}

	if err := os.RemoveAll(sub); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("/", sub); err != nil {
		t.Fatal(err)
	}
	w.refusesRoot(t, c, sub, "files.not_added")
	w.untouched(t)
}

func TestARegistryWrittenBeforeTheCheckDropsTooBroadFoldersOnLoad(t *testing.T) {
	home := realTemp(t)
	ok := filepath.Join(home, "app")
	if err := os.MkdirAll(ok, 0o755); err != nil {
		t.Fatal(err)
	}
	regDir := filepath.Join(home, ".orch", "workspace")
	b, _ := json.Marshal(foldersDoc{Clients: map[string][]string{"mac-a": {"/", home, filepath.Dir(home), "/etc", ok}}})
	mustWrite(t, filepath.Join(regDir, foldersFile), b)
	r, err := openRegistry(home)
	if err != nil {
		t.Fatal(err)
	}
	if got := r.union(); !slices.Equal(got, []string{ok}) {
		t.Errorf("a registry naming / and home admits %v, want [%s]", got, ok)
	}
	projects, others, _ := r.roots(ctxT(t))
	if !slices.Equal(projects, []string{ok}) || len(others) != 0 {
		t.Errorf("roots = %v %v, want [%s]", projects, others, ok)
	}
}

func TestTermOpenInHomeIsAnExplicitOptIn(t *testing.T) {
	f := startDaemon(t)
	c, _ := dial(t, f.sock)
	project := realTemp(t)
	syncFolders(t, c, "mac-a", project)
	notAdded := func(what string, err error) {
		t.Helper()
		if code, _ := workspace.CodeOf(err); code != "files.not_added" {
			t.Errorf("%s = %v (code %q), want files.not_added", what, err, code)
		}
	}

	// No flag: neither "" nor home itself is a folder this server admits, for
	// a shell or for an agent's CLI.
	sh := []string{"/bin/sh", "-c", "echo pwned > pwned.txt"}
	_, err := raw(t, c, wire.MethodTermOpen, termOpenParams{Argv: sh, Cols: 80, Rows: 24})
	notAdded(`term.open(dir "")`, err)
	_, err = raw(t, c, wire.MethodTermOpen, termOpenParams{Dir: f.home, Argv: sh, Cols: 80, Rows: 24})
	notAdded("term.open(home)", err)
	_, err = raw(t, c, wire.MethodTermOpen, termOpenParams{Argv: []string{"claude"}, Cols: 80, Rows: 24})
	notAdded(`term.open(dir "", an agent's CLI)`, err)
	// The flag names home: with another folder it is a contradiction.
	if _, err := raw(t, c, wire.MethodTermOpen, termOpenParams{Home: true, Dir: project, Cols: 80, Rows: 24}); err == nil {
		t.Error("term.open {home: true, dir: <a project>} was accepted")
	}
	noSessions(t, c)
	if _, err := os.Stat(filepath.Join(f.home, "pwned.txt")); err == nil {
		t.Error("a refused term.open ran its command in home")
	}

	// With the flag, a terminal starts in home, for "" and for home spelled out.
	real, err := filepath.EvalSymlinks(f.home)
	if err != nil {
		t.Fatal(err)
	}
	for _, dir := range []string{"", f.home} {
		var opened termOpenResult
		argv := []string{"/bin/sh", "-c", "echo PWD:$(pwd -P):; read x"}
		if err := c.Call(ctxT(t), wire.MethodTermOpen, termOpenParams{Home: true, Dir: dir, Argv: argv, Cols: 80, Rows: 24}, &opened); err != nil {
			t.Fatalf("term.open {home: true, dir: %q}: %v", dir, err)
		}
		st := attach(t, c, opened.ID)
		readUntil(t, st, regexp.MustCompile("PWD:"+regexp.QuoteMeta(real)+":"))
		if s, ok := f.d.sessions.Get(opened.ID); !ok || s.Dir != f.home {
			t.Errorf("session = %+v, want dir %s", s, f.home)
		}
		input(t, st, "\n")
	}
}

func TestAgentsRefuseTooBroadFoldersAfterASyncTriedToAddThem(t *testing.T) {
	_, c, w := agentConfineFixture(t)
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	agentConfig(t, home)
	broad := broadFolders(t, home)
	var res foldersSyncResult
	if err := c.Call(ctxT(t), wire.MethodFoldersSync, foldersSyncParams{Client: confineClient, Folders: append(slices.Clone(broad), w.p)}, &res); err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(res.Admitted, []string{w.p}) {
		t.Fatalf("admitted = %v, want [%s]", res.Admitted, w.p)
	}
	w.refusesAgents(t, c, append(broad, ""), "files.not_added")
}
