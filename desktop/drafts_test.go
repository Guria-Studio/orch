package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"
)

// draftClock answers one second later at each call.
func draftClock() func() time.Time {
	at := time.Date(2026, 3, 4, 5, 6, 7, 0, time.FixedZone("x", 3600))
	return func() time.Time {
		at = at.Add(time.Second)
		return at
	}
}

func testDrafts(t *testing.T) (*Drafts, string) {
	t.Helper()
	path := filepath.Join(t.TempDir(), "drafts.json")
	return newDrafts(path, draftClock()), path
}

func keepDraft(t *testing.T, d *Drafts, root, path, text string) {
	t.Helper()
	if err := d.Keep(SavedDraft{Root: root, Path: path, Text: text, Base: "v1"}); err != nil {
		t.Fatalf("Keep(%s, %s): %v", root, path, err)
	}
}

func listDrafts(t *testing.T, d *Drafts) DraftList {
	t.Helper()
	l, err := d.List()
	if err != nil {
		t.Fatal(err)
	}
	return l
}

// texts is "path=text" of every draft a new service reads from the file.
func texts(t *testing.T, path string) []string {
	t.Helper()
	var got []string
	for _, s := range listDrafts(t, newDrafts(path, draftClock())).Drafts {
		got = append(got, s.Path+"="+s.Text)
	}
	return got
}

func wantDraftError(t *testing.T, err error, code, path string) {
	t.Helper()
	if got, params := codeOf(err); got != code || params["path"] != path {
		t.Errorf("error = %v (code %q, params %v), want %s naming %s", err, got, params, code, path)
	}
}

func wantUnsaved(t *testing.T, d *Drafts, want ...UnsavedFile) {
	t.Helper()
	if got := d.unsaved(); !slices.Equal(got, want) {
		t.Errorf("unsaved() = %+v, want %+v", got, want)
	}
}

func TestDraftsAreListedByANewService(t *testing.T) {
	d, path := testDrafts(t)
	text := "línea 1\r\nline\t<2> & \"3\" \u2028 🙂\x00 end\n"
	want := []SavedDraft{
		{Root: "/home/you/project", Path: "a/b.go", Text: text, Base: "123:45", SavedAt: "2026-03-04T04:06:08Z"},
		{Root: "remote://0badc0de/srv/app", Path: "a/b.go", Text: "remote " + text, Base: "9", SavedAt: "2026-03-04T04:06:09Z"},
	}
	for _, s := range want {
		s.SavedAt = "" // the service sets it
		if err := d.Keep(s); err != nil {
			t.Fatal(err)
		}
	}
	got := listDrafts(t, newDrafts(path, draftClock()))
	if !slices.Equal(got.Drafts, want) || got.MovedTo != "" {
		t.Errorf("List = %+v, want %+v", got, want)
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Errorf("mode = %o, want 600", fi.Mode().Perm())
	}
	if names := entryNames(t, filepath.Dir(path)); !slices.Equal(names, []string{"drafts.json"}) {
		t.Errorf("folder holds %v, want only drafts.json", names)
	}
}

func TestAnEmptyDraftListIsNotNull(t *testing.T) {
	d, _ := testDrafts(t)
	b, err := json.Marshal(listDrafts(t, d))
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != `{"drafts":[],"movedTo":""}` {
		t.Errorf("List = %s", b)
	}
}

func TestKeepingAgainReplaces(t *testing.T) {
	d, path := testDrafts(t)
	keepDraft(t, d, "/r", "a", "one")
	keepDraft(t, d, "/r", "b", "two")
	keepDraft(t, d, "/r", "a", "three")
	// Oldest first: the draft kept again is now the newest.
	if got := texts(t, path); !slices.Equal(got, []string{"b=two", "a=three"}) {
		t.Errorf("drafts = %v", got)
	}
}

func TestKeepWantsARootAndAPath(t *testing.T) {
	d, path := testDrafts(t)
	for _, s := range []SavedDraft{{Path: "a", Text: "x"}, {Root: "/r", Text: "x"}} {
		if err := d.Keep(s); err == nil {
			t.Errorf("Keep(%+v) succeeded", s)
		}
	}
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Errorf("a file was written (%v)", err)
	}
	wantUnsaved(t, d)
}

