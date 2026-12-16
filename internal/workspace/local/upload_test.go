package local

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"math/rand"
	"os"
	"path/filepath"
	"testing"

	"github.com/Guria-Studio/orch/internal/workspace"
)

func uploadRoots(dir string) Roots {
	return func(context.Context) ([]string, []string, error) { return []string{dir}, nil, nil }
}

func sumOf(b []byte) string {
	s := sha256.Sum256(b)
	return hex.EncodeToString(s[:])
}

// feed writes b to u in 64 KiB pieces, as the wire would.
func feed(t *testing.T, u *Upload, b []byte) {
	t.Helper()
	for len(b) > 0 {
		n := min(len(b), 64<<10)
		if err := u.Write(b[:n]); err != nil {
			t.Fatalf("Write: %v", err)
		}
		b = b[n:]
	}
}

func names(t *testing.T, dir string) []string {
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

func TestUpload30MiBCommitsWithTheSameSha256(t *testing.T) {
	dir := t.TempDir()
	data := make([]byte, 30<<20)
	if _, err := rand.New(rand.NewSource(1)).Read(data); err != nil { // #nosec G404 -- seeded test data, the same bytes every run
		t.Fatal(err)
	}
	u, err := BeginUpload(context.Background(), uploadRoots(dir), dir, "big.bin", int64(len(data)))
	if err != nil {
		t.Fatal(err)
	}
	feed(t, u, data)
	rel, renamed, err := u.Commit(sumOf(data))
	if err != nil || renamed || rel != "big.bin" {
		t.Fatalf("Commit = %q, %v, %v", rel, renamed, err)
	}
	got, err := os.ReadFile(filepath.Join(dir, "big.bin")) // #nosec G304 -- t.TempDir()
	if err != nil {
		t.Fatal(err)
	}
	if sumOf(got) != sumOf(data) {
		t.Error("the committed file differs from what was sent")
	}
	if n := names(t, dir); len(n) != 1 {
		t.Errorf("folder holds %v, want only big.bin", n)
	}
}

func TestUploadWithAWrongDigestLeavesNoFile(t *testing.T) {
	dir := t.TempDir()
	u, err := BeginUpload(context.Background(), uploadRoots(dir), dir, "a.txt", 5)
	if err != nil {
		t.Fatal(err)
	}
	feed(t, u, []byte("hello"))
	if _, _, err := u.Commit(sumOf([]byte("other"))); err == nil {
		t.Fatal("Commit with a wrong digest succeeded")
	} else if code, _ := workspace.CodeOf(err); code != "remote.checksum" {
		t.Errorf("Commit = %v, want remote.checksum", err)
	}
	if n := names(t, dir); len(n) != 0 {
		t.Errorf("folder holds %v after a refused commit, want nothing", n)
	}
}

func TestUploadCancelLeavesNoTemporary(t *testing.T) {
	dir := t.TempDir()
	u, err := BeginUpload(context.Background(), uploadRoots(dir), dir, "a.txt", 10)
	if err != nil {
		t.Fatal(err)
	}
	if n := names(t, dir); len(n) != 1 {
		t.Fatalf("begin left %v, want one hidden temporary", n)
	}
	feed(t, u, []byte("half"))
	u.Cancel()
	u.Cancel() // twice is fine
	if n := names(t, dir); len(n) != 0 {
		t.Errorf("folder holds %v after cancel, want nothing", n)
	}
	if err := u.Write([]byte("x")); err == nil {
		t.Error("Write after Cancel succeeded")
	}
}

func TestUploadOverAnExistingNameGetsTheNumberedForm(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "note.txt"), []byte("mine"), 0o600); err != nil {
		t.Fatal(err)
	}
	for i, want := range []string{"note (1).txt", "note (2).txt"} {
		u, err := BeginUpload(context.Background(), uploadRoots(dir), dir, "note.txt", 5)
		if err != nil {
			t.Fatal(err)
		}
		feed(t, u, []byte("hello"))
		rel, renamed, err := u.Commit(sumOf([]byte("hello")))
		if err != nil || !renamed || rel != want {
			t.Fatalf("commit %d = %q, %v, %v; want %q", i, rel, renamed, err, want)
		}
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "note.txt")); string(b) != "mine" { // #nosec G304 -- t.TempDir()
		t.Errorf("note.txt = %q, want it untouched", b)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "note (1).txt")); !bytes.Equal(b, []byte("hello")) { // #nosec G304 -- t.TempDir()
		t.Errorf("note (1).txt = %q", b)
	}
}

func TestUploadIsConfinedAndCapped(t *testing.T) {
	dir, other := t.TempDir(), t.TempDir()
	ctx := context.Background()
	if _, err := BeginUpload(ctx, uploadRoots(dir), other, "a", 1); err == nil {
		t.Error("an upload into a folder that was not added succeeded")
	} else if code, _ := workspace.CodeOf(err); code != "files.not_added" {
		t.Errorf("not added = %v, want files.not_added", err)
	}
	for _, rel := range []string{"../a", "/etc/a", "", "."} {
		if _, err := BeginUpload(ctx, uploadRoots(dir), dir, rel, 1); err == nil {
			t.Errorf("rel %q was accepted", rel)
		}
	}
	if _, err := BeginUpload(ctx, uploadRoots(dir), dir, "nope/a", 1); err == nil {
		t.Error("an upload into a missing folder succeeded")
	}
	_, err := BeginUpload(ctx, uploadRoots(dir), dir, "a", MaxUploadBytes+1)
	if code, params := workspace.CodeOf(err); code != "remote.too_large" || params["cap"] == "" {
		t.Errorf("over the cap = %v, want remote.too_large {cap}", err)
	}
	if n := names(t, dir); len(n) != 0 {
		t.Errorf("refusals left %v", n)
	}
}

func TestUploadWithTooManyOrTooFewBytesLeavesNothing(t *testing.T) {
	dir := t.TempDir()
	ctx := context.Background()
	u, _ := BeginUpload(ctx, uploadRoots(dir), dir, "a", 3)
	if err := u.Write([]byte("abcd")); err == nil {
		t.Error("a Write past the size succeeded")
	}
	u, _ = BeginUpload(ctx, uploadRoots(dir), dir, "a", 3)
	feed(t, u, []byte("ab"))
	if _, _, err := u.Commit(sumOf([]byte("ab"))); err == nil {
		t.Error("Commit of a short upload succeeded")
	}
	if n := names(t, dir); len(n) != 0 {
		t.Errorf("folder holds %v, want nothing", n)
	}
}
