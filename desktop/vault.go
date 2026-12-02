package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode"
	"unicode/utf8"
)

// The NSD vault: the Obsidian notes of the "Onboard NSD" site, read-only.
//
// The site (github.com/Condor-Martech/onboard-nsd, used with its owners'
// permission) is a Next.js app whose own graph is the link graph of its notes:
// node = note, edge = link. A programmatic client authenticates with
// `Authorization: Bearer <token>`; with a token the routes below are allowed,
// while /api/graph and /api/chat answer 403 (cookie sessions only). So the
// graph is rebuilt here from /api/notes, with the site's semantics (a Go port
// of src/lib/vault/graph.ts buildGraph, src/lib/ui/nucleo.ts ligarAoNucleo and
// src/lib/vault/text.ts normalizeKey, not a copy of the TypeScript):
//
//	GET /api/notes          NoteSummary[] (+ header x-indexed-at)
//	GET /api/notes/<id>     Note with its markdown content
//	GET /api/search?q&limit [{id,title,score,snippet}]
//
// Rules this file keeps: the token is sent only from Go, only over https (or
// to localhost), never follows a redirect, and is never returned, logged, put
// in an error or kept in desktop.json (token storage: vault_token.go). There
// are no write methods and no "fetch any URL" method: every request is one of
// the three routes above, on the configured host.

const (
	vaultTimeout     = 15 * time.Second
	vaultCacheFor    = time.Minute
	vaultMaxNotes    = 8 << 20
	vaultMaxNote     = 1 << 20
	vaultMaxSearch   = 256 << 10
	vaultContentCap  = 24000 // characters of a note's markdown
	vaultMaxID       = 512
	vaultMaxQuery    = 200
	vaultMaxHits     = 20
	vaultNucleoTitle = "Núcleo de Soluções Digitais"
)

// VaultStatus is what the Settings page and the graph tab say about the
// connection. It never carries the token.
type VaultStatus struct {
	Configured bool   `json:"configured"`
	URL        string `json:"url"`
	// Reachable is null until something has asked the site.
	Reachable *bool  `json:"reachable"`
	Error     string `json:"error"`
	// ErrorCode and ErrorParams say Error for the page to translate (coded.go);
	// empty when Error has no code.
	ErrorCode   string            `json:"errorCode,omitempty"`
	ErrorParams map[string]string `json:"errorParams,omitempty"`
	Notes       int               `json:"notes"`
	IndexedAt   string            `json:"indexedAt"`
}

// VaultNode is a note as a node of the graph.
type VaultNode struct {
	ID      string `json:"id"`
	Title   string `json:"title"`
	Projeto string `json:"projeto"` // "" for a loose note
	Tipo    string `json:"tipo"`    // "" when the note has none
	Estado  string `json:"estado"`
	// Degree is links + backlinks; it sizes the node.
	Degree int `json:"degree"`
}

// VaultLink is an edge. Estrutural ones are drawing only (a project's hub to
// the Núcleo), not links of a note.
type VaultLink struct {
	Source     string `json:"source"`
	Target     string `json:"target"`
	Estrutural bool   `json:"estrutural"`
}

// VaultGraph is the link graph. Stale is true when the site could not be
// reached and this is the last good copy.
type VaultGraph struct {
	Nodes     []VaultNode `json:"nodes"`
	Links     []VaultLink `json:"links"`
	IndexedAt string      `json:"indexedAt"`
	Stale     bool        `json:"stale"`
	FetchedAt string      `json:"fetchedAt"`
}

// VaultNote is one note with its markdown, cut at 24,000 characters.
type VaultNote struct {
	ID         string   `json:"id"`
	Title      string   `json:"title"`
	Projeto    string   `json:"projeto"`
	Tipo       string   `json:"tipo"`
	Estado     string   `json:"estado"`
	Atualizado string   `json:"atualizado"`
	Content    string   `json:"content"`
	Links      []string `json:"links"`
	Backlinks  []string `json:"backlinks"`
	Truncated  bool     `json:"truncated"`
}

// VaultHit is one search result.
type VaultHit struct {
	ID      string  `json:"id"`
	Title   string  `json:"title"`
	Score   float64 `json:"score"`
	Snippet string  `json:"snippet"`
}

// VaultFacet is a value of a note field and how many notes have it.
type VaultFacet struct {
	Name  string `json:"name"`
	Count int    `json:"count"`
}

