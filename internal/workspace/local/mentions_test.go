package local

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// The composer's @ picker: files and folders whose name holds the query (or
// whose path does, for a query with a slash), folders marked, .git and
// node_modules left out, nothing outside the admitted folder.
func TestFindMentions(t *testing.T) {
	root, outside := t.TempDir(), t.TempDir()
	mk := func(base, rel, body string) {
		t.Helper()
		p := filepath.Join(base, rel)
		if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	mk(root, "src/main.ts", "x")
	mk(root, "src/sub/deep.ts", "x")
	mk(root, "node_modules/sdk/index.js", "x")
	mk(root, ".git/HEAD", "ref: refs/heads/main\n")
	mk(outside, "secret.txt", "s")
	// A symlink resolving outside the folder is never followed.
	if err := os.Symlink(outside, filepath.Join(root, "escape")); err != nil {
		t.Skip("symlinks unavailable:", err)
	}
	f := newTF("", root).f

	got, err := f.FindMentions(bg, root, "S")
	if err != nil {
		t.Fatal(err)
	}
	paths := map[string]bool{}
	for _, e := range got {
		paths[e.Path] = e.Dir
	}
	if dir, ok := paths["src"]; !ok || !dir {
		t.Errorf("FindMentions S = %+v; want the src folder, marked", got)
	}
	if dir, ok := paths["src/sub/deep.ts"]; !ok || dir {
		t.Errorf("FindMentions S = %+v; want deep.ts, a file", got)
	}
	for p := range paths {
		if strings.HasPrefix(p, "node_modules") || strings.HasPrefix(p, ".git") {
			t.Errorf("FindMentions walked into %s", p)
		}
	}
	if got, _ := f.FindMentions(bg, root, "src/sub"); len(got) != 2 || got[0].Path != "src/sub" || got[1].Path != "src/sub/deep.ts" {
		t.Errorf("FindMentions src/sub = %+v", got)
	}
	if got, _ := f.FindMentions(bg, root, "   "); len(got) != 0 {
		t.Errorf("an empty query = %+v", got)
	}

	// A file resolving outside the folder is not found; the folder not added
	// is refused.
	if got, _ := f.FindMentions(bg, root, "secret"); len(got) != 0 {
		t.Errorf("FindMentions found a file outside the folder: %+v", got)
	}
	if _, err := f.FindMentions(bg, outside, "secret"); err == nil {
		t.Error("FindMentions searched a folder that was not added")
	}

	// Capped.
	for i := range MaxMentions + 5 {
		mk(root, fmt.Sprintf("many/item%03d.txt", i), "x")
	}
	if got, _ := f.FindMentions(bg, root, "item"); len(got) != MaxMentions {
		t.Errorf("FindMentions item = %d entries, want the cap of %d", len(got), MaxMentions)
	}
}
