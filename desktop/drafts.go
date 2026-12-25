package main

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"log"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"
)

// The unsaved text of file tabs, kept in one private file of the app's config
// folder so that it survives the app (drafts.json beside desktop.json). The
// files the drafts are of are never read or written here. It is the only copy
// of text somebody typed: nothing overwrites a file of it that did not load.

// The most text one draft may hold, and all of them together.
const (
	maxDraftBytes  = 2 << 20
	maxDraftsBytes = 16 << 20
)

// SavedDraft is the unsaved text of one file. Root is the folder as the page
// names it (remote://<server>/<path> for one on a server); Root and Path are
// the key. Base is the file version the edits started from, and SavedAt, in
// RFC3339 UTC, is set by Keep.
type SavedDraft struct {
	Root    string `json:"root"`
	Path    string `json:"path"`
	Text    string `json:"text"`
	Base    string `json:"base"`
	SavedAt string `json:"savedAt"`
}

// DraftList is what List answers: the drafts, oldest first, and where the
// drafts file went when it did not parse.
type DraftList struct {
	Drafts  []SavedDraft `json:"drafts"`
	MovedTo string       `json:"movedTo"`
}

// UnsavedFile is a file with unsaved changes. Kept is false when their last
// text is not in the drafts file.
type UnsavedFile struct {
	Root string `json:"root"`
	Path string `json:"path"`
	Kept bool   `json:"kept"`
}

type draftsFile struct {
	Drafts []SavedDraft `json:"drafts"`
}

type draftKey struct{ root, path string }

// draftReport is what the page last said of a draft: seq numbers the call.
type draftReport struct {
	seq  uint64
	kept bool
}

// Drafts keeps the drafts (bound as a service).
type Drafts struct {
	path  string
	now   func() time.Time
	write func(path string, b []byte) error

	// mu guards the three below. It is never held during disk I/O: unsaved
	// takes it on the app's main thread.
	mu       sync.Mutex
	seq      uint64
	reported map[draftKey]draftReport
	last     chan struct{} // closed when the latest queued call is done

	// The rest belongs to the call whose turn it is (queue).
	loaded  bool
	broken  error        // the file could not be read or moved: write nothing
	movedTo string       // where the file that did not parse is now
	drafts  []SavedDraft // what the file is to hold
	stale   bool         // a failed Drop left the file with more than drafts
}

// newDrafts does no I/O: a second launch of the app builds the services too
// before it exits. The file is read at the first call.
func newDrafts(path string, now func() time.Time) *Drafts {
	return &Drafts{path: path, now: now, write: writeFileAtomic, reported: map[draftKey]draftReport{}}
}

// draftsPath is beside the settings file. The two build kinds can run at once
// and each writes the whole file, so each has its own.
func draftsPath(dev bool) string {
	name := "drafts.json"
	if dev {
		name = "drafts.dev.json"
	}
	return filepath.Join(filepath.Dir(settingsPath()), name)
}

// holdsSecrets says whether path names a file that usually holds secrets; no
// copy of its text is made.
func holdsSecrets(path string) bool {
	name := strings.ToLower(filepath.Base(path))
	switch name {
	case ".env.example", ".env.sample", ".env.template":
		return false
	case ".env", ".envrc", "id_rsa", "id_ecdsa", "id_ed25519", "id_ed25519_sk",
		".netrc", ".npmrc", ".pgpass", ".git-credentials", "credentials":
		return true
	}
	if strings.HasPrefix(name, ".env.") {
		return true
	}
	return slices.Contains([]string{".pem", ".key", ".p12", ".pfx"}, filepath.Ext(name))
}

// queue takes the next turn at the file, so that calls reach it one at a time
// and in order. d.mu is held; the caller unlocks it, then calls wait, and done
// when it has finished.
func (d *Drafts) queue() (wait, done func()) {
	before, mine := d.last, make(chan struct{})
	d.last = mine
	wait = func() {
		if before != nil {
			<-before
		}
	}
	return wait, func() { close(mine) }
}

// List returns the drafts of the file.
func (d *Drafts) List() (DraftList, error) {
	d.mu.Lock()
	wait, done := d.queue()
	d.mu.Unlock()
	wait()
	defer done()
	d.load()

	list := DraftList{Drafts: []SavedDraft{}, MovedTo: d.movedTo}
	if d.broken != nil {
		return list, d.broken
	}
	list.Drafts = append(list.Drafts, d.drafts...)
	slices.SortStableFunc(list.Drafts, func(a, b SavedDraft) int { return strings.Compare(a.SavedAt, b.SavedAt) })

	d.mu.Lock()
	defer d.mu.Unlock()
	for _, s := range d.drafts {
		k := draftKey{s.Root, s.Path}
		if _, ok := d.reported[k]; !ok {
			d.reported[k] = draftReport{kept: true}
		}
	}
	return list, nil
}

