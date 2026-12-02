package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

// fakeSecret is an obviously fake bearer token; no real one ever appears in a
// test. Every returned value and error is checked for it.
const fakeSecret = "FAKE-TOKEN-NOT-A-SECRET-0123456789abcdef"

// memStore is a tokenStore that lives in memory.
type memStore struct {
	mu  sync.Mutex
	tok string
	err error
}

func (m *memStore) Get() (string, error) { m.mu.Lock(); defer m.mu.Unlock(); return m.tok, m.err }
func (m *memStore) Set(t string) error   { m.mu.Lock(); defer m.mu.Unlock(); m.tok = t; return m.err }
func (m *memStore) Delete() error        { m.mu.Lock(); defer m.mu.Unlock(); m.tok = ""; return m.err }

func note(id, title, projeto, tipo string, links, backlinks []string) map[string]any {
	n := map[string]any{"id": id, "title": title, "estado": "ativo", "tags": []string{}, "links": links, "backlinks": backlinks, "atualizado": "2026-11-03T10:00:00Z", "campoNovo": 1}
	if projeto != "" {
		n["projeto"] = projeto
	} else {
		n["projeto"] = nil
	}
	if tipo != "" {
		n["tipo"] = tipo
	} else {
		n["tipo"] = nil
	}
	return n
}

const nucleoTitle = "Núcleo de Soluções Digitais"

// siteNotes mimics the site's /api/notes.
func siteNotes() []map[string]any {
	nuc := nucleoTitle + "/" + nucleoTitle
	return []map[string]any{
		note(nuc, nucleoTitle, nucleoTitle, "projeto", []string{nucleoTitle + "/Fluxo", "Mesa/Mesa", nuc}, []string{"Mesa/Mesa"}),
		note(nucleoTitle+"/Fluxo", "Fluxo", nucleoTitle, "runbook", nil, []string{nuc}),
		// Mesa's hub already links to the Núcleo (both directions): no structural edge.
		note("Mesa/Mesa", "Mesa", "Mesa", "projeto", []string{nuc, "Mesa/Quick start"}, []string{nuc, "Mesa/Quick start"}),
		// A->B and B->A are one edge; "Fantasma/x" does not exist; self link ignored.
		note("Mesa/Quick start", "Quick start", "Mesa", "runbook", []string{"Mesa/Mesa", "Fantasma/x", "Mesa/Quick start"}, []string{"Mesa/Mesa"}),
		// Condor's hub is not linked to the Núcleo: structural edge.
		note("Condor/Condor", "Condor", "Condor", "projeto", nil, nil),
		// A loose note and a non-hub in another project: nothing structural.
		note("Solta", "Solta", "", "", nil, nil),
	}
}

type fakeSite struct {
	srv       *httptest.Server
	hits      atomic.Int32
	fail      atomic.Bool
	notes     func() any
	indexedAt atomic.Value
	lastPath  atomic.Value // r.URL.EscapedPath()
	lastQuery atomic.Value
}

