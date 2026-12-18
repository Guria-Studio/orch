package main

import (
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"sync"
	"testing"
)

// searchRemote is a Search over the router of the in-process daemons (pipe
// dialer), with every "search" event it emits on a channel. gate, when set,
// is called for each event before it is queued: a test parks the connection's
// reader in it, which keeps a search provably in flight.
type searchRemote struct {
	*Search
	events chan SearchEvent
	gate   func(SearchEvent)
}

func newSearchRemote(t *testing.T, s *Servers, p *Projects) *searchRemote {
	t.Helper()
	sr := &searchRemote{events: make(chan SearchEvent, 1024)}
	sr.Search = newSearch(&Files{projects: p, router: newRouter(nil, s)}, newGit(p))
	sr.emit = func(name string, data any) {
		ev, ok := data.(SearchEvent)
		if !ok || name != "search" {
			return
		}
		if sr.gate != nil {
			sr.gate(ev)
		}
		sr.events <- ev
	}
	// Whatever a test left in flight is over before its servers shut down.
	t.Cleanup(sr.cancels.Wait)
	return sr
}

// searchServers is folderServer that also hands back the server events, for
// a test that connects a second server.
func searchServers(t *testing.T) (*Projects, *Servers, *serverEvents, string) {
	t.Helper()
	p, _ := serversEnv(t)
	s, ev := startServers(t, p, pipeDialer(t), serversOptions{})
	info, err := s.Add("devbox", "Dev")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Connect(info.ID); err != nil {
		t.Fatal(err)
	}
	ev.until(t, info.ID, "connected", stateIs("connected"))
	return p, s, ev, info.ID
}

// serverFolder connects another server and adds dir to it; its qualified root.
func serverFolder(t *testing.T, s *Servers, ev *serverEvents, target, dir string) string {
	t.Helper()
	info, err := s.Add(target, target)
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Connect(info.ID); err != nil {
		t.Fatal(err)
	}
	ev.until(t, info.ID, "connected", stateIs("connected"))
	root, err := s.AddFolder(info.ID, dir)
	if err != nil {
		t.Fatal(err)
	}
	return root
}

// park returns a gate that holds the first batch of search id inside the
// page's emit: parked is closed when it is there, and it stays until release
// is closed. The search is then provably in flight, its Done queued behind.
func park(id string) (gate func(SearchEvent), parked, release chan struct{}) {
	parked, release = make(chan struct{}), make(chan struct{})
	var once sync.Once
	gate = func(ev SearchEvent) {
		if ev.ID != id || ev.Done {
			return
		}
		once.Do(func() {
			close(parked)
			<-release
		})
	}
	return gate, parked, release
}

// drain is every event queued right now.
func drain(ch <-chan SearchEvent) []SearchEvent {
	var out []SearchEvent
	for {
		select {
		case ev := <-ch:
			out = append(out, ev)
		default:
			return out
		}
	}
}

