package dashboard

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/config"
	"github.com/Guria-Studio/orch/internal/model"
	"github.com/Guria-Studio/orch/internal/state"
)

// testToken is the token the gated project expects.
//
// The same spelling every other test in this package uses. Not a
// leetspeak-looking string: rule 5 makes anything that reads like a
// credential blocking even when it is invented, and a reviewer should not
// have to decide whether a fixture is real.
const testToken = "test-token-stakeholder"

// errBoom is the failure the fakes raise — the same shape readroutes_test
// uses, because "the database would not answer" is the only read failure
// these paths have to survive.
var errBoom = errors.New("database is locked")

// frozen is the clock the portfolio projects from, so an ETA is a value a
// test can write down.
var frozen = time.Date(2026, 9, 12, 12, 0, 0, 0, time.UTC)

// portfolioServer builds one project's Server over a fake backend.
func portfolioServer(t *testing.T, id string, profile Profile, token string, st StateReader) *Server {
	t.Helper()
	root := writeProject(t, "spec_root: specs\n", testTasksJSON)
	s, err := New(cfg(profile, token), Options{
		Static: spaHandler(t),
		State:  st,
		Paths:  config.Paths{Root: root, ID: id, ConfigYAML: filepath.Join(root, "config.yaml")},
	})
	if err != nil {
		t.Fatalf("New(%s): %v", id, err)
	}
	return s
}

func newPortfolio(t *testing.T, opts PortfolioOptions) *Portfolio {
	t.Helper()
	if opts.Config.Profile == "" {
		opts.Config = cfg(ProfileOperator, "")
	}
	if opts.Static == nil {
		opts.Static = spaHandler(t)
	}
	if opts.Now == nil {
		opts.Now = func() time.Time { return frozen }
	}
	p, err := NewPortfolio(opts)
	if err != nil {
		t.Fatalf("NewPortfolio: %v", err)
	}
	return p
}

func getPortfolio(t *testing.T, p *Portfolio) portfolioPayload {
	t.Helper()
	rec := httptest.NewRecorder()
	p.Handler().ServeHTTP(rec, localRequest("/api/portfolio"))
	if rec.Code != http.StatusOK {
		t.Fatalf("/api/portfolio = %d, want 200: %s", rec.Code, rec.Body.String())
	}
	var out portfolioPayload
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode /api/portfolio: %v\n%s", err, rec.Body.String())
	}
	return out
}

// ---- the payload -----------------------------------------------------------

// TestPortfolioRowUsesTheSameNumbersAsTheProject is the property the whole
// design rests on: a row is computed by the same `sprintHealth` and
// `graph.Summarize` the single-project routes call, so the headline and the
// panel behind it cannot disagree.
//
// Asserted by comparing the row against `/p/<id>/api/sprint`'s own body rather
// than against numbers typed here — a hand-written expectation would pass
// while both drifted together.
func TestPortfolioRowUsesTheSameNumbersAsTheProject(t *testing.T) {
	st := &fakeState{
		tasks: []state.TaskRuntime{
			{ID: "T-1", Status: "done"},
			{ID: "T-2", Status: "in-progress"},
			{ID: "T-3", Status: "blocked"},
		},
		done7d:     7,
		lastEvents: map[string]state.Event{"T-3": {EventType: "block", TS: "2026-09-11T09:00:00Z", Extra: map[string]any{"reason": "no API key"}}},
	}
	p := newPortfolio(t, PortfolioOptions{
		Projects: []PortfolioProject{{ID: "demo", Server: portfolioServer(t, "demo", ProfileOperator, "", st)}},
	})

	row := getPortfolio(t, p).Projects[0]

	rec := httptest.NewRecorder()
	p.Handler().ServeHTTP(rec, localRequest("/p/demo/api/sprint"))
	var sprint sprintPayload
	if err := json.Unmarshal(rec.Body.Bytes(), &sprint); err != nil {
		t.Fatalf("decode /p/demo/api/sprint: %v\n%s", err, rec.Body.String())
	}

	if row.VelocityPerDay != sprint.VelocityPerDay {
		t.Errorf("velocity: portfolio %v, project %v", row.VelocityPerDay, sprint.VelocityPerDay)
	}
	if row.Confidence != sprint.Confidence {
		t.Errorf("confidence: portfolio %q, project %q", row.Confidence, sprint.Confidence)
	}
	if row.Blocked != sprint.BlockedCount {
		t.Errorf("blocked: portfolio %d, project %d", row.Blocked, sprint.BlockedCount)
	}
	if len(row.Blockers) == 0 || row.Blockers[0].Reason != "no API key" {
		t.Errorf("blockers = %+v; want the project's own reason", row.Blockers)
	}
	if row.Done != 1 || row.InProgress != 1 || row.Total != 3 {
		t.Errorf("counters = %d done / %d in progress / %d total", row.Done, row.InProgress, row.Total)
	}
}

// A project whose state cannot be read is a greyed-out card, not a 500.
//
// Rule 25 in spirit: the assertion is that the OTHER project is still there
// and still right. "Returns 200" would not distinguish a portfolio that
// degraded from one that happened not to touch the broken project at all.
func TestOneBrokenProjectDoesNotBlankThePage(t *testing.T) {
	broken := &fakeState{tasksErr: errBoom}
	healthy := &fakeState{tasks: []state.TaskRuntime{{ID: "T-1", Status: "done"}}}

	p := newPortfolio(t, PortfolioOptions{
		Projects: []PortfolioProject{
			{ID: "broken", Server: portfolioServer(t, "broken", ProfileOperator, "", broken)},
			{ID: "healthy", Server: portfolioServer(t, "healthy", ProfileOperator, "", healthy)},
		},
	})

	got := getPortfolio(t, p)
	if len(got.Projects) != 2 {
		t.Fatalf("%d rows, want 2 — a broken project must still have a card", len(got.Projects))
	}
	if got.Projects[0].Available {
		t.Error("the broken project reports available")
	}
	if got.Projects[0].Reason == "" {
		t.Error("the broken project gives no reason")
	}
	if !got.Projects[1].Available || got.Projects[1].Done != 1 {
		t.Errorf("the healthy project is wrong: %+v", got.Projects[1])
	}
}