func newFakeSite(t *testing.T) *fakeSite {
	t.Helper()
	f := &fakeSite{notes: func() any { return siteNotes() }}
	f.indexedAt.Store("2026-11-03T10:00:00Z")
	f.srv = httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.hits.Add(1)
		f.lastPath.Store(r.URL.EscapedPath())
		f.lastQuery.Store(r.URL.RawQuery)
		if r.Header.Get("Authorization") != "Bearer "+fakeSecret || r.Header.Get("User-Agent") != "orch-desktop" {
			http.Error(w, "nope "+fakeSecret, http.StatusUnauthorized)
			return
		}
		if f.fail.Load() {
			http.Error(w, "boom "+fakeSecret, http.StatusInternalServerError)
			return
		}
		switch {
		case r.URL.Path == "/api/notes":
			w.Header().Set("x-indexed-at", f.indexedAt.Load().(string))
			_ = json.NewEncoder(w).Encode(f.notes())
		case strings.HasPrefix(r.URL.Path, "/api/notes/"):
			id := strings.TrimPrefix(r.URL.Path, "/api/notes/")
			if id == "missing" {
				http.Error(w, `{"error":"x"}`, http.StatusNotFound)
				return
			}
			n := note(id, "T", "P", "modulo", []string{"a"}, []string{"b"})
			n["content"] = strings.Repeat("é", 30000)
			_ = json.NewEncoder(w).Encode(n)
		case r.URL.Path == "/api/search":
			_, _ = w.Write([]byte(`[{"id":"a/b","title":"B","score":1.5,"snippet":"…hit…","extra":true}]`))
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(f.srv.Close)
	return f
}

func newTestVault(t *testing.T, url string) (*Vault, *memStore) {
	t.Helper()
	p := &Projects{path: filepath.Join(t.TempDir(), "orch", "desktop.json"), settings: Settings{Prefs: Prefs{VaultURL: url}}}
	st := &memStore{tok: fakeSecret}
	v := newVault(p)
	v.store = st
	v.getenv = func(string) string { return "" }
	return v, st
}

// noSecret fails when v, marshalled, carries the token.
func noSecret(t *testing.T, what string, v any) {
	t.Helper()
	b, _ := json.Marshal(v)
	if strings.Contains(string(b), fakeSecret) || strings.Contains(fmt.Sprint(v), fakeSecret) {
		t.Errorf("%s carries the token: %s", what, b)
	}
}

func noSecretErr(t *testing.T, what string, err error) {
	t.Helper()
	if err != nil && strings.Contains(err.Error(), fakeSecret) {
		t.Errorf("%s error carries the token: %v", what, err)
	}
}

func TestVaultGraphSemantics(t *testing.T) {
	site := newFakeSite(t)
	v, _ := newTestVault(t, site.srv.URL)
	g, err := v.Graph(false)
	if err != nil {
		t.Fatal(err)
	}
	if len(g.Nodes) != 6 {
		t.Fatalf("nodes = %d, want 6", len(g.Nodes))
	}
	deg := map[string]int{}
	for _, n := range g.Nodes {
		deg[n.ID] = n.Degree
	}
	nuc := nucleoTitle + "/" + nucleoTitle
	// degree = links + backlinks as the site counts them (even a self link or a missing target).
	if deg[nuc] != 4 || deg["Mesa/Quick start"] != 4 || deg["Solta"] != 0 {
		t.Errorf("degrees = %v", deg)
	}
	if n := g.Nodes[5]; n.Projeto != "" || n.Tipo != "" || n.Estado != "ativo" {
		t.Errorf("a note with null projeto/tipo = %+v", n)
	}
	type edge struct {
		a, b string
		s    bool
	}
	var got []edge
	for _, l := range g.Links {
		a, b := l.Source, l.Target
		if a > b {
			a, b = b, a
		}
		got = append(got, edge{a, b, l.Estrutural})
	}
	want := []edge{
		{nucleoTitle + "/Fluxo", nuc, false},
		{"Mesa/Mesa", nuc, false},
		{"Mesa/Mesa", "Mesa/Quick start", false},
		{"Condor/Condor", nuc, true},
	}
	// order: the notes' links in order, then the structural ones
	if !reflect.DeepEqual(got, want) {
		t.Errorf("edges\n got %v\nwant %v", got, want)
	}
	if g.IndexedAt != "2026-11-03T10:00:00Z" || g.Stale || g.FetchedAt == "" {
		t.Errorf("meta = %q stale=%v fetchedAt=%q", g.IndexedAt, g.Stale, g.FetchedAt)
	}
	noSecret(t, "graph", g)
}

func TestVaultGraphWithoutNucleo(t *testing.T) {
	site := newFakeSite(t)
	site.notes = func() any {
		return []map[string]any{note("A/A", "A", "A", "projeto", nil, nil), note("B/B", "B", "B", "projeto", nil, nil)}
	}
	v, _ := newTestVault(t, site.srv.URL)
	g, err := v.Graph(false)
	if err != nil || len(g.Links) != 0 {
		t.Errorf("graph = %+v, %v; no Núcleo means no structural edges", g, err)
	}
	// Same-project hubs of the Núcleo's own project get no structural edge either.
	site.notes = func() any {
		return []map[string]any{note("N/N", nucleoTitle, "N", "projeto", nil, nil), note("N/Outro", "Outro", "N", "projeto", nil, nil)}
	}
	g, err = v.Graph(true)
	if err != nil || len(g.Links) != 0 {
		t.Errorf("graph = %+v, %v; same-project hub must not be linked", g, err)
	}
}

func TestVaultGraphCache(t *testing.T) {
	site := newFakeSite(t)
	v, _ := newTestVault(t, site.srv.URL)
	clock := time.Date(2026, 11, 3, 10, 0, 0, 0, time.UTC)
	v.now = func() time.Time { return clock }

	if _, err := v.Graph(false); err != nil {
		t.Fatal(err)
	}
	if _, err := v.Graph(false); err != nil || site.hits.Load() != 1 {
		t.Fatalf("a second call within the minute made %d requests (%v)", site.hits.Load(), err)
	}
	if _, err := v.Facets(); err != nil || site.hits.Load() != 1 {
		t.Fatalf("Facets did not use the cache: %d (%v)", site.hits.Load(), err)
	}
	site.indexedAt.Store("2026-11-03T11:00:00Z")
	g, _ := v.Graph(true)
	if site.hits.Load() != 2 || g.IndexedAt != "2026-11-03T11:00:00Z" {
		t.Errorf("refresh: %d requests, indexedAt %q", site.hits.Load(), g.IndexedAt)
	}
	clock = clock.Add(61 * time.Second)
	if _, err := v.Graph(false); err != nil || site.hits.Load() != 3 {
		t.Errorf("an old cache was not refetched: %d (%v)", site.hits.Load(), err)
	}

	// The network fails: the cache is served as stale.
	site.fail.Store(true)
	clock = clock.Add(61 * time.Second)
	g, err := v.Graph(false)
	if err != nil || !g.Stale || len(g.Nodes) != 6 {
		t.Errorf("stale graph = stale:%v nodes:%d err:%v", g.Stale, len(g.Nodes), err)
	}
	noSecret(t, "stale graph", g)

	// No cache and a failure: an error.
	v2, _ := newTestVault(t, site.srv.URL)
	if _, err := v2.Graph(false); err == nil {
		t.Error("no cache and a failing site returned no error")
	} else {
		noSecretErr(t, "graph", err)
	}
}

func TestVaultBurstMakesOneFetch(t *testing.T) {
	site := newFakeSite(t)
	v, _ := newTestVault(t, site.srv.URL)
	var wg sync.WaitGroup
	for range 12 {
		wg.Add(1)
		go func() { defer wg.Done(); _, _ = v.Graph(false) }()
	}
	wg.Wait()
	if n := site.hits.Load(); n != 1 {
		t.Errorf("a burst of 12 calls made %d requests", n)
	}
}

func TestVaultErrorMapping(t *testing.T) {
	status := func(code int, hdr map[string]string) func(*testing.T) string {
		return func(t *testing.T) string {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				for k, val := range hdr {
					w.Header().Set(k, val)
				}
				http.Error(w, "body with "+fakeSecret, code)
			}))
			t.Cleanup(srv.Close)
			return srv.URL
		}
	}
	redirect := func(t *testing.T) string {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, "http://example.invalid/steal", http.StatusFound)
		}))
		t.Cleanup(srv.Close)
		return srv.URL
	}
	timeout := func(t *testing.T) string {
		release := make(chan struct{})
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { <-release }))
		t.Cleanup(func() { close(release); srv.Close() })
		return srv.URL
	}
	closed := func(t *testing.T) string {
		srv := httptest.NewServer(http.NotFoundHandler())
		u := srv.URL
		srv.Close()
		return u
	}
	// code and params are what the page translates the reason by (coded.go).
	cases := []struct {
		name   string
		url    func(*testing.T) string
		want   string
		code   string
		params map[string]string
	}{
		{"401", status(401, nil), "rejected the token", "vault.unauthorized", nil},
		{"403", status(403, nil), "not allowed", "vault.forbidden", nil},
		{"429", status(429, map[string]string{"Retry-After": "42"}), "42 seconds", "vault.rate_limited_for", map[string]string{"seconds": "42"}},
		{"429 without a delay", status(429, nil), "try again shortly", "vault.rate_limited", nil},
		{"500", status(500, nil), "500", "vault.http_error", map[string]string{"status": "500"}},
		{"timeout", timeout, "did not answer", "vault.timeout", nil},
		{"network", closed, "could not reach", "vault.unreachable", nil},
		{"redirect", redirect, "redirect", "vault.redirect_refused", nil},
		{"plain http on a public host", func(*testing.T) string { return "http://notes.example.com" }, "https", "vault.https_required", nil},
		{"not a url", func(*testing.T) string { return "ftp://x" }, "https", "vault.https_required", nil},
		{"not configured", func(*testing.T) string { return "" }, "not configured", "vault.not_configured", nil},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			v, _ := newTestVault(t, c.url(t))
			v.client.Timeout = 150 * time.Millisecond
			st := v.Check()
			if st.Reachable != nil && *st.Reachable {
				t.Fatalf("Check = reachable: %+v", st)
			}
			if !strings.Contains(st.Error, c.want) {
				t.Errorf("Check error = %q, want it to mention %q", st.Error, c.want)
			}
			if strings.Contains(st.Error, "body with") {
				t.Errorf("Check error echoes the response body: %q", st.Error)
			}
			if st.ErrorCode != c.code || !reflect.DeepEqual(st.ErrorParams, c.params) {
				t.Errorf("Check code = %q %v, want %q %v", st.ErrorCode, st.ErrorParams, c.code, c.params)
			}
			if got := v.Status(); got.ErrorCode != st.ErrorCode && c.code != "vault.not_configured" {
				t.Errorf("Status code = %q, want Check's %q", got.ErrorCode, st.ErrorCode)
			}
			noSecret(t, "status", st)
			_, err := v.Graph(true)
			if err == nil {
				t.Fatal("Graph returned no error")
			}
			if code, params := codeOf(err); code != c.code || !reflect.DeepEqual(params, c.params) {
				t.Errorf("Graph error code = %q %v, want %q %v", code, params, c.code, c.params)
			}
			noSecretErr(t, "Graph", err)
			if strings.Contains(err.Error(), "body with") {
				t.Errorf("error echoes the body: %v", err)
			}
		})
	}
}

