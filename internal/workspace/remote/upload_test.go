package remote

import (
	"crypto/sha256"
	"encoding/hex"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/Guria-Studio/orch/internal/workspace/daemon"
)

func dirNames(t *testing.T, dir string) []string {
	t.Helper()
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var out []string
	for _, e := range ents {
		out = append(out, e.Name())
	}
	return out
}

func TestAnUploadOverThePipeCommitsAndNumbersATakenName(t *testing.T) {
	c, _, _ := pipeClient(t)
	dir := syncedFolder(t, c)
	data := make([]byte, 700<<10) // past the 256 KiB window: the credit loop runs
	for i := range data {
		data[i] = byte(i * 7)
	}
	sum := sha256.Sum256(data)
	for i, want := range []string{"a (1).txt", "a (2).txt"} {
		up, err := c.Files().Upload(ctxT(t), dir, "a.txt", int64(len(data)))
		if err != nil {
			t.Fatalf("Upload %d: %v", i, err)
		}
		st, err := c.UploadStream(up)
		if err != nil {
			t.Fatal(err)
		}
		if _, err := st.WriteCtx(ctxT(t), data); err != nil {
			t.Fatalf("DATA: %v", err)
		}
		res, err := c.CommitUpload(ctxT(t), up.ID, hex.EncodeToString(sum[:]))
		if err != nil || res.Path != want || !res.Renamed {
			t.Fatalf("CommitUpload = %+v, %v; want %q renamed", res, err, want)
		}
		got, err := os.ReadFile(filepath.Join(dir, want)) // #nosec G304 -- t.TempDir()
		if err != nil || sha256.Sum256(got) != sum {
			t.Errorf("%s differs from what was sent (%v)", want, err)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "a.txt")); string(b) != "hello\n" { // #nosec G304 -- t.TempDir()
		t.Errorf("a.txt = %q, want it untouched", b)
	}
}

func TestAWrongDigestOrACancelOverThePipeLeavesNothing(t *testing.T) {
	c, _, _ := pipeClient(t)
	dir := syncedFolder(t, c)
	before := dirNames(t, dir)

	up, err := c.Files().Upload(ctxT(t), dir, "new.bin", 4)
	if err != nil {
		t.Fatal(err)
	}
	st, err := c.UploadStream(up)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.WriteCtx(ctxT(t), []byte("abcd")); err != nil {
		t.Fatal(err)
	}
	if _, err := c.CommitUpload(ctxT(t), up.ID, hex.EncodeToString(make([]byte, 32))); !isCode(err, "remote.checksum") {
		t.Errorf("CommitUpload with a wrong digest = %v, want remote.checksum", err)
	}
	if got := dirNames(t, dir); !slices.Equal(got, before) {
		t.Errorf("folder holds %v after a refused commit, want %v", got, before)
	}

	up, err = c.Files().Upload(ctxT(t), dir, "new.bin", 4)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.CancelUpload(ctxT(t), up.ID); err != nil {
		t.Fatal(err)
	}
	if got := dirNames(t, dir); !slices.Equal(got, before) {
		t.Errorf("folder holds %v after a cancel, want %v", got, before)
	}
	if err := c.CancelUpload(ctxT(t), up.ID); err == nil {
		t.Error("a second cancel of the same upload succeeded")
	}
}

func TestAnUploadWhoseLinkIsCutMidwayLeavesNoTemporaryOnTheDaemon(t *testing.T) {
	c, _, rwc := pipeClient(t)
	dir := syncedFolder(t, c)
	before := dirNames(t, dir)

	const total = 4 << 20
	up, err := c.Files().Upload(ctxT(t), dir, "big.bin", total)
	if err != nil {
		t.Fatal(err)
	}
	if got := dirNames(t, dir); len(got) != len(before)+1 {
		t.Fatalf("begin left %v, want one hidden temporary beside %v", got, before)
	}
	st, err := c.UploadStream(up)
	if err != nil {
		t.Fatal(err)
	}
	// Half the bytes: WriteCtx returns once the writer took them all, and
	// they go on credit, so the daemon has consumed at least all but a window.
	if _, err := st.WriteCtx(ctxT(t), make([]byte, total/2)); err != nil {
		t.Fatalf("DATA: %v", err)
	}
	_ = rwc.Close() // the link is cut

	wait(t, done(daemon.WaitUploads), "the daemon to drop the upload")
	if got := dirNames(t, dir); !slices.Equal(got, before) {
		t.Errorf("folder holds %v after the link was cut, want %v", got, before)
	}
}