// VaultFacets are the filters the graph tab offers.
type VaultFacets struct {
	Projetos []VaultFacet `json:"projetos"`
	Tipos    []VaultFacet `json:"tipos"`
	Estados  []VaultFacet `json:"estados"`
}

// apiNote is /api/notes' element and /api/notes/<id>'s body; unknown fields
// are ignored and missing optional ones are zero.
type apiNote struct {
	ID         string   `json:"id"`
	Title      string   `json:"title"`
	Projeto    *string  `json:"projeto"`
	Tipo       *string  `json:"tipo"`
	Estado     string   `json:"estado"`
	Atualizado *string  `json:"atualizado"`
	Content    string   `json:"content"`
	Links      []string `json:"links"`
	Backlinks  []string `json:"backlinks"`
}

func (n apiNote) projeto() string { return deref(n.Projeto) }
func (n apiNote) tipo() string    { return deref(n.Tipo) }
func (n apiNote) estado() string {
	if n.Estado == "" {
		return "ativo" // the site's default
	}
	return n.Estado
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// notesCache is the last good /api/notes.
type notesCache struct {
	url       string
	notes     []apiNote
	graph     VaultGraph
	indexedAt string
	fetchedAt time.Time
}

// Vault is the bound service. All of it is read-only toward the site.
type Vault struct {
	projects *Projects
	store    tokenStore
	client   *http.Client
	getenv   func(string) string
	now      func() time.Time

	fetchMu sync.Mutex // one fetch at a time: a burst of calls makes one request

	mu        sync.Mutex
	cache     *notesCache
	reachable *bool
	lastErr   error
}

var errRedirectRefused = errors.New("redirect refused")

func newVault(p *Projects) *Vault {
	return &Vault{
		projects: p,
		store:    &fileTokenStore{path: filepath.Join(filepath.Dir(p.path), "vault-token")},
		client: &http.Client{
			Timeout: vaultTimeout,
			// The token goes to the configured host and nowhere else.
			CheckRedirect: func(*http.Request, []*http.Request) error { return errRedirectRefused },
		},
		getenv: os.Getenv,
		now:    time.Now,
	}
}

// ---- configuration -------------------------------------------------------

var errVaultNotConfigured = codedErr("vault.not_configured", "the vault is not configured: add its address and token in Settings")

// cleanVaultURL is raw as a vault base address: https, or http only for
// localhost; no credentials, query or fragment; no trailing slash.
func cleanVaultURL(raw string) (string, error) {
	raw = strings.TrimSpace(raw)
	errHTTPS := codedErr("vault.https_required", "the vault address must be an https address (http is only allowed for localhost)")
	if raw == "" || strings.ContainsFunc(raw, unicode.IsSpace) || strings.ContainsAny(raw, "?#\\") {
		return "", codedErr("vault.address_chars", "the vault address is not valid: no spaces, query or fragment")
	}
	if _, err := cleanBrowserURL(raw, false); err != nil {
		if strings.HasPrefix(strings.ToLower(raw), "http") {
			return "", fmt.Errorf("the vault address is not valid: %w", err)
		}
		return "", errHTTPS
	}
	u, err := url.Parse(raw)
	if err != nil {
		return "", errHTTPS
	}
	switch u.Scheme {
	case "https":
	case "http":
		switch u.Hostname() {
		case "localhost", "127.0.0.1", "::1":
		default:
			return "", errHTTPS
		}
	default:
		return "", errHTTPS
	}
	return u.Scheme + "://" + u.Host + strings.TrimRight(u.EscapedPath(), "/"), nil
}

// config is the address and token in use: what Settings saved, else the
// NSD_URL / NSD_TOKEN environment.
func (v *Vault) config() (base, token string, err error) {
	raw := v.projects.Prefs().VaultURL
	if raw == "" {
		raw = strings.TrimSpace(v.getenv("NSD_URL"))
	}
	if raw == "" {
		return "", "", errVaultNotConfigured
	}
	base, err = cleanVaultURL(raw)
	if err != nil {
		return "", "", err
	}
	if t, gerr := v.store.Get(); gerr == nil && t != "" {
		token = t
	} else if e := strings.TrimSpace(v.getenv("NSD_TOKEN")); e != "" {
		token = e
	}
	if token == "" {
		return base, "", errVaultNotConfigured
	}
	if checkVaultToken(token) != nil {
		return base, "", codedErr("vault.saved_token_invalid", "the saved token is not valid: save it again in Settings")
	}
	return base, token, nil
}

// checkVaultToken refuses what cannot be a bearer token: printable ASCII,
// 32 to 512 characters, no whitespace. Its message never repeats the token.
func checkVaultToken(t string) error {
	if len(t) < 32 || len(t) > 512 {
		return codedErr("vault.token_length", "the token must be 32 to 512 characters")
	}
	for i := 0; i < len(t); i++ {
		if t[i] <= 0x20 || t[i] >= 0x7f {
			return codedErr("vault.token_chars", "the token must be printable ASCII with no spaces")
		}
	}
	return nil
}

// SetVaultURL is bound: the vault's base address ("" clears it).
func (v *Vault) SetVaultURL(raw string) error {
	clean := ""
	if strings.TrimSpace(raw) != "" {
		c, err := cleanVaultURL(raw)
		if err != nil {
			return err
		}
		clean = c
	}
	p := v.projects
	p.change.Lock()
	defer p.change.Unlock()
	p.mu.Lock()
	p.settings.Prefs.VaultURL = clean
	s := p.settings
	p.mu.Unlock()
	if err := saveSettings(p.path, s); err != nil {
		return err
	}
	v.forget()
	return nil
}

// SetVaultToken is bound: saves the token on this machine. There is no way
// to read it back.
func (v *Vault) SetVaultToken(token string) error {
	token = strings.TrimSpace(token)
	if err := checkVaultToken(token); err != nil {
		return err
	}
	if err := v.store.Set(token); err != nil {
		return fmt.Errorf("could not save the token: %w", err)
	}
	v.forget()
	return nil
}

// ClearVaultToken is bound: removes the saved token.
func (v *Vault) ClearVaultToken() error {
	if err := v.store.Delete(); err != nil {
		return fmt.Errorf("could not remove the token: %w", err)
	}
	v.forget()
	return nil
}

// HasVaultToken is bound: whether a token is saved (not the environment's).
func (v *Vault) HasVaultToken() bool {
	t, err := v.store.Get()
	return err == nil && t != ""
}

// forget drops what was learned under the old address or token.
func (v *Vault) forget() {
	v.mu.Lock()
	v.cache, v.reachable, v.lastErr = nil, nil, nil
	v.mu.Unlock()
}

// ---- requests ------------------------------------------------------------

var errVaultNotFound = codedErr("vault.note_not_found", "note not found")

func rateLimitErr(retryAfter string) error {
	n, err := strconv.Atoi(strings.TrimSpace(retryAfter))
	switch {
	case err != nil || n < 1 || n > 3600:
		return codedErr("vault.rate_limited", "the vault is rate limiting this app (429): try again shortly")
	case n == 1:
		return codedErr("vault.rate_limited_for", "the vault is rate limiting this app (429): try again in 1 second", "seconds", "1")
	}
	return codedErr("vault.rate_limited_for", fmt.Sprintf("the vault is rate limiting this app (429): try again in %d seconds", n), "seconds", strconv.Itoa(n))
}

// get does one GET of an already escaped path on the configured host and
// returns the body, capped at max. Every error is a human sentence with no
// token and no piece of the response.
func (v *Vault) get(path string, query url.Values, max int64) ([]byte, http.Header, error) {
	base, token, err := v.config()
	if err != nil {
		return nil, nil, err
	}
	target := base + path
	if len(query) > 0 {
		target += "?" + query.Encode()
	}
	ctx, cancel := context.WithTimeout(context.Background(), vaultTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, target, nil)
	if err != nil {
		return nil, nil, codedErr("vault.address_invalid", "the vault address is not valid")
	}
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("User-Agent", "orch-desktop")
	resp, err := v.client.Do(req)
	if err != nil {
		var ne net.Error
		switch {
		case errors.Is(err, errRedirectRefused):
			return nil, nil, codedErr("vault.redirect_refused", "the vault tried to redirect the request; redirects are refused")
		case errors.Is(err, context.DeadlineExceeded) || (errors.As(err, &ne) && ne.Timeout()):
			return nil, nil, codedErr("vault.timeout", "the vault did not answer in time")
		}
		return nil, nil, codedErr("vault.unreachable", "could not reach the vault (network error)")
	}
	defer func() { _ = resp.Body.Close() }()
	switch {
	case resp.StatusCode == http.StatusUnauthorized:
		return nil, nil, codedErr("vault.unauthorized", "the vault rejected the token (401): save a new one in Settings")
	case resp.StatusCode == http.StatusForbidden:
		return nil, nil, codedErr("vault.forbidden", "this route is not allowed for this token (403)")
	case resp.StatusCode == http.StatusNotFound:
		return nil, nil, errVaultNotFound
	case resp.StatusCode == http.StatusTooManyRequests:
		return nil, nil, rateLimitErr(resp.Header.Get("Retry-After"))
	case resp.StatusCode < 200 || resp.StatusCode > 299:
		return nil, nil, codedErr("vault.http_error", fmt.Sprintf("the vault answered with an error (%d)", resp.StatusCode), "status", strconv.Itoa(resp.StatusCode))
	}
	b, err := io.ReadAll(io.LimitReader(resp.Body, max+1))
	if err != nil {
		return nil, nil, codedErr("vault.answer_unreadable", "could not read the vault's answer")
	}
	if int64(len(b)) > max {
		return nil, nil, codedErr("vault.answer_too_large", "the vault's answer is too large")
	}
	return b, resp.Header, nil
}

// notes is the cached /api/notes, refetched when older than a minute or when
// refresh is set. allowStale serves the last good copy (marked stale) when the
// site cannot be reached. One caller fetches at a time, so a burst of calls
// makes one request.
func (v *Vault) notes(refresh, allowStale bool) (*notesCache, bool, error) {
	v.fetchMu.Lock()
	defer v.fetchMu.Unlock()
	base, _, cfgErr := v.config()
	v.mu.Lock()
	c := v.cache
	v.mu.Unlock()
	if c != nil && c.url != base {
		c = nil
	}
	if cfgErr == nil && c != nil && !refresh && v.now().Sub(c.fetchedAt) < vaultCacheFor {
		return c, false, nil
	}
	var fresh *notesCache
	err := cfgErr
	if err == nil {
		fresh, err = v.fetchNotes(base)
	}
	v.mu.Lock()
	defer v.mu.Unlock()
	if err != nil {
		ok := false
		v.reachable, v.lastErr = &ok, err
		if errors.Is(err, errVaultNotConfigured) {
			v.reachable = nil
		}
		if allowStale && c != nil && cfgErr == nil {
			return c, true, nil
		}
		return nil, false, err
	}
	ok := true
	v.reachable, v.lastErr = &ok, nil
	v.cache = fresh
	return fresh, false, nil
}

func (v *Vault) fetchNotes(base string) (*notesCache, error) {
	b, hdr, err := v.get("/api/notes", nil, vaultMaxNotes)
	if err != nil {
		return nil, err
	}
	var notes []apiNote
	if json.Unmarshal(b, &notes) != nil {
		return nil, codedErr("vault.notes_unexpected", "the vault's notes list is not what was expected")
	}
	at := v.now()
	c := &notesCache{url: base, notes: notes, indexedAt: hdr.Get("x-indexed-at"), fetchedAt: at}
	c.graph = buildVaultGraph(notes)
	c.graph.IndexedAt = c.indexedAt
	c.graph.FetchedAt = at.UTC().Format(time.RFC3339)
	return c, nil
}

// ---- bound methods -------------------------------------------------------

// Status is bound: what is known, with no request.
func (v *Vault) Status() VaultStatus {
	base, _, err := v.config()
	st := VaultStatus{Configured: err == nil, URL: base}
	v.mu.Lock()
	defer v.mu.Unlock()
	if st.Configured {
		st.Reachable = v.reachable
		st.setError(v.lastErr)
	} else if err != nil && !errors.Is(err, errVaultNotConfigured) {
		st.setError(err)
	}
	if v.cache != nil && v.cache.url == base {
		st.Notes, st.IndexedAt = len(v.cache.notes), v.cache.indexedAt
	}
	return st
}

// Check is bound: one request to confirm the address and token work, and why
// not when they do not.
func (v *Vault) Check() VaultStatus {
	_, _, err := v.notes(true, false)
	st := v.Status()
	if err != nil {
		ok := false
		if !errors.Is(err, errVaultNotConfigured) {
			st.Reachable = &ok
		}
		st.setError(err)
	}
	return st
}

// setError puts err's text and, when it has one, its code on st; nil clears.
func (st *VaultStatus) setError(err error) {
	st.Error, st.ErrorCode, st.ErrorParams = "", "", nil
	if err != nil {
		st.Error = err.Error()
		st.ErrorCode, st.ErrorParams = codeOf(err)
	}
}

// Graph is bound: the link graph of the notes, from a minute-old cache unless
// refresh is set; when the site is down, the last good graph marked stale.
func (v *Vault) Graph(refresh bool) (VaultGraph, error) {
	c, stale, err := v.notes(refresh, true)
	if err != nil {
		return VaultGraph{}, err
	}
	g := c.graph
	g.Stale = stale
	return g, nil
}

// Facets is bound: the projetos, tipos and estados of the notes, with counts.
func (v *Vault) Facets() (VaultFacets, error) {
	c, _, err := v.notes(false, true)
	if err != nil {
		return VaultFacets{}, err
	}
	proj, tipo, estado := map[string]int{}, map[string]int{}, map[string]int{}
	for _, n := range c.notes {
		if p := n.projeto(); p != "" {
			proj[p]++
		}
		if t := n.tipo(); t != "" {
			tipo[t]++
		}
		estado[n.estado()]++
	}
	return VaultFacets{Projetos: facetList(proj), Tipos: facetList(tipo), Estados: facetList(estado)}, nil
}

func facetList(m map[string]int) []VaultFacet {
	out := make([]VaultFacet, 0, len(m))
	for k, n := range m {
		out = append(out, VaultFacet{Name: k, Count: n})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Count != out[j].Count {
			return out[i].Count > out[j].Count
		}
		return out[i].Name < out[j].Name
	})
	return out
}