// The counters survive a failure in a LATER read. Losing the summary because
// the event log would not answer throws away the answer to keep the question
// tidy.
func TestPartialReadKeepsTheCounters(t *testing.T) {
	st := &fakeState{
		tasks:     []state.TaskRuntime{{ID: "T-1", Status: "done"}},
		done7dErr: errBoom,
		spendErr:  errBoom,
	}
	p := newPortfolio(t, PortfolioOptions{
		Projects: []PortfolioProject{{ID: "demo", Server: portfolioServer(t, "demo", ProfileOperator, "", st)}},
	})

	row := getPortfolio(t, p).Projects[0]
	if !row.Available {
		t.Fatal("a project whose counters read fine reports unavailable")
	}
	if row.Done != 1 || row.Total != 3 {
		t.Errorf("counters lost: %d/%d", row.Done, row.Total)
	}
	if row.Spend.Available {
		t.Error("spend reports available after a failed read")
	}
	if row.VelocityPerDay != 0 {
		t.Errorf("velocity = %v after a failed read, want 0", row.VelocityPerDay)
	}
}

func TestBlockersAreCappedAtThree(t *testing.T) {
	rows := []blockerRow{{TaskID: "a"}, {TaskID: "b"}, {TaskID: "c"}, {TaskID: "d"}}
	if got := capBlockers(rows); len(got) != portfolioBlockerLimit {
		t.Errorf("capBlockers kept %d, want %d", len(got), portfolioBlockerLimit)
	}
	// nil becomes an empty list, never null: the page ranges over it.
	if got := capBlockers(nil); got == nil || len(got) != 0 {
		t.Errorf("capBlockers(nil) = %#v, want an empty slice", got)
	}
}

func TestUnavailableProjectsAreListedNotDropped(t *testing.T) {
	p := newPortfolio(t, PortfolioOptions{
		Projects:    []PortfolioProject{{ID: "demo", Server: portfolioServer(t, "demo", ProfileOperator, "", &fakeState{})}},
		Unavailable: []UnavailableProject{{Root: "/tmp/junk", Reason: "no tasks.json"}},
	})
	got := getPortfolio(t, p)
	if len(got.Unavailable) != 1 || got.Unavailable[0].Root != "/tmp/junk" {
		t.Fatalf("unavailable = %+v", got.Unavailable)
	}
	if got.Unavailable[0].Reason != "no tasks.json" {
		t.Errorf("reason = %q", got.Unavailable[0].Reason)
	}
}

// ---- delegation ------------------------------------------------------------

// TestEachProjectKeepsItsOwnAccessModel is why the portfolio delegates to each
// project's Server instead of re-serving its routes: the gate that answers is
// that project's, with that project's token.
//
// The operator project answers without one and the stakeholder project does
// not, in the same process, through the same front door.
func TestEachProjectKeepsItsOwnAccessModel(t *testing.T) {
	p := newPortfolio(t, PortfolioOptions{
		Projects: []PortfolioProject{
			{ID: "open", Server: portfolioServer(t, "open", ProfileOperator, "", &fakeState{})},
			{ID: "gated", Server: portfolioServer(t, "gated", ProfileStakeholder, testToken, &fakeState{})},
		},
	})

	cases := []struct {
		name  string
		path  string
		token string
		want  int
	}{
		{"operator project, no token", "/p/open/api/whoami", "", http.StatusOK},
		{"stakeholder project, no token", "/p/gated/api/whoami", "", http.StatusUnauthorized},
		{"stakeholder project, wrong token", "/p/gated/api/whoami", "not-the-token", http.StatusUnauthorized},
		{"stakeholder project, right token", "/p/gated/api/whoami", testToken, http.StatusOK},
		// The token is valid and the route is still not on that project's
		// allow-list: 403, not 200. The portfolio must not widen it.
		{"stakeholder project, route not allowed", "/p/gated/api/metrics", testToken, http.StatusForbidden},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tc.path, nil)
			req.Host = "127.0.0.1:7420"
			if tc.token != "" {
				req.Header.Set("Authorization", "Bearer "+tc.token)
			}
			rec := httptest.NewRecorder()
			p.Handler().ServeHTTP(rec, req)
			if rec.Code != tc.want {
				t.Errorf("%s = %d, want %d (%s)", tc.path, rec.Code, tc.want, rec.Body.String())
			}
		})
	}
}

func TestUnknownProjectIs404NotTheSPA(t *testing.T) {
	p := newPortfolio(t, PortfolioOptions{
		Projects: []PortfolioProject{{ID: "demo", Server: portfolioServer(t, "demo", ProfileOperator, "", &fakeState{})}},
	})
	for path, name := range map[string]string{
		"/p/ghost/api/tasks":     "ghost",
		"/p/ghost":               "ghost",
		"/p/mi%20app/":           "mi app",
		"/p/mi%20app":            "mi app",
		"/p/%7Bproject_id%7D/":   "{project_id}",
		"/p/demo%2Fapi/tasks":    "demo/api", // one segment, not demo's /api
		"/p/%2E%2E/api/tasks":    "..",
		"/p/Demo/api/portfolio/": "Demo",
	} {
		rec := httptest.NewRecorder()
		p.Handler().ServeHTTP(rec, localRequest(path))
		if rec.Code != http.StatusNotFound {
			t.Errorf("unknown project %s = %d, want 404", path, rec.Code)
		}
		if body := rec.Body.String(); !strings.Contains(body, strconv.Quote(name)) {
			t.Errorf("%s: the 404 does not name the project: %q", path, body)
		}
	}
}

