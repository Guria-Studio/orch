package main

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// NFR-11 (arch 002): a connected server with nothing changing costs the
// link under 5 KB/s. The test counts the bytes that cross the link for the
// polls of 5 minutes and compares them with that budget. No clock: every
// cycle is driven by a direct call, and the 5 s pings are counted from the
// frames the wire sends for them.
const (
	idleWindowSeconds = 300
	pagePollSeconds   = 10 // the page's portfolio and tasks polls
	trayPollSeconds   = 15 // watchInterval
	pingSeconds       = 5  // wire.PingInterval
	idleBudgetPerSec  = 5 * 1000
	idleBudget        = idleWindowSeconds * idleBudgetPerSec // 1.5 MB
	idleFixtureTasks  = 100
)

// countedConn counts every byte that crosses the link, in both directions.
type countedConn struct {
	io.ReadWriteCloser
	n *atomic.Int64
}

func (c countedConn) Read(p []byte) (int, error) {
	n, err := c.ReadWriteCloser.Read(p)
	c.n.Add(int64(n))
	return n, err
}

func (c countedConn) Write(p []byte) (int, error) {
	n, err := c.ReadWriteCloser.Write(p)
	c.n.Add(int64(n))
	return n, err
}

// countingPipe is an orchPipe whose links are counted.
type countingPipe struct {
	*orchPipe
	n atomic.Int64
}

func (p *countingPipe) Dial(ctx context.Context, target string) (io.ReadWriteCloser, error) {
	rwc, err := p.orchPipe.Dial(ctx, target)
	if err != nil {
		return nil, err
	}
	return countedConn{ReadWriteCloser: rwc, n: &p.n}, nil
}

// idleTasksJSON is a tasks.json of n tasks in a chain of phases, as a real
// project's: titles, descriptions, dependencies and files.
func idleTasksJSON(n int) ([]byte, error) {
	type task struct {
		ID           string   `json:"id"`
		Phase        int      `json:"phase"`
		Title        string   `json:"title"`
		Description  string   `json:"description"`
		Model        string   `json:"model"`
		Reason       string   `json:"reason"`
		Status       string   `json:"status"`
		Dependencies []string `json:"dependencies"`
		EstimateH    float64  `json:"estimateHours"`
		Files        []string `json:"files"`
		SpecRef      string   `json:"specRef"`
	}
	type phase struct {
		ID   int    `json:"id"`
		Name string `json:"name"`
	}
	const perPhase = 10
	doc := struct {
		Meta   map[string]string `json:"meta"`
		Phases []phase           `json:"phases"`
		Tasks  []task            `json:"tasks"`
	}{Meta: map[string]string{"project": "idle-project", "generatedAt": "2026-12-14"}}
	for i := range n {
		ph := i / perPhase
		if i%perPhase == 0 {
			doc.Phases = append(doc.Phases, phase{ID: ph, Name: fmt.Sprintf("F%d — Phase %d", ph, ph)})
		}
		t := task{
			ID:          fmt.Sprintf("F%d.T%d", ph, i%perPhase+1),
			Phase:       ph,
			Title:       fmt.Sprintf("Task %d of the idle fixture", i+1),
			Description: fmt.Sprintf("Task %d: a paragraph of description about what to build, long enough to weigh as a real task does on the wire.", i+1),
			Model:       "claude/sonnet",
			Reason:      "Standard tier.",
			Status:      "todo",
			EstimateH:   1.5,
			Files:       []string{fmt.Sprintf("pkg/p%d/file%d.go", ph, i), fmt.Sprintf("pkg/p%d/file%d_test.go", ph, i)},
			SpecRef:     fmt.Sprintf("specs/f%d.md#T%d", ph, i%perPhase+1),
		}
		if i > 0 {
			t.Dependencies = []string{doc.Tasks[i-1].ID}
		} else {
			t.Dependencies = []string{}
		}
		doc.Tasks = append(doc.Tasks, t)
	}
	return json.MarshalIndent(doc, "", "  ")
}

// pingBytes is what one 5 s ping costs on the link: the client's PING and
// the daemon's PONG, as the wire frames them.
func pingBytes(t *testing.T) int {
	t.Helper()
	nonce := wire.Uint64Payload(1)
	total := 0
	for _, typ := range []wire.FrameType{wire.TypePing, wire.TypePong} {
		b, err := wire.AppendFrame(nil, wire.Frame{Type: typ, Payload: nonce})
		if err != nil {
			t.Fatal(err)
		}
		total += len(b)
	}
	return total
}

