package daemon

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"github.com/Guria-Studio/orch/internal/workspace"
	"log"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/Guria-Studio/orch/internal/judge"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

const judgeMarker = "sk-marker-4f9a1c77"

// lockedBuffer collects what every goroutine logs.
type lockedBuffer struct {
	mu sync.Mutex
	b  bytes.Buffer
}

func (l *lockedBuffer) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.Write(p)
}

func (l *lockedBuffer) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.b.String()
}

// judgeFixture is a daemon with one admitted folder, the person's judge files
// in a folder of the test's and every log in one buffer.
func judgeFixture(t *testing.T) (*wire.Conn, *confineWorld, string, *lockedBuffer) {
	t.Helper()
	logs := &lockedBuffer{}
	oldSlog, oldLog := slog.Default(), log.Writer()
	slog.SetDefault(slog.New(slog.NewTextHandler(logs, &slog.HandlerOptions{Level: slog.LevelDebug})))
	log.SetOutput(logs)
	t.Cleanup(func() { slog.SetDefault(oldSlog); log.SetOutput(oldLog) })
	dir := filepath.Join(t.TempDir(), "orch")
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	t.Setenv(judge.TestDirEnv, dir)
	if v, ok := os.LookupEnv("ORCH_TASK_ID"); ok {
		t.Setenv("ORCH_TASK_ID", v)
		if err := os.Unsetenv("ORCH_TASK_ID"); err != nil {
			t.Fatal(err)
		}
	}
	c, w := confineFixture(t)
	return c, w, dir, logs
}

func judgeCalls(root, address string) map[string]judgeParams {
	return map[string]judgeParams{
		wire.MethodJudgeRead:      {Root: root},
		wire.MethodJudgeChoose:    {Root: root, Destination: judge.Own, Model: "m"},
		wire.MethodJudgeKey:       {Root: root, Destination: judge.Own, Key: judgeMarker, Address: address},
		wire.MethodJudgeKeyRemove: {Root: root, Destination: judge.TypeSafe},
		wire.MethodJudgeAddress:   {Root: root, Destination: judge.Own, Address: address},
		wire.MethodJudgeOn:        {Root: root},
		wire.MethodJudgeApprove:   {Root: root},
		wire.MethodJudgeRevoke:    {Root: root},
		wire.MethodJudgeTest:      {Root: root, Destination: judge.Own, Model: "m", Address: address},
	}
}