// /p/<id> without the trailing slash must reach the project, not the
// portfolio page — a redirect rather than a silent fall-through to "/".
func TestProjectRootRedirectsToItsSlash(t *testing.T) {
	p := newPortfolio(t, PortfolioOptions{
		Projects: []PortfolioProject{{ID: "demo", Server: portfolioServer(t, "demo", ProfileOperator, "", &fakeState{})}},
	})
	rec := httptest.NewRecorder()
	p.Handler().ServeHTTP(rec, localRequest("/p/demo"))
	if rec.Code != http.StatusMovedPermanently {
		t.Fatalf("/p/demo = %d, want 301", rec.Code)
	}
	if got := rec.Header().Get("Location"); got != "/p/demo/" {
		t.Errorf("Location = %q, want /p/demo/", got)
	}
}

// A link carries its token in the query: a redirect that drops it sends the
// reader to a login. And the portal's address without its slash is redirected
// here: the project's own mux did it with the prefix already off, to a
// /stakeholder/ of the root that does not exist.
func TestThePortfoliosRedirectsKeepThePrefixAndTheQuery(t *testing.T) {
	var projects []PortfolioProject
	for _, id := range []string{"demo", "R&D 100%"} {
		projects = append(projects, PortfolioProject{ID: id, Server: portfolioServer(t, id, ProfileOperator, "", &fakeState{})})
	}
	p := newPortfolio(t, PortfolioOptions{Projects: projects})
	for path, want := range map[string]string{
		"/p/demo?token=abc":                         "/p/demo/?token=abc",
		"/p/demo?token=a%2Fb%2Bc&x=//evil.example/": "/p/demo/?token=a%2Fb%2Bc&x=//evil.example/",
		"/p/R%26D%20100%25?token=abc":               "/p/R%26D%20100%25/?token=abc",
		"/p/demo/stakeholder":                       "/p/demo/stakeholder/",
		"/p/demo/stakeholder?token=abc":             "/p/demo/stakeholder/?token=abc",
		"/p/R&D%20100%25/stakeholder?token=abc":     "/p/R&D%20100%25/stakeholder/?token=abc",
	} {
		rec := httptest.NewRecorder()
		p.Handler().ServeHTTP(rec, localRequest(path))
		if got := rec.Header().Get("Location"); rec.Code != http.StatusMovedPermanently || got != want {
			t.Errorf("%s = %d to %q, want 301 to %q", path, rec.Code, got, want)
		}
	}

	rec := httptest.NewRecorder()
	p.Handler().ServeHTTP(rec, localRequest("/p/ghost/stakeholder"))
	if rec.Code != http.StatusNotFound || !strings.Contains(rec.Body.String(), `"ghost"`) {
		t.Errorf("/p/ghost/stakeholder = %d %q, want a 404 that names the project", rec.Code, rec.Body)
	}
}

// The page draws these two outside its layout, before it asks what server it
// is on: a form for a token the portfolio does not have, and "This dashboard
// already has a project". A project's own login is still the page.
func TestThePortfolioHasNoLoginAndNoWelcome(t *testing.T) {
	p := newPortfolio(t, PortfolioOptions{
		Projects: []PortfolioProject{{ID: "demo", Server: portfolioServer(t, "demo", ProfileOperator, "", &fakeState{})}},
	})
	for _, path := range []string{"/login", "/login?token=abc", "/welcome"} {
		rec := httptest.NewRecorder()
		p.Handler().ServeHTTP(rec, localRequest(path))
		// Not a 301: the browser would keep it for a dashboard of one project.
		if got := rec.Header().Get("Location"); rec.Code != http.StatusFound || got != "/" {
			t.Errorf("%s = %d to %q, want 302 to /", path, rec.Code, got)
		}
	}
	rec := httptest.NewRecorder()
	p.Handler().ServeHTTP(rec, localRequest("/p/demo/login"))
	if rec.Code != http.StatusOK {
		t.Errorf("/p/demo/login = %d, want the project's page", rec.Code)
	}
}

// folderNames are project ids as a folder's name makes them (config.
// DefaultProjectID): a pattern of http.ServeMux, or a path, gives a meaning of
// its own to something in each but the first.
var folderNames = []string{
	"demo", "mi app", "{x}", "a}b{", "{project_id}", "{rest...}", "{$}",
	"café", "100%", "50%20off", "%zz", "R&D", "a+b,c;d=e@f:g", "app (1)!", "it's",
	"what?", "c#", `a\b`, "a[b]", "GET x", "日本 語",
}

// pageEscape is encodeURIComponent, how both pages spell an id in a path
// (PortfolioPage.tsx, desktop's projectBase): unlike url.PathEscape it escapes
// $&+,/:;=?@ and leaves !'()* as they are.
func pageEscape(s string) string {
	return strings.NewReplacer("+", "%20", "%21", "!", "%27", "'", "%28", "(", "%29", ")", "%2A", "*").Replace(url.QueryEscape(s))
}