func TestDroppingTheLastDraftRemovesTheFile(t *testing.T) {
	d, path := testDrafts(t)
	if err := d.Drop("/r", "none"); err != nil {
		t.Errorf("Drop of nothing: %v", err)
	}
	keepDraft(t, d, "/r", "a", "one")
	keepDraft(t, d, "/r", "b", "two")
	if err := d.Drop("/r", "a"); err != nil {
		t.Fatal(err)
	}
	if got := texts(t, path); !slices.Equal(got, []string{"b=two"}) {
		t.Errorf("drafts = %v", got)
	}
	wantUnsaved(t, d, UnsavedFile{Root: "/r", Path: "b", Kept: true})
	if err := d.Drop("/r", "b"); err != nil {
		t.Fatal(err)
	}
	if names := entryNames(t, filepath.Dir(path)); len(names) != 0 {
		t.Errorf("folder holds %v, want nothing", names)
	}
	wantUnsaved(t, d)
}

func TestADraftOverTheLimit(t *testing.T) {
	d, path := testDrafts(t)
	keepDraft(t, d, "/r", "a", "earlier")
	keepDraft(t, d, "/r", "full", strings.Repeat("x", maxDraftBytes))
	err := d.Keep(SavedDraft{Root: "/r", Path: "a", Text: strings.Repeat("x", maxDraftBytes+1)})
	wantDraftError(t, err, "drafts.too_large", "a")
	wantUnsaved(t, d, UnsavedFile{Root: "/r", Path: "a"}, UnsavedFile{Root: "/r", Path: "full", Kept: true})
	got := listDrafts(t, newDrafts(path, draftClock())).Drafts
	if len(got) != 2 || got[0].Text != "earlier" {
		t.Errorf("the earlier text is gone")
	}
	keepDraft(t, d, "/r", "a", "smaller")
	wantUnsaved(t, d, UnsavedFile{Root: "/r", Path: "a", Kept: true}, UnsavedFile{Root: "/r", Path: "full", Kept: true})
}

func TestTheDraftsOverTheTotalLimit(t *testing.T) {
	d, path := testDrafts(t)
	keepDraft(t, d, "/r", "a", "early")
	big := strings.Repeat("x", maxDraftBytes)
	for _, name := range []string{"b", "c", "d", "e", "f", "g", "h"} {
		keepDraft(t, d, "/r", name, big)
	}
	// Exactly the total.
	keepDraft(t, d, "/r", "i", big[:maxDraftsBytes-7*maxDraftBytes-len("early")])
	err := d.Keep(SavedDraft{Root: "/r", Path: "a", Text: "early and longer"})
	wantDraftError(t, err, "drafts.full", "a")
	got := listDrafts(t, newDrafts(path, draftClock())).Drafts
	if len(got) != 9 || got[0].Path != "a" || got[0].Text != "early" {
		t.Errorf("the earlier text is gone")
	}
	if u := d.unsaved(); len(u) != 9 || u[0] != (UnsavedFile{Root: "/r", Path: "a"}) || !u[1].Kept {
		t.Errorf("unsaved() = %+v", u)
	}
	keepDraft(t, d, "/r", "a", "new")
	if u := d.unsaved(); !u[0].Kept {
		t.Errorf("a smaller Keep is not kept: %+v", u[0])
	}
}

func TestAWriteThatFails(t *testing.T) {
	d, path := testDrafts(t)
	keepDraft(t, d, "/r", "a", "earlier")
	d.write = func(string, []byte) error { return errors.New("disk full") }
	wantDraftError(t, d.Keep(SavedDraft{Root: "/r", Path: "a", Text: "later"}), "drafts.write_failed", "a")
	wantUnsaved(t, d, UnsavedFile{Root: "/r", Path: "a"})
	if got := texts(t, path); !slices.Equal(got, []string{"a=earlier"}) {
		t.Errorf("drafts = %v", got)
	}
	d.write = writeFileAtomic
	keepDraft(t, d, "/r", "b", "two")
	if got := texts(t, path); !slices.Equal(got, []string{"a=earlier", "b=two"}) {
		t.Errorf("after the disk is back, drafts = %v", got)
	}
}

// A draft dropped while the disk would not take the write stays dropped.
func TestADropThatCannotBeWritten(t *testing.T) {
	d, path := testDrafts(t)
	keepDraft(t, d, "/r", "a", "one")
	keepDraft(t, d, "/r", "b", "two")
	d.write = func(string, []byte) error { return errors.New("disk full") }
	wantDraftError(t, d.Drop("/r", "a"), "drafts.write_failed", "a")
	wantUnsaved(t, d, UnsavedFile{Root: "/r", Path: "b", Kept: true})
	d.write = writeFileAtomic
	if err := d.Drop("/r", "a"); err != nil {
		t.Fatal(err)
	}
	if got := texts(t, path); !slices.Equal(got, []string{"b=two"}) {
		t.Errorf("drafts = %v", got)
	}
}

