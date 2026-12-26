package main

import (
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"
)

func writeTestFile(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	if err := os.WriteFile(path, []byte(content), mode); err != nil {
		t.Fatal(err)
	}
	// The umask may have narrowed it.
	if err := os.Chmod(path, mode); err != nil {
		t.Fatal(err)
	}
}

func readTestFile(t *testing.T, path string) string {
	t.Helper()
	b, err := os.ReadFile(path) // #nosec G304 -- the test's own temp file
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func entryNames(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	return names
}

func TestSaveSettingsKeepsAnUnreadableFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "desktop.json")
	writeTestFile(t, path, "{", 0o600)
	err := saveSettings(path, Settings{Projects: []string{"/a"}})
	code, params := codeOf(err)
	if code != "settings.unreadable" || params["path"] != path {
		t.Errorf("saveSettings = %v (code %q, params %v), want settings.unreadable naming %s", err, code, params, path)
	}
	if got := readTestFile(t, path); got != "{" {
		t.Errorf("the file holds %q, want it untouched", got)
	}
}

func TestSaveSettingsWritesPrivatelyAndLeavesNoTemporaryFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "desktop.json")
	writeTestFile(t, path, "{}", 0o644)
	if err := saveSettings(path, Settings{Projects: []string{"/a"}}); err != nil {
		t.Fatal(err)
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("mode = %o, want 600", fi.Mode().Perm())
	}
	if got := entryNames(t, dir); !slices.Equal(got, []string{"desktop.json"}) {
		t.Errorf("folder holds %v, want only desktop.json", got)
	}
}

func TestWriteFileAtomicThatCannotRenameLeavesNothing(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "desktop.json")
	if err := os.Mkdir(target, 0o750); err != nil {
		t.Fatal(err)
	}
	if err := writeFileAtomic(target, []byte("{}")); err == nil {
		t.Fatal("writing over a folder succeeded")
	}
	if got := entryNames(t, dir); !slices.Equal(got, []string{"desktop.json"}) {
		t.Errorf("folder holds %v, want only the target", got)
	}
}

// A desktop.json linked from a dotfiles folder stays a link, relative or
// absolute, and also before its target exists.
func TestWriteFileAtomicFollowsASymlink(t *testing.T) {
	for name, tc := range map[string]struct {
		relative bool
		exists   bool
	}{
		"absolute":               {exists: true},
		"relative":               {relative: true, exists: true},
		"target not yet written": {},
	} {
		t.Run(name, func(t *testing.T) {
			dir := t.TempDir()
			dotfiles := filepath.Join(dir, "dotfiles")
			if err := os.Mkdir(dotfiles, 0o750); err != nil {
				t.Fatal(err)
			}
			target := filepath.Join(dotfiles, "desktop.json")
			if tc.exists {
				writeTestFile(t, target, "old", 0o600)
			}
			link := filepath.Join(dir, "desktop.json")
			to := target
			if tc.relative {
				to = filepath.Join("dotfiles", "desktop.json")
			}
			if err := os.Symlink(to, link); err != nil {
				t.Skip("no symlinks here:", err)
			}
			if err := writeFileAtomic(link, []byte("new")); err != nil {
				t.Fatal(err)
			}
			fi, err := os.Lstat(link)
			if err != nil {
				t.Fatal(err)
			}
			if fi.Mode()&os.ModeSymlink == 0 {
				t.Error("the link was replaced by a file")
			}
			if got := readTestFile(t, target); got != "new" {
				t.Errorf("target holds %q, want new", got)
			}
		})
	}
}

func TestSetAsideNeverReplacesAFile(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "desktop.json")
	now := time.Date(2026, 3, 4, 5, 6, 7, 0, time.FixedZone("x", 3600))
	var moved []string
	for _, content := range []string{"first", "second", "third"} {
		writeTestFile(t, path, content, 0o600)
		to, err := setAside(path, now)
		if err != nil {
			t.Fatal(err)
		}
		moved = append(moved, to)
	}
	base := path + ".broken-20260304T040607Z"
	if want := []string{base, base + "-2", base + "-3"}; !slices.Equal(moved, want) {
		t.Fatalf("moved to %v, want %v", moved, want)
	}
	for i, content := range []string{"first", "second", "third"} {
		if got := readTestFile(t, moved[i]); got != content {
			t.Errorf("%s holds %q, want %q", moved[i], got, content)
		}
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Errorf("the file is still at %s (%v)", path, err)
	}
}

func TestSetAsideMovesASymlinksTarget(t *testing.T) {
	dir := t.TempDir()
	// The answer is the resolved path; macOS's temp dir is itself a link.
	dir, err := filepath.EvalSymlinks(dir)
	if err != nil {
		t.Fatal(err)
	}
	target := filepath.Join(dir, "real.json")
	writeTestFile(t, target, "{", 0o600)
	link := filepath.Join(dir, "desktop.json")
	if err := os.Symlink(target, link); err != nil {
		t.Skip("no symlinks here:", err)
	}
	moved, err := setAside(link, time.Unix(0, 0))
	if err != nil {
		t.Fatal(err)
	}
	if want := target + ".broken-19700101T000000Z"; moved != want {
		t.Errorf("moved to %s, want %s", moved, want)
	}
	if _, err := os.Lstat(link); err != nil {
		t.Errorf("the link is gone: %v", err)
	}
}

