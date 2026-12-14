package daemon

import (
	"bytes"
	"os"
	"path/filepath"
	"sort"
	"testing"
)

// logFiles is the names in dir, sorted.
func logFiles(t *testing.T, dir string) []string {
	t.Helper()
	ents, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range ents {
		names = append(names, e.Name())
	}
	sort.Strings(names)
	return names
}

func TestWritingPast1MiBRotatesAndKeepsTwoFiles(t *testing.T) {
	home := t.TempDir()
	path := LogPath(home)
	l, err := OpenLog(path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })

	line := append(bytes.Repeat([]byte("a"), 1023), '\n') // 1 KiB
	for i := 0; i < 1024; i++ {                            // exactly 1 MiB: no rotation yet
		if _, err := l.Write(line); err != nil {
			t.Fatal(err)
		}
	}
	if got := logFiles(t, filepath.Dir(path)); len(got) != 1 {
		t.Fatalf("at exactly 1 MiB the log rotated: %v", got)
	}

	// Past 1 MiB: the full log becomes workspace.log.1, the line starts a new one.
	if _, err := l.Write([]byte("second\n")); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); string(b) != "second\n" { // #nosec G304 -- the test's temp log
		t.Errorf("after rotating, workspace.log = %q, want only the new line", b)
	}
	if st, err := os.Stat(path + ".1"); err != nil || st.Size() != logMax {
		t.Fatalf("workspace.log.1 = %v, %v; want the full 1 MiB log", st, err)
	}

	// Past it again: the old .1 is dropped, never a third file.
	big := bytes.Repeat([]byte("b"), logMax)
	if _, err := l.Write(big); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Write([]byte("third\n")); err != nil {
		t.Fatal(err)
	}
	want := []string{"workspace.log", "workspace.log.1"}
	if got := logFiles(t, filepath.Dir(path)); len(got) != 2 || got[0] != want[0] || got[1] != want[1] {
		t.Fatalf("files after two rotations = %v, want %v", got, want)
	}
	if b, _ := os.ReadFile(path); string(b) != "third\n" { // #nosec G304 -- the test's temp log
		t.Errorf("workspace.log = %q, want the last line only", b)
	}
	one, err := os.ReadFile(path + ".1") // #nosec G304 -- the test's temp log
	if err != nil {
		t.Fatal(err)
	}
	// "second\n" plus 1 MiB of b's would pass the bound, so the b's started
	// a file of their own, and "third\n" rotated that one to .1: the files
	// with the a's and with "second" are gone.
	if !bytes.Equal(one, big) {
		t.Errorf("workspace.log.1 holds %d bytes (a's: %v, second: %v), want the 1 MiB of b's only",
			len(one), bytes.Contains(one, []byte("a")), bytes.Contains(one, []byte("second")))
	}

	// Private: the file 0600, its directory 0700.
	if st, _ := os.Stat(path); st.Mode().Perm() != 0o600 {
		t.Errorf("workspace.log mode %v, want 0600", st.Mode().Perm())
	}
	if st, _ := os.Stat(filepath.Dir(path)); st.Mode().Perm() != 0o700 {
		t.Errorf("log directory mode %v, want 0700", st.Mode().Perm())
	}
}

func TestReopeningAFullLogRotatesBeforeTheDaemonWrites(t *testing.T) {
	path := LogPath(t.TempDir())
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(path, bytes.Repeat([]byte("x"), logMax), 0o600); err != nil {
		t.Fatal(err)
	}
	l, err := openLog(path, logMax)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	if err := l.rotateIfFull(); err != nil {
		t.Fatal(err)
	}
	if st, err := os.Stat(path); err != nil || st.Size() != 0 {
		t.Errorf("workspace.log after rotateIfFull = %v, %v; want empty", st, err)
	}
	if st, err := os.Stat(path + ".1"); err != nil || st.Size() != logMax {
		t.Errorf("workspace.log.1 = %v, %v; want the full log", st, err)
	}
	// A log under the bound is left as it is, and appended to.
	if err := l.rotateIfFull(); err != nil {
		t.Fatal(err)
	}
	if _, err := l.Write([]byte("x\n")); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); string(b) != "x\n" { // #nosec G304 -- the test's temp log
		t.Errorf("workspace.log = %q", b)
	}
}

func TestOpenLogRefusesALink(t *testing.T) {
	path := LogPath(t.TempDir())
	if err := os.MkdirAll(filepath.Dir(path), 0o700); err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(t.TempDir(), "elsewhere")
	if err := os.Symlink(target, path); err != nil {
		t.Fatal(err)
	}
	if l, err := OpenLog(path); err == nil {
		_ = l.Close()
		t.Fatal("OpenLog followed a link at the log's path")
	}
	if _, err := os.Lstat(target); !os.IsNotExist(err) {
		t.Errorf("the link's target was created: %v", err)
	}
}

func TestIsLogKnowsTheWorkspaceLog(t *testing.T) {
	home := t.TempDir()
	l, err := OpenLog(LogPath(home))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = l.Close() })
	if !IsLog(l.file(), home) {
		t.Error("IsLog(the workspace log) = false")
	}
	other, err := os.CreateTemp(t.TempDir(), "other")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = other.Close() })
	if IsLog(other, home) {
		t.Error("IsLog(another file) = true")
	}
	if IsLog(nil, home) {
		t.Error("IsLog(nil) = true")
	}
}