// The next write of another draft leaves out one whose Drop failed.
func TestAFailedDropIsNotWrittenBack(t *testing.T) {
	d, path := testDrafts(t)
	keepDraft(t, d, "/r", "a", "one")
	keepDraft(t, d, "/r", "b", "two")
	d.write = func(string, []byte) error { return errors.New("disk full") }
	wantDraftError(t, d.Drop("/r", "a"), "drafts.write_failed", "a")
	d.write = writeFileAtomic
	keepDraft(t, d, "/r", "b", "three")
	if got := texts(t, path); !slices.Equal(got, []string{"b=three"}) {
		t.Errorf("drafts = %v", got)
	}
}

func TestHoldsSecrets(t *testing.T) {
	for path, want := range map[string]bool{
		".env": true, ".ENV": true, "config/.env.local": true, ".env.production": true,
		".env.example.local": true,
		".env.example":       false, ".env.sample": false, "a/.Env.Template": false,
		".envrc": true, "a/.ENVRC": true, "env": false, "main.env.go": false,
		"tls/server.pem": true, "a.KEY": true, "cert.p12": true, "cert.pfx": true,
		"keys.go": false, "a.pem.md": false,
		"id_rsa": true, "home/id_ecdsa": true, "ID_ED25519": true, "id_rsa.pub": false,
		".netrc": true, "x/.npmrc": true, "npmrc": false,
		".pgpass": true, ".git-credentials": true, "id_ed25519_sk": true, "id_ed25519_sk.pub": false,
		".aws/credentials": true, "Credentials": true, "credentials.go": false,
		".env/readme.md": false, "secrets.pem/a.txt": false,
	} {
		if got := holdsSecrets(path); got != want {
			t.Errorf("holdsSecrets(%q) = %v, want %v", path, got, want)
		}
	}
}

func TestASecretFileIsNeverCopied(t *testing.T) {
	d, path := testDrafts(t)
	const secret = "TOKEN=invented-value"
	keep := func() {
		t.Helper()
		wantDraftError(t, d.Keep(SavedDraft{Root: "/r", Path: "config/.env.local", Text: secret}), "drafts.secret", "config/.env.local")
	}
	keep()
	if _, err := os.Lstat(path); !os.IsNotExist(err) {
		t.Errorf("a file was written (%v)", err)
	}
	keepDraft(t, d, "/r", "a", "one")
	keep()
	keepDraft(t, d, "/r", "b", "two")
	if got := readTestFile(t, path); strings.Contains(got, secret) || strings.Contains(got, ".env.local") {
		t.Errorf("the file holds the secret: %s", got)
	}
	wantUnsaved(t, d,
		UnsavedFile{Root: "/r", Path: "a", Kept: true},
		UnsavedFile{Root: "/r", Path: "b", Kept: true},
		UnsavedFile{Root: "/r", Path: "config/.env.local"})
}

func TestAnEarlierLaunchsDraftsAreUnsavedOnceListed(t *testing.T) {
	d, path := testDrafts(t)
	keepDraft(t, d, "/r", "a", "one")
	next := newDrafts(path, draftClock())
	wantUnsaved(t, next)
	listDrafts(t, next)
	wantUnsaved(t, next, UnsavedFile{Root: "/r", Path: "a", Kept: true})
}

func TestABrokenDraftsFileIsMovedAside(t *testing.T) {
	d, path := testDrafts(t)
	writeTestFile(t, path, "{", 0o600)
	got := listDrafts(t, d)
	if len(got.Drafts) != 0 || got.Drafts == nil {
		t.Errorf("drafts = %#v, want an empty list", got.Drafts)
	}
	if !strings.HasPrefix(filepath.Base(got.MovedTo), "drafts.json.broken-") {
		t.Fatalf("movedTo = %q", got.MovedTo)
	}
	if c := readTestFile(t, got.MovedTo); c != "{" {
		t.Errorf("moved file holds %q", c)
	}
	keepDraft(t, d, "/r", "a", "one")
	if again := listDrafts(t, d); again.MovedTo != got.MovedTo || len(again.Drafts) != 1 {
		t.Errorf("List again = %+v", again)
	}
}

