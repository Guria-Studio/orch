package local

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/Guria-Studio/orch/internal/workspace"
)

// addedFolder is a folder Roots names (as one of the others, not an orch
// project), with a file in it, beside a folder it does not name.
func addedFolder(t *testing.T) (roots Roots, added, outside string) {
	t.Helper()
	base, err := filepath.EvalSymlinks(t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	added = filepath.Join(base, "added")
	outside = filepath.Join(base, "outside")
	for _, d := range []string{added, outside} {
		if err := os.Mkdir(d, 0o750); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(added, "a.txt"), []byte("a"), 0o600); err != nil {
		t.Fatal(err)
	}
	return fixedRoots(nil, []string{added}), added, outside
}

func TestAdmitAnAddedFolder(t *testing.T) {
	roots, added, _ := addedFolder(t)
	r, err := Admit(context.Background(), roots, added)
	if err != nil {
		t.Fatalf("Admit(%s) = %v", added, err)
	}
	defer func() { _ = r.Close() }()
	if r.Name() != added {
		t.Errorf("Admit root = %s; want %s", r.Name(), added)
	}
	if _, err := r.Stat("a.txt"); err != nil {
		t.Errorf("the admitted root does not see a.txt: %v", err)
	}

	// An orch project is admitted too, and so is a host's own Roots.
	h := New(Options{Roots: fixedRoots([]string{added}, nil)}).(Admitter)
	r2, err := h.Admit(context.Background(), added)
	if err != nil {
		t.Fatalf("host Admit(%s) = %v", added, err)
	}
	_ = r2.Close()
}

func TestAdmitRefusesWithNotAdded(t *testing.T) {
	roots, added, outside := addedFolder(t)
	link := filepath.Join(added, "out")
	if err := os.Symlink(outside, link); err != nil {
		t.Fatal(err)
	}
	sep := string(filepath.Separator)
	for name, root := range map[string]string{
		"a path outside every root":       outside,
		"a symlink pointing out of a root": link,
		"a .. escape":                      added + sep + ".." + sep + "outside",
		"a .. back to the root":            added + sep + "x" + sep + "..",
		"a relative path":                  "added",
		"no path at all":                   "",
	} {
		t.Run(name, func(t *testing.T) {
			r, err := Admit(context.Background(), roots, root)
			if r != nil {
				_ = r.Close()
				t.Fatalf("Admit(%q) returned a handle", root)
			}
			if code, params := workspace.CodeOf(err); code != "files.not_added" || params["root"] != root {
				t.Errorf("Admit(%q) = %v (%q %v); want files.not_added {root}", root, err, code, params)
			}
		})
	}
}

func TestAdmitWithNoRootsAdmitsNothing(t *testing.T) {
	_, added, _ := addedFolder(t)
	r, err := New(Options{}).(Admitter).Admit(context.Background(), added)
	if r != nil {
		_ = r.Close()
		t.Fatal("a host with no Roots admitted a folder")
	}
	if code, _ := workspace.CodeOf(err); code != "files.not_added" {
		t.Errorf("Admit with no Roots = %v; want files.not_added", err)
	}
}

func TestAdmitPassesOnTheRootsError(t *testing.T) {
	boom := errors.New("the registry is unreadable")
	roots := func(context.Context) ([]string, []string, error) { return nil, nil, boom }
	if r, err := Admit(context.Background(), roots, "/anything"); r != nil || !errors.Is(err, boom) {
		t.Errorf("Admit with a failing Roots = %v, %v; want no handle and its error", r, err)
	}
}