// A project's id is its folder's name, and a folder can have any. The id went
// raw into a ServeMux pattern: "mi app" panicked ("invalid method") and took
// every other project with it, and one with "&" or "'", or with an accent and
// an escaped "/" further on, was listed and answered 404.
func TestAFolderOfAnyNameIsAProjectOfThePortfolio(t *testing.T) {
	projects := make([]PortfolioProject, 0, len(folderNames))
	for _, id := range folderNames {
		projects = append(projects, PortfolioProject{ID: id, Server: portfolioServer(t, id, ProfileOperator, "", &fakeState{})})
	}
	p := newPortfolio(t, PortfolioOptions{Projects: projects})

	rows := getPortfolio(t, p).Projects
	if len(rows) != len(folderNames) {
		t.Fatalf("%d rows, want %d", len(rows), len(folderNames))
	}
	get := func(target string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		p.Handler().ServeHTTP(rec, localRequest(target))
		return rec
	}
	for i, id := range folderNames {
		t.Run(id, func(t *testing.T) {
			if rows[i].ProjectID != id || !rows[i].Available {
				t.Errorf("row = %q, available %v (%s); want %q available", rows[i].ProjectID, rows[i].Available, rows[i].Reason, id)
			}
			for _, seg := range []string{pageEscape(id), url.PathEscape(id)} {
				// Its own route, and it is this project that answers.
				rec := get("/p/" + seg + "/api/tasks")
				var tasks struct {
					ProjectID string `json:"project_id"`
				}
				if err := json.Unmarshal(rec.Body.Bytes(), &tasks); err != nil || rec.Code != http.StatusOK || tasks.ProjectID != id {
					t.Errorf("/p/%s/api/tasks = %d %.80s; want the tasks of %q", seg, rec.Code, rec.Body, id)
				}
				// Without the slash: a redirect to an address that is this project's.
				rec = get("/p/" + seg)
				loc := rec.Header().Get("Location")
				if rec.Code != http.StatusMovedPermanently || loc != "/p/"+seg+"/" {
					t.Errorf("/p/%s = %d to %q; want 301 to /p/%s/", seg, rec.Code, loc, seg)
				} else if rec = get(loc); rec.Code != http.StatusOK {
					t.Errorf("%s = %d, want the project's page", loc, rec.Code)
				}
			}
		})
	}
}

// The project's own handler sees the path as if it had no prefix: decoded, and
// escaped too when the escaping says something the decoded path does not (a "/"
// inside a segment). The id's own spelling says nothing about that.
func TestAProjectSeesItsPathWithoutThePrefix(t *testing.T) {
	var projects []PortfolioProject
	for _, id := range folderNames {
		s := portfolioServer(t, id, ProfileOperator, "", &fakeState{})
		s.mux = http.NewServeMux()
		s.mux.HandleFunc("GET /api/task/{id}/diff", func(w http.ResponseWriter, r *http.Request) {
			_, _ = fmt.Fprintf(w, "%s|%s|%s|%s|%s", r.PathValue("id"), r.PathValue("project_id"), r.URL.Path, r.URL.EscapedPath(), r.URL.RawQuery)
		})
		projects = append(projects, PortfolioProject{ID: id, Server: s})
	}
	p := newPortfolio(t, PortfolioOptions{Projects: projects})
	for _, id := range folderNames {
		for _, seg := range []string{pageEscape(id), url.PathEscape(id)} {
			rec := httptest.NewRecorder()
			p.Handler().ServeHTTP(rec, localRequest("/p/"+seg+"/api/task/F1%2FT%203/diff?since=3"))
			if got, want := rec.Body.String(), "F1/T 3||/api/task/F1/T 3/diff|/api/task/F1%2FT%203/diff|since=3"; got != want {
				t.Errorf("/p/%s/…: the project saw %q, want %q", seg, got, want)
			}
		}
	}
	// orch.http's caller may send the path unescaped (a desktop older than its
	// server did): a space or an accent still names the project.
	req := localRequest("/")
	req.URL.Path, req.URL.RawPath = "/p/mi app/api/task/T 1/diff", "/p/mi app/api/task/T 1/diff"
	rec := httptest.NewRecorder()
	p.Handler().ServeHTTP(rec, req)
	if got, want := rec.Body.String(), "T 1||/api/task/T 1/diff|/api/task/T%201/diff|"; got != want {
		t.Errorf("an unescaped path: the project saw %q, want %q", got, want)
	}
}

// The "p" of /p/ can come escaped too: ServeMux matches it all the same. What
// the project sees is what follows its own segment, and never another one's.
func TestAnEscapedPrefixIsStillThePrefix(t *testing.T) {
	s := portfolioServer(t, "demo", ProfileOperator, "", &fakeState{})
	s.mux = http.NewServeMux()
	s.mux.HandleFunc("/", func(w http.ResponseWriter, r *http.Request) {
		_, _ = fmt.Fprintf(w, "%s|%s", r.URL.Path, r.URL.EscapedPath())
	})
	p := newPortfolio(t, PortfolioOptions{Projects: []PortfolioProject{{ID: "demo", Server: s}}})
	for path, want := range map[string]string{
		"/%70/demo/a%2Fb":        "/a/b|/a%2Fb",
		"/p/%64emo/a%2Fb":        "/a/b|/a%2Fb",
		"/%70/demo/%2F%64emo":    "//demo|/%2F%64emo",
		"/%70/demo/":             "/|/",
		"/p/demo/%2F":            "//|/%2F",
		"/%70/%64emo/x/%2E%2E/y": "/x/../y|/x/%2E%2E/y",
	} {
		rec := httptest.NewRecorder()
		p.Handler().ServeHTTP(rec, localRequest(path))
		if got := rec.Body.String(); rec.Code != http.StatusOK || got != want {
			t.Errorf("%s = %d %q to %q; the project should see %q", path, rec.Code, got, rec.Header().Get("Location"), want)
		}
	}
	// Whatever is asked, nothing panics and no redirect leaves this server. A
	// CONNECT is the odd one: ServeMux does not clean its path.
	for _, first := range []string{"p", "%70", "%50", "P"} {
		for _, id := range []string{"demo", "%64emo", "ghost", "", ".", "%2F", "demo%2F"} {
			for _, rest := range []string{"", "/", "//", "/%2F", "/..", "/%2E%2E/", "/?a=/b", "?a=//b/", "/stakeholder"} {
				for _, method := range []string{http.MethodGet, http.MethodPost, http.MethodConnect} {
					req := localRequest("/")
					req.Method = method
					u, err := url.Parse("/" + first + "/" + id + rest)
					if err != nil {
						t.Fatal(err)
					}
					req.URL = u
					rec := httptest.NewRecorder()
					func() {
						defer func() {
							if e := recover(); e != nil {
								t.Errorf("%s %s panicked: %v", method, u, e)
							}
						}()
						p.Handler().ServeHTTP(rec, req)
					}()
					if loc, err := url.Parse(rec.Header().Get("Location")); err != nil || loc.Host != "" {
						t.Errorf("%s %s redirects to %q", method, u, rec.Header().Get("Location"))
					}
				}
			}
		}
	}
}