// wantRefused checks that nothing writes the file at path until the app
// starts again, repaired or not.
func wantRefused(t *testing.T, d *Drafts, path, broken string) {
	t.Helper()
	for _, content := range []string{broken, `{"drafts":[{"root":"/r","path":"kept","text":"typed","base":"","savedAt":""}]}`} {
		if content != "" {
			writeTestFile(t, path, content, 0o600)
		}
		wantDraftError(t, d.Keep(SavedDraft{Root: "/r", Path: "a", Text: "one"}), "drafts.write_failed", "a")
		wantUnsaved(t, d, UnsavedFile{Root: "/r", Path: "a"})
		if err := d.Drop("/r", "kept"); err != nil {
			t.Errorf("Drop: %v", err)
		}
		if err := d.Drop("/r", "a"); err != nil {
			t.Errorf("Drop: %v", err)
		}
		if content != "" {
			if c := readTestFile(t, path); c != content {
				t.Errorf("the file holds %q, want %q", c, content)
			}
		}
		if _, err := d.List(); err == nil {
			t.Error("List succeeded")
		}
	}
}

func TestADraftsFileThatCannotBeMovedIsLeftAlone(t *testing.T) {
	d, path := testDrafts(t)
	writeTestFile(t, path, "{", 0o600)
	dir := filepath.Dir(path)
	if err := os.Chmod(dir, 0o500); err != nil { // #nosec G302 -- a folder
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) }) // #nosec G302 -- a folder
	if probe, err := os.CreateTemp(dir, "probe"); err == nil {
		_ = probe.Close()
		t.Skip("folder permissions are not enforced here")
	}
	if _, err := d.List(); err == nil {
		t.Fatal("List succeeded")
	}
	if err := os.Chmod(dir, 0o700); err != nil { // #nosec G302 -- a folder
		t.Fatal(err)
	}
	wantRefused(t, d, path, "{")
}

// The JSON parse error quotes the file, which holds what somebody typed, and
// the error of List reaches the page.
func TestListDoesNotQuoteAFileThatDoesNotParse(t *testing.T) {
	d, path := testDrafts(t)
	writeTestFile(t, path, `{"drafts":[]}Z`, 0o600)
	dir := filepath.Dir(path)
	if err := os.Chmod(dir, 0o500); err != nil { // #nosec G302 -- a folder
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = os.Chmod(dir, 0o700) }) // #nosec G302 -- a folder
	if probe, err := os.CreateTemp(dir, "probe"); err == nil {
		_ = probe.Close()
		t.Skip("folder permissions are not enforced here")
	}
	_, err := d.List()
	if err == nil {
		t.Fatal("List succeeded")
	}
	if msg := err.Error(); !strings.Contains(msg, "does not parse") || strings.Contains(msg, "'Z'") {
		t.Errorf("error = %q", msg)
	}
}

func TestADraftsFileThatCannotBeReadIsLeftAlone(t *testing.T) {
	d, path := testDrafts(t)
	// A link to itself: neither read nor resolved.
	if err := os.Symlink(path, path); err != nil {
		t.Skip("no symlinks here:", err)
	}
	if _, err := d.List(); err == nil {
		t.Fatal("List succeeded")
	}
	if err := os.Remove(path); err != nil {
		t.Fatal(err)
	}
	wantRefused(t, d, path, "")
}

func TestTheFirstCallSweepsLeftoverTemporaryFiles(t *testing.T) {
	calls := map[string]func(*Drafts) error{
		"List": func(d *Drafts) error { _, err := d.List(); return err },
		"Keep": func(d *Drafts) error { return d.Keep(SavedDraft{Root: "/r", Path: ".env"}) },
		"Drop": func(d *Drafts) error { return d.Drop("/r", "a") },
	}
	for name, call := range calls {
		t.Run(name, func(t *testing.T) {
			d, path := testDrafts(t)
			dir := filepath.Dir(path)
			others := []string{".desktop.json-1", ".drafts.dev.json-2", "drafts.json.broken-x"}
			for _, f := range append([]string{".drafts.json-123"}, others...) {
				writeTestFile(t, filepath.Join(dir, f), "typed", 0o600)
			}
			_ = call(d)
			if got := entryNames(t, dir); !slices.Equal(got, others) {
				t.Errorf("folder holds %v, want %v", got, others)
			}
		})
	}
}

