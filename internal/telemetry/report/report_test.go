package report

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"slices"
	"strings"
	"sync"
	"testing"
	"testing/fstest"
	"time"
)

const (
	installID = "0123456789abcdef0123456789abcdef"
	mod       = "github.com/Guria-Studio/orch/"
)

// The test binary doubles as the program that crashes and as a second orch.
func TestMain(m *testing.M) {
	switch mode := os.Getenv("REPORT_TEST_CHILD"); mode {
	case "panic":
		panic(errors.New(poisonMessage()))
	case "named":
		// The runtime prints these by another road than an error.
		type words string
		panic(words(poisonMessage()))
	case "string":
		panic(poisonMessage())
	case "nil":
		var p *struct{ n int }
		p.n++
	case "crash":
		// A child that does not die leaves by itself, long before the
		// parent's deadline, which also covers a slow start.
		time.AfterFunc(5*time.Second, func() { os.Exit(0) })
		crashes[os.Getenv("REPORT_TEST_NAME")].die()
		os.Exit(0)
	case "queue":
		r := Reporter{Dir: os.Getenv("REPORT_TEST_DIR"), Version: "v1.2.3"}
		for i := range 40 {
			r.Queue(true, Failure{Component: CLI, Kind: Panic, Stack: stackOf(fmt.Sprintf("F%s%d", os.Getenv("REPORT_TEST_NAME"), i))})
		}
		os.Exit(0)
	}
	home, err := os.MkdirTemp("", "report-home")
	if err != nil {
		panic(err)
	}
	_ = os.Setenv("HOME", home)
	code := m.Run()
	_ = os.RemoveAll(home)
	os.Exit(code)
}

var poison = []string{
	"/Users/jdoe", "/home/jdoe", `C:\Users\jdoe`, "ghp_abcdefghijklmnopqrstuvwxyz012345", "sk-proj-abcdefghij1234567890",
	"acme-secret-project", "feature/jdoe-branch", "jdoes-macbook", "hunter2", "example.internal", "private.example.com",
}

func poisonMessage() string {
	return strings.Join(poison, " ") + "\ngoroutine 1 [running]:\n" + mod + "acme-secret-project.hunter2()\n\t/home/jdoe/x.go:1 +0x1"
}

// stackOf is a Stack with one orch function called name.
func stackOf(name string) Stack {
	_, s := ParseCrash([]byte("goroutine 1 [running]:\n" + mod + "internal/x." + name + "()\n\t/src/x.go:7 +0x1\n"))
	return s
}

// collector is a loopback GlitchTip that keeps what it was sent.
type collector struct {
	*httptest.Server
	mu     sync.Mutex
	bodies [][]byte
	heads  []http.Header
	paths  []string
	status int
	header map[string]string
}

func newCollector(t *testing.T) *collector {
	t.Helper()
	c := &collector{status: 200}
	c.Server = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		c.mu.Lock()
		defer c.mu.Unlock()
		c.bodies, c.heads, c.paths = append(c.bodies, b), append(c.heads, r.Header.Clone()), append(c.paths, r.URL.Path)
		for k, v := range c.header {
			w.Header().Set(k, v)
		}
		w.WriteHeader(c.status)
	}))
	t.Cleanup(c.Close)
	return c
}

func (c *collector) dsn() string { return strings.Replace(c.URL, "://", "://abc123@", 1) + "/7" }

func (c *collector) count() int {
	c.mu.Lock()
	defer c.mu.Unlock()
	return len(c.bodies)
}

type clock struct{ t time.Time }

func (c *clock) now() time.Time { return c.t }

func newReporter(t *testing.T) (Reporter, *clock) {
	t.Helper()
	c := &clock{time.Date(2026, 1, 10, 12, 0, 0, 0, time.UTC)}
	return Reporter{Dir: t.TempDir(), InstallID: installID, Version: "v1.2.3", Now: c.now}, c
}

func failureOf(name string) Failure {
	return Failure{Component: CLI, Kind: Panic, Stack: stackOf(name)}
}

