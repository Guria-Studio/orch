package daemon

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// F6.1.T3: the folder registry, folders.sync and fs.browse. Every call goes
// through a loopback daemon over its unix socket, as a Mac's would.

func syncFolders(t *testing.T, c *wire.Conn, client string, folders ...string) foldersSyncResult {
	t.Helper()
	var res foldersSyncResult
	if err := c.Call(ctxT(t), wire.MethodFoldersSync, foldersSyncParams{Client: client, Folders: folders}, &res); err != nil {
		t.Fatalf("folders.sync: %v", err)
	}
	return res
}

func TestFoldersSyncAdmitsADirAndRefusesTheRestWithTheirCodes(t *testing.T) {
	f := startDaemon(t)
	c, _ := dial(t, f.sock)
	dir := t.TempDir()
	file := filepath.Join(dir, "notes.txt")
	if err := os.WriteFile(file, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	missing := filepath.Join(dir, "gone")
	res := syncFolders(t, c, "mac-a", dir, "relative/path", file, missing, dir+"/../"+filepath.Base(dir))

	if !slices.Equal(res.Admitted, []string{dir}) {
		t.Errorf("admitted = %v, want [%s]", res.Admitted, dir)
	}
	want := []refusal{
		{Path: "relative/path", Code: "files.not_added"},
		{Path: file, Code: "remote.not_a_folder"},
		{Path: missing, Code: "remote.not_a_folder"},
		{Path: dir + "/../" + filepath.Base(dir), Code: "files.not_added"}, // not clean
	}
	if !slices.Equal(res.Refused, want) {
		t.Errorf("refused = %+v, want %+v", res.Refused, want)
	}
	if got := f.d.folders.union(); !slices.Equal(got, []string{dir}) {
		t.Errorf("the daemon admits %v, want [%s]", got, dir)
	}
}

func TestFoldersSyncUnionsClientsAndOneDoesNotDropTheOther(t *testing.T) {
	f := startDaemon(t)
	c, _ := dial(t, f.sock)
	a, b, a2 := t.TempDir(), t.TempDir(), t.TempDir()
	syncFolders(t, c, "mac-a", a)
	syncFolders(t, c, "mac-b", b)
	want := []string{a, b}
	slices.Sort(want)
	if got := f.d.folders.union(); !slices.Equal(got, want) {
		t.Errorf("union = %v, want %v", got, want)
	}
	// mac-a replaces its own list: a goes, a2 comes, mac-b's b stays.
	syncFolders(t, c, "mac-a", a2)
	want = []string{a2, b}
	slices.Sort(want)
	if got := f.d.folders.union(); !slices.Equal(got, want) {
		t.Errorf("after mac-a's second sync, union = %v, want %v", got, want)
	}
	// An empty list removes the client, not the other's folders.
	syncFolders(t, c, "mac-a")
	if got := f.d.folders.union(); !slices.Equal(got, []string{b}) {
		t.Errorf("after mac-a synced nothing, union = %v, want [%s]", got, b)
	}
	if err := c.Call(ctxT(t), wire.MethodFoldersSync, foldersSyncParams{Folders: []string{a}}, nil); err == nil {
		t.Error("folders.sync with no client id was accepted")
	}
}

func TestFolderRegistrySurvivesARestart(t *testing.T) {
	f := startDaemon(t)
	c, _ := dial(t, f.sock)
	dir := t.TempDir()
	syncFolders(t, c, "mac-a", dir)

	regDir := filepath.Join(f.home, ".orch", "workspace")
	fi, err := os.Stat(regDir)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o700 {
		t.Errorf("%s mode = %v, want 0700", regDir, fi.Mode().Perm())
	}
	fi, err = os.Stat(filepath.Join(regDir, foldersFile))
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("folders.json mode = %v, want 0600", fi.Mode().Perm())
	}
	entries, err := os.ReadDir(regDir)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 {
		t.Errorf("%s holds %d entries, want folders.json alone (no temporary left)", regDir, len(entries))
	}
	b, err := os.ReadFile(filepath.Join(regDir, foldersFile)) // #nosec G304 -- the test's registry
	if err != nil {
		t.Fatal(err)
	}
	var doc foldersDoc
	if err := json.Unmarshal(b, &doc); err != nil || !slices.Equal(doc.Clients["mac-a"], []string{dir}) {
		t.Errorf("folders.json = %s (%v), want {clients: {mac-a: [%s]}}", b, err, dir)
	}

	if err := f.shutdown(); err != nil {
		t.Fatal(err)
	}
	d2, err := New(Options{Home: f.home, Socket: filepath.Join(shortDir(t), "ws.sock"), Logf: f.logs.logf})
	if err != nil {
		t.Fatal(err)
	}
	if got := d2.folders.union(); !slices.Equal(got, []string{dir}) {
		t.Errorf("after a restart the daemon admits %v, want [%s]", got, dir)
	}
}

