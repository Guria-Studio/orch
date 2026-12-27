package acp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func runnerHome(t *testing.T) string {
	t.Helper()
	worktreeWithNpmrc(t)
	return filepath.Join(os.Getenv("HOME"), RunnerRoot)
}

func TestTheRunnersRootMustBeTheUsersOwnFolder(t *testing.T) {
	for name, spoil := range map[string]func(root string) error{
		"a link": func(root string) error { return os.Symlink(t.TempDir(), root) },
		"others can write": func(root string) error {
			if err := os.Mkdir(root, 0o700); err != nil {
				return err
			}
			return os.Chmod(root, 0o777) // #nosec G302 -- what the test is about
		},
		"not a folder": func(root string) error { return os.WriteFile(root, nil, 0o600) },
	} {
		t.Run(name, func(t *testing.T) {
			root := runnerHome(t)
			if err := os.MkdirAll(filepath.Dir(root), 0o700); err != nil {
				t.Fatal(err)
			}
			if err := spoil(root); err != nil {
				t.Fatal(err)
			}
			d, err := NewRunnerDir()
			if err == nil {
				d.Close()
				t.Fatal("made a folder there")
			}
			if !strings.Contains(err.Error(), root) {
				t.Error(err)
			}
		})
	}
}

// What a crash left goes at the next start: only orch's own names, only those
// nobody holds, and nothing a link leads to.
func TestLeftRunnerFoldersAreSwept(t *testing.T) {
	root := runnerHome(t)
	held, err := NewRunnerDir()
	if err != nil {
		t.Fatal(err)
	}
	defer held.Close()
	elsewhere := t.TempDir()
	keep := filepath.Join(elsewhere, "keep")
	stale := filepath.Join(root, "r-"+strings.Repeat("a", 32))
	other := filepath.Join(root, "mine")
	link := filepath.Join(root, "r-"+strings.Repeat("b", 32))
	for _, err := range []error{
		os.WriteFile(keep, nil, 0o600), os.Mkdir(stale, 0o700), os.Mkdir(other, 0o700),
		os.Symlink(elsewhere, link), os.Symlink(elsewhere, filepath.Join(stale, "out")),
	} {
		if err != nil {
			t.Fatal(err)
		}
	}
	next, err := NewRunnerDir()
	if err != nil {
		t.Fatal(err)
	}
	next.Close()
	if _, err := os.Lstat(stale); !os.IsNotExist(err) {
		t.Error("the stale folder is left")
	}
	if _, err := os.Lstat(next.Path); !os.IsNotExist(err) {
		t.Error("a closed folder is left")
	}
	for _, path := range []string{held.Path, other, link, keep} {
		if _, err := os.Lstat(path); err != nil {
			t.Errorf("removed %s", path)
		}
	}
}

func TestAHandedFolderIsCheckedAndLeftToItsMaker(t *testing.T) {
	root := runnerHome(t)
	made, err := NewRunnerDir()
	if err != nil {
		t.Fatal(err)
	}
	defer made.Close()
	d, err := OpenRunnerDir(made.Path)
	if err != nil {
		t.Fatal(err)
	}
	d.Close()
	if _, err := os.Stat(made.Path); err != nil {
		t.Fatal("the bridge removed the engine's folder")
	}
	for _, path := range []string{t.TempDir(), root, made.Path + "/.."} {
		if _, err := OpenRunnerDir(path); err == nil {
			t.Errorf("took %s", path)
		}
	}
	if err := os.WriteFile(filepath.Join(made.Path, ".npmrc"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := OpenRunnerDir(made.Path); err == nil {
		t.Error("took a folder with more than the package.json")
	}
}