func TestSetAsideThatCannotMoveLeavesNothing(t *testing.T) {
	dir := t.TempDir()
	if to, err := setAside(filepath.Join(dir, "missing.json"), time.Unix(0, 0)); err == nil {
		t.Fatalf("moved a missing file to %s", to)
	}
	if got := entryNames(t, dir); len(got) != 0 {
		t.Errorf("folder holds %v, want nothing", got)
	}
}

func TestSettingsNotice(t *testing.T) {
	now := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	start := func(t *testing.T, path string) *Projects {
		t.Helper()
		_, loadErr := loadSettings(path)
		p := &Projects{path: path}
		p.asideSettings(loadErr, now)
		return p
	}

	t.Run("a good start", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "desktop.json")
		writeTestFile(t, path, "{}", 0o600)
		if got := start(t, path).SettingsNotice(); got != (SettingsNotice{}) {
			t.Errorf("notice = %+v, want empty", got)
		}
		if got := readTestFile(t, path); got != "{}" {
			t.Errorf("a good file was touched: %q", got)
		}
	})

	t.Run("a broken start", func(t *testing.T) {
		path := filepath.Join(t.TempDir(), "desktop.json")
		writeTestFile(t, path, "{", 0o600)
		p := start(t, path)
		got := p.SettingsNotice()
		if got.Path != path || !strings.HasPrefix(filepath.Base(got.MovedTo), "desktop.json.broken-20260304T050607Z") || got.Error == "" {
			t.Fatalf("notice = %+v", got)
		}
		// The cause alone: loadSettings' advice to delete the file would
		// now be about the new settings.
		if strings.Contains(got.Error, "delete") || strings.Contains(got.Error, "desktop.json") {
			t.Errorf("error = %q, want only the cause", got.Error)
		}
		if c := readTestFile(t, got.MovedTo); c != "{" {
			t.Errorf("moved file holds %q", c)
		}
		if err := saveSettings(path, Settings{}); err != nil {
			t.Errorf("saving after the move: %v", err)
		}
	})

	t.Run("it cannot be moved", func(t *testing.T) {
		// A link to itself: neither read nor resolved.
		path := filepath.Join(t.TempDir(), "desktop.json")
		if err := os.Symlink(path, path); err != nil {
			t.Skip("no symlinks here:", err)
		}
		got := start(t, path).SettingsNotice()
		if got.Path != path || got.MovedTo != "" || got.Error == "" {
			t.Errorf("notice = %+v, want the path, no movedTo and an error", got)
		}
		if strings.Contains(got.Error, "delete") {
			t.Errorf("error = %q, want only the cause", got.Error)
		}

		// Repaired while the app runs, with empty settings in memory: the
		// file must not be replaced until a restart has read it.
		if err := os.Remove(path); err != nil {
			t.Fatal(err)
		}
		repaired := `{"projects":["/kept"]}`
		writeTestFile(t, path, repaired, 0o600)
		err := saveSettings(path, Settings{})
		if code, params := codeOf(err); code != "settings.unreadable" || params["path"] != path {
			t.Errorf("saveSettings = %v (code %q, params %v), want settings.unreadable", err, code, params)
		}
		if c := readTestFile(t, path); c != repaired {
			t.Errorf("the repaired file holds %q, want %q", c, repaired)
		}
	})
}

func TestSettingsCodesAreTranslated(t *testing.T) {
	emit := regexp.MustCompile(`(?:codedErr|newCoded|NewCoded)\(\s*"(settings\.[a-z_.]+)"`)
	codes := map[string]bool{}
	for _, f := range []string{"settingsfile.go", "projects.go"} {
		b, err := os.ReadFile(f) // #nosec G304 -- this package's own sources
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range emit.FindAllStringSubmatch(string(b), -1) {
			codes[m[1]] = true
		}
	}
	if !codes["settings.unreadable"] {
		t.Fatalf("found no settings.unreadable among %v", codes)
	}
	part := readTestFile(t, filepath.Join("frontend", "src", "i18n", "parts", "settings.ts"))
	for _, lang := range []string{"en", "es", "pt"} {
		start := strings.Index(part, "export const "+lang+" = {")
		if start < 0 {
			t.Fatalf("settings.ts has no %s dictionary", lang)
		}
		block := part[start:]
		if end := strings.Index(block, "\n}"); end >= 0 {
			block = block[:end]
		}
		for code := range codes {
			if !strings.Contains(block, `"code.`+code+`":`) {
				t.Errorf("%s has no code.%s", lang, code)
			}
		}
	}
}

// A file that could not be moved stays refused until a restart, so the words
// must ask for one.
func TestSettingsNotMovedAsksForARestart(t *testing.T) {
	part := readTestFile(t, filepath.Join("frontend", "src", "i18n", "parts", "settings.ts"))
	lines := regexp.MustCompile(`"settings\.not_moved": "(.*)",`).FindAllStringSubmatch(part, -1)
	restart := []string{"restart orch", "reinicia orch", "reinicie o orch"} // en, es, pt
	if len(lines) != len(restart) {
		t.Fatalf("settings.not_moved in %d dictionaries, want %d", len(lines), len(restart))
	}
	for i, m := range lines {
		if !strings.Contains(m[1], restart[i]) {
			t.Errorf("%q does not say %q", m[1], restart[i])
		}
	}
}