// MatchNote is bound: the ids of the notes whose title or id is exactly label
// once case, accents and spacing are ignored; it links a task to a node.
func (v *Vault) MatchNote(label string) ([]string, error) {
	key := normalizeKey(label)
	out := []string{}
	if key == "" {
		return out, nil
	}
	c, _, err := v.notes(false, true)
	if err != nil {
		return nil, err
	}
	for _, n := range c.notes {
		if normalizeKey(n.ID) == key || normalizeKey(n.Title) == key {
			out = append(out, n.ID)
		}
	}
	return out, nil
}

// checkNoteID refuses an id that is not a note's path inside the vault.
func checkNoteID(id string) error {
	bad := errors.New("not a note id")
	if id == "" || strings.TrimSpace(id) == "" || len(id) > vaultMaxID || !utf8.ValidString(id) {
		return bad
	}
	if strings.HasPrefix(id, "/") || strings.ContainsAny(id, "?#\\") {
		return bad
	}
	for _, r := range id {
		if r < 0x20 || r == 0x7f {
			return bad
		}
	}
	for _, seg := range strings.Split(id, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return bad
		}
	}
	return nil
}

// Note is bound: one note with its markdown (cut at 24,000 characters).
func (v *Vault) Note(id string) (VaultNote, error) {
	if err := checkNoteID(id); err != nil {
		return VaultNote{}, fmt.Errorf("%q is %w", truncateRunes(id, 40), err)
	}
	segs := strings.Split(id, "/")
	for i, s := range segs {
		segs[i] = url.PathEscape(s)
	}
	b, _, err := v.get("/api/notes/"+strings.Join(segs, "/"), nil, vaultMaxNote)
	if err != nil {
		return VaultNote{}, err
	}
	var n apiNote
	if json.Unmarshal(b, &n) != nil {
		return VaultNote{}, codedErr("vault.note_unexpected", "the vault's note is not what was expected")
	}
	out := VaultNote{ID: n.ID, Title: n.Title, Projeto: n.projeto(), Tipo: n.tipo(), Estado: n.estado(),
		Atualizado: deref(n.Atualizado), Content: n.Content, Links: nonNil(n.Links), Backlinks: nonNil(n.Backlinks)}
	if utf8.RuneCountInString(out.Content) > vaultContentCap {
		out.Content, out.Truncated = truncateRunes(out.Content, vaultContentCap), true
	}
	return out, nil
}

