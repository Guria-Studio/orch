package report

import (
	"context"
	"crypto/tls"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func queued(t *testing.T, r Reporter) []string {
	t.Helper()
	got, err := filepath.Glob(filepath.Join(r.Dir, "telemetry", "queue", "*"))
	if err != nil {
		t.Fatal(err)
	}
	return got
}

func TestSentRequest(t *testing.T) {
	r, _ := newReporter(t)
	c := newCollector(t)
	r.Queue(true, failureOf("F"))
	if n := r.Flush(context.Background(), allow, c.dsn()); n != 1 {
		t.Fatalf("sent %d", n)
	}
	h := c.heads[0]
	if c.paths[0] != "/api/7/envelope/" || h.Get("User-Agent") != "orch/v1.2.3" || h.Get("Content-Type") != "application/x-sentry-envelope" ||
		h.Get("X-Sentry-Auth") != "Sentry sentry_version=7, sentry_key=abc123, sentry_client=orch/v1.2.3" {
		t.Errorf("%s %v", c.paths[0], h)
	}
	last, err := LastSent(r.Dir)
	if err != nil || string(last) != string(c.bodies[0]) {
		t.Errorf("last sent: %v %q", err, last)
	}
	if len(queued(t, r)) != 0 {
		t.Error("still queued")
	}
	t.Logf("envelope:\n%s", last)
}

func TestModes(t *testing.T) {
	r, _ := newReporter(t)
	r.Queue(true, failureOf("F"))
	c := newCollector(t)
	r.Flush(context.Background(), allow, c.dsn())
	r.Queue(true, failureOf("G"))
	root := filepath.Join(r.Dir, "telemetry")
	seen := 0
	err := filepath.Walk(root, func(path string, info os.FileInfo, err error) error {
		if err != nil {
			return err
		}
		seen++
		want := os.FileMode(0o600)
		if info.IsDir() {
			want = 0o700
		}
		if info.Mode().Perm() != want {
			t.Errorf("%s is %v", path, info.Mode().Perm())
		}
		return nil
	})
	if err != nil || seen < 5 {
		t.Errorf("%d files, %v", seen, err)
	}
}

func TestNoPermission(t *testing.T) {
	r, _ := newReporter(t)
	c := newCollector(t)
	if r.Queue(false, failureOf("F")) {
		t.Error("queued")
	}
	if _, err := os.Stat(filepath.Join(r.Dir, "telemetry")); !os.IsNotExist(err) {
		t.Error("wrote without permission")
	}
	if !r.Queue(true, failureOf("F")) {
		t.Fatal("not queued")
	}
	if r.Flush(context.Background(), deny, c.dsn()) != 0 || c.count() != 0 || len(queued(t, r)) != 1 {
		t.Error("sent or lost without permission")
	}
	if r.Flush(context.Background(), allow, c.dsn()) != 1 {
		t.Error("not sent once permitted")
	}
}

func TestBadDSNOrInstallID(t *testing.T) {
	r, _ := newReporter(t)
	c := newCollector(t)
	r.Queue(true, failureOf("F"))
	for _, dsn := range []string{
		"", "::", "https://example.com/1", "https://k@/1", "https://k@example.com", "https://k@example.com/x",
		"http://k@example.com/1", "ftp://k@127.0.0.1/1", "https://k%0a@example.com/1", "https://k@example.com/1?a=b",
		"http://k@127.0.0.1.example.com/1",
	} {
		if r.Flush(context.Background(), allow, dsn) != 0 {
			t.Errorf("%q: sent", dsn)
		}
	}
	bad := r
	bad.InstallID = "jdoe"
	if bad.Flush(context.Background(), allow, c.dsn()) != 0 || c.count() != 0 {
		t.Error("sent with a free-text install id")
	}
	if len(queued(t, r)) != 1 || r.Flush(context.Background(), allow, c.dsn()) != 1 {
		t.Error("the report was lost")
	}
}

// Each answer either drops the report or keeps it for a bounded number of tries.
func TestCollectorAnswers(t *testing.T) {
	for _, tc := range []struct {
		status int
		kept   bool
	}{{400, false}, {401, false}, {403, false}, {413, false}, {408, true}, {429, true}, {500, true}, {502, true}, {302, true}} {
		t.Run(fmt.Sprint(tc.status), func(t *testing.T) {
			r, clk := newReporter(t)
			c := newCollector(t)
			c.status = tc.status
			c.header = map[string]string{"Location": "/elsewhere"}
			r.Queue(true, failureOf("F"))
			r.Queue(true, failureOf("G"))
			if n := r.Flush(context.Background(), allow, c.dsn()); n != 0 {
				t.Errorf("sent %d", n)
			}
			want, calls := 0, 2
			if tc.kept {
				want, calls = 2, 1
			}
			if len(queued(t, r)) != want || c.count() != calls {
				t.Errorf("%d queued, %d requests", len(queued(t, r)), c.count())
			}
			if _, err := LastSent(r.Dir); err != nil {
				t.Errorf("what left is not kept: %v", err)
			}
			for range 30 {
				clk.t = clk.t.Add(2 * time.Hour)
				r.Flush(context.Background(), allow, c.dsn())
			}
			if len(queued(t, r)) != 0 || c.count() > 2*maxAttempts {
				t.Errorf("after 30 tries: %d queued, %d requests", len(queued(t, r)), c.count())
			}
		})
	}
}

func TestRetryAfter(t *testing.T) {
	r, clk := newReporter(t)
	c := newCollector(t)
	c.status, c.header = 429, map[string]string{"Retry-After": "600"}
	r.Queue(true, failureOf("F"))
	r.Flush(context.Background(), allow, c.dsn())
	c.status = 200
	clk.t = clk.t.Add(9 * time.Minute)
	if r.Flush(context.Background(), allow, c.dsn()) != 0 || c.count() != 1 {
		t.Error("sent before Retry-After")
	}
	clk.t = clk.t.Add(2 * time.Minute)
	if r.Flush(context.Background(), allow, c.dsn()) != 1 {
		t.Error("not sent after Retry-After")
	}
}

func TestDownSlowAndBadTLS(t *testing.T) {
	down := httptest.NewServer(nil)
	down.Close()
	release := make(chan struct{})
	slow := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { <-release }))
	defer slow.Close()
	defer close(release)
	tlsServer := httptest.NewUnstartedServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	tlsServer.TLS = &tls.Config{MinVersion: tls.VersionTLS12}
	tlsServer.Config.ErrorLog = log.New(io.Discard, "", 0)
	tlsServer.StartTLS()
	defer tlsServer.Close()
	for name, url := range map[string]string{"down": down.URL, "slow": slow.URL, "bad tls": tlsServer.URL} {
		t.Run(name, func(t *testing.T) {
			r, _ := newReporter(t)
			r.Timeout = 300 * time.Millisecond
			r.Queue(true, failureOf("F"))
			r.Queue(true, failureOf("G"))
			start := time.Now()
			n := r.Flush(context.Background(), allow, strings.Replace(url, "://", "://k@", 1)+"/1")
			if n != 0 || len(queued(t, r)) != 2 || time.Since(start) > time.Second {
				t.Errorf("sent %d, %d queued, %v", n, len(queued(t, r)), time.Since(start))
			}
			if _, err := LastSent(r.Dir); (err == nil) != (name == "slow") {
				t.Errorf("last sent: %v", err)
			}
		})
	}
	// With a certificate it trusts, https works.
	r, _ := newReporter(t)
	r.Transport = tlsServer.Client().Transport
	r.Queue(true, failureOf("F"))
	if r.Flush(context.Background(), allow, strings.Replace(tlsServer.URL, "://", "://k@", 1)+"/1") != 1 {
		t.Error("https: not sent")
	}
}

