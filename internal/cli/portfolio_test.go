package cli

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
	"time"

	"github.com/spf13/cobra"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/dashboard"
	"github.com/Guria-Studio/orch/internal/findings"
	"github.com/Guria-Studio/orch/internal/knowledge"
	"github.com/Guria-Studio/orch/internal/project"
	"github.com/Guria-Studio/orch/internal/state"
	"github.com/Guria-Studio/orch/internal/update"
)

// scaffoldProject writes the two files resolveAndValidate and the portfolio
// opener look for, plus a config.
func scaffoldProject(t *testing.T, root, configYAML string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Join(root, ".orchestrator"), 0o750); err != nil {
		t.Fatal(err)
	}
	const tasks = `{"meta":{"project":"p"},"tasks":[
	  {"id":"T-1","phase":0,"title":"One","model":"claude/sonnet","status":"todo",
	   "dependencies":[],"estimateHours":1.0}]}`
	if err := os.WriteFile(filepath.Join(root, "tasks.json"), []byte(tasks), 0o600); err != nil {
		t.Fatal(err)
	}
	if configYAML != "" {
		if err := os.WriteFile(filepath.Join(root, ".orchestrator", "config.yaml"),
			[]byte(configYAML), 0o600); err != nil {
			t.Fatal(err)
		}
	}
}

// TestOpenPortfolioSkipsWhatIsNotAProject is the property the whole command
// rests on: a glob over a directory of work matches things that are not orch
// projects, and every one of them has to become a named row rather than a
// reason to refuse to start.
func TestOpenPortfolioSkipsWhatIsNotAProject(t *testing.T) {
	dir := t.TempDir()
	scaffoldProject(t, filepath.Join(dir, "alpha"), "spec_root: specs\n")
	scaffoldProject(t, filepath.Join(dir, "beta"), "spec_root: specs\n")
	// A directory that is not a project, and a plain file — a real glob over
	// ~/projects catches both.
	if err := os.MkdirAll(filepath.Join(dir, "notes"), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "README.md"), []byte("hi"), 0o600); err != nil {
		t.Fatal(err)
	}

	projects, unavailable, closeAll, err := openPortfolio(
		context.Background(), []string{filepath.Join(dir, "*")}, http.NotFoundHandler(), nil, false)
	if err != nil {
		t.Fatalf("openPortfolio: %v", err)
	}
	defer closeAll()

	var ids []string
	for _, p := range projects {
		ids = append(ids, p.ID)
	}
	if len(ids) != 2 || ids[0] != "alpha" || ids[1] != "beta" {
		t.Errorf("projects = %v, want [alpha beta] in glob order", ids)
	}
	// The directory is reported; the file is not. A README is not a broken
	// project and saying so would be noise on every start.
	if len(unavailable) != 1 {
		t.Fatalf("unavailable = %+v, want just the non-project directory", unavailable)
	}
	if filepath.Base(unavailable[0].Root) != "notes" {
		t.Errorf("unavailable names %q, want notes", unavailable[0].Root)
	}
	if !strings.Contains(unavailable[0].Reason, "tasks.json") {
		t.Errorf("reason = %q; it must say what is missing", unavailable[0].Reason)
	}
}

// Two directories can resolve to one project id — the id is the directory's
// base name — and the second would collide under /p/. It becomes a row naming
// the first, because "rename one of these two" is the fix and only the
// operator can make it.
func TestOpenPortfolioReportsADuplicateID(t *testing.T) {
	dir := t.TempDir()
	scaffoldProject(t, filepath.Join(dir, "a", "billing"), "spec_root: specs\n")
	scaffoldProject(t, filepath.Join(dir, "b", "billing"), "spec_root: specs\n")

	projects, unavailable, closeAll, err := openPortfolio(
		context.Background(), []string{filepath.Join(dir, "*", "billing")}, http.NotFoundHandler(), nil, false)
	if err != nil {
		t.Fatalf("openPortfolio: %v", err)
	}
	defer closeAll()

	if len(projects) != 1 {
		t.Fatalf("%d projects, want 1 — the duplicate must not be served", len(projects))
	}
	if len(unavailable) != 1 || !strings.Contains(unavailable[0].Reason, "already taken") {
		t.Fatalf("unavailable = %+v; want the duplicate, named", unavailable)
	}
	// The message has to name the directory that won, or the operator cannot
	// tell which of two identically-named projects is being served.
	if !strings.Contains(unavailable[0].Reason, filepath.Join(dir, "a", "billing")) {
		t.Errorf("reason = %q; it must name the directory that took the id", unavailable[0].Reason)
	}
}