func TestFsBrowseListsOnlyDirectories(t *testing.T) {
	f := startDaemon(t)
	c, _ := dial(t, f.sock)
	dir := t.TempDir()
	for _, d := range []string{"src", "docs", ".hidden"} {
		if err := os.Mkdir(filepath.Join(dir, d), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	for _, name := range []string{"README.md", "secret.env"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte("content"), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Symlink(filepath.Join(dir, "src"), filepath.Join(dir, "link-to-dir")); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(filepath.Join(dir, "README.md"), filepath.Join(dir, "link-to-file")); err != nil {
		t.Fatal(err)
	}

	var list workspace.DirList
	if err := c.Call(ctxT(t), wire.MethodFsBrowse, fsBrowseParams{Path: dir}, &list); err != nil {
		t.Fatalf("fs.browse: %v", err)
	}
	want := []string{".hidden", "docs", "link-to-dir", "src"}
	if list.Path != dir || !slices.Equal(list.Dirs, want) || list.Truncated {
		t.Errorf("fs.browse %s = %+v, want dirs %v", dir, list, want)
	}

	// "" is the SSH user's home, outside any registered folder.
	if err := os.Mkdir(filepath.Join(f.home, "projects"), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := c.Call(ctxT(t), wire.MethodFsBrowse, fsBrowseParams{}, &list); err != nil {
		t.Fatalf("fs.browse home: %v", err)
	}
	if list.Path != f.home || !slices.Contains(list.Dirs, "projects") {
		t.Errorf("fs.browse \"\" = %+v, want home %s with projects", list, f.home)
	}

	err := c.Call(ctxT(t), wire.MethodFsBrowse, fsBrowseParams{Path: filepath.Join(dir, "README.md")}, &list)
	if code, _ := workspace.CodeOf(err); code != "remote.not_a_folder" {
		t.Errorf("fs.browse of a file = %v (code %q), want remote.not_a_folder", err, code)
	}
	err = c.Call(ctxT(t), wire.MethodFsBrowse, fsBrowseParams{Path: "relative"}, &list)
	if code, _ := workspace.CodeOf(err); code != "files.not_added" {
		t.Errorf("fs.browse of a relative path = %v (code %q), want files.not_added", err, code)
	}
}

func TestTermOpenInASyncedFolderStartsThereAndElsewhereIsRefused(t *testing.T) {
	f := startDaemon(t)
	c, _ := dial(t, f.sock)
	synced, unsynced := t.TempDir(), t.TempDir()
	syncFolders(t, c, "mac-a", synced)

	var opened termOpenResult
	argv := []string{"/bin/sh", "-c", "echo PWD:$(pwd -P):; read x"}
	if err := c.Call(ctxT(t), wire.MethodTermOpen, termOpenParams{Dir: synced, Argv: argv, Cols: 80, Rows: 24}, &opened); err != nil {
		t.Fatalf("term.open in a synced folder: %v", err)
	}
	real, err := filepath.EvalSymlinks(synced)
	if err != nil {
		t.Fatal(err)
	}
	st := attach(t, c, opened.ID)
	readUntil(t, st, regexp.MustCompile("PWD:"+regexp.QuoteMeta(real)+":"))
	if s, ok := f.d.sessions.Get(opened.ID); !ok || s.Dir != synced {
		t.Errorf("session = %+v, want dir %s", s, synced)
	}
	input(t, st, "\n")

	err = c.Call(ctxT(t), wire.MethodTermOpen, termOpenParams{Dir: unsynced, Cols: 80, Rows: 24}, nil)
	if code, params := workspace.CodeOf(err); code != "files.not_added" || params["root"] != unsynced {
		t.Fatalf("term.open in an unsynced folder = %v (code %q, params %v), want files.not_added", err, code, params)
	}
}

// fakePortfolio stands in for cli.PortfolioHandler (daemon does not import
// cli): /api/portfolio lists the base name of every folder it was opened
// over that holds .orchestrator/, and each open and close is counted.
type fakePortfolio struct {
	mu             sync.Mutex
	opened, closed int
}

func (f *fakePortfolio) open(_ context.Context, folders []string, _ func(string, ...any)) (http.Handler, func(), error) {
	var ids []string
	for _, dir := range folders {
		if fi, err := os.Stat(filepath.Join(dir, ".orchestrator")); err == nil && fi.IsDir() {
			ids = append(ids, filepath.Base(dir))
		}
	}
	f.mu.Lock()
	f.opened++
	f.mu.Unlock()
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/portfolio", func(w http.ResponseWriter, _ *http.Request) {
		_ = json.NewEncoder(w).Encode(map[string][]string{"projects": ids})
	})
	return mux, func() {
		f.mu.Lock()
		f.closed++
		f.mu.Unlock()
	}, nil
}

func (f *fakePortfolio) counts() (opened, closed int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.opened, f.closed
}

func portfolioOver(t *testing.T, c *wire.Conn) string {
	t.Helper()
	var resp workspace.HTTPResponse
	if err := c.Call(ctxT(t), wire.MethodOrchHTTP, workspace.HTTPRequest{Method: http.MethodGet, Path: "/api/portfolio"}, &resp); err != nil {
		t.Fatalf("orch.http /api/portfolio: %v", err)
	}
	if resp.Status != http.StatusOK {
		t.Fatalf("orch.http /api/portfolio = %d %s", resp.Status, resp.Body)
	}
	return string(resp.Body)
}

// F7.1.T1: the portfolio follows the folder registry. Syncing a new project
// folder reopens it, so the project shows in /api/portfolio through
// orch.http; the portfolio served before is released; a sync that does not
// change the admitted set does not reopen it.
func TestFoldersSyncOfANewProjectFolderShowsItInThePortfolio(t *testing.T) {
	fp := &fakePortfolio{}
	f := startDaemon(t, func(d *Daemon) { d.portfolio.open = fp.open })
	c, _ := dial(t, f.sock)

	var none workspace.HTTPResponse
	if err := c.Call(ctxT(t), wire.MethodOrchHTTP, workspace.HTTPRequest{Method: http.MethodGet, Path: "/api/portfolio"}, &none); err != nil {
		t.Fatal(err)
	}
	if none.Status != http.StatusServiceUnavailable {
		t.Errorf("before any sync, /api/portfolio = %d, want 503 (no project)", none.Status)
	}

	alpha := filepath.Join(t.TempDir(), "alpha")
	beta := filepath.Join(t.TempDir(), "beta")
	for _, p := range []string{alpha, beta} {
		if err := os.MkdirAll(filepath.Join(p, ".orchestrator"), 0o750); err != nil {
			t.Fatal(err)
		}
	}
	syncFolders(t, c, "mac-a", alpha)
	if body := portfolioOver(t, c); !strings.Contains(body, `"alpha"`) || strings.Contains(body, `"beta"`) {
		t.Errorf("after syncing alpha, /api/portfolio = %s; want alpha only", body)
	}
	syncFolders(t, c, "mac-a", alpha, beta)
	if body := portfolioOver(t, c); !strings.Contains(body, `"alpha"`) || !strings.Contains(body, `"beta"`) {
		t.Errorf("after syncing beta, /api/portfolio = %s; want alpha and beta", body)
	}
	if opened, closed := fp.counts(); opened != 2 || closed != 1 {
		t.Errorf("opened %d, closed %d; want 2 and 1 (the first released when the second opened)", opened, closed)
	}
	syncFolders(t, c, "mac-a", beta, alpha) // same set
	if opened, _ := fp.counts(); opened != 2 {
		t.Errorf("a sync that changed nothing reopened the portfolio (%d opens)", opened)
	}
}

// A panic while the projects are opened is one more reason there is none to
// serve: the registry keeps the folder, so a daemon that let it through would
// not start again, for any Mac of this server.
func TestAPanicOpeningThePortfolioDoesNotStopTheDaemon(t *testing.T) {
	home, folder := t.TempDir(), t.TempDir()
	r, err := openRegistry(home)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := r.sync("mac-a", []string{folder}); err != nil {
		t.Fatal(err)
	}
	var logged strings.Builder
	d, err := New(Options{
		Home: home,
		Portfolio: func(context.Context, []string, func(string, ...any)) (http.Handler, func(), error) {
			panic("that folder")
		},
		Logf: func(format string, args ...any) { fmt.Fprintf(&logged, format+"\n", args...) },
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = d.Close() })
	resp, err := d.host.Orch().HTTP(t.Context(), workspace.HTTPRequest{Path: "/api/portfolio"})
	if err != nil {
		t.Fatal(err)
	}
	if resp.Status != http.StatusServiceUnavailable || !strings.Contains(string(resp.Body), "that folder") {
		t.Errorf("/api/portfolio = %d %q, want 503 and what happened", resp.Status, resp.Body)
	}
	if !strings.Contains(logged.String(), "that folder") || !strings.Contains(logged.String(), "folders_test.go") {
		t.Errorf("the log does not say what panicked and where:\n%s", &logged)
	}
}

func TestRunMethodsRefuseAFolderNoClientAdded(t *testing.T) {
	f := startDaemon(t)
	c, _ := dial(t, f.sock)
	// run.start (F7.2.T1), run.stop (F7.2.T2) and run.attach (F7.2.T3) are
	// filled: a folder no client added is refused before anything starts, is
	// signalled or is tailed.
	for _, m := range []string{wire.MethodRunStart, wire.MethodRunStartWith, wire.MethodRunStop, wire.MethodRunAttach} {
		err := c.Call(ctxT(t), m, map[string]any{"root": f.home}, nil)
		if code, _ := workspace.CodeOf(err); code != "files.not_added" {
			t.Errorf("%s on a folder not added = %v, want files.not_added", m, err)
		}
	}
}