// The live events reach the browser through a listener, a flush at a time.
func TestTheEventStreamOfAProjectWhoseFolderHasASpace(t *testing.T) {
	st := &fakeState{}
	p := newPortfolio(t, PortfolioOptions{
		Projects: []PortfolioProject{{ID: "mi app", Server: portfolioServer(t, "mi app", ProfileOperator, "", st)}},
	})
	srv := httptest.NewServer(p.Handler())
	t.Cleanup(srv.Close)
	frames, closeStream := openStream(t, srv, "/p/mi%20app/api/events/stream")
	defer closeStream()
	st.appendEvent(state.Event{ID: 1, TaskID: "T-1", EventType: "dispatch", TS: "2026-09-12T11:00:00Z"})
	if ev, ok := frames.next(3 * time.Second); !ok || ev.TaskID != "T-1" {
		t.Errorf("frame = %+v, %v; want T-1's dispatch", ev, ok)
	}
}

// ---- construction ----------------------------------------------------------

func TestNewPortfolioRefusals(t *testing.T) {
	server := func(id string) *Server { return portfolioServer(t, id, ProfileOperator, "", &fakeState{}) }

	cases := []struct {
		name string
		opts PortfolioOptions
	}{
		{
			// The one that matters: a stakeholder portfolio would show every
			// project's counters to a token holder scoped to one of them.
			name: "a stakeholder profile",
			opts: PortfolioOptions{Config: cfg(ProfileStakeholder, testToken), Projects: []PortfolioProject{{ID: "a", Server: server("a")}}},
		},
		{
			name: "both is not operator either",
			opts: PortfolioOptions{Config: cfg(ProfileBoth, testToken), Projects: []PortfolioProject{{ID: "a", Server: server("a")}}},
		},
		{
			// Two directories can resolve to one id, and the second would
			// shadow the first.
			name: "a duplicate project id",
			opts: PortfolioOptions{Projects: []PortfolioProject{
				{ID: "a", Server: server("a")}, {ID: "a", Server: server("a2")},
			}},
		},
		{name: "no projects at all", opts: PortfolioOptions{}},
		{name: "a project with no id", opts: PortfolioOptions{Projects: []PortfolioProject{{Server: server("a")}}}},
		{name: "a project with no server", opts: PortfolioOptions{Projects: []PortfolioProject{{ID: "a"}}}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			opts := tc.opts
			if opts.Config.Profile == "" {
				opts.Config = cfg(ProfileOperator, "")
			}
			opts.Static = spaHandler(t)
			if _, err := NewPortfolio(opts); err == nil {
				t.Error("NewPortfolio accepted it")
			}
		})
	}
}

// ---- the seam with the portfolio page (G8.6) -------------------------------

// TestSingleProjectDashboardRefusesPortfolio is the one finding in this file
// that is not about the portfolio at all: it is about the dashboard that is
// NOT one.
//
// `/api/portfolio` is registered only under `--portfolio`, so without the
// prefix rule it falls through to the SPA at "/" and answers **200 with
// HTML**. Since the rule landed this is one case of it rather than a handler
// of its own — the same 404 any unimplemented data route gets. The page's
// "is this process a portfolio?" check reads a 404; a page of HTML parsed as
// a payload is truthy, so the nav item appears on every single-project
// dashboard and the page then indexes a string. Found by orch-opus reviewing
// G8.5 against the G8.6 client, in a browser neither side owns.
func TestSingleProjectDashboardRefusesPortfolio(t *testing.T) {
	s := portfolioServer(t, "demo", ProfileOperator, "", &fakeState{})

	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, localRequest("/api/portfolio"))

	if rec.Code != http.StatusNotFound {
		t.Fatalf("/api/portfolio on a single-project dashboard = %d, want 404 "+
			"(the page's whole gate reads this status)", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); !strings.Contains(ct, "application/json") {
		t.Errorf("Content-Type = %q; HTML here is what the bug looked like", ct)
	}
	var body apiNotFoundPayload
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("decode the refusal: %v\n%s", err, rec.Body.String())
	}
	if body.Error == "" {
		t.Errorf("the refusal says nothing: %+v", body)
	}
	// The path is echoed so a reader of a log or a curl knows which route
	// was missing, not merely that one was.
	if body.Path != "/api/portfolio" {
		t.Errorf("path = %q, want the path that was asked for", body.Path)
	}
}

// And it stays a 404 on a stakeholder dashboard rather than becoming a 401.
//
// This is why the route is ungated — the second exception to "every data route
// goes through `gated`", after the SPA. It carries no data; it is the absence
// of a feature, and 401 for something that does not exist here is the same
// unusable answer as the 200 was.
func TestPortfolioRefusalIsNotGated(t *testing.T) {
	s := portfolioServer(t, "demo", ProfileStakeholder, testToken, &fakeState{})

	rec := httptest.NewRecorder()
	s.Handler().ServeHTTP(rec, localRequest("/api/portfolio"))
	if rec.Code != http.StatusNotFound {
		t.Errorf("/api/portfolio with no token = %d, want 404 — the absence of a "+
			"feature is not a thing to authenticate", rec.Code)
	}
}

// ---- degrading really is per section ---------------------------------------

