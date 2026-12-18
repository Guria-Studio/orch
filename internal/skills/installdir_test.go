package skills

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// write puts rel (slash-separated) under dir with content and mode.
func write(t *testing.T, dir, rel, content string, mode os.FileMode) {
	t.Helper()
	p := filepath.Join(dir, filepath.FromSlash(rel))
	if err := os.MkdirAll(filepath.Dir(p), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(p, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(p, mode); err != nil {
		t.Fatal(err)
	}
}

const skillMD = "---\nname: demo\ndescription: a demo\n---\n\n# Demo\n"

func source(t *testing.T) string {
	t.Helper()
	src := t.TempDir()
	write(t, src, "SKILL.md", skillMD, 0o644)
	write(t, src, "refs/notes.md", "notes\n", 0o644)
	return src
}

func TestValidName(t *testing.T) {
	for _, ok := range []string{"demo", "a1", "my-skill", "0x"} {
		if !ValidName(ok) {
			t.Errorf("ValidName(%q) = false", ok)
		}
	}
	for _, bad := range []string{"", "..", "../x", "a/b", `a\b`, "-x", "Demo", "a b", ".hidden", "a.b", strings.Repeat("a", 65)} {
		if ValidName(bad) {
			t.Errorf("ValidName(%q) = true", bad)
		}
	}
}

func TestScanDirListsFilesAndFlagsRisk(t *testing.T) {
	src := source(t)
	write(t, src, "run.sh", "#!/bin/sh\necho hi\n", 0o755)
	write(t, src, "tool.py", "print(1)\n", 0o644) // a script by extension, not executable bit
	if err := os.Symlink("/etc/passwd", filepath.Join(src, "leak")); err != nil {
		t.Fatal(err)
	}
	tree, err := ScanDir(src)
	if err != nil {
		t.Fatal(err)
	}
	by := map[string]TreeEntry{}
	for _, e := range tree.Entries {
		by[e.Path] = e
	}
	if !by["run.sh"].Executable || !by["run.sh"].Script {
		t.Errorf("run.sh = %+v, want executable script", by["run.sh"])
	}
	if by["tool.py"].Executable || !by["tool.py"].Script {
		t.Errorf("tool.py = %+v, want script, not executable", by["tool.py"])
	}
	if by["SKILL.md"].Script || by["SKILL.md"].Executable {
		t.Errorf("SKILL.md flagged: %+v", by["SKILL.md"])
	}
	leak := by["leak"]
	if !leak.Symlink || leak.Link != "/etc/passwd" {
		t.Errorf("leak = %+v, want a symlink to /etc/passwd", leak)
	}
	if _, ok := tree.File("leak"); ok {
		t.Error("the content of a symlink was read")
	}
	if tree.Hash == "" || tree.FileCount != 4 {
		t.Errorf("hash %q, FileCount %d (want 4 regular files)", tree.Hash, tree.FileCount)
	}
}

func TestScanDirHashTracksContentAndMode(t *testing.T) {
	src := source(t)
	a, _ := ScanDir(src)
	b, _ := ScanDir(src)
	if a.Hash != b.Hash {
		t.Fatal("same folder, different hashes")
	}
	write(t, src, "refs/notes.md", "changed\n", 0o644)
	c, _ := ScanDir(src)
	if c.Hash == a.Hash {
		t.Error("a changed file left the hash alone")
	}
	write(t, src, "refs/notes.md", "notes\n", 0o755)
	d, _ := ScanDir(src)
	if d.Hash == a.Hash {
		t.Error("a changed mode left the hash alone")
	}
}

func TestScanDirRefusals(t *testing.T) {
	t.Run("no SKILL.md", func(t *testing.T) {
		src := t.TempDir()
		write(t, src, "README.md", "x", 0o644)
		if _, err := ScanDir(src); !errors.Is(err, ErrNoSkillMD) {
			t.Errorf("err = %v, want ErrNoSkillMD", err)
		}
	})
	t.Run("SKILL.md is a symlink", func(t *testing.T) {
		src := t.TempDir()
		real := filepath.Join(t.TempDir(), "SKILL.md")
		if err := os.WriteFile(real, []byte(skillMD), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(real, filepath.Join(src, "SKILL.md")); err != nil {
			t.Fatal(err)
		}
		if _, err := ScanDir(src); !errors.Is(err, ErrNoSkillMD) {
			t.Errorf("err = %v, want ErrNoSkillMD", err)
		}
	})
	t.Run("oversized file", func(t *testing.T) {
		src := source(t)
		write(t, src, "big.bin", strings.Repeat("x", MaxFileBytes+1), 0o644)
		if _, err := ScanDir(src); !errors.Is(err, ErrTooLarge) {
			t.Errorf("err = %v, want ErrTooLarge", err)
		}
	})
	t.Run("too many files", func(t *testing.T) {
		src := source(t)
		for i := 0; i <= MaxFiles; i++ {
			write(t, src, "many/f"+strings.Repeat("a", i%7)+string(rune('a'+i%26))+string(rune('a'+i/26))+".txt", "x", 0o644)
		}
		if _, err := ScanDir(src); !errors.Is(err, ErrTooLarge) {
			t.Errorf("err = %v, want ErrTooLarge", err)
		}
	})
	t.Run("not a folder", func(t *testing.T) {
		f := filepath.Join(t.TempDir(), "f")
		if err := os.WriteFile(f, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := ScanDir(f); err == nil {
			t.Error("a file was scanned as a folder")
		}
	})
}

func TestInstallDirCopiesTheTree(t *testing.T) {
	src := source(t)
	write(t, src, "run.sh", "#!/bin/sh\n", 0o755)
	dir := t.TempDir()
	res, err := InstallDir(src, "demo", TargetClaude, Options{ClaudeDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if res.Action != ActionInstalled || res.Path != filepath.Join(dir, "demo") {
		t.Fatalf("res = %+v", res)
	}
	got, err := os.ReadFile(filepath.Join(dir, "demo", "refs", "notes.md")) // #nosec G304 -- t.TempDir()
	if err != nil || string(got) != "notes\n" {
		t.Errorf("notes.md = %q, %v", got, err)
	}
	st, err := os.Stat(filepath.Join(dir, "demo", "run.sh"))
	if err != nil || st.Mode().Perm()&0o100 == 0 {
		t.Errorf("run.sh lost its executable bit: %v, %v", st, err)
	}
	st, _ = os.Stat(filepath.Join(dir, "demo", "SKILL.md"))
	if st.Mode().Perm()&0o022 != 0 {
		t.Errorf("SKILL.md is group/other writable: %v", st.Mode())
	}
}

func TestInstallDirToCodex(t *testing.T) {
	src := source(t)
	dir := t.TempDir()
	res, err := InstallDir(src, "demo", TargetCodex, Options{CodexDir: dir})
	if err != nil || res.Path != filepath.Join(dir, "demo") {
		t.Fatalf("res = %+v, err = %v", res, err)
	}
}

func TestInstallDirOnlyDirectoryTargets(t *testing.T) {
	for _, tg := range []Target{TargetOpencode, TargetCursor, "nope"} {
		if _, err := InstallDir(source(t), "demo", tg, Options{ProjectRoot: t.TempDir()}); err == nil {
			t.Errorf("target %q accepted", tg)
		}
	}
}

func TestInstallDirRefusesBadNamesAndWritesNothing(t *testing.T) {
	dir := t.TempDir()
	parent := filepath.Dir(dir)
	for _, name := range []string{"..", "../evil", "a/b", "", "/abs", "Up"} {
		if _, err := InstallDir(source(t), name, TargetClaude, Options{ClaudeDir: dir}); err == nil {
			t.Errorf("name %q accepted", name)
		}
	}
	if es, _ := os.ReadDir(dir); len(es) != 0 {
		t.Errorf("a refused install left %d entries", len(es))
	}
	if _, err := os.Stat(filepath.Join(parent, "evil")); err == nil {
		t.Error("a traversal name escaped the skills folder")
	}
}

func TestInstallDirSkipsSymlinksInTheSource(t *testing.T) {
	src := source(t)
	secret := filepath.Join(t.TempDir(), "secret")
	if err := os.WriteFile(secret, []byte("s3cret"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink(secret, filepath.Join(src, "link")); err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	res, err := InstallDir(src, "demo", TargetClaude, Options{ClaudeDir: dir})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(filepath.Join(dir, "demo", "link")); err == nil {
		t.Error("the symlink was installed")
	}
	if len(res.Skipped) != 1 || res.Skipped[0] != "link" {
		t.Errorf("Skipped = %v, want [link]", res.Skipped)
	}
}

func TestInstallDirExistingNeedsForce(t *testing.T) {
	src := source(t)
	dir := t.TempDir()
	if _, err := InstallDir(src, "demo", TargetClaude, Options{ClaudeDir: dir}); err != nil {
		t.Fatal(err)
	}
	res, err := InstallDir(src, "demo", TargetClaude, Options{ClaudeDir: dir})
	if err != nil || res.Action != ActionUnchanged {
		t.Fatalf("second install: %+v, %v (want unchanged)", res, err)
	}
	write(t, src, "refs/notes.md", "newer\n", 0o644)
	res, err = InstallDir(src, "demo", TargetClaude, Options{ClaudeDir: dir})
	if err != nil || res.Action != ActionSkipped {
		t.Fatalf("differing install: %+v, %v (want skipped)", res, err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "demo", "refs", "notes.md")); string(b) != "notes\n" { // #nosec G304 -- t.TempDir()
		t.Errorf("skipped install overwrote the file: %q", b)
	}
	res, err = InstallDir(src, "demo", TargetClaude, Options{ClaudeDir: dir, Force: true})
	if err != nil || res.Action != ActionUpdated {
		t.Fatalf("forced install: %+v, %v (want updated)", res, err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "demo", "refs", "notes.md")); string(b) != "newer\n" { // #nosec G304 -- t.TempDir()
		t.Errorf("forced install kept the old file: %q", b)
	}
}

func TestInstallDirDryRunWritesNothing(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "skills")
	res, err := InstallDir(source(t), "demo", TargetClaude, Options{ClaudeDir: dir, DryRun: true})
	if err != nil || res.Action != ActionInstalled {
		t.Fatalf("res = %+v, err = %v", res, err)
	}
	if _, err := os.Stat(dir); err == nil {
		t.Error("a dry run created the skills folder")
	}
}

func TestInstallDirRefusesASymlinkedDestination(t *testing.T) {
	dir := t.TempDir()
	outside := t.TempDir()
	if err := os.Symlink(outside, filepath.Join(dir, "demo")); err != nil {
		t.Fatal(err)
	}
	_, err := InstallDir(source(t), "demo", TargetClaude, Options{ClaudeDir: dir, Force: true})
	if err == nil {
		t.Fatal("installed through a symlinked destination")
	}
	if es, _ := os.ReadDir(outside); len(es) != 0 {
		t.Errorf("wrote %d entries outside the skills folder", len(es))
	}
}

func TestInstallTreeInstallsWhatWasScanned(t *testing.T) {
	src := source(t)
	tree, err := ScanDir(src)
	if err != nil {
		t.Fatal(err)
	}
	write(t, src, "refs/notes.md", "swapped after the scan\n", 0o644)
	dir := t.TempDir()
	if _, err := InstallTree(tree, "demo", TargetClaude, Options{ClaudeDir: dir}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(filepath.Join(dir, "demo", "refs", "notes.md")); string(b) != "notes\n" { // #nosec G304 -- t.TempDir()
		t.Errorf("installed %q, not the scanned content", b)
	}
}

func TestStateOf(t *testing.T) {
	sk := testSkill()
	dir := t.TempDir()
	opts := Options{ClaudeDir: dir}
	st, path, err := StateOf(sk, TargetClaude, opts)
	if err != nil || st != StateMissing || path != filepath.Join(dir, "orch", "SKILL.md") {
		t.Fatalf("missing: %q %q %v", st, path, err)
	}
	if _, err := Install(sk, TargetClaude, opts); err != nil {
		t.Fatal(err)
	}
	if st, _, _ = StateOf(sk, TargetClaude, opts); st != StateCurrent {
		t.Errorf("after install: %q", st)
	}
	changed := sk
	changed.Content += "more\n"
	if st, _, _ = StateOf(changed, TargetClaude, opts); st != StateDifferent {
		t.Errorf("differing: %q", st)
	}
	if _, err := os.Stat(filepath.Join(dir, "orch", "SKILL.md")); err != nil {
		t.Fatal(err)
	}
}

func TestFrontmatter(t *testing.T) {
	got := Frontmatter("---\r\nname: \"demo\"\r\ndescription: >\r\n  folded line one\r\n  line two\r\nother: 'x'\r\n---\r\nbody")
	if got["name"] != "demo" || got["other"] != "x" || got["description"] != "folded line one line two" {
		t.Errorf("Frontmatter = %#v", got)
	}
	if len(Frontmatter("no fence")) != 0 {
		t.Error("frontmatter found where there is none")
	}
	if Body("---\nname: a\n---\n\nhello\n") != "hello\n" {
		t.Error("Body did not strip the frontmatter")
	}
}