// needleDir is a folder of n files that each hold one line with "needle".
func needleDir(t *testing.T, n int) string {
	t.Helper()
	dir := t.TempDir()
	for i := range n {
		name := filepath.Join(dir, fmt.Sprintf("f%03d.txt", i))
		if err := os.WriteFile(name, []byte("a needle here\n"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	return dir
}

// untilDone reads events until one of id is Done and returns everything it
// read, whatever search each belongs to.
func untilDone(t *testing.T, ch <-chan SearchEvent, id string) []SearchEvent {
	t.Helper()
	var got []SearchEvent
	for ev := range ch {
		got = append(got, ev)
		if ev.ID == id && ev.Done {
			return got
		}
	}
	t.Fatalf("events closed before %s was done", id)
	return nil
}

// ofID is the events of search id.
func ofID(evs []SearchEvent, id string) []SearchEvent {
	var out []SearchEvent
	for _, ev := range evs {
		if ev.ID == id {
			out = append(out, ev)
		}
	}
	return out
}

func TestRemoteSearchPathsReturnsTheServersFiles(t *testing.T) {
	p, s, _, id := folderServer(t)
	dir := seededDir(t)
	root, err := s.AddFolder(id, dir)
	if err != nil {
		t.Fatal(err)
	}
	sr := newSearchRemote(t, s, p)

	list, err := sr.Paths(root)
	if err != nil {
		t.Fatalf("Paths: %v", err)
	}
	if want := []string{"a.txt", "b.txt"}; !slices.Equal(slices.Sorted(slices.Values(list.Paths)), want) {
		t.Errorf("Paths = %v, want %v", list.Paths, want)
	}
	if list.Source == "" || list.Truncated {
		t.Errorf("Paths = %+v, want a source and no truncation", list)
	}
}

func TestRemoteSearchPathsRefusesAFolderNotAdded(t *testing.T) {
	p, s, _, id := folderServer(t)
	sr := newSearchRemote(t, s, p)

	_, err := sr.Paths("remote://" + id + seededDir(t))
	wantFolderCode(t, err, "files.not_added")
}

func TestRemoteSearchStreamsEventsUntilDone(t *testing.T) {
	p, s, _, id := folderServer(t)
	root, err := s.AddFolder(id, needleDir(t, 450))
	if err != nil {
		t.Fatal(err)
	}
	sr := newSearchRemote(t, s, p)

	if err := sr.Start("run-1", root, "needle", false); err != nil {
		t.Fatal(err)
	}
	got := untilDone(t, sr.events, "run-1")
	last := got[len(got)-1]
	if last.Error != "" || last.Truncated != "" {
		t.Fatalf("final event = %+v, want no error and no truncation", last)
	}
	files := map[string]bool{}
	for _, ev := range got {
		for _, f := range ev.Files {
			files[f.Path] = true
			if len(f.Matches) != 1 || f.Matches[0].Line != 1 || f.Matches[0].Text != "a needle here" {
				t.Errorf("matches of %s = %+v", f.Path, f.Matches)
			}
		}
	}
	if len(files) != 450 {
		t.Errorf("files matched = %d, want 450", len(files))
	}
	if len(got) < 3 {
		t.Errorf("%d events, want the matches in several batches and a final one", len(got))
	}
}

func TestRemoteSearchRefusesAFolderNotAdded(t *testing.T) {
	p, s, _, id := folderServer(t)
	sr := newSearchRemote(t, s, p)

	err := sr.Start("run-1", "remote://"+id+seededDir(t), "hello", false)
	wantFolderCode(t, err, "files.not_added")
}

// A search on another host supersedes the running one: once its first batch
// is parked in the page's emit, the first search is provably in flight, and
// from the second Start on none of its events reaches the page, Done included.
func TestRemoteSearchOnAnotherHostCancelsTheFirst(t *testing.T) {
	p, s, ev, id := searchServers(t)
	first, err := s.AddFolder(id, needleDir(t, 450))
	if err != nil {
		t.Fatal(err)
	}
	second := serverFolder(t, s, ev, "devbox2", needleDir(t, 3))
	sr := newSearchRemote(t, s, p)
	gate, parked, release := park("one")
	sr.gate = gate

	if err := sr.Start("one", first, "needle", false); err != nil {
		t.Fatal(err)
	}
	<-parked
	if err := sr.Start("two", second, "needle", false); err != nil {
		t.Fatal(err)
	}
	close(release)

	got := untilDone(t, sr.events, "two")
	two := ofID(got, "two")
	if last := two[len(two)-1]; last.Error != "" || len(two) < 2 {
		t.Fatalf("second search = %+v", two)
	}
	sr.cancels.Wait()
	got = append(got, drain(sr.events)...)
	// The batch parked in the gate is the one event of "one" that was already
	// on its way when "two" started.
	one := ofID(got, "one")
	if len(one) != 1 || one[0].Done {
		t.Errorf("events of the superseded search = %+v, want only the parked batch", one)
	}
}

// Cancel stops a remote search: nothing more of it reaches the page, and the
// next search on that server runs to its Done.
func TestRemoteSearchCancelStopsIt(t *testing.T) {
	p, s, _, id := searchServers(t)
	root, err := s.AddFolder(id, needleDir(t, 450))
	if err != nil {
		t.Fatal(err)
	}
	sr := newSearchRemote(t, s, p)
	gate, parked, release := park("one")
	sr.gate = gate

	if err := sr.Start("one", root, "needle", false); err != nil {
		t.Fatal(err)
	}
	<-parked
	sr.Cancel("one")
	sr.Cancel("unknown") // another id does nothing
	close(release)
	sr.cancels.Wait()

	if err := sr.Start("two", root, "needle", false); err != nil {
		t.Fatal(err)
	}
	got := untilDone(t, sr.events, "two")
	if two := ofID(got, "two"); two[len(two)-1].Error != "" {
		t.Fatalf("search after the cancel = %+v", two)
	}
	one := ofID(append(got, drain(sr.events)...), "one")
	if len(one) != 1 || one[0].Done {
		t.Errorf("events of the cancelled search = %+v, want only the parked batch", one)
	}
}
