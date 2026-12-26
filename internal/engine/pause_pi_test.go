package engine

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/model"
)

// piModelsFile writes pi's models.json in a temp agent folder, provider "box"
// at baseURL, and returns a writer that moves it.
func piModelsFile(t *testing.T, baseURL string) func(string) {
	t.Helper()
	dir := t.TempDir()
	t.Setenv("PI_CODING_AGENT_DIR", dir)
	move := func(url string) {
		t.Helper()
		raw, err := json.Marshal(map[string]any{"providers": map[string]any{"box": map[string]string{"baseUrl": url}}})
		if err != nil {
			t.Fatal(err)
		}
		write(t, filepath.Join(dir, "models.json"), string(raw))
	}
	move(baseURL)
	return move
}

func piRoute() model.RouteEntry {
	r := route(model.BackendPi, "box/m", false)
	return r
}

// piAnswer gives the fake pi its answer for C-1.
func (f *pauseFixture) piAnswer(t *testing.T, out, exitCode string) string {
	t.Helper()
	dir := filepath.Join(filepath.Dir(f.fakeDir), string(model.BackendPi))
	if err := os.MkdirAll(dir, 0o750); err != nil {
		t.Fatal(err)
	}
	write(t, filepath.Join(dir, "C-1"+fakeOutExt), out)
	write(t, filepath.Join(dir, "C-1"+fakeExitExt), exitCode)
	return dir
}

// The package's tests read no models.json of this machine.
func TestEngineTestsReadNoRealPiFolder(t *testing.T) {
	home, err := os.UserHomeDir()
	if err != nil {
		t.Fatal(err)
	}
	dir := os.Getenv("PI_CODING_AGENT_DIR")
	if dir == "" || dir == filepath.Join(home, ".pi", "agent") {
		t.Errorf("PI_CODING_AGENT_DIR = %q, want a temporary folder", dir)
	}
}

// A tunnel's address changes while a run lives: the new one is asked, and the
// pause of the old one, which no route leads to any more, ends.
func TestAPiServerThatMovedIsAskedAtItsNewAddress(t *testing.T) {
	const moved = "http://127.0.0.1:9090/v1"
	move := piModelsFile(t, pausedServer)
	f := newPauseFixture(t, []model.Task{task("C-1", 1, "local/a")}, SchedulerOptions{PerProvider: map[string]int{"pi": 1}})
	f.s.Routes["local/a"] = piRoute()
	f.piAnswer(t, "", "0")
	f.pause(t)
	if got := f.probe.asked; len(got) == 0 || got[0] != pausedServer {
		t.Fatalf("asked %v, want the address of models.json", got)
	}

	move(moved)
	f.probe.set(nil)
	f.after(t, time.Second)
	f.after(t, 200*time.Millisecond)

	if got := f.probe.asked[len(f.probe.asked)-1]; got != moved {
		t.Errorf("last asked %q, want %q", got, moved)
	}
	if f.s.Dispatched() != 1 {
		t.Errorf("dispatched %d, want the task at the new address", f.s.Dispatched())
	}
	if got := f.eventsOf(EventRouteResumed); len(got) != 1 {
		t.Errorf("route_resumed %d times, want the old pause ended", len(got))
	}
	if len(f.notify.backs) != 0 {
		t.Errorf("ServerBack %v: the old server never answered", f.notify.backs)
	}
	if _, err := f.s.DrainWait(context.Background(), 30*time.Second); err != nil {
		t.Fatal(err)
	}
	if st := f.s.servers.states[pausedServer]; st != nil {
		t.Errorf("the old address is still kept: %+v", st.paused)
	}
}

// An attempt is judged by the address it ran against, not by where the file
// points when it ends.
func TestAnAttemptIsClassifiedByTheAddressItRanAgainst(t *testing.T) {
	move := piModelsFile(t, pausedServer)
	f := newPauseFixture(t, []model.Task{task("C-1", 1, "local/a")}, SchedulerOptions{PerProvider: map[string]int{"pi": 1}})
	f.s.Routes["local/a"] = piRoute()
	piDir := f.piAnswer(t, "fetch failed\n", "1")
	write(t, filepath.Join(piDir, "C-1"+fakeSleepExt), "0.3")

	if n := f.start(t, 0); n != 1 {
		t.Fatalf("dispatched %d, want 1", n)
	}
	move("http://127.0.0.1:9090/v1")
	f.probe.set(errRefused)
	if _, err := f.s.DrainWait(context.Background(), 30*time.Second); err != nil {
		t.Fatal(err)
	}
	if got := f.probe.asked; !slices.Equal(got, []string{pausedServer, pausedServer}) {
		t.Errorf("asked %v, want the dispatch's address twice", got)
	}
}
