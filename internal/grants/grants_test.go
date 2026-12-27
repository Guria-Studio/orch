package grants

import (
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"testing"
	"time"
)

func write(t *testing.T, root, body string) string {
	t.Helper()
	p := filepath.Join(root, filepath.FromSlash(Rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
	return p
}

// A grant keeps when and through what it was made, and is recorded once.
func TestMergeRecordsWhenAndVia(t *testing.T) {
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	out, added, err := Merge(nil, []string{"Bash(cat:*)", "Bash(cat:*)"}, "cli", at)
	if err != nil || !slices.Equal(added, []string{"Bash(cat:*)"}) {
		t.Fatalf("added = %q, %v", added, err)
	}
	got, err := Parse(out)
	if err != nil || len(got) != 1 || got[0] != (Grant{Rule: "Bash(cat:*)", At: "2026-01-02T03:04:05Z", Via: "cli"}) {
		t.Fatalf("Parse = %+v, %v", got, err)
	}
	if out2, added, err := Merge(out, []string{"Bash(cat:*)"}, "desktop", at); err != nil || out2 != nil || added != nil {
		t.Errorf("a second grant = %q, %q, %v; want nothing to write", out2, added, err)
	}
	if _, _, err := Merge([]byte("{nope"), []string{"WebFetch"}, "cli", at); err == nil {
		t.Error("a ledger that does not parse was rewritten")
	}
}

func TestRead(t *testing.T) {
	const one = `{"version":1,"grants":[{"rule":"WebFetch","at":"2026-01-02T03:04:05Z","via":"cli"}]}`
	root := t.TempDir()
	if got := Read(root); len(got) != 0 {
		t.Errorf("no ledger: %q", got)
	}
	p := write(t, root, one)
	if got := Read(root); !slices.Equal(got, []string{"WebFetch"}) {
		t.Errorf("Read = %q", got)
	}

	// A ledger that came with the repository was not written by orch here.
	for _, args := range [][]string{{"init", "-q"}, {"add", "-f", Rel}} {
		if out, err := exec.Command("git", append([]string{"-C", root}, args...)...).CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	if got := Read(root); len(got) != 0 {
		t.Errorf("a ledger git tracks: %q, want none", got)
	}

	// Nor is one that points elsewhere.
	other := t.TempDir()
	if err := os.Remove(p); err != nil {
		t.Fatal(err)
	}
	elsewhere := filepath.Join(other, "g.json")
	if err := os.WriteFile(elsewhere, []byte(one), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(elsewhere, p); err != nil {
		t.Fatal(err)
	}
	if got := Read(t.TempDir()); len(got) != 0 {
		t.Errorf("Read = %q", got)
	}
	if got := Read(root); len(got) != 0 {
		t.Errorf("a symlinked ledger: %q, want none", got)
	}
}