func TestJudgeOverTheWire(t *testing.T) {
	c, w, dir, logs := judgeFixture(t)
	var seen bytes.Buffer
	asked := ""
	server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, r *http.Request) {
		asked = r.Header.Get("Authorization")
		http.Error(rw, "no: "+asked, http.StatusUnauthorized)
	}))
	t.Cleanup(server.Close)
	t.Cleanup(judge.AllowTestServer(server.URL))

	call := func(method string, params any, result any) error {
		t.Helper()
		out, err := raw(t, c, method, params)
		seen.Write(out)
		if err != nil {
			seen.WriteString(err.Error())
		} else if result != nil {
			if err := json.Unmarshal(out, result); err != nil {
				t.Fatal(err)
			}
		}
		return err
	}
	must := func(method string, params any, result any) {
		t.Helper()
		if err := call(method, params, result); err != nil {
			t.Fatalf("%s: %v", method, err)
		}
	}

	// The address first: a new one drops the key.
	must(wire.MethodJudgeAddress, judgeParams{Root: w.p, Destination: judge.Own, Address: server.URL}, nil)
	must(wire.MethodJudgeChoose, judgeParams{Root: w.p, Destination: judge.Own, Model: "m"}, nil)
	var st judge.WindowState
	must(wire.MethodJudgeKey, judgeParams{Root: w.p, Destination: judge.Own, Key: judgeMarker, Address: server.URL}, &st)
	if !st.Keys[judge.Own] || st.Destination != judge.Own || st.Approved || st.On {
		t.Fatalf("state = %+v", st)
	}
	info, err := os.Stat(filepath.Join(dir, "judge.json"))
	if err != nil || info.Mode().Perm() != 0o600 {
		t.Fatalf("judge.json: %v %v", info, err)
	}
	must(wire.MethodJudgeTest, judgeParams{Root: w.p, Destination: judge.Own, Model: "m", Address: server.URL}, nil)
	if asked != "Bearer "+judgeMarker {
		t.Fatalf("the test asked with %q", asked)
	}

	shown := judge.WindowShown{Folder: st.Folder, Origin: st.Origin, Destination: st.Destination, Model: "another", Address: server.URL}
	var answer judge.WindowApproval
	must(wire.MethodJudgeApprove, judgeParams{Root: w.p, Shown: shown}, &answer)
	if !answer.Changed || answer.State.Approved {
		t.Fatalf("approved what was not there: %+v", answer)
	}
	if b, err := os.ReadFile(filepath.Join(dir, "approvals.json")); err == nil && bytes.Contains(b, []byte(server.URL)) { // #nosec G304 -- the test's file
		t.Fatalf("approvals.json after a change: %s", b)
	}
	shown.Model = st.Model
	must(wire.MethodJudgeApprove, judgeParams{Root: w.p, Shown: shown}, &answer)
	if answer.Changed || !answer.State.Approved || !answer.State.On {
		t.Fatalf("approve = %+v", answer)
	}
	must(wire.MethodJudgeOn, judgeParams{Root: w.p}, &st)
	if st.On || !st.Approved {
		t.Fatalf("off = %+v", st)
	}
	must(wire.MethodJudgeRevoke, judgeParams{Root: w.p}, &st)
	if st.Approved {
		t.Fatalf("revoked = %+v", st)
	}

	// Malformed requests: the key where it does not belong.
	for _, bad := range []any{
		judgeMarker,
		[]any{judgeMarker},
		map[string]any{"root": w.p, "destination": judge.Own, "key": []string{judgeMarker}},
		map[string]any{"root": w.p, "destination": judgeMarker, "key": judgeMarker},
		map[string]any{"root": w.outside, "destination": judge.Own, "key": judgeMarker},
		map[string]any{"root": w.p, "destination": judge.Own, "key": judgeMarker + " two words"},
		map[string]any{"root": w.p, "on": judgeMarker, "key": judgeMarker},
	} {
		if err := call(wire.MethodJudgeKey, bad, nil); err == nil {
			t.Errorf("%T was taken", bad)
		}
	}
	// A file that is not JSON, with the key in it.
	if err := os.WriteFile(filepath.Join(dir, "judge.json"), []byte("{"+judgeMarker), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := call(wire.MethodJudgeKey, judgeParams{Root: w.p, Destination: judge.Own, Key: judgeMarker}, nil); err == nil {
		t.Error("a broken file was written over")
	}

	if strings.Contains(seen.String(), judgeMarker) {
		t.Errorf("the key is in an answer or an error:\n%s", seen.String())
	}
	if strings.Contains(logs.String(), judgeMarker) {
		t.Errorf("the key is in a log:\n%s", logs.String())
	}
}

// The person's file is read and written only where no link and no folder
// others can write stands in the way.
func TestJudgeKeyRefusesAFileOthersCouldReach(t *testing.T) {
	c, w, dir, _ := judgeFixture(t)
	params := judgeParams{Root: w.p, Destination: judge.TypeSafe, Key: judgeMarker}
	elsewhere := filepath.Join(t.TempDir(), "judge.json")
	if err := os.WriteFile(elsewhere, []byte("{}"), 0o600); err != nil {
		t.Fatal(err)
	}
	store := filepath.Join(dir, "judge.json")
	if err := os.Symlink(elsewhere, store); err != nil {
		t.Fatal(err)
	}
	if _, err := raw(t, c, wire.MethodJudgeKey, params); err == nil {
		t.Error("a link was written through")
	}
	if b, err := os.ReadFile(elsewhere); err != nil || string(b) != "{}" { // #nosec G304 -- the test's file
		t.Errorf("the link's target: %s %v", b, err)
	}
	if err := os.Remove(store); err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0o777); err != nil { // #nosec G302 -- what is refused
		t.Fatal(err)
	}
	if _, err := raw(t, c, wire.MethodJudgeKey, params); err == nil {
		t.Error("written in a folder others can write")
	}
}

