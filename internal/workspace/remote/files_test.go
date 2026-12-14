package remote

import (
	"context"
	"encoding/json"
	"os"
	"slices"
	"path/filepath"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// syncedFolder is a temp folder holding a.txt, b.txt and sub/, registered with
// the daemon behind c as a folder the Mac added.
func syncedFolder(t *testing.T, c *Client) string {
	t.Helper()
	dir := t.TempDir()
	for name, body := range map[string]string{"b.txt": "bee\n", "a.txt": "hello\n"} {
		if err := os.WriteFile(filepath.Join(dir, name), []byte(body), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.Mkdir(filepath.Join(dir, "sub"), 0o755); err != nil {
		t.Fatal(err)
	}
	var res struct {
		Admitted []string `json:"admitted"`
	}
	params := map[string]any{"client": "test-mac", "folders": []string{dir}}
	if err := c.conn.Call(ctxT(t), wire.MethodFoldersSync, params, &res); err != nil {
		t.Fatalf("folders.sync: %v", err)
	}
	if len(res.Admitted) != 1 || res.Admitted[0] != dir {
		t.Fatalf("folders.sync admitted %v, want [%s]", res.Admitted, dir)
	}
	return dir
}

func TestFilesListAndRead(t *testing.T) {
	c, _, _ := pipeClient(t)
	dir := syncedFolder(t, c)

	got, err := c.Files().List(ctxT(t), dir, "")
	if err != nil {
		t.Fatalf("List: %v", err)
	}
	want := []workspace.Entry{
		{Name: "sub", Path: "sub", Dir: true},
		{Name: "a.txt", Path: "a.txt"},
		{Name: "b.txt", Path: "b.txt"},
	}
	if len(got) != len(want) {
		t.Fatalf("List = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("List[%d] = %v, want %v", i, got[i], want[i])
		}
	}

	fc, err := c.Files().Read(ctxT(t), dir, "a.txt")
	if err != nil {
		t.Fatalf("Read: %v", err)
	}
	if fc.Text != "hello\n" || fc.Size != 6 || fc.Binary || fc.Truncated || fc.Version == "" {
		t.Errorf("Read = %+v", fc)
	}
}

func TestFilesRefuseWhatIsNotAdded(t *testing.T) {
	c, _, _ := pipeClient(t)
	syncedFolder(t, c)
	other := t.TempDir() // never synced: the daemon admits nothing there
	if err := os.WriteFile(filepath.Join(other, "secret"), []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Files().List(ctxT(t), other, ""); !isCode(err, "files.not_added") {
		t.Errorf("List outside the folders = %v, want files.not_added", err)
	}
	if _, err := c.Files().Read(ctxT(t), other, "secret"); !isCode(err, "files.not_added") {
		t.Errorf("Read outside the folders = %v, want files.not_added", err)
	}
}

func TestFilesReadStaysInsideTheFolder(t *testing.T) {
	c, _, _ := pipeClient(t)
	dir := syncedFolder(t, c)
	if _, err := c.Files().Read(ctxT(t), dir, "../"+filepath.Base(dir)+"/a.txt"); err == nil {
		t.Error("Read of a path leaving the folder succeeded, want a refusal")
	}
}

// Write is the local side's since F6.2.T1: the daemon's host saves, and a
// stale expected version is a conflict that leaves the file alone.
func TestFilesWriteReachesLocalSide(t *testing.T) {
	c, _, _ := pipeClient(t)
	dir := syncedFolder(t, c)
	res, err := c.Files().Write(ctxT(t), dir, "a.txt", "changed", "")
	if err != nil || !res.Conflict {
		t.Errorf("Write expecting no file over a.txt = %+v, %v; want a conflict", res, err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "a.txt")); string(b) != "hello\n" {
		t.Errorf("a.txt = %q after a conflicting Write", b)
	}
	read, err := c.Files().Read(ctxT(t), dir, "a.txt")
	if err != nil {
		t.Fatal(err)
	}
	if res, err := c.Files().Write(ctxT(t), dir, "a.txt", "changed", read.Version); err != nil || res.Conflict {
		t.Fatalf("Write at the read version = %+v, %v", res, err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "a.txt")); string(b) != "changed" {
		t.Errorf("a.txt = %q after Write", b)
	}
}

// Search is the local side's since F6.5.T2: Paths lists the server's files.
func TestSearchPathsListsTheServersFiles(t *testing.T) {
	c, _, _ := pipeClient(t)
	dir := syncedFolder(t, c)
	list, err := c.Search().Paths(ctxT(t), dir)
	if err != nil || !slices.Contains(list.Paths, "a.txt") {
		t.Errorf("Search.Paths = %+v, %v; want a.txt among the files", list, err)
	}
}

func TestUploadStubAnswersProtocol(t *testing.T) {
	c, _, _ := pipeClient(t)
	dir := syncedFolder(t, c)
	if _, err := c.Files().Upload(ctxT(t), dir, "a.bin", 1); !isCode(err, "remote.protocol") {
		t.Errorf("Files.Upload = %v, want remote.protocol", err)
	}
}

func TestFilesReadPastTheDeadlineTimesOutAndCancelsTheHandler(t *testing.T) {
	started := make(chan struct{})
	cancelled := make(chan error, 1)
	f := newFake(t, map[string]wire.Handler{
		wire.MethodFilesRead: func(ctx context.Context, _ json.RawMessage) (any, error) {
			close(started)
			<-ctx.Done() // blocks until $/cancel (or the connection) ends it
			cancelled <- ctx.Err()
			return nil, ctx.Err()
		},
	})
	f.c.fileTimeout = 50 * time.Millisecond

	_, err := f.c.Files().Read(ctxT(t), "/srv/app", "a.txt")
	if !isCode(err, "remote.timeout") {
		t.Fatalf("Read = %v, want remote.timeout", err)
	}
	wait(t, started, "the handler to start")
	if got := wait(t, cancelled, "the handler's context to be cancelled"); got != context.Canceled {
		t.Errorf("handler ctx error = %v, want context.Canceled", got)
	}
}