func TestVaultCheckAndStatus(t *testing.T) {
	site := newFakeSite(t)
	v, _ := newTestVault(t, site.srv.URL)
	st := v.Status()
	if !st.Configured || st.URL != site.srv.URL || st.Reachable != nil || site.hits.Load() != 0 {
		t.Errorf("Status before Check = %+v (hits %d); it must not touch the network", st, site.hits.Load())
	}
	st = v.Check()
	if st.Reachable == nil || !*st.Reachable || st.Notes != 6 || st.IndexedAt == "" || st.Error != "" {
		t.Errorf("Check = %+v", st)
	}
	if st = v.Status(); st.Reachable == nil || !*st.Reachable || st.Notes != 6 {
		t.Errorf("Status after Check = %+v", st)
	}
	noSecret(t, "status", st)

	// A wrong token is a 401 with the reason, and not configured without one.
	v2, store := newTestVault(t, site.srv.URL)
	store.tok = "WRONG-" + strings.Repeat("x", 40)
	if st := v2.Check(); st.Reachable == nil || *st.Reachable || !strings.Contains(st.Error, "rejected") {
		t.Errorf("wrong token Check = %+v", st)
	}
	store.tok = ""
	if st := v2.Status(); st.Configured {
		t.Errorf("no token but Configured: %+v", st)
	}
}