// Keep adds or replaces one draft and writes the file. When it returns an
// error, the earlier text of that draft stays in the file.
func (d *Drafts) Keep(draft SavedDraft) error {
	if draft.Root == "" || draft.Path == "" {
		return errors.New("a draft needs a root and a path")
	}
	k := draftKey{draft.Root, draft.Path}
	d.mu.Lock()
	draft.SavedAt = d.now().UTC().Format(time.RFC3339)
	d.seq++
	seq := d.seq
	d.reported[k] = draftReport{seq: seq}
	wait, done := d.queue()
	d.mu.Unlock()
	wait()
	defer done()
	d.load()

	if holdsSecrets(draft.Path) {
		return codedErr("drafts.secret", draft.Path+" may hold secrets, so orch keeps no copy of its unsaved changes. Save it before you quit", "path", draft.Path)
	}
	if len(draft.Text) > maxDraftBytes {
		return codedErr("drafts.too_large", draft.Path+" is too large to keep a safety copy of its unsaved changes. Save it before you quit", "path", draft.Path)
	}
	if d.broken != nil {
		return writeFailed(draft.Path)
	}
	next := append(d.without(k), draft)
	total := 0
	for _, s := range next {
		total += len(s.Text)
	}
	if total > maxDraftsBytes {
		return codedErr("drafts.full", "There is no room for a safety copy of the unsaved changes to "+draft.Path+". Save it before you quit", "path", draft.Path)
	}
	if err := d.save(next); err != nil {
		log.Printf("orch-desktop: keeping a draft of %s in %s (%d bytes): %v", draft.Path, draft.Root, len(draft.Text), err)
		return writeFailed(draft.Path)
	}

	d.mu.Lock()
	defer d.mu.Unlock()
	// A later call for this draft has its own say.
	if d.reported[k].seq == seq {
		d.reported[k] = draftReport{seq: seq, kept: true}
	}
	return nil
}

// Drop removes a draft; dropping one that is not there is no error.
func (d *Drafts) Drop(root, path string) error {
	k := draftKey{root, path}
	d.mu.Lock()
	d.seq++
	seq := d.seq
	delete(d.reported, k)
	wait, done := d.queue()
	d.mu.Unlock()
	wait()
	defer done()
	d.load()

	// A List that had its turn before this one may have put it back.
	d.mu.Lock()
	if d.reported[k].seq < seq {
		delete(d.reported, k)
	}
	d.mu.Unlock()

	if d.broken != nil {
		return nil
	}
	next := d.without(k)
	if len(next) == len(d.drafts) && !d.stale {
		return nil
	}
	if err := d.save(next); err != nil {
		log.Printf("orch-desktop: dropping the draft of %s in %s: %v", path, root, err)
		// The next write leaves it out.
		d.drafts, d.stale = next, true
		return writeFailed(path)
	}
	return nil
}

func writeFailed(path string) error {
	return codedErr("drafts.write_failed", "orch could not write a safety copy of the unsaved changes to "+path+". Save it before you quit", "path", path)
}

// unsaved is every draft the page reported and did not drop, for the quit
// question. It runs on the app's main thread: it reads no file and waits for
// no write.
func (d *Drafts) unsaved() []UnsavedFile {
	d.mu.Lock()
	files := make([]UnsavedFile, 0, len(d.reported))
	for k, r := range d.reported {
		files = append(files, UnsavedFile{Root: k.root, Path: k.path, Kept: r.kept})
	}
	d.mu.Unlock()
	slices.SortFunc(files, func(a, b UnsavedFile) int {
		return cmp.Or(strings.Compare(a.Root, b.Root), strings.Compare(a.Path, b.Path))
	})
	return files
}

// without is a copy of the drafts without the one of k.
func (d *Drafts) without(k draftKey) []SavedDraft {
	return slices.DeleteFunc(slices.Clone(d.drafts), func(s SavedDraft) bool {
		return s.Root == k.root && s.Path == k.path
	})
}

// save makes the file hold drafts, or removes it when there is none. On an
// error the file and d are as they were.
func (d *Drafts) save(drafts []SavedDraft) error {
	if len(drafts) == 0 {
		target, err := linkTarget(d.path)
		if err != nil {
			return err
		}
		if err := os.Remove(target); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return err
		}
	} else {
		b, err := json.Marshal(draftsFile{drafts})
		if err != nil {
			return err
		}
		if err := d.write(d.path, b); err != nil {
			return err
		}
	}
	d.drafts, d.stale = drafts, false
	return nil
}

// load reads the file, once. One that does not parse is moved aside; one that
// cannot be read or moved makes d write nothing until the app starts again,
// since what it holds in memory is not what the file does.
func (d *Drafts) load() {
	if d.loaded {
		return
	}
	d.loaded = true
	removeDraftLeftovers(d.path)
	b, err := os.ReadFile(d.path) // #nosec G304 -- the app's own drafts file
	if errors.Is(err, fs.ErrNotExist) {
		return
	}
	if err != nil {
		log.Printf("orch-desktop: reading the drafts file: %v", err)
		d.broken = fmt.Errorf("reading the drafts file: %w", err)
		return
	}
	var f draftsFile
	if err := json.Unmarshal(b, &f); err != nil {
		// The parse error can quote the file: it is not logged.
		moved, moveErr := setAside(d.path, d.now())
		if moveErr != nil {
			log.Printf("orch-desktop: %s (%d bytes) does not parse and cannot be moved aside: %v", d.path, len(b), moveErr)
			// Nor put in the error: List's reaches the page.
			d.broken = errors.Join(fmt.Errorf("reading %s: the file does not parse", d.path), moveErr)
			return
		}
		log.Printf("orch-desktop: the drafts file (%d bytes) did not parse; it is now %s", len(b), moved)
		d.movedTo = moved
		return
	}
	d.drafts = f.Drafts
}

// removeDraftLeftovers deletes the temporary files of writeFileAtomic that a
// crash in the middle of a write left: they hold unsaved text.
func removeDraftLeftovers(path string) {
	target, err := linkTarget(path)
	if err != nil {
		return // load says why
	}
	dir := filepath.Dir(target)
	prefix := "." + filepath.Base(target) + "-"
	entries, err := os.ReadDir(dir)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		log.Printf("orch-desktop: looking for leftover drafts files: %v", err)
	}
	for _, e := range entries {
		if e.IsDir() || !strings.HasPrefix(e.Name(), prefix) {
			continue
		}
		if err := os.Remove(filepath.Join(dir, e.Name())); err != nil {
			log.Printf("orch-desktop: removing a leftover drafts file: %v", err)
		}
	}
}