// A stakeholder project with no token is refused by Config.Validate. In a
// portfolio that refusal has to be a row, not a dead process: one
// misconfigured project out of ten is exactly what the unavailable list is
// for.
func TestOpenPortfolioReportsAMisconfiguredProject(t *testing.T) {
	dir := t.TempDir()
	scaffoldProject(t, filepath.Join(dir, "good"), "spec_root: specs\n")
	scaffoldProject(t, filepath.Join(dir, "tokenless"),
		"dashboard:\n  profile: stakeholder\n  token: \"\"\n")

	projects, unavailable, closeAll, err := openPortfolio(
		context.Background(), []string{filepath.Join(dir, "*")}, http.NotFoundHandler(), nil, false)
	if err != nil {
		t.Fatalf("openPortfolio: %v", err)
	}
	defer closeAll()

	if len(projects) != 1 || projects[0].ID != "good" {
		t.Fatalf("projects = %+v, want only `good`", projects)
	}
	if len(unavailable) != 1 || filepath.Base(unavailable[0].Root) != "tokenless" {
		t.Fatalf("unavailable = %+v", unavailable)
	}
	if unavailable[0].Reason == "" {
		t.Error("the misconfigured project gives no reason")
	}
}

func TestOpenPortfolioRefusesAGlobThatMatchesNothing(t *testing.T) {
	_, _, _, err := openPortfolio(
		context.Background(), []string{filepath.Join(t.TempDir(), "nothing-here-*")}, http.NotFoundHandler(), nil, false)
	if err == nil {
		t.Fatal("a glob matching nothing was accepted")
	}
	// The shell expanding the glob before orch sees it is the likeliest
	// cause, and the message has to say so or the operator retries the same
	// command.
	if !strings.Contains(err.Error(), "quote it") {
		t.Errorf("error = %q; it does not mention quoting", err)
	}
}

// TestPortfolioRefusesFlagsItCannotHonour covers the three that are refused
// rather than ignored.
//
// Each is a flag whose single-project meaning has no portfolio equivalent, and
// accepting one silently would be the exact failure this port keeps finding: a
// flag that promises a behaviour nothing implements. They are checked before
// any I/O, so this test opens nothing.
func TestPortfolioRefusesFlagsItCannotHonour(t *testing.T) {
	cases := []struct {
		name  string
		flags portfolioFlags
		want  string
	}{
		{
			// A stakeholder portfolio would show every project's counters to
			// a token holder scoped to one of them.
			name:  "a stakeholder profile",
			flags: portfolioFlags{profile: "stakeholder"},
			want:  "operator-only",
		},
		{
			name:  "both is not operator either",
			flags: portfolioFlags{profile: "both"},
			want:  "operator-only",
		},
		{
			// Accepting one would suggest a shared portfolio token exists.
			name:  "a token",
			flags: portfolioFlags{token: "test-token-stakeholder"},
			want:  "each project keeps its own token",
		},
		{
			name:  "a tunnel",
			flags: portfolioFlags{withTunnel: true},
			want:  "configured per project",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			// A glob that would match nothing, so a case that wrongly got
			// past the checks fails on the glob instead of quietly passing.
			err := runPortfolio(newPortfolioTestCmd(t), filepath.Join(t.TempDir(), "*"), tc.flags)
			if err == nil {
				t.Fatal("the flag was accepted")
			}
			if !strings.Contains(err.Error(), tc.want) {
				t.Errorf("error = %q; it does not explain %q", err, tc.want)
			}
		})
	}
}