func TestIdleTrafficStaysUnderBudget(t *testing.T) {
	p, _ := serversEnv(t)
	pipe := &countingPipe{orchPipe: newOrchPipe(t)}

	// The fixture: the parity project's layout with a 100-task tasks.json.
	dir := filepath.Join(pipe.home, "idle-project")
	src, err := filepath.Abs(filepath.Join("..", "testdata", "parity-project"))
	if err != nil {
		t.Fatal(err)
	}
	if err := os.CopyFS(dir, os.DirFS(src)); err != nil {
		t.Fatal(err)
	}
	tasks, err := idleTasksJSON(idleFixtureTasks)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "tasks.json"), tasks, 0o600); err != nil {
		t.Fatal(err)
	}

	s, ev := startServers(t, p, pipe, serversOptions{clock: manualClock{}})
	info, err := s.Add("devbox", "Dev")
	if err != nil {
		t.Fatal(err)
	}
	if err := s.Connect(info.ID); err != nil {
		t.Fatal(err)
	}
	ev.until(t, info.ID, "connected", stateIs("connected"))
	if _, err := s.AddFolder(info.ID, dir); err != nil {
		t.Fatalf("AddFolder: %v", err)
	}
	b := newBridge(s)
	get := func(path string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		b.ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/r/"+info.ID+path, nil))
		return rec
	}

	rows, err := readPortfolioAt(b, "/r/"+info.ID+"/api/portfolio")
	if err != nil || len(rows) != 1 {
		t.Fatalf("portfolio = %v, %v; want the fixture project", rows, err)
	}
	tasksPath := "/p/" + rows[0].ID + "/api/tasks"

	// The page's two polls and the tray's one. What each asks is what the
	// real one asks: watch.go's poll for the tray, and the page's GETs.
	pagePoll := func() {
		if rec := get("/api/portfolio"); rec.Code != http.StatusOK {
			t.Fatalf("page portfolio poll = %d %s", rec.Code, rec.Body)
		}
		rec := get(tasksPath)
		if rec.Code != http.StatusOK {
			t.Fatalf("page tasks poll = %d %s", rec.Code, rec.Body)
		}
		var body any
		if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
			t.Fatalf("tasks body: %v", err)
		}
	}
	w := &watcher{
		local:   http.NotFoundHandler(),
		bridge:  b,
		servers: s.List,
		folders: p.remoteFolderPaths,
		ask:     func() {},
		notice:  func(n Notice) { t.Errorf("nothing changed, yet a notice: %+v", n) },
		lang:    func() string { return "en" },
		label:   func(string) {},
	}

	// Warm-up: the first reading of each URL carries the body, and is not
	// idle traffic. Check the fixture really is 100 tasks first.
	pagePoll()
	w.poll()
	if got := countTasks(t, get(tasksPath).Body.Bytes()); got != idleFixtureTasks {
		t.Fatalf("the fixture served %d tasks, want %d", got, idleFixtureTasks)
	}

	// Idle: the cycles of 5 minutes, nothing changing.
	pageCycles := idleWindowSeconds / pagePollSeconds
	trayCycles := idleWindowSeconds / trayPollSeconds
	pings := idleWindowSeconds / pingSeconds

	before := pipe.n.Load()
	for range pageCycles {
		pagePoll()
	}
	pageBytes := pipe.n.Load() - before

	before = pipe.n.Load()
	for range trayCycles {
		w.poll()
	}
	trayBytes := pipe.n.Load() - before

	pingTotal := int64(pings * pingBytes(t))
	total := pageBytes + trayBytes + pingTotal

	t.Logf("fixture: %d tasks, tasks.json %d bytes", idleFixtureTasks, len(tasks))
	t.Logf("page poll (portfolio + tasks): %d bytes per cycle, %d cycles = %d bytes", pageBytes/int64(pageCycles), pageCycles, pageBytes)
	t.Logf("tray poll (portfolio):         %d bytes per cycle, %d cycles = %d bytes", trayBytes/int64(trayCycles), trayCycles, trayBytes)
	t.Logf("ping + pong:                   %d bytes per ping, %d pings = %d bytes", pingBytes(t), pings, pingTotal)
	t.Logf("total for %d s: %d bytes (%.1f B/s), budget %d bytes (%d B/s)",
		idleWindowSeconds, total, float64(total)/idleWindowSeconds, idleBudget, idleBudgetPerSec)

	if total >= idleBudget {
		t.Errorf("idle traffic of %d s = %d bytes, want under %d (5 KB/s)", idleWindowSeconds, total, idleBudget)
	}
	// An unchanged poll must never carry a body: a regression to a full
	// answer would weigh the tasks.json per cycle, far over this.
	if perCycle := pageBytes / int64(pageCycles); perCycle >= int64(len(tasks)) {
		t.Errorf("an idle page poll carries %d bytes, as much as the %d-byte tasks.json: the 304 is not saving the body", perCycle, len(tasks))
	}
}

func countTasks(t *testing.T, body []byte) int {
	t.Helper()
	var doc struct {
		Tasks []json.RawMessage `json:"tasks"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		var list []json.RawMessage
		if err2 := json.Unmarshal(body, &list); err2 != nil {
			t.Fatalf("tasks body: %v", err)
		}
		return len(list)
	}
	return len(doc.Tasks)
}