func nonNil(l []string) []string {
	if l == nil {
		return []string{}
	}
	return l
}

func truncateRunes(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

// Search is bound: the site's own ranked search, 1 to 20 hits.
func (v *Vault) Search(q string, limit int) ([]VaultHit, error) {
	q = truncateRunes(strings.TrimSpace(q), vaultMaxQuery)
	if q == "" {
		return []VaultHit{}, nil
	}
	limit = min(max(limit, 1), vaultMaxHits)
	b, _, err := v.get("/api/search", url.Values{"q": {q}, "limit": {strconv.Itoa(limit)}}, vaultMaxSearch)
	if err != nil {
		return nil, err
	}
	var hits []VaultHit
	if json.Unmarshal(b, &hits) != nil {
		return nil, errors.New("the vault's search answer is not what was expected")
	}
	if hits == nil {
		hits = []VaultHit{}
	}
	return hits, nil
}

// ---- the graph -----------------------------------------------------------

// buildVaultGraph is the site's graph: a node per note (degree = links +
// backlinks), one edge per pair of linked notes however many directions
// (buildGraph), then ligarAoNucleo's structural edges. Unlike the site's
// indexer, which only emits resolved links, this also drops a link to a note
// that is not in the list and a note's link to itself, so no edge dangles.
func buildVaultGraph(notes []apiNote) VaultGraph {
	g := VaultGraph{Nodes: make([]VaultNode, 0, len(notes)), Links: []VaultLink{}}
	byID := make(map[string]apiNote, len(notes))
	for _, n := range notes {
		byID[n.ID] = n
		g.Nodes = append(g.Nodes, VaultNode{ID: n.ID, Title: n.Title, Projeto: n.projeto(), Tipo: n.tipo(),
			Estado: n.estado(), Degree: len(n.Links) + len(n.Backlinks)})
	}
	type pair struct{ a, b string }
	seen := map[pair]bool{}
	for _, n := range notes {
		for _, t := range n.Links {
			if _, ok := byID[t]; !ok || t == n.ID {
				continue
			}
			k := pair{n.ID, t}
			if t < n.ID {
				k = pair{t, n.ID}
			}
			if seen[k] {
				continue
			}
			seen[k] = true
			g.Links = append(g.Links, VaultLink{Source: n.ID, Target: t})
		}
	}
	// ligarAoNucleo: the hub (tipo "projeto") of every other project gets a
	// structural edge to the Núcleo's own hub unless they are already linked.
	// The Núcleo is the first projeto note titled "Núcleo de Soluções Digitais".
	centre := -1
	for i, n := range g.Nodes {
		if n.Tipo == "projeto" && normalizeKey(n.Title) == normalizeKey(vaultNucleoTitle) {
			centre = i
			break
		}
	}
	if centre < 0 {
		return g
	}
	c := g.Nodes[centre]
	linked := map[string]bool{}
	for _, l := range g.Links {
		switch c.ID {
		case l.Source:
			linked[l.Target] = true
		case l.Target:
			linked[l.Source] = true
		}
	}
	for _, n := range g.Nodes {
		if n.Tipo == "projeto" && n.ID != c.ID && n.Projeto != c.Projeto && !linked[n.ID] {
			g.Links = append(g.Links, VaultLink{Source: n.ID, Target: c.ID, Estrutural: true})
		}
	}
	return g
}

// accentBases maps each letter that has a canonical decomposition (so NFD
// would split it) to the accented lower-case forms Latin text uses; the
// site's normalizeKey strips exactly those marks. Letters with none (ß, đ, ł,
// ø, æ) stay as they are, as under NFD.
var accentBases = map[rune]string{
	'a': "àáâãäåāăą", 'c': "çćĉċč", 'd': "ď", 'e': "èéêëēĕėęě", 'g': "ĝğġģ", 'h': "ĥ",
	'i': "ìíîïĩīĭį", 'j': "ĵ", 'k': "ķ", 'l': "ĺļľ", 'n': "ñńņňǹ", 'o': "òóôõöōŏő",
	'r': "ŕŗř", 's': "śŝşš", 't': "ţť", 'u': "ùúûüũūŭůűų", 'w': "ŵ", 'y': "ýÿŷ", 'z': "źżž",
}

var accentFold = func() map[rune]rune {
	m := map[rune]rune{}
	for base, accented := range accentBases {
		for _, r := range accented {
			m[r] = base
		}
	}
	return m
}()

// normalizeKey is the site's comparison key (src/lib/vault/text.ts): no
// accents, lower case, runs of whitespace collapsed to one space, trimmed.
func normalizeKey(s string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(s) {
		if unicode.Is(unicode.Mn, r) {
			continue // a combining mark of an already decomposed text
		}
		if f, ok := accentFold[r]; ok {
			r = f
		}
		b.WriteRune(r)
	}
	return strings.Join(strings.Fields(b.String()), " ")
}