func TestDailyLimits(t *testing.T) {
	r, clk := newReporter(t)
	c := newCollector(t)
	if !r.Queue(true, failureOf("F")) || r.Queue(true, failureOf("F")) {
		t.Error("the same error: want once")
	}
	r.Flush(context.Background(), allow, c.dsn())
	clk.t = clk.t.Add(23 * time.Hour)
	if r.Queue(true, failureOf("F")) {
		t.Error("again within the day")
	}
	for i := range 30 {
		r.Queue(true, failureOf(fmt.Sprintf("G%d", i)))
		r.Flush(context.Background(), allow, c.dsn())
	}
	if c.count() != maxPerDay {
		t.Errorf("%d sent in a day, want %d", c.count(), maxPerDay)
	}
	clk.t = clk.t.Add(25 * time.Hour)
	if !r.Queue(true, failureOf("F")) {
		t.Error("not the next day")
	}
}

func TestQueueSizeAndExpiry(t *testing.T) {
	r, clk := newReporter(t)
	for i := range 30 {
		r.Queue(true, failureOf(fmt.Sprintf("F%d", i)))
		clk.t = clk.t.Add(2 * time.Hour)
	}
	if got := len(queued(t, r)); got != maxQueued {
		t.Errorf("%d queued, want %d", got, maxQueued)
	}
	clk.t = clk.t.Add(8 * 24 * time.Hour)
	c := newCollector(t)
	if r.Flush(context.Background(), allow, c.dsn()) != 0 || len(queued(t, r)) != 0 {
		t.Errorf("expired reports: %d requests, %d queued", c.count(), len(queued(t, r)))
	}
}