// TestAFailedVelocityReadKeepsTheBlockers is the bug orch-opus found: the
// blocker lookup was nested inside the velocity read's `else`, so one failure
// took both and the row said "N blocked" while listing none.
//
// The assertion is the pair — the count AND the reasons — because the count
// alone is what made the old behaviour look fine.
func TestAFailedVelocityReadKeepsTheBlockers(t *testing.T) {
	st := &fakeState{
		tasks: []state.TaskRuntime{
			{ID: "T-1", Status: "blocked"},
			{ID: "T-3", Status: "blocked"},
		},
		done7dErr: errBoom,
		lastEvents: map[string]state.Event{
			"T-3": {EventType: "block", Extra: map[string]any{"reason": "no API key"}},
		},
	}
	p := newPortfolio(t, PortfolioOptions{
		Projects: []PortfolioProject{{ID: "demo", Server: portfolioServer(t, "demo", ProfileOperator, "", st)}},
	})

	row := getPortfolio(t, p).Projects[0]
	if row.Blocked == 0 {
		t.Fatal("no blocked count, so this test proves nothing")
	}
	if len(row.Blockers) == 0 {
		t.Fatalf("row says %d blocked and lists none — the reasons went out with "+
			"the velocity read", row.Blocked)
	}
	var sawReason bool
	for _, b := range row.Blockers {
		if b.Reason == "no API key" {
			sawReason = true
		}
	}
	if !sawReason {
		t.Errorf("blockers = %+v; want T-3's own reason", row.Blockers)
	}
	// And the failed read still shows as no projection, not as a confident
	// zero: `sprintHealth` renders velocity 0 as confidence "none".
	if row.VelocityPerDay != 0 || row.ETADate != nil {
		t.Errorf("velocity = %v, eta = %v; a failed count must not project",
			row.VelocityPerDay, row.ETADate)
	}
}

// ---- the run, and what needs a person ---------------------------------------

// getObject is a JSON object answered at path, by key: these tests tell a key
// that is absent from one that is null.
func getObject(t *testing.T, h http.Handler, path string) (map[string]any, string) {
	t.Helper()
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, localRequest(path))
	if rec.Code != http.StatusOK {
		t.Fatalf("%s = %d, want 200: %s", path, rec.Code, rec.Body.String())
	}
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("decode %s: %v", path, err)
	}
	return out, rec.Body.String()
}

// oneProject is a portfolio of one project, and its row by key.
func oneProject(t *testing.T, st StateReader) (*Portfolio, map[string]any) {
	t.Helper()
	p := newPortfolio(t, PortfolioOptions{
		Projects: []PortfolioProject{{ID: "demo", Server: portfolioServer(t, "demo", ProfileOperator, "", st)}},
	})
	return p, portfolioRowOf(t, p)
}

func portfolioRowOf(t *testing.T, p *Portfolio) map[string]any {
	t.Helper()
	body, _ := getObject(t, p.Handler(), "/api/portfolio")
	rows, _ := body["projects"].([]any)
	if len(rows) != 1 {
		t.Fatalf("%d rows, want 1", len(rows))
	}
	row, _ := rows[0].(map[string]any)
	return row
}

// A row and the project's own page answer with the same run and the same
// list, whatever state the run is in.
func TestPortfolioRowAnswersWhatTheProjectDoes(t *testing.T) {
	run := []state.Run{{RunID: "run-1", StartedAt: runStart, UpdatedAt: runStart, Mode: "auto", Status: "live", ParentPID: goneProcess}}
	for _, tt := range []struct {
		name  string
		runs  []state.Run
		end   state.RunEnd
		flown []state.Dispatch
		// want is end_reason, or the status of a run that has none.
		want  string
		items int
	}{
		{"never ran", nil, state.RunEnd{}, nil, "", 3},
		{"finished", run, ended("run_ended", map[string]any{"reason": "finished"}), nil, "finished", 3},
		{"failed", run, ended("run_ended", map[string]any{"reason": "failed", "detail": "disk full"}), nil, "failed", 3},
		{"died", run, state.RunEnd{LastTS: runLast}, nil, "died", 4},
		{"live", run, ended("run_ended", map[string]any{"reason": "finished"}),
			[]state.Dispatch{{RunID: "run-0", TaskID: "T-1", Backend: "claude", PID: os.Getpid()}}, "live", 3},
	} {
		t.Run(tt.name, func(t *testing.T) {
			p, row := oneProject(t, &fakeState{
				tasks: []state.TaskRuntime{
					{ID: "T-1", Status: model.StatusInProgress},
					{ID: "T-2", Status: model.StatusTodo},
					{ID: "T-3", Status: model.StatusBlocked},
				},
				lastEvents: map[string]state.Event{
					"T-1": event("agent_stalled", runLast, map[string]any{"reason": "silent for 10m0s"}),
					// Far ahead: the two answers have two clocks here.
					"T-2": event("budget_skip", runLast, map[string]any{"reason": "over its cap", "reset_at": "2999-01-01T00:00:00Z"}),
					"T-3": event("block", runLast, map[string]any{"reason": "no API key"}),
				},
				runs: tt.runs, runEnds: map[string]state.RunEnd{"run-1": tt.end}, inFlight: tt.flown,
				spends: []state.Spend{spend("claude-sonnet-4-6", 10, 10, 1, runStart, "T-1")},
			})
			now, _ := getObject(t, p.Handler(), "/p/demo/api/now")

			for _, key := range []string{"run", "needs_attention"} {
				if _, ok := row[key]; !ok {
					t.Fatalf("the row has no %q", key)
				}
			}
			nowRun, ran := now["run"].(map[string]any)
			if ran != (tt.want != "") {
				t.Fatalf("/api/now run = %v", now["run"])
			}
			if ran {
				if _, ok := nowRun["spent_usd"]; !ok {
					t.Error("/api/now does not say what the run spent")
				}
				delete(nowRun, "spent_usd") // the one key a row leaves out
				got := nowRun["end_reason"]
				if got == nil {
					got = nowRun["status"]
				}
				if got != tt.want {
					t.Errorf("run = %v, want %s", nowRun, tt.want)
				}
			}
			if !reflect.DeepEqual(row["run"], now["run"]) {
				t.Errorf("run: portfolio %v, project %v", row["run"], now["run"])
			}
			if !reflect.DeepEqual(row["needs_attention"], now["needs_attention"]) {
				t.Errorf("needs_attention: portfolio %v, project %v", row["needs_attention"], now["needs_attention"])
			}
			list, _ := row["needs_attention"].(map[string]any)
			if items, _ := list["items"].([]any); len(items) != tt.items || list["total"] != float64(tt.items) {
				t.Errorf("needs_attention = %v, want %d items", list, tt.items)
			}
		})
	}
}