// send queues f and flushes it, and returns the bytes the collector got.
func send(t *testing.T, f Failure) []byte {
	t.Helper()
	r, _ := newReporter(t)
	c := newCollector(t)
	if !r.Queue(true, f) {
		t.Fatal("not queued")
	}
	if n := r.Flush(context.Background(), allow, c.dsn()); n != 1 {
		t.Fatalf("sent %d, want 1", n)
	}
	return c.bodies[0]
}

type decoded struct {
	Platform  string
	Release   string
	Tags      map[string]string
	Exception struct {
		Values []struct {
			Type       string
			Stacktrace struct {
				Frames []struct {
					Function, Filename string
					Lineno, Colno      int
				}
			}
		}
	}
}

func decode(t *testing.T, envelope []byte) decoded {
	t.Helper()
	lines := bytes.Split(bytes.TrimSuffix(envelope, []byte("\n")), []byte("\n"))
	if len(lines) != 3 {
		t.Fatalf("envelope has %d lines, want 3:\n%s", len(lines), envelope)
	}
	var d decoded
	if err := json.Unmarshal(lines[2], &d); err != nil {
		t.Fatal(err)
	}
	return d
}

func functions(d decoded) []string {
	var out []string
	for _, f := range d.Exception.Values[0].Stacktrace.Frames {
		out = append(out, strings.TrimPrefix(f.Function, mod)+" "+f.Filename)
	}
	return out
}

func clean(t *testing.T, b []byte) {
	t.Helper()
	for _, p := range append(slices.Clone(poison), os.Getenv("HOME"), "hunter2", "jdoe", "acme", "example.com") {
		if bytes.Contains(b, []byte(p)) {
			t.Errorf("%q left in the report:\n%s", p, b)
		}
	}
}

//go:noinline
func explode() { panic(errors.New(poisonMessage())) }

func TestPoisonRecoveredPanic(t *testing.T) {
	for k, v := range map[string]string{"PROJECT": "acme-secret-project", "HOSTNAME": "jdoes-macbook"} {
		t.Setenv(k, v)
	}
	var f Failure
	func() {
		defer func() {
			v := recover()
			f = Failure{Component: CLI, Kind: PanicKind(v), Stack: Callers()}
		}()
		explode()
	}()
	b := send(t, f)
	clean(t, b)
	got := functions(decode(t, b))
	if len(got) == 0 || got[len(got)-1] != "internal/telemetry/report.explode internal/telemetry/report/report_test.go" {
		t.Errorf("innermost frame: %q", got)
	}
}

func TestPoisonCrashOutput(t *testing.T) {
	for mode, kind := range map[string]string{"panic": "panic", "string": "panic", "named": "panic", "nil": "nil_dereference"} {
		cmd := exec.Command(os.Args[0])
		cmd.Env = append(os.Environ(), "REPORT_TEST_CHILD="+mode)
		out, err := cmd.CombinedOutput()
		if err == nil {
			t.Fatalf("%s: the child did not crash", mode)
		}
		k, s := ParseCrash(out)
		b := send(t, Failure{Component: CLI, Kind: k, Stack: s})
		clean(t, b)
		d := decode(t, b)
		if d.Exception.Values[0].Type != kind {
			t.Errorf("%s: type %q, want %q", mode, d.Exception.Values[0].Type, kind)
		}
		if got := functions(d); !slices.Contains(got, "internal/telemetry/report.TestMain internal/telemetry/report/report_test.go") {
			t.Errorf("%s: frames %q\n%s", mode, got, out)
		}
	}
}

func TestPanicKind(t *testing.T) {
	for want, f := range map[Kind]func(){
		NilDereference:  func() { var p *int; *p = 1 },
		IndexOutOfRange: func() { s, i := []int{}, 3; s[i] = 1 },
		SliceOutOfRange: func() { s, i := []int{}, 3; _ = s[i:] },
		NilMapWrite:     func() { var m map[string]int; m["a"] = 1 }, //nolint:staticcheck // on purpose
		TypeAssertion:   func() { var v any = "s"; _ = v.(int) },
		DivideByZero:    func() { a := 0; _ = 1 / a },
		Panic:           func() { panic("index out of range") },
	} {
		func() {
			defer func() {
				if got := PanicKind(recover()); got != want {
					t.Errorf("got %d, want %d", got, want)
				}
			}()
			f()
		}()
	}
}