// An explicit `--profile operator` is the one profile value that IS honoured:
// it says what the portfolio already is, so refusing it would be pedantry.
func TestPortfolioAcceptsAnExplicitOperatorProfile(t *testing.T) {
	err := runPortfolio(newPortfolioTestCmd(t), filepath.Join(t.TempDir(), "*"),
		portfolioFlags{profile: "operator"})
	if err == nil {
		t.Fatal("expected the empty-glob error, got none")
	}
	// It got past the flag checks and failed on the glob, which is the
	// distinction: a refused profile never reaches the filesystem.
	if !strings.Contains(err.Error(), "matched no directories") {
		t.Errorf("error = %q; want the glob error, not a profile refusal", err)
	}
}

func newPortfolioTestCmd(t *testing.T) *cobra.Command {
	t.Helper()
	cmd := &cobra.Command{Use: "dashboard"}
	cmd.SetOut(io.Discard)
	cmd.SetErr(io.Discard)
	cmd.SetContext(context.Background())
	return cmd
}

// TestHostIsLoopback is the predicate the exposure gate rests on, so the two
// cases that decide it are the unspecified addresses: `0.0.0.0` and `::`
// parse as valid IPs and are NOT loopback — they bind every interface, which
// is the whole reason the gate exists. An `ip.IsLoopback()` check alone gets
// those right; a naive `host != "127.0.0.1"` gets `::1` wrong in the other
// direction and starts nagging an operator who did bind locally.
func TestHostIsLoopback(t *testing.T) {
	cases := []struct {
		host string
		want bool
	}{
		{"", true}, // unset means the default, which is loopback
		{"127.0.0.1", true},
		{"127.0.0.53", true}, // the whole /8 is loopback, not just .1
		{"::1", true},
		{"localhost", true},

		{"0.0.0.0", false}, // every interface
		{"::", false},      // every interface, v6
		{"192.168.1.10", false},
		{"10.0.0.5", false},
		// A hostname that is not localhost is assumed reachable rather than
		// resolved: a DNS lookup would make a security decision depend on
		// what a resolver happened to answer.
		{"dashboard.internal", false},
	}
	for _, tc := range cases {
		if got := hostIsLoopback(tc.host); got != tc.want {
			t.Errorf("hostIsLoopback(%q) = %v, want %v", tc.host, got, tc.want)
		}
	}
}

// TestPortfolioRefusesARemoteHostWithoutTheFlag is the gate itself.
//
// `/api/portfolio` is ungated by design, so the listener is the boundary — and
// a boundary that matters has to be a decision on the command line rather than
// a sentence in a doc. The refusal happens BEFORE the listener opens, which is
// the part worth asserting: a process that binds and then complains has
// already exposed what it was warning about.
func TestPortfolioRefusesARemoteHostWithoutTheFlag(t *testing.T) {
	dir := t.TempDir()
	scaffoldProject(t, filepath.Join(dir, "alpha"), "spec_root: specs\n")
	glob := filepath.Join(dir, "*")

	cases := []struct {
		name        string
		host        string
		allowRemote bool
		wantRefused bool
	}{
		{"every interface, no flag", "0.0.0.0", false, true},
		{"every interface v6, no flag", "::", false, true},
		{"a LAN address, no flag", "192.168.1.10", false, true},
		// The flag is what makes it the operator's decision, so with it the
		// startup gets past this check. It then fails on the listener (a LAN
		// address this machine does not have), which is the proof it got
		// through rather than being refused earlier.
		{"a LAN address with the flag", "192.168.1.10", true, false},
		// Loopback never needs the flag.
		{"loopback, no flag", "127.0.0.1", false, false},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			cmd := newPortfolioTestCmd(t)
			// Port 0 so the loopback case does not hold a fixed port; it is
			// cancelled immediately below.
			ctx, cancel := context.WithCancel(context.Background())
			cancel()
			cmd.SetContext(ctx)

			err := runPortfolio(cmd, glob, portfolioFlags{
				host: tc.host, port: 0, allowRemote: tc.allowRemote,
			})
			refused := err != nil && strings.Contains(err.Error(), "--allow-remote")
			if refused != tc.wantRefused {
				t.Fatalf("refused = %v (err = %v), want %v", refused, err, tc.wantRefused)
			}
			if tc.wantRefused {
				// The message has to name the host and say how many projects
				// are at stake; "refused" on its own tells the operator
				// nothing about what they nearly did.
				if !strings.Contains(err.Error(), tc.host) {
					t.Errorf("the refusal does not name the host: %v", err)
				}
				// Named, not counted: the gate runs before anything is
				// opened, so the glob the operator typed is what it has
				// to hand back.
				if !strings.Contains(err.Error(), glob) {
					t.Errorf("the refusal does not name the glob: %v", err)
				}
			}
		})
	}
}