func TestNewDraftsDoesNoIO(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "missing")
	newDrafts(filepath.Join(dir, "drafts.json"), time.Now)
	if _, err := os.Lstat(dir); !os.IsNotExist(err) {
		t.Errorf("the folder exists (%v)", err)
	}
	path := filepath.Join(t.TempDir(), "drafts.json")
	writeTestFile(t, path, "{", 0o600)
	newDrafts(path, time.Now)
	if got := readTestFile(t, path); got != "{" {
		t.Errorf("the file holds %q", got)
	}
}

// synctest.Wait returns once every goroutine of the bubble is blocked: a call
// that had not waited for its turn would have started its write by then.
func TestWritesGoInTheOrderOfTheCalls(t *testing.T) {
	d, path := testDrafts(t)
	synctest.Test(t, func(t *testing.T) {
		var started atomic.Int32
		hold := make(chan struct{})
		d.write = func(p string, b []byte) error {
			started.Add(1)
			<-hold
			return writeFileAtomic(p, b)
		}
		for _, text := range []string{"first", "second"} {
			go func() {
				if err := d.Keep(SavedDraft{Root: "/r", Path: "a", Text: text}); err != nil {
					t.Error(err)
				}
			}()
			synctest.Wait()
		}
		if n := started.Load(); n != 1 {
			t.Errorf("%d writes started while the first was in progress", n)
		}
		// unsaved runs on the app's main thread: a write in progress does not
		// hold it.
		wantUnsaved(t, d, UnsavedFile{Root: "/r", Path: "a"})
		hold <- struct{}{}
		synctest.Wait()
		// The first write is done, but the last text is still not in the file.
		wantUnsaved(t, d, UnsavedFile{Root: "/r", Path: "a"})
		hold <- struct{}{}
		synctest.Wait()
		wantUnsaved(t, d, UnsavedFile{Root: "/r", Path: "a", Kept: true})
	})
	if got := texts(t, path); !slices.Equal(got, []string{"a=second"}) {
		t.Errorf("drafts = %v", got)
	}
}

// A List that has its turn between the call of a Drop and the Drop's own turn
// still finds the draft in the file.
func TestAListQueuedBeforeADropDoesNotBringTheDraftBack(t *testing.T) {
	old, path := testDrafts(t)
	keepDraft(t, old, "/r", "a", "one")
	d := newDrafts(path, draftClock())
	synctest.Test(t, func(t *testing.T) {
		hold := make(chan struct{})
		d.write = func(p string, b []byte) error {
			<-hold
			return writeFileAtomic(p, b)
		}
		go func() { _ = d.Keep(SavedDraft{Root: "/r", Path: "b", Text: "x"}) }()
		synctest.Wait()
		go func() { _, _ = d.List() }()
		synctest.Wait()
		go func() { _ = d.Drop("/r", "a") }()
		synctest.Wait()
		close(hold)
		synctest.Wait()
	})
	wantUnsaved(t, d, UnsavedFile{Root: "/r", Path: "b", Kept: true})
}

func TestDraftsFileNames(t *testing.T) {
	release, dev := draftsPath(false), draftsPath(true)
	dir := filepath.Dir(settingsPath())
	if release != filepath.Join(dir, "drafts.json") || dev != filepath.Join(dir, "drafts.dev.json") {
		t.Errorf("draftsPath = %s and %s", release, dev)
	}
}

func TestDraftsCodesAreTranslated(t *testing.T) {
	emit := regexp.MustCompile(`(?:codedErr|newCoded|NewCoded)\(\s*"(drafts\.[a-z_.]+)"`)
	codes := map[string]bool{}
	for _, m := range emit.FindAllStringSubmatch(readTestFile(t, "drafts.go"), -1) {
		codes[m[1]] = true
	}
	for _, code := range []string{"drafts.too_large", "drafts.full", "drafts.write_failed", "drafts.secret"} {
		if !codes[code] {
			t.Fatalf("drafts.go does not emit %s: %v", code, codes)
		}
	}
	part := readTestFile(t, filepath.Join("frontend", "src", "i18n", "parts", "files.ts"))
	for _, lang := range []string{"en", "es", "pt"} {
		start := strings.Index(part, "export const "+lang+" = {")
		if start < 0 {
			t.Fatalf("files.ts has no %s dictionary", lang)
		}
		block := part[start:]
		if end := strings.Index(block, "\n}"); end >= 0 {
			block = block[:end]
		}
		for code := range codes {
			if !strings.Contains(block, `"code.`+code+`": "`) || !strings.Contains(block, "{path}") {
				t.Errorf("%s has no code.%s", lang, code)
			}
		}
	}
}