func TestFrames(t *testing.T) {
	trace := "panic: x\n\ngoroutine 9 [running]:\n" +
		"runtime.panic({0x1, 0x2})\n\t/usr/local/go/src/runtime/panic.go:1 +0x1\n" +
		"github.com/acme/secret/pkg.Do(0x1)\n\t/home/jdoe/go/pkg/mod/github.com/acme/secret@v1/do.go:4\n" +
		"github.com/Guria-Studio/orch-cloud/x.Do()\n\t/x/do.go:4\n" +
		"vendor/github.com/Guria-Studio/orch/x.Do()\n\t/x/do.go:4\n" +
		mod + "internal/a.Map[go.shape.struct { Hunter2 []string \"hunter2\" }](0x1)\n\t" + mod + "internal/a/generic.go:1 +0x2\n" +
		mod + "internal/b.(*T[...]).Run.func1.2({0xc0, 0x3}, ...)\n\tC:\\Users\\jdoe\\orch\\internal\\b\\closure.go:2 +0x2\n" +
		mod + "internal/c.(*T).Do-fm(...)\n\t/home/jdoe/acme/vendor/c/method.go:3\n" +
		mod + "desktop/d.T.Do()\n\t" + mod + "desktop@v0.0.0/d/value.go:4 +0x2\n" +
		"main.(*Service).Start.gowrap1()\n\t/Users/jdoe/acme-secret-project/desktop/main.go:5 +0x2\n" +
		mod + "internal/e.Bad()\n\t/x/hunter2 secret.go:6\n" +
		mod + "internal/e.Bad hunter2()\n\t/x/bad.go:6\n" +
		"created by " + mod + "internal/f.Start in goroutine 1\n\t/x/start.go:7 +0x1\n" +
		"\ngoroutine 10 [chan receive]:\n" + mod + "internal/g.Other()\n\t/x/other.go:8\n"
	k, s := ParseCrash([]byte(trace))
	b := send(t, Failure{Component: App, Kind: k, Stack: s})
	clean(t, b)
	want := []string{
		"internal/f.Start internal/f/start.go",
		"main.(*Service).Start.gowrap1 desktop/main.go",
		"desktop/d.T.Do desktop/d/value.go",
		"internal/c.(*T).Do-fm internal/c/method.go",
		"internal/b.(*T).Run.func1.2 internal/b/closure.go",
		"internal/a.Map internal/a/generic.go",
	}
	if got := functions(decode(t, b)); !slices.Equal(got, want) {
		t.Errorf("frames:\n got %q\nwant %q", got, want)
	}
}

func TestLongAndMalformedTraces(t *testing.T) {
	long := "goroutine 1 [running]:\n" + strings.Repeat(mod+"internal/x.F()\n\t/x/x.go:1\n", 100000)
	_, s := ParseCrash([]byte(long))
	if got := len(decode(t, send(t, Failure{Component: CLI, Stack: s})).Exception.Values[0].Stacktrace.Frames); got != maxFrames {
		t.Errorf("%d frames, want %d", got, maxFrames)
	}
	for _, bad := range []string{
		"", "\x00\xff", mod + "internal/x.F()\n\t/x/x.go:1", "goroutine 1 [running]:\n" + mod + "internal/x.F()",
		"goroutine 1 [running]:\n\t/x/x.go:1\n", "goroutine 1 [running]:\n" + mod + "internal/x.F(\n\t/x/x.go:99999999999999999999\n",
		"goroutine 1 [running]:\n" + strings.Repeat("a", 1<<21),
	} {
		if _, s := ParseCrash([]byte(bad)); len(s.frames) != 0 {
			t.Errorf("%.60q: %d frames", bad, len(s.frames))
		}
	}
}