func TestClockGoesBackwards(t *testing.T) {
	r, clk := newReporter(t)
	c := newCollector(t)
	c.status, c.header = 429, map[string]string{"Retry-After": "600"}
	r.Queue(true, failureOf("F"))
	r.Flush(context.Background(), allow, c.dsn())
	clk.t = clk.t.Add(-time.Hour)
	c.status = 200
	if r.Queue(true, failureOf("F")) {
		t.Error("an hour back: the same error was queued again")
	}
	clk.t = clk.t.Add(-365 * 24 * time.Hour)
	if !r.Queue(true, failureOf("F")) {
		t.Error("a year back: blocked")
	}
	if r.Flush(context.Background(), allow, c.dsn()) != 1 {
		t.Error("a year back: held off, or the report from the future was sent")
	}
}

func TestCorruptFiles(t *testing.T) {
	r, _ := newReporter(t)
	c := newCollector(t)
	r.Queue(true, failureOf("F"))
	q := filepath.Join(r.Dir, "telemetry", "queue")
	real, err := os.ReadFile(queued(t, r)[0])
	if err != nil {
		t.Fatal(err)
	}
	// Copies of a good report, each under its own id so that only the change is
	// wrong with it.
	id := strings.TrimSuffix(filepath.Base(queued(t, r)[0]), ".json")
	files := map[string]string{"0.json": "{", "x.tmp": "hunter2", "notes.txt": "hunter2"}
	for i, change := range [][2]string{
		{`"release":"v1.2.3"`, `"release":"hunter2"`},
		{`"release"`, `"message":"hunter2","release"`},
		{"internal/x.F", "internal/x.F hunter2"},
		{`"filename":"internal/x/x.go"`, `"filename":"/home/jdoe/x.go"`},
		{`"component":"cli"`, `"component":"hunter2"`},
		{`{"queued"`, `null {"queued"`},
		{`"attempts":0`, `"attempts":5`},
		{`"environment"`, strings.Repeat(" ", 1<<17) + `"environment"`},
	} {
		other := fmt.Sprintf("%032d", i)
		if !strings.Contains(string(real), change[0]) {
			t.Fatalf("%q is not in %s", change[0], real)
		}
		files[other+".json"] = strings.Replace(strings.ReplaceAll(string(real), id, other), change[0], change[1], 1)
	}
	for name, body := range files {
		if err := os.WriteFile(filepath.Join(q, name), []byte(body), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	if err := os.WriteFile(filepath.Join(r.Dir, "telemetry", "state.json"), []byte("{{"), 0o600); err != nil {
		t.Fatal(err)
	}
	if n := r.Flush(context.Background(), allow, c.dsn()); n != 1 || c.count() != 1 {
		t.Errorf("sent %d, %d requests", n, c.count())
	}
	for _, b := range c.bodies {
		clean(t, b)
	}
	if got := queued(t, r); len(got) != 0 {
		t.Errorf("left: %q", got)
	}
}

func TestReadOnlyOrUnwritable(t *testing.T) {
	r, _ := newReporter(t)
	c := newCollector(t)
	r.Queue(true, failureOf("E"))
	r.Flush(context.Background(), allow, c.dsn()) // leaves the lock files
	if !r.Queue(true, failureOf("F")) || c.count() != 1 {
		t.Fatal("not set up")
	}
	for _, d := range []string{"telemetry/queue", "telemetry"} {
		p := filepath.Join(r.Dir, d)
		if err := os.Chmod(p, 0o500); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(p, 0o700) })
	}
	if os.Getuid() == 0 {
		t.Skip("root writes anyway")
	}
	r.Queue(true, failureOf("G"))
	r.Flush(context.Background(), allow, c.dsn())
	r.Flush(context.Background(), allow, c.dsn())
	if c.count() != 1 {
		t.Errorf("%d requests: a report that cannot be marked would be sent again and again", c.count())
	}
	file := filepath.Join(t.TempDir(), "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	r.Dir = file
	if r.Queue(true, failureOf("H")) || r.Flush(context.Background(), allow, c.dsn()) != 0 {
		t.Error("wrote under a file")
	}
}

func TestTwoProcesses(t *testing.T) {
	r, _ := newReporter(t)
	var cmds []*exec.Cmd
	for _, name := range []string{"a", "b"} {
		cmd := exec.Command(os.Args[0])
		cmd.Env = append(os.Environ(), "REPORT_TEST_CHILD=queue", "REPORT_TEST_DIR="+r.Dir, "REPORT_TEST_NAME="+name)
		if err := cmd.Start(); err != nil {
			t.Fatal(err)
		}
		cmds = append(cmds, cmd)
	}
	for _, cmd := range cmds {
		if err := cmd.Wait(); err != nil {
			t.Fatal(err)
		}
	}
	if got := len(queued(t, r)); got != maxQueued {
		t.Fatalf("%d queued, want %d", got, maxQueued)
	}
	// And two senders in one process send each report once.
	r.Now = nil
	c := newCollector(t)
	done := make(chan int)
	for range 2 {
		go func() { done <- r.Flush(context.Background(), allow, c.dsn()) }()
	}
	if n := <-done + <-done; n != maxQueued || c.count() != maxQueued {
		t.Errorf("sent %d, %d requests, want %d", n, c.count(), maxQueued)
	}
}

func TestDelete(t *testing.T) {
	r, _ := newReporter(t)
	c := newCollector(t)
	keep := filepath.Join(r.Dir, "install_id")
	if err := os.WriteFile(keep, []byte(installID), 0o600); err != nil {
		t.Fatal(err)
	}
	r.Queue(true, failureOf("F"))
	r.Flush(context.Background(), allow, c.dsn())
	r.Queue(true, failureOf("G"))
	if err := Delete(r.Dir); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(r.Dir, "telemetry")); !os.IsNotExist(err) {
		t.Error("telemetry/ is still there")
	}
	if _, err := os.Stat(keep); err != nil {
		t.Error("install_id was removed")
	}
	if err := Delete(r.Dir); err != nil {
		t.Error(err)
	}
}