func TestJudgeRefusesOtherFoldersAndTasks(t *testing.T) {
	c, w, dir, _ := judgeFixture(t)
	for _, root := range []string{w.outside, w.sibling, "p", w.p + "/../outside"} {
		for method, params := range judgeCalls(root, "http://127.0.0.1:1") {
			if out, err := raw(t, c, method, params); err == nil {
				t.Errorf("%s %s = %s, want a refusal", method, root, out)
			}
		}
	}
	t.Setenv("ORCH_TASK_ID", "T1")
	for method, params := range judgeCalls(w.p, "http://127.0.0.1:1") {
		if out, err := raw(t, c, method, params); err == nil && method != wire.MethodJudgeRead {
			t.Errorf("%s inside a task = %s", method, out)
		}
	}
	for _, name := range []string{"judge.json", "approvals.json"} {
		if _, err := os.Stat(filepath.Join(dir, name)); !os.IsNotExist(err) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Two windows at once: each write keeps the other's.
func TestJudgeWritesAtOnce(t *testing.T) {
	c, w, dir, _ := judgeFixture(t)
	var wg sync.WaitGroup
	for _, destination := range []string{judge.OpenRouter, judge.TypeSafe, judge.Own, judge.NineRouter} {
		wg.Add(1)
		go func() {
			defer wg.Done()
			var st judge.WindowState
			if err := c.Call(ctxT(t), wire.MethodJudgeKey, judgeParams{Root: w.p, Destination: destination, Key: "k-" + destination, Address: shownAddress(destination)}, &st); err != nil {
				t.Error(err)
			}
		}()
	}
	wg.Wait()
	p, err := judge.Load(filepath.Join(dir, "judge.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, d := range judge.Destinations() {
		if p.Access(d.ID).Key == "" {
			t.Errorf("%s lost its key", d.ID)
		}
	}
}

// Nothing a handler panics with leaves it, and printing the params shows no key.
func TestJudgeParamsNeverPrint(t *testing.T) {
	p := judgeParams{Root: "/r", Destination: judge.Own, Key: judgeMarker}
	for _, got := range []string{p.String(), p.GoString()} {
		if strings.Contains(got, judgeMarker) {
			t.Errorf("params print as %s", got)
		}
	}
	_, err := guardJudge(context.Background(), p, func(context.Context, judgeParams) (any, error) { panic(p.Key) })
	if err == nil || strings.Contains(err.Error(), judgeMarker) {
		t.Errorf("a panic answers %v", err)
	}
}

// shownAddress is what a window shows for destination with nothing saved.
func shownAddress(destination string) string {
	info, _ := judge.Info(destination)
	return info.Address
}

// Somebody else changes the address while a key is typed: the key is not saved
// for the new one and nothing is sent to it.
func TestJudgeKeyIsForTheAddressShown(t *testing.T) {
	c, w, dir, logs := judgeFixture(t)
	asked := 0
	server := httptest.NewServer(http.HandlerFunc(func(rw http.ResponseWriter, _ *http.Request) {
		asked++
		http.Error(rw, "no", http.StatusUnauthorized)
	}))
	t.Cleanup(server.Close)
	t.Cleanup(judge.AllowTestServer(server.URL))
	store := filepath.Join(dir, "judge.json")
	if err := judge.SetAddress(store, judge.Own, server.URL); err != nil {
		t.Fatal(err)
	}
	for method, p := range map[string]judgeParams{
		wire.MethodJudgeKey:  {Root: w.p, Destination: judge.Own, Key: judgeMarker, Address: "http://127.0.0.1:1"},
		wire.MethodJudgeTest: {Root: w.p, Destination: judge.Own, Model: "m", Address: "http://127.0.0.1:1"},
	} {
		err := c.Call(ctxT(t), method, p, nil)
		code, params := workspace.CodeOf(err)
		if code != "judge.address_changed" || params["address"] != server.URL || strings.Contains(fmt.Sprint(err), judgeMarker) {
			t.Errorf("%s = %s %v %v", method, code, params, err)
		}
	}
	person, err := judge.Load(store)
	if err != nil {
		t.Fatal(err)
	}
	if person.Access(judge.Own).Key != "" || asked != 0 {
		t.Errorf("saved %v, sent %d", person.Access(judge.Own).Key != "", asked)
	}
	if strings.Contains(logs.String(), judgeMarker) {
		t.Errorf("the key is in a log:\n%s", logs.String())
	}
}