func TestWindowStack(t *testing.T) {
	assets := fstest.MapFS{"assets/index-Ab12Cd34.js": {Data: []byte("a\n" + strings.Repeat("b", 40))}, "assets/style.css": {}, "secret.js": {}}
	s := WindowStack(assets, []Position{
		{"assets/index-Ab12Cd34.js", 2, 30},
		{"assets/hunter2.js", 1, 1},
		{"assets/style.css", 1, 1},
		{"secret.js", 1, 1},
		{"https://private.example.com/assets/index-Ab12Cd34.js", 1, 1},
		{"assets/../secret.js", 1, 1},
	})
	b := send(t, Failure{Component: Window, Kind: JSTypeError, Stack: s})
	clean(t, b)
	d := decode(t, b)
	fr := d.Exception.Values[0].Stacktrace.Frames
	if d.Platform != "javascript" || len(fr) != 1 || fr[0].Filename != "assets/index-Ab12Cd34.js" || fr[0].Lineno != 2 || fr[0].Colno != 30 {
		t.Errorf("%s %+v", d.Platform, fr)
	}
}

// envelopeKeys is every key of an envelope that is sent: of a report from the
// window and of one from orch's own Go code.
func envelopeKeys(t *testing.T) []string {
	t.Helper()
	assets := fstest.MapFS{"assets/a.js": {Data: []byte("abc")}}
	f := Failure{Component: Window, Kind: JSTypeError, Stack: WindowStack(assets, []Position{{"assets/a.js", 1, 2}})}
	lines := bytes.Split(send(t, f), []byte("\n"))
	g := send(t, failureOf("F"))
	var keys []string
	var walk func(prefix string, v any)
	walk = func(prefix string, v any) {
		switch v := v.(type) {
		case map[string]any:
			for k, x := range v {
				keys = append(keys, prefix+k)
				walk(prefix+k+".", x)
			}
		case []any:
			for _, x := range v {
				walk(prefix, x)
			}
		}
	}
	for i, l := range append(lines[:3], bytes.Split(g, []byte("\n"))[:3]...) {
		var v any
		if err := json.Unmarshal(l, &v); err != nil {
			t.Fatal(err)
		}
		walk([]string{"header.", "item.", ""}[i%3], v)
	}
	slices.Sort(keys)
	return slices.Compact(keys)
}

// A field that is added to a report fails here until it is added to the list,
// on purpose: it must be one the person was told about.
func TestOnlyAllowedKeys(t *testing.T) {
	want := []string{
		"environment", "event_id", "exception", "exception.values", "exception.values.stacktrace",
		"exception.values.stacktrace.frames", "exception.values.stacktrace.frames.colno",
		"exception.values.stacktrace.frames.filename", "exception.values.stacktrace.frames.function",
		"exception.values.stacktrace.frames.lineno", "exception.values.type", "fingerprint",
		"header.event_id", "item.length", "item.type", "level", "platform", "release", "tags", "tags.arch",
		"tags.code", "tags.component", "tags.os", "timestamp", "user", "user.id",
	}
	if got := envelopeKeys(t); !slices.Equal(got, want) {
		t.Errorf("keys:\n got %q\nwant %q", got, want)
	}
}

func TestUnknownValuesAreOther(t *testing.T) {
	r, _ := newReporter(t)
	r.Version = "v1.2.3-4-gabc-hunter2"
	c := newCollector(t)
	r.Queue(true, Failure{Component: 99, Kind: 200, Code: 200})
	r.Flush(context.Background(), allow, c.dsn())
	if c.count() != 1 {
		t.Fatal("not sent")
	}
	clean(t, c.bodies[0])
	d := decode(t, c.bodies[0])
	if d.Release != "other" || d.Tags["component"] != "other" || d.Tags["code"] != "other" || d.Exception.Values[0].Type != "other" {
		t.Errorf("%s", c.bodies[0])
	}
}

func TestSecondNetDropsTheWholeReport(t *testing.T) {
	r, _ := newReporter(t)
	if r.Queue(true, failureOf("ghp_abcdefghijklmnopqrstuvwxyz012345")) {
		t.Error("queued")
	}
	if !r.Queue(true, failureOf("F")) {
		t.Error("a clean one was not queued")
	}
	if got := queued(t, r); len(got) != 1 {
		t.Errorf("%d queued", len(got))
	}
}