func TestVaultBodyCaps(t *testing.T) {
	site := newFakeSite(t)
	v, _ := newTestVault(t, site.srv.URL)
	site.notes = func() any { return []map[string]any{note("big", strings.Repeat("x", 9<<20), "", "", nil, nil)} }
	if _, err := v.Graph(true); err == nil || !strings.Contains(err.Error(), "too large") {
		t.Errorf("a 9 MB notes list: %v", err)
	} else if code, _ := codeOf(err); code != "vault.answer_too_large" {
		t.Errorf("a 9 MB notes list: code %q", code)
	}
	big := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"id":"a","title":"` + strings.Repeat("x", 2<<20) + `"}`))
	}))
	defer big.Close()
	v2, _ := newTestVault(t, big.URL)
	if _, err := v2.Note("a"); err == nil || !strings.Contains(err.Error(), "too large") {
		t.Errorf("a 2 MB note: %v", err)
	}
	huge := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`[{"id":"a","snippet":"` + strings.Repeat("x", 300<<10) + `"}]`))
	}))
	defer huge.Close()
	v3, _ := newTestVault(t, huge.URL)
	if _, err := v3.Search("x", 5); err == nil || !strings.Contains(err.Error(), "too large") {
		t.Errorf("a 300 KB search answer: %v", err)
	}
}

func TestVaultNote(t *testing.T) {
	site := newFakeSite(t)
	v, _ := newTestVault(t, site.srv.URL)
	n, err := v.Note("Mesa Editorial/Runbooks/Quick start")
	if err != nil {
		t.Fatal(err)
	}
	if got := site.lastPath.Load().(string); got != "/api/notes/Mesa%20Editorial/Runbooks/Quick%20start" {
		t.Errorf("path = %q: each segment is percent-encoded, the slashes between stay", got)
	}
	if !n.Truncated || len([]rune(n.Content)) != 24000 || n.Title != "T" || len(n.Links) != 1 || len(n.Backlinks) != 1 || n.Tipo != "modulo" {
		t.Errorf("note = truncated:%v runes:%d %+v", n.Truncated, len([]rune(n.Content)), n)
	}
	// An accented id is encoded as UTF-8 percent bytes, not sent raw.
	if _, err := v.Note("Núcleo/Fluxo?"); err == nil {
		t.Error("a ? in the id was accepted")
	}
	if _, err := v.Note("Núcleo/Fluxo"); err != nil {
		t.Fatal(err)
	}
	if got := site.lastPath.Load().(string); got != "/api/notes/N%C3%BAcleo/Fluxo" {
		t.Errorf("path = %q", got)
	}
	// An encoded slash stays one segment: the % itself is escaped.
	if _, err := v.Note("a%2Fb"); err != nil {
		t.Fatal(err)
	}
	if got := site.lastPath.Load().(string); got != "/api/notes/a%252Fb" {
		t.Errorf("path = %q", got)
	}
	if _, err := v.Note("missing"); err == nil || !strings.Contains(err.Error(), "not found") {
		t.Errorf("missing note: %v", err)
	} else if code, _ := codeOf(err); code != "vault.note_not_found" {
		t.Errorf("missing note: code %q", code)
	}
}

func TestVaultNoteIDValidation(t *testing.T) {
	site := newFakeSite(t)
	v, _ := newTestVault(t, site.srv.URL)
	before := site.hits.Load()
	for _, id := range []string{
		"", "   ", "../etc/passwd", "a/../b", "..", "/abs", "a//b", "a/", "a\x00b", "a?x=1", "a#frag", `a\b`,
		"a\nb", strings.Repeat("x", 513),
	} {
		if _, err := v.Note(id); err == nil {
			t.Errorf("Note(%q) accepted", id)
		}
	}
	if site.hits.Load() != before {
		t.Error("an invalid id reached the network")
	}
	if _, err := v.Note("a/.hidden/b..c"); err != nil {
		t.Errorf("dots inside a segment are fine: %v", err)
	}
}

func TestVaultSearch(t *testing.T) {
	site := newFakeSite(t)
	v, _ := newTestVault(t, site.srv.URL)
	hits, err := v.Search("  onboarding & más  ", 999)
	if err != nil || len(hits) != 1 || hits[0].ID != "a/b" || hits[0].Score != 1.5 || hits[0].Snippet != "…hit…" {
		t.Fatalf("hits = %+v, %v", hits, err)
	}
	if q := site.lastQuery.Load().(string); q != "limit=20&q=onboarding+%26+m%C3%A1s" {
		t.Errorf("query = %q", q)
	}
	for in, want := range map[int]string{0: "limit=1", -5: "limit=1", 7: "limit=7"} {
		_, _ = v.Search("x", in)
		if q := site.lastQuery.Load().(string); !strings.HasPrefix(q, want+"&") {
			t.Errorf("limit %d -> %q, want %s", in, q, want)
		}
	}
	_, _ = v.Search(strings.Repeat("ñ", 500), 5)
	if q := site.lastQuery.Load().(string); strings.Count(q, "%C3%B1") != 200 {
		t.Errorf("a long query is capped at 200 characters: %q", q)
	}
	n := site.hits.Load()
	if hits, err := v.Search("   ", 5); err != nil || len(hits) != 0 || site.hits.Load() != n {
		t.Errorf("an empty query = %v, %v, %d requests", hits, err, site.hits.Load()-n)
	}
}

func TestVaultFacets(t *testing.T) {
	site := newFakeSite(t)
	v, _ := newTestVault(t, site.srv.URL)
	f, err := v.Facets()
	if err != nil {
		t.Fatal(err)
	}
	byName := func(l []VaultFacet) map[string]int {
		m := map[string]int{}
		for _, x := range l {
			m[x.Name] = x.Count
		}
		return m
	}
	if got := byName(f.Projetos); !reflect.DeepEqual(got, map[string]int{"Mesa": 2, "Condor": 1, nucleoTitle: 2}) {
		t.Errorf("projetos = %v (loose notes have no project and are not counted)", got)
	}
	if got := byName(f.Tipos); !reflect.DeepEqual(got, map[string]int{"projeto": 3, "runbook": 2}) {
		t.Errorf("tipos = %v", got)
	}
	if got := byName(f.Estados); !reflect.DeepEqual(got, map[string]int{"ativo": 6}) {
		t.Errorf("estados = %v", got)
	}
	if f.Projetos[0].Count < f.Projetos[len(f.Projetos)-1].Count {
		t.Errorf("facets are not sorted by count: %+v", f.Projetos)
	}
}

func TestVaultMatchNote(t *testing.T) {
	site := newFakeSite(t)
	v, _ := newTestVault(t, site.srv.URL)
	for label, want := range map[string][]string{
		"nucleo de solucoes digitais": {nucleoTitle + "/" + nucleoTitle},
		"  QUICK   START ":            nil, // exact: the title is "Quick start" but this has extra spaces collapsed -> matches
		"mesa":                        {"Mesa/Mesa"},
		"Mesa/Quick start":            {"Mesa/Quick start"},
		"quick":                       nil,
		"":                            nil,
		"Fantasma":                    nil,
	} {
		got, err := v.MatchNote(label)
		if err != nil {
			t.Fatal(err)
		}
		if label == "  QUICK   START " {
			want = []string{"Mesa/Quick start"}
		}
		if !reflect.DeepEqual(got, want) && !(len(got) == 0 && len(want) == 0) {
			t.Errorf("MatchNote(%q) = %v, want %v", label, got, want)
		}
	}
}

func TestNormalizeKey(t *testing.T) {
	for in, want := range map[string]string{
		"Núcleo  de\tSoluções": "nucleo de solucoes",
		"ÁÉÍÓÚ ÀÂÃÊÔÇ Ü":       "aeiou aaaeoc u",
		"Núcleo":              "nucleo", // already decomposed
		"  Ñandú ":             "nandu",
		"Straße":               "straße", // no canonical decomposition: kept, as NFD would
	} {
		if got := normalizeKey(in); got != want {
			t.Errorf("normalizeKey(%q) = %q, want %q", in, got, want)
		}
	}
}

func TestVaultTokenValidation(t *testing.T) {
	for name, tok := range map[string]string{
		"short":     "abc",
		"space":     strings.Repeat("a", 20) + " " + strings.Repeat("b", 20),
		"newline":   strings.Repeat("a", 40) + "\n",
		"tab":       strings.Repeat("a", 20) + "\t" + strings.Repeat("b", 20),
		"non ascii": strings.Repeat("a", 40) + "é",
		"control":   strings.Repeat("a", 40) + "\x00",
		"too long":  strings.Repeat("a", 513),
		"empty":     "",
		"31 chars":  strings.Repeat("a", 31),
	} {
		if err := checkVaultToken(tok); err == nil {
			t.Errorf("%s: accepted", name)
		} else if strings.Contains(err.Error(), tok) && tok != "" {
			t.Errorf("%s: the error repeats the token: %v", name, err)
		} else if code, _ := codeOf(err); code != "vault.token_length" && code != "vault.token_chars" {
			t.Errorf("%s: code = %q", name, code)
		}
	}
	for _, ok := range []string{strings.Repeat("a", 32), strings.Repeat("Zz9._~+/=-", 51)} {
		if err := checkVaultToken(ok); err != nil {
			t.Errorf("%d chars refused: %v", len(ok), err)
		}
	}
}

func TestVaultTokenLifecycle(t *testing.T) {
	site := newFakeSite(t)
	v, st := newTestVault(t, site.srv.URL)
	st.tok = ""
	if v.HasVaultToken() || v.Status().Configured {
		t.Fatal("a token before any was saved")
	}
	if err := v.SetVaultToken("short"); err == nil || st.tok != "" {
		t.Errorf("a short token was saved: %v", err)
	}
	if err := v.SetVaultToken("  " + fakeSecret + "\n"); err != nil {
		t.Fatal(err) // pasted with whitespace around: trimmed
	}
	if st.tok != fakeSecret || !v.HasVaultToken() || !v.Status().Configured {
		t.Errorf("stored %q", st.tok)
	}
	if _, err := v.Graph(false); err != nil {
		t.Fatal(err)
	}
	// Replacing or removing drops what was cached under the old token.
	if err := v.ClearVaultToken(); err != nil || v.HasVaultToken() {
		t.Fatalf("clear: %v", err)
	}
	if _, err := v.Graph(false); err == nil {
		t.Error("the cache outlived the token")
	}
	// A store that fails reports it without the token.
	st.err = errors.New("disk full")
	if err := v.SetVaultToken(fakeSecret); err == nil || strings.Contains(err.Error(), fakeSecret) {
		t.Errorf("store error = %v", err)
	}
}

func TestVaultEnvFallback(t *testing.T) {
	site := newFakeSite(t)
	v, st := newTestVault(t, "")
	st.tok = ""
	env := map[string]string{"NSD_URL": site.srv.URL, "NSD_TOKEN": fakeSecret + "\n"}
	v.getenv = func(k string) string { return env[k] }
	if s := v.Status(); !s.Configured || s.URL != site.srv.URL {
		t.Fatalf("env fallback = %+v", s)
	}
	if v.HasVaultToken() {
		t.Error("HasVaultToken is about what is saved, not the env fallback")
	}
	if _, err := v.Graph(false); err != nil {
		t.Errorf("graph through env: %v", err)
	}
	// What is saved wins over the environment.
	st.tok = "SAVED-" + strings.Repeat("y", 40)
	v.cache = nil
	if _, err := v.Graph(false); err == nil || !strings.Contains(err.Error(), "rejected") {
		t.Errorf("saved token did not win: %v", err)
	}
}

func TestVaultURLSetting(t *testing.T) {
	v, _ := newTestVault(t, "")
	path := v.projects.path
	for _, bad := range []string{"http://notes.example.com", "ftp://x", "https://", "https://u:p@x.com", "https://x.com/?a=1", "https://x.com/#f", "javascript:alert(1)", "https://x.com/a b"} {
		if err := v.SetVaultURL(bad); err == nil {
			t.Errorf("SetVaultURL(%q) accepted", bad)
		}
	}
	for in, want := range map[string]string{
		"https://onboard.cndr.me/":       "https://onboard.cndr.me",
		" http://localhost:3000 ":        "http://localhost:3000",
		"http://127.0.0.1:8080":          "http://127.0.0.1:8080",
		"http://[::1]:8080/":             "http://[::1]:8080",
		"https://onboard.cndr.me/prefix": "https://onboard.cndr.me/prefix",
	} {
		if err := v.SetVaultURL(in); err != nil {
			t.Errorf("SetVaultURL(%q): %v", in, err)
			continue
		}
		if got := v.projects.Prefs().VaultURL; got != want {
			t.Errorf("SetVaultURL(%q) stored %q, want %q", in, got, want)
		}
	}
	if err := v.SetVaultURL(""); err != nil || v.projects.Prefs().VaultURL != "" {
		t.Errorf("clearing the URL: %v", err)
	}
	// An old desktop.json without the key reads as empty, and SetPrefs keeps the URL.
	if err := os.WriteFile(path, []byte(`{"projects":["~/a"],"fontSize":13}`), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := loadSettings(path)
	if err != nil || s.Prefs.VaultURL != "" {
		t.Fatalf("old file = %+v, %v", s, err)
	}
	if err := v.SetVaultURL("https://onboard.cndr.me"); err != nil {
		t.Fatal(err)
	}
	if err := v.projects.SetPrefs(Prefs{FontSize: 14}); err != nil {
		t.Fatal(err)
	}
	if got := v.projects.Prefs().VaultURL; got != "https://onboard.cndr.me" {
		t.Errorf("SetPrefs dropped the vault URL: %q", got)
	}
	raw, _ := os.ReadFile(path)
	if !strings.Contains(string(raw), `"vaultURL": "https://onboard.cndr.me"`) || strings.Contains(string(raw), fakeSecret) {
		t.Errorf("desktop.json = %s", raw)
	}
}

func TestFileTokenStore(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "orch")
	st := &fileTokenStore{path: filepath.Join(dir, "vault-token")}
	if tok, err := st.Get(); tok != "" || err != nil {
		t.Fatalf("empty store = %q, %v", tok, err)
	}
	if err := st.Set(fakeSecret); err != nil {
		t.Fatal(err)
	}
	if tok, err := st.Get(); tok != fakeSecret || err != nil {
		t.Fatalf("Get = %v", err)
	}
	if runtime.GOOS != "windows" {
		fi, err := os.Stat(st.path)
		if err != nil || fi.Mode().Perm() != 0o600 {
			t.Errorf("token file mode = %v, %v; want 0600", fi.Mode(), err)
		}
		di, _ := os.Stat(dir)
		if di.Mode().Perm() != 0o700 {
			t.Errorf("token dir mode = %v; want 0700", di.Mode())
		}
	}
	// Replaced atomically: no temp file is left, and the value is the new one.
	if err := st.Set("ANOTHER-" + strings.Repeat("z", 40)); err != nil {
		t.Fatal(err)
	}
	entries, _ := os.ReadDir(dir)
	if len(entries) != 1 {
		t.Errorf("files in the token dir: %v", entries)
	}
	if err := st.Delete(); err != nil {
		t.Fatal(err)
	}
	if tok, _ := st.Get(); tok != "" {
		t.Error("token still there after Delete")
	}
	if err := st.Delete(); err != nil {
		t.Errorf("deleting twice: %v", err)
	}
}

func TestVaultServiceWiresFileStore(t *testing.T) {
	dir := t.TempDir()
	p := &Projects{path: filepath.Join(dir, "orch", "desktop.json")}
	v := newVault(p)
	fs, ok := v.store.(*fileTokenStore)
	if !ok || filepath.Dir(fs.path) != filepath.Dir(p.path) || filepath.Base(fs.path) == "desktop.json" {
		t.Errorf("default store = %#v; want a file beside, but apart from, desktop.json", v.store)
	}
}

func TestRetryAfterIsBounded(t *testing.T) {
	for in, want := range map[string]string{"7": "7 seconds", "": "shortly", "abc": "shortly", "-3": "shortly", "999999": "shortly", "1": "1 second"} {
		if got := rateLimitErr(in).Error(); !strings.Contains(got, want) {
			t.Errorf("rateLimitErr(%q) = %q, want %q", in, got, want)
		}
	}
}