// Turning reports off while one is on the wire leaves nothing behind.
func TestDeleteDuringSend(t *testing.T) {
	r, _ := newReporter(t)
	s := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		if err := Delete(r.Dir); err != nil {
			t.Error(err)
		}
	}))
	defer s.Close()
	r.Queue(true, failureOf("F"))
	if r.Flush(context.Background(), allow, strings.Replace(s.URL, "://", "://k@", 1)+"/1") != 1 {
		t.Error("not sent")
	}
	if _, err := os.Stat(filepath.Join(r.Dir, "telemetry")); !os.IsNotExist(err) {
		t.Error("telemetry/ came back")
	}
}

// Off and on again while one is on the wire: the old report is not written back.
func TestOffAndOnDuringSend(t *testing.T) {
	r, _ := newReporter(t)
	s := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {
		if err := Delete(r.Dir); err != nil {
			t.Error(err)
		}
		r.Queue(true, failureOf("G"))
	}))
	defer s.Close()
	r.Queue(true, failureOf("F"))
	r.Flush(context.Background(), allow, strings.Replace(s.URL, "://", "://k@", 1)+"/1")
	if _, err := LastSent(r.Dir); !os.IsNotExist(err) {
		t.Errorf("the report from before is kept: %v", err)
	}
}

func allow([]string) Permission { return true }
func deny([]string) Permission  { return false }

// Each report is asked about with the projects it happened in, which stay on
// this computer.
func TestPermissionPerProject(t *testing.T) {
	r, _ := newReporter(t)
	c := newCollector(t)
	r.Projects = []string{"/work/acme-secret-project"}
	r.Queue(true, failureOf("F"))
	r.Projects = []string{"/work/other"}
	r.Queue(true, failureOf("G"))
	var asked []string
	n := r.Flush(context.Background(), func(projects []string) Permission {
		asked = append(asked, projects...)
		return Permission(!slices.Contains(projects, "/work/acme-secret-project"))
	}, c.dsn())
	if n != 1 || len(queued(t, r)) != 1 || !slices.Contains(asked, "/work/acme-secret-project") {
		t.Errorf("sent %d, %d queued, asked %q", n, len(queued(t, r)), asked)
	}
	for _, b := range c.bodies {
		clean(t, b)
		if strings.Contains(string(b), "/work") {
			t.Errorf("a project's folder left: %s", b)
		}
	}
}

func TestEvery(t *testing.T) {
	r, clk := newReporter(t)
	r.Every = time.Hour
	c := newCollector(t)
	flush := func() int { return r.Flush(context.Background(), allow, c.dsn()) }
	if flush() != 0 {
		t.Fatal("sent nothing queued")
	}
	r.Queue(true, failureOf("F"))
	r.Queue(true, failureOf("G"))
	if n := flush(); n != 2 {
		t.Fatalf("sent %d", n)
	}
	clk.t = clk.t.Add(2 * time.Hour)
	if flush() != 0 {
		t.Fatal("sent nothing queued")
	}
	r.Queue(true, failureOf("H"))
	if flush() != 1 {
		t.Fatal("a Flush with nothing to send used up the hour")
	}
	r.Queue(true, failureOf("I"))
	clk.t = clk.t.Add(59 * time.Minute)
	if flush() != 0 {
		t.Error("twice within the hour")
	}
	clk.t = clk.t.Add(2 * time.Minute)
	if flush() != 1 {
		t.Error("not after the hour")
	}
}