func TestPortfolioRowCapsWhatNeedsAttention(t *testing.T) {
	var tasks []string
	for i := range 60 {
		tasks = append(tasks, fmt.Sprintf(`{"id":"T-%d","phase":0,"title":"Task %d","model":"claude/sonnet","status":"blocked","dependencies":[],"estimateHours":1.0}`, i, i))
	}
	root := writeProject(t, "spec_root: specs\n", `{"meta":{"project":"demo"},"tasks":[`+strings.Join(tasks, ",")+`]}`)
	s, err := New(cfg(ProfileOperator, ""), Options{
		Static: spaHandler(t),
		State:  &fakeState{},
		Paths:  config.Paths{Root: root, ID: "demo", ConfigYAML: filepath.Join(root, "config.yaml")},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	row := portfolioRowOf(t, newPortfolio(t, PortfolioOptions{Projects: []PortfolioProject{{ID: "demo", Server: s}}}))
	list, _ := row["needs_attention"].(map[string]any)
	if items, _ := list["items"].([]any); len(items) != 50 || list["total"] != 60.0 {
		t.Errorf("needs_attention = %d items of %v, want 50 of 60", len(items), list["total"])
	}
}

// A list that could not be read has no key, which reads as an older server:
// an empty one would say that nothing needs a person.
func TestPortfolioRowLeavesOutWhatItCouldNotRead(t *testing.T) {
	run := []state.Run{{RunID: "run-1", StartedAt: runStart, ParentPID: goneProcess}}
	for _, tt := range []struct {
		name string
		st   *fakeState
		// hasRun: the row still has its run.
		hasRun bool
	}{
		{"the newest events", &fakeState{runs: run, lastEventsErr: errBoom}, true},
		// The list would lack a run that died, which is good news by omission.
		{"the run", &fakeState{runs: run, runEndErr: errBoom}, false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tt.st.tasks = []state.TaskRuntime{{ID: "T-1", Status: model.StatusDone}}
			_, row := oneProject(t, tt.st)
			if got, ok := row["needs_attention"]; ok {
				t.Errorf("needs_attention = %v, want no such key", got)
			}
			if got, ok := row["run"]; ok != tt.hasRun {
				t.Errorf("run = %v (there: %v), want it there: %v", got, ok, tt.hasRun)
			}
			if row["available"] != true || row["total"] != 3.0 || row["done"] != 1.0 || row["blocked"] != 1.0 {
				t.Errorf("available %v, %v total, %v done, %v blocked; want true, 3, 1 and 1",
					row["available"], row["total"], row["done"], row["blocked"])
			}
			if blockers, _ := row["blockers"].([]any); len(blockers) != 1 {
				t.Errorf("blockers = %v, want T-3", row["blockers"])
			}
		})
	}
}

// Many projects answer this every few seconds, so the newest events are asked
// for once, and not for the tasks that are done.
func TestPortfolioRowAsksForTheNewestEventsOnce(t *testing.T) {
	st := &fakeState{tasks: []state.TaskRuntime{{ID: "T-1", Status: model.StatusDone}}}
	oneProject(t, st)
	if st.eventAsks != 1 || !slices.Equal(st.askedForEvents, []string{"T-2", "T-3"}) {
		t.Errorf("asked %d times, last for %q; want once for T-2 and T-3", st.eventAsks, st.askedForEvents)
	}
}

// An agent's question is for the operator's own views of its task; these three
// answers also reach whoever reads the portfolio, which asks for no token.
func TestNoAnswerQuotesAQuestion(t *testing.T) {
	const question, option, note = "Which bank holds the escrow", "the one in Lisbon", "waiting for the operator's answer"
	comments := []json.RawMessage{
		json.RawMessage(`{"author":"claude","at":"` + runStart + `","body":"` + note + `"}`),
		json.RawMessage(`{"author":"claude","at":"` + runStart + `","kind":"` + state.NoteKindQuestion + `","body":"` + question + `","options":["` + option + `"]}`),
	}
	p, row := oneProject(t, &fakeState{tasks: []state.TaskRuntime{{ID: "T-3", Status: model.StatusBlocked, Comments: comments}}})
	now, _ := getObject(t, p.Handler(), "/p/demo/api/now")
	sprint, _ := getObject(t, p.Handler(), "/p/demo/api/sprint")

	list, _ := row["needs_attention"].(map[string]any)
	items, _ := list["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("needs_attention = %v, want the question", list)
	}
	if item, _ := items[0].(map[string]any); item["reason"] != "question" || item["detail"] != "" {
		t.Errorf("item = %v, want a question with no detail", item)
	}
	// The reason is the note that goes with the question.
	pace, _ := now["pace"].(map[string]any)
	for name, blockers := range map[string]any{
		"the row's blockers": row["blockers"], "/api/now's attention": now["attention"],
		"/api/now's pace": pace["blockers"], "/api/sprint's blockers": sprint["blockers"],
	} {
		rows, _ := blockers.([]any)
		if len(rows) != 1 {
			t.Errorf("%s = %v, want T-3", name, blockers)
			continue
		}
		if b, _ := rows[0].(map[string]any); b["reason"] != note {
			t.Errorf("%s: reason = %q, want %q", name, b["reason"], note)
		}
	}
	for name, body := range map[string]map[string]any{"the row": row, "/api/now": now, "/api/sprint": sprint} {
		text, err := json.Marshal(body)
		if err != nil {
			t.Fatal(err)
		}
		for _, secret := range []string{question, option} {
			if strings.Contains(string(text), secret) {
				t.Errorf("%s quotes %q: %s", name, secret, text)
			}
		}
	}
}

// ---- the last event --------------------------------------------------------

// A row is asked for every few seconds, for every project: it reads the newest
// event and never the log.
func TestPortfolioRowReadsItsLastEventAndNotTheLog(t *testing.T) {
	st := &fakeState{events: []state.Event{
		event("dispatch", runStart, nil),
		{EventType: "block", TaskID: "T-3", TS: runLast},
	}}
	_, row := oneProject(t, st)
	if st.allEventAsks != 0 {
		t.Errorf("a portfolio request made %d AllEvents calls, want none", st.allEventAsks)
	}
	want := map[string]any{"event_type": "block", "task_id": "T-3", "ts": runLast}
	if !reflect.DeepEqual(row["last_event"], want) {
		t.Errorf("last_event = %v, want %v", row["last_event"], want)
	}
}

// A log that will not answer costs the one section that reads it.
func TestPortfolioRowSurvivesAnUnreadableLog(t *testing.T) {
	for _, tt := range []struct {
		name string
		st   *fakeState
		// hasLast: the row still has its last event.
		hasLast bool
	}{
		{"the last event", &fakeState{lastEventErr: errBoom}, false},
		{"the whole log", &fakeState{eventsErr: errBoom}, true},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tt.st.tasks = []state.TaskRuntime{{ID: "T-1", Status: model.StatusDone}}
			tt.st.events = []state.Event{event("success", runLast, nil)}
			_, row := oneProject(t, tt.st)
			if got := row["last_event"]; (got != nil) != tt.hasLast {
				t.Errorf("last_event = %v, want it there: %v", got, tt.hasLast)
			}
			if row["available"] != true || row["total"] != 3.0 || row["done"] != 1.0 || row["blocked"] != 1.0 {
				t.Errorf("available %v (%v), %v total, %v done, %v blocked; want true, 3, 1 and 1",
					row["available"], row["reason"], row["total"], row["done"], row["blocked"])
			}
		})
	}
}