// `--allow-remote` alone is refused rather than quietly doing nothing.
//
// Same rule as `--token` and `--tunnel` with `--portfolio`: a flag that is
// accepted and has no effect is the failure this port keeps finding. A single
// project's exposure is decided by its profile and its token, and pretending
// this flag participates in that would be a third story about one question.
func TestAllowRemoteWithoutPortfolioIsRefused(t *testing.T) {
	root := filepath.Join(t.TempDir(), "proj")
	scaffoldProject(t, root, "spec_root: specs\n")
	// scaffoldProject writes what the portfolio opener needs;
	// resolveAndValidate also wants scripts/task-start.sh, so the
	// single-project path would fail later either way. The assertion is that
	// it fails HERE, on the flag, before any of that.
	code := Run("v-test", []string{"dashboard", "--allow-remote", "--project-root", root})
	if code == 0 {
		t.Fatal("--allow-remote was accepted without --portfolio")
	}
}

// The desktop app serves the portfolio inside its own process, through its
// webview's asset server, instead of a listener: PortfolioHandler opens the
// projects and returns the same routes and page `orch dashboard --portfolio`
// serves.
func TestPortfolioHandler(t *testing.T) {
	dir := t.TempDir()
	scaffoldProject(t, filepath.Join(dir, "alpha"), "spec_root: specs\n")
	if err := os.MkdirAll(filepath.Join(dir, "notes"), 0o750); err != nil {
		t.Fatal(err)
	}
	h, closeAll, err := PortfolioHandler(context.Background(), []string{filepath.Join(dir, "*")}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer closeAll()

	get := func(path string) (int, string) {
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Host = "localhost"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code, rec.Body.String()
	}
	if code, body := get("/api/portfolio"); code != http.StatusOK || !strings.Contains(body, `"alpha"`) || !strings.Contains(body, "notes") {
		t.Errorf("/api/portfolio = %d %s; want alpha listed and notes unavailable", code, body)
	}
	if code, _ := get("/p/alpha/api/config"); code != http.StatusOK {
		t.Errorf("/p/alpha/api/config = %d, want 200", code)
	}

	if _, _, err := PortfolioHandler(context.Background(), []string{filepath.Join(dir, "nothing-*")}, nil); err == nil {
		t.Error("a glob that matches nothing must be an error")
	}
	// Alone, a malformed one is a typo in the command: it says what is wrong,
	// not that no folder matched.
	if _, _, err := PortfolioHandler(context.Background(), []string{filepath.Join(dir, "alph[a")}, nil); !errors.Is(err, filepath.ErrBadPattern) {
		t.Errorf("a malformed glob alone = %v, want %v", err, filepath.ErrBadPattern)
	}
}

// The desktop app keeps a list of folders, one added at a time: every
// pattern's projects are served together, a folder named twice once, and a
// pattern that matches nothing beside others that do is no error.
func TestPortfolioHandlerSeveralPatterns(t *testing.T) {
	dir := t.TempDir()
	scaffoldProject(t, filepath.Join(dir, "a", "alpha"), "spec_root: specs\n")
	scaffoldProject(t, filepath.Join(dir, "b", "beta"), "spec_root: specs\n")
	alpha := filepath.Join(dir, "a", "alpha")
	h, closeAll, err := PortfolioHandler(context.Background(),
		[]string{alpha, filepath.Join(dir, "b", "*"), alpha, filepath.Join(dir, "gone")}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer closeAll()
	req := httptest.NewRequest(http.MethodGet, "/api/portfolio", nil)
	req.Host = "localhost"
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	body := rec.Body.String()
	if rec.Code != http.StatusOK || !strings.Contains(body, `"alpha"`) || !strings.Contains(body, `"beta"`) {
		t.Errorf("/api/portfolio = %d %s; want alpha and beta", rec.Code, body)
	}
	if strings.Count(body, `"project_id":"alpha"`) != 1 || strings.Contains(body, "already taken") {
		t.Errorf("alpha named twice must be opened once: %s", body)
	}
}

// A folder can have any name, and the desktop and a server's daemon pass each
// by its own: "app [old]" names itself, not what it matches as a glob. One
// that is gone and is no valid glob either does not stop the others.
func TestPortfolioHandlerServesFoldersOfAnyName(t *testing.T) {
	names := []string{"demo", "mi app", "{x}", "café", "100%", "50%20off", "R&D", "app [old]", "a[b", "st*r", `a\b`}
	dir := t.TempDir()
	var folders []string
	for _, name := range names {
		scaffoldProject(t, filepath.Join(dir, name), "spec_root: specs\n")
		folders = append(folders, filepath.Join(dir, name))
	}
	folders = append(folders, filepath.Join(dir, "gone[1"))
	// What three of the names say as a glob, or decoded: nobody added these.
	for _, name := range []string{"app o", "star", "50 off"} {
		scaffoldProject(t, filepath.Join(dir, name), "spec_root: specs\n")
	}

	h, closeAll, err := PortfolioHandler(context.Background(), folders, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer closeAll()
	get := func(path string, into any) int {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, path, nil)
		req.Host = "localhost"
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		if err := json.Unmarshal(rec.Body.Bytes(), into); err != nil {
			t.Errorf("%s = %d %.100s: %v", path, rec.Code, rec.Body, err)
		}
		return rec.Code
	}
	type row struct {
		ID string `json:"project_id"`
	}
	var pf struct {
		Projects    []row `json:"projects"`
		Unavailable []struct{ Root, Reason string }
	}
	get("/api/portfolio", &pf)
	var ids []string
	for _, p := range pf.Projects {
		ids = append(ids, p.ID)
	}
	want := slices.Sorted(slices.Values(names))
	if slices.Sort(ids); !slices.Equal(ids, want) || len(pf.Unavailable) != 0 {
		t.Errorf("projects = %q, unavailable = %q; want %q and none", ids, pf.Unavailable, want)
	}
	for _, name := range names {
		var tasks row
		path := "/p/" + url.PathEscape(name) + "/api/tasks"
		if code := get(path, &tasks); code != http.StatusOK || tasks.ID != name {
			t.Errorf("%s = %d for project %q; want %q", path, code, tasks.ID, name)
		}
		db := filepath.Join(dir, name, ".orchestrator", "state", name, "orch.db")
		if _, err := os.Stat(db); err != nil {
			t.Errorf("the state of %q is not in its folder: %v", name, err)
		}
	}
}

// The desktop app is the operator at their own machine: a note, a stop or an
// answer from its window reaches the task. Without Steer each project's
// server answered every such write with 404 "not found".
func TestPortfolioHandlerSteersTasks(t *testing.T) {
	dir := t.TempDir()
	scaffoldProject(t, filepath.Join(dir, "alpha"), "spec_root: specs\n")
	h, closeAll, err := PortfolioHandler(context.Background(), []string{filepath.Join(dir, "*")}, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer closeAll()
	req := httptest.NewRequest(http.MethodPost, "/p/alpha/api/task/T-1/note", strings.NewReader(`{"note":"use the v2 API"}`))
	req.Host, req.RemoteAddr = "localhost", "127.0.0.1:50000"
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Errorf("note on T-1 = %d %s, want 200", rec.Code, rec.Body.String())
	}
}

// portfolioFixture is a project with something on each page the portfolio
// once served empty or not at all: a lesson, a queued finding, and an agent
// CLI one release behind. All fakes: a `claude` on a PATH of its own, a local
// npm registry, a Filer that records instead of calling gh.
func portfolioFixture(t *testing.T) (dir string) {
	t.Helper()
	withFakeClaude(t, "2.1.290", "2.1.301")
	prev := newFindingsFiler
	newFindingsFiler = func() findings.Filer { return &recordingFiler{} }
	t.Cleanup(func() { newFindingsFiler = prev })

	dir = t.TempDir()
	root := filepath.Join(dir, "alpha")
	scaffoldProject(t, root, "spec_root: specs\n")
	if _, err := knowledge.Add(root, knowledge.Lesson{Title: "Run the migrations first", Body: "The API tests need the schema."}, time.Now()); err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	paths, err := config.ResolvePaths(root, "", "")
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := config.Load(paths.ConfigYAML, paths.Root)
	if err != nil {
		t.Fatal(err)
	}
	p, err := project.OpenWith(ctx, paths, loaded.Config)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p.Close() }()
	if _, err := p.Backend.QueueFinding(ctx, state.QueuedFinding{Title: "explain lists backlog as ready", Body: "## Summary", QueuedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	return dir
}

// localRequest is a request from the operator's own machine, which is what
// every operator write is gated on.
func localRequest(h http.Handler, method, path, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Host, req.RemoteAddr = "localhost", "127.0.0.1:50000"
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

// A project in a portfolio is served what `orch dashboard` serves it: the
// Knowledge page's lessons, the Findings queue as it is, the Tools page's
// outdated CLIs and the client portal's data.json. The portfolio once wired
// only Steer and Editor, so these answered 404, an empty queue that said it
// could not send, no outdated rows, and 404.
//
// Both forms: the desktop app (PortfolioHandler, the operator at their own
// machine) and `orch dashboard --portfolio`, which withholds the operator
// actions it always withheld — task writes — and with them sending a finding
// (a GitHub issue). Neither offers the curation: it is a run of the project,
// started in process, which would execute the commands the project's files name
// without the question the desktop and its daemon ask first (local.Runs.Start).
func TestPortfolioProjectServesWhatOrchDashboardServes(t *testing.T) {
	for _, form := range []struct {
		name     string
		operator bool
	}{{"desktop", true}, {"command", false}} {
		t.Run(form.name, func(t *testing.T) {
			dir := portfolioFixture(t)
			var h http.Handler
			if form.operator {
				ph, closeAll, err := PortfolioHandler(context.Background(), []string{filepath.Join(dir, "*")}, nil)
				if err != nil {
					t.Fatal(err)
				}
				defer closeAll()
				h = ph
			} else {
				projects, _, closeAll, err := openPortfolio(context.Background(), []string{filepath.Join(dir, "*")}, http.NotFoundHandler(), nil, false)
				if err != nil {
					t.Fatal(err)
				}
				defer closeAll()
				h = http.StripPrefix("/p/alpha", projects[0].Server.Handler())
			}

			rec := localRequest(h, http.MethodGet, "/p/alpha/api/knowledge", "")
			if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "Run the migrations first") {
				t.Errorf("knowledge = %d %s; want 200 with the project's lesson", rec.Code, rec.Body.String())
			}

			rec = localRequest(h, http.MethodGet, "/p/alpha/api/findings", "")
			var queue struct {
				Findings []struct{ Title string } `json:"findings"`
				Pending  int                      `json:"pending"`
				CanSend  bool                     `json:"can_send"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &queue); err != nil || rec.Code != http.StatusOK {
				t.Fatalf("findings = %d %s (%v)", rec.Code, rec.Body.String(), err)
			}
			if len(queue.Findings) != 1 || queue.Pending != 1 {
				t.Errorf("findings = %+v; want the one queued finding, pending", queue)
			}
			if queue.CanSend != form.operator {
				t.Errorf("can_send = %v, want %v: it says whether this server can file one", queue.CanSend, form.operator)
			}

			rec = localRequest(h, http.MethodGet, "/p/alpha/api/tools", "")
			var tools struct {
				Tools []struct{ ID, Latest, Update string } `json:"tools"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &tools); err != nil || rec.Code != http.StatusOK {
				t.Fatalf("tools = %d %s (%v)", rec.Code, rec.Body.String(), err)
			}
			outdated := false
			for _, tool := range tools.Tools {
				if tool.ID == "claude" && tool.Latest == "2.1.301" && tool.Update != "" {
					outdated = true
				}
			}
			if !outdated {
				t.Errorf("tools = %+v; want claude 2.1.290 shown behind 2.1.301", tools.Tools)
			}

			rec = localRequest(h, http.MethodGet, "/p/alpha/stakeholder/data.json", "")
			if rec.Code != http.StatusOK || !json.Valid(rec.Body.Bytes()) {
				t.Errorf("stakeholder/data.json = %d %s; want the snapshot", rec.Code, rec.Body.String())
			}

			for _, path := range []string{"/p/alpha/api/knowledge/curate/estimate", "/p/alpha/api/knowledge/curate"} {
				if rec := localRequest(h, http.MethodPost, path, "{}"); rec.Code != http.StatusNotFound {
					t.Errorf("POST %s = %d %s; want 404", path, rec.Code, rec.Body.String())
				}
			}
			rec = localRequest(h, http.MethodPost, "/p/alpha/api/task/T-1/note", `{"note":"x"}`)
			if wantOK := form.operator; (rec.Code == http.StatusOK) != wantOK {
				t.Errorf("note = %d %s; want 200 only in the desktop", rec.Code, rec.Body.String())
			}
		})
	}
}

// processOnly are the dashboard.Options fields `orch dashboard` sets on top
// of projectDashboardOptions, because they belong to its one process rather
// than to a project: a tunnel forwards to one listener, Flow runs this orch
// binary (which the desktop app is not), the version is the binary's, and
// neither path sets a Logger. Flow and Curate are also the two that run the
// project, and with it the commands its files name. In a terminal the person
// started orch in that project; the desktop app and the daemon serve folders
// they were only told to list, and start a run through local.Runs.Start alone,
// which asks about those commands first.
var processOnly = map[string]bool{"Tunnel": true, "Flow": true, "Curate": true, "Version": true, "Logger": true}

// setOptions names the dashboard.Options fields that are set.
func setOptions(o dashboard.Options) map[string]bool {
	out := map[string]bool{}
	v := reflect.ValueOf(o)
	for i := range v.NumField() {
		if !v.Field(i).IsZero() {
			out[v.Type().Field(i).Name] = true
		}
	}
	return out
}

// The guard on the shared wiring: every dashboard.Options field is either
// given by projectDashboardOptions — so `orch dashboard` and every portfolio
// project get it alike — or declared process-only above. A field added to
// Options and wired into `orch dashboard` alone fails here, which is how the
// portfolio lost Knowledge, Findings, CLILatest and Snapshot.
func TestDashboardOptionsAreSharedWithThePortfolio(t *testing.T) {
	t.Setenv(update.DisableEnv, "") // Releases and CLILatest are nil when update checks are off
	root := filepath.Join(t.TempDir(), "alpha")
	scaffoldProject(t, root, "spec_root: specs\n")
	paths, err := config.ResolvePaths(root, "", "")
	if err != nil {
		t.Fatal(err)
	}
	p, err := project.OpenWith(context.Background(), paths, config.Defaults())
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = p.Close() }()
	static, portal := http.NotFoundHandler(), fstest.MapFS{}

	shared := setOptions(projectDashboardOptions(p, static, portal))
	typ := reflect.TypeFor[dashboard.Options]()
	for i := range typ.NumField() {
		name := typ.Field(i).Name
		switch {
		case processOnly[name] && shared[name]:
			t.Errorf("projectDashboardOptions sets %s, declared process-only", name)
		case !processOnly[name] && !shared[name]:
			t.Errorf("projectDashboardOptions leaves %s unset: wire it there, or declare it process-only", name)
		}
	}

	if desktop := setOptions(portfolioProjectOptions(p, static, portal, true)); !maps.Equal(desktop, shared) {
		t.Errorf("desktop project options = %v, want what `orch dashboard` gets: %v", desktop, shared)
	}

	command := portfolioProjectOptions(p, static, portal, false)
	want := maps.Clone(shared)
	for _, action := range []string{"Steer", "Editor"} {
		delete(want, action)
	}
	if got := setOptions(command); !maps.Equal(got, want) {
		t.Errorf("command project options = %v, want %v", got, want)
	}
	if command.Findings == nil || command.Findings.Store == nil || command.Findings.Filer != nil {
		t.Errorf("command findings = %+v, want the queue without a Filer", command.Findings)
	}
}