// ---- the name is a name ----------------------------------------------------

// project_name was the id a second time. Two keys carrying one value invite
// the page to render the wrong one, and the value they carried was the
// directory's base name rather than anything a human chose.
func TestProjectNameComesFromTasksJSON(t *testing.T) {
	p := newPortfolio(t, PortfolioOptions{
		// testTasksJSON's meta.project is "demo"; the id here is not.
		Projects: []PortfolioProject{{ID: "billing-api", Server: portfolioServer(t, "billing-api", ProfileOperator, "", &fakeState{})}},
	})

	row := getPortfolio(t, p).Projects[0]
	if row.ProjectID != "billing-api" {
		t.Errorf("project_id = %q", row.ProjectID)
	}
	if row.ProjectName != "demo" {
		t.Errorf("project_name = %q, want %q from tasks.json's meta.project",
			row.ProjectName, "demo")
	}
}

// A project whose tasks.json names none falls back to the id, because an
// empty name on a card is worse than a repeated one.
func TestProjectNameFallsBackToTheID(t *testing.T) {
	root := writeProject(t, "spec_root: specs\n",
		`{"tasks":[{"id":"T-1","phase":0,"title":"One","model":"claude/sonnet","status":"todo","dependencies":[],"estimateHours":1.0}]}`)
	s, err := New(cfg(ProfileOperator, ""), Options{
		Static: spaHandler(t),
		State:  &fakeState{},
		Paths:  config.Paths{Root: root, ID: "nameless", ConfigYAML: filepath.Join(root, "config.yaml")},
	})
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	p := newPortfolio(t, PortfolioOptions{Projects: []PortfolioProject{{ID: "nameless", Server: s}}})

	if got := getPortfolio(t, p).Projects[0].ProjectName; got != "nameless" {
		t.Errorf("project_name = %q, want the id as the fallback", got)
	}
}

// The page at the portfolio's root asks what it is on before anything else, as
// it does on a project's: the answer is what keeps it from asking for a project
// that is not there. A project's own answer does not change under the prefix.
func TestThePortfolioSaysWhatItIs(t *testing.T) {
	p := newPortfolio(t, PortfolioOptions{
		Projects: []PortfolioProject{{ID: "demo", Server: portfolioServer(t, "demo", ProfileOperator, "", &fakeState{})}},
	})
	for path, want := range map[string]string{
		"/api/whoami":        `{"profile":"operator","portfolio":true}`,
		"/p/demo/api/whoami": `{"profile":"operator"}`,
	} {
		rec := httptest.NewRecorder()
		p.Handler().ServeHTTP(rec, localRequest(path))
		if got := strings.TrimSpace(rec.Body.String()); rec.Code != http.StatusOK || got != want {
			t.Errorf("%s = %d %s, want 200 %s", path, rec.Code, got, want)
		}
	}

	req := localRequest("/api/whoami")
	req.Host = "evil.example"
	rec := httptest.NewRecorder()
	p.Handler().ServeHTTP(rec, req)
	if rec.Code != http.StatusForbidden {
		t.Errorf("a foreign Host got %d from /api/whoami, want 403", rec.Code)
	}
}

// /p/<id> is a portfolio's prefix, and the page reads it off its own address.
// A dashboard of one project has none: a tab left there by a portfolio on the
// same port goes to the project, as the page's own router used to send it. Not
// a 301, which the browser would keep for the next portfolio.
func TestAPortfoliosAddressOnASingleProjectOpensTheProject(t *testing.T) {
	s := portfolioServer(t, "demo", ProfileOperator, "", &fakeState{})
	for path, want := range map[string]string{
		"/p/demo/":                    "/",
		"/p/mi%20app/cost/budget":     "/",
		"/p/demo/?token=abc&status=x": "/?token=abc&status=x",
	} {
		resp := get(t, s, path)
		if resp.StatusCode != http.StatusFound || resp.Header.Get("Location") != want {
			t.Errorf("%s = %d to %q, want 302 to %q", path, resp.StatusCode, resp.Header.Get("Location"), want)
		}
	}
}
