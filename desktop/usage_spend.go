package main

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/Guria-Studio/orch/internal/pricing"
	"github.com/Guria-Studio/orch/internal/telemetry/capture"
	_ "modernc.org/sqlite" // read-only access to OpenCode's database; pure Go, no cgo
)

// Spend of the CLIs that usually run on an API key (pay per token): they have
// no 5-hour or weekly quota, so the usage panel shows what they cost today and
// this week instead, from their own local logs, measured against a weekly
// budget the person may set. A CLI logged in with a Claude or ChatGPT
// subscription spends that account's quota, not money: it says whose.
//
// What is on disk (checked on a real machine, field names only):
//
//   - Pi: <agent dir>/sessions/<cwd>/<start>_<id>.jsonl, one JSON entry per
//     line; an assistant message is {"type":"message","id","timestamp"
//     (RFC 3339),"message":{"role":"assistant","provider","model","timestamp"
//     (Unix ms),"usage":{"input","output","cacheRead","cacheWrite",
//     "totalTokens","cost":{"input","output","cacheRead","cacheWrite",
//     "total"}}}}. The agent dir is ~/.pi/agent or $PI_CODING_AGENT_DIR; the
//     sessions, $PI_CODING_AGENT_SESSION_DIR, settings.json's sessionDir, or
//     <agent dir>/sessions. Logins: <agent dir>/auth.json, {"<provider>":
//     {"type":"oauth"|"api_key",...}}.
//   - OpenCode: $XDG_DATA_HOME/opencode (~/.local/share/opencode)/opencode.db,
//     SQLite. Table session_message (type "assistant", time_created in Unix
//     ms, data JSON {"model":{"id","providerID"},"cost","tokens":{"input",
//     "output","reasoning","cache":{"read","write"}}}); the older table
//     message has data {"role","providerID","modelID","cost","tokens"}.
//     Logins: auth.json beside it, {"<provider>":{"type":"oauth"|"api"|
//     "wellknown",...}}, and the database's credential table (integration_id,
//     method_id).
//
// Privacy: only token counts, costs, times and provider/model ids are read.
// From a login file only each entry's "type" is kept; a credential's value is
// never selected, kept, logged or returned, and no error quotes a file.
//
// The windows: "today" is since local midnight; the week is the trailing
// seven days (now minus 168 hours), like the providers' own seven-day windows.
//
// Cost: a recorded cost above zero is what was charged. A message with tokens
// and no cost is priced with internal/pricing only when its model has a row of
// its own ("provider/model", then "model"; never the table's default), and
// the result says Estimated. Tokens on a model without a price are counted but
// not priced, and CostKnown is false: no guess.

const (
	spendCurrency   = "USD"
	spendWeek       = 7 * 24 * time.Hour
	spendFileAge    = 8 * 24 * time.Hour // files untouched for longer are not opened
	spendTimeBudget = 3 * time.Second    // per source; the sources run side by side
	spendBudgetMax  = 1_000_000.0        // a weekly budget above this is a typo

	piFileCap      = 32 << 20  // the tail of a bigger session file is read
	piTotalCap     = 256 << 20 // across all of Pi's files
	authFileCap    = 1 << 20
	openCodeRowCap = 200_000

	authOAuth = "oauth"
	authAPI   = "api"
)

// SpendTotals is one window's spend.
type SpendTotals struct {
	// Cost is in Currency: recorded plus estimated, without unpriced tokens.
	Cost float64 `json:"cost"`
	// TokensIn is the input not read from or written to the prompt cache;
	// TokensCache is the cache reads plus writes; TokensOut includes reasoning.
	TokensIn    int64  `json:"tokensIn"`
	TokensOut   int64  `json:"tokensOut"`
	TokensCache int64  `json:"tokensCache"`
	Currency    string `json:"currency"`
}

// SpendBudget is a CLI's weekly budget, in Currency (always USD: every cost
// read here is in dollars).
type SpendBudget struct {
	Weekly   float64 `json:"weekly"`
	Currency string  `json:"currency"`
}

// CLISpend is one pay-per-token CLI's spend.
type CLISpend struct {
	CLI string `json:"cli"`
	// Mode is "api" (it spends money: an API key, in a login file or the
	// environment), "subscription" (logged in only with a subscription) or
	// "unknown" (no login and no usage found).
	Mode string `json:"mode"`
	// SharesQuotaWith names the CLIs whose subscription quota its logins use
	// ("claude", "codex"), sorted; empty when none. Set with either mode.
	SharesQuotaWith []string    `json:"sharesQuotaWith"`
	Today           SpendTotals `json:"today"`
	Week            SpendTotals `json:"week"`
	// TodayFrom and WeekFrom are where the windows start (RFC 3339, UTC).
	TodayFrom string `json:"todayFrom"`
	WeekFrom  string `json:"weekFrom"`
	// CostKnown is false when some of the week's tokens had neither a
	// recorded cost nor a price (UnpricedModels, as "provider/model").
	// Estimated is true when part of the cost comes from the price table.
	CostKnown      bool     `json:"costKnown"`
	Estimated      bool     `json:"estimated"`
	UnpricedModels []string `json:"unpricedModels"`
	// LastAt is the newest message in the week, any login (RFC 3339, UTC).
	LastAt string `json:"lastAt"`
	// Budget is the person's weekly budget for it; nil when none.
	Budget *SpendBudget `json:"budget"`
	// Partial: a size or time cap stopped the read; the numbers are a floor.
	Partial bool `json:"partial"`
	// Error says what could not be read; the other fields hold what could.
	// ErrorCode says it for the page to translate (coded.go).
	Error     string `json:"error"`
	ErrorCode string `json:"errorCode,omitempty"`
}

// spendRecord is one assistant message's usage, normalised.
type spendRecord struct {
	at              time.Time
	provider, model string
	in, out         int64 // in: not from or to the cache; out: with reasoning
	cacheRead       int64
	cacheWrite      int64
	cost            float64 // as recorded; 0 is "not recorded"
}

// spendRead is what one source found.
type spendRead struct {
	records []spendRecord
	auth    map[string]string // provider id -> authOAuth | authAPI
	partial bool
	err     error // our own words, never a file's content
}

// spendSource is one CLI's reader.
type spendSource struct {
	id string
	// quota maps a provider id logged in with a subscription to the CLI whose
	// quota it is.
	quota map[string]string
	read  func(home string, getenv func(string) string, since, deadline time.Time) spendRead
}

var spendSources = []spendSource{
	{id: "pi", quota: map[string]string{"anthropic": "claude", "openai": "codex", "openai-codex": "codex"}, read: readPiSpend},
	{id: "opencode", quota: map[string]string{"anthropic": "claude", "openai": "codex"}, read: readOpenCodeSpend},
}

func spendSourceByID(id string) (spendSource, bool) {
	for _, s := range spendSources {
		if s.id == id {
			return s, true
		}
	}
	return spendSource{}, false
}

// UsageSpend is bound: the spend of the pay-per-token CLIs that are connected
// and whose ring is on, each with its budget. One CLI failing to read never
// affects another.
func (p *Projects) UsageSpend() []CLISpend {
	home, err := userHomeDir()
	if err != nil {
		return []CLISpend{}
	}
	pr := p.Prefs()
	off := map[string]bool{}
	for _, id := range pr.UsageOff {
		off[id] = true
	}
	return usageSpend(home, os.Getenv, time.Now(), off, pr.SpendBudgets)
}

// usageSpend is UsageSpend's work: the detected, not switched off, spend CLIs.
func usageSpend(home string, getenv func(string) string, now time.Time, off map[string]bool, budgets map[string]SpendBudget) []CLISpend {
	var ids []string
	for _, c := range knownCLIs {
		if _, ok := spendSourceByID(c.id); !ok || off[c.id] || detectVia(home, c) == "" {
			continue
		}
		ids = append(ids, c.id)
	}
	out := readSpend(home, getenv, now, time.Now().Add(spendTimeBudget), ids)
	for i := range out {
		if b, ok := budgets[out[i].CLI]; ok && validBudget(b.Weekly) == nil && b.Weekly > 0 {
			out[i].Budget = &SpendBudget{Weekly: b.Weekly, Currency: spendCurrency}
		}
	}
	return out
}

// cliSpend is every spend source's numbers at now.
func cliSpend(home string, getenv func(string) string, now time.Time) []CLISpend {
	return cliSpendBy(home, getenv, now, time.Now().Add(spendTimeBudget))
}

// cliSpendBy is cliSpend with the (wall-clock) deadline given.
func cliSpendBy(home string, getenv func(string) string, now, deadline time.Time) []CLISpend {
	ids := make([]string, 0, len(spendSources))
	for _, s := range spendSources {
		ids = append(ids, s.id)
	}
	return readSpend(home, getenv, now, deadline, ids)
}

// readSpend reads the named sources side by side, each isolated.
func readSpend(home string, getenv func(string) string, now, deadline time.Time, ids []string) []CLISpend {
	out := make([]CLISpend, len(ids))
	var wg sync.WaitGroup
	for i, id := range ids {
		src, ok := spendSourceByID(id)
		if !ok {
			continue
		}
		wg.Add(1)
		go func() {
			defer wg.Done()
			out[i] = spendOne(src, home, getenv, now, deadline)
		}()
	}
	wg.Wait()
	return out
}

// spendOne reads one source; a panic in it is that source's error alone.
func spendOne(src spendSource, home string, getenv func(string) string, now, deadline time.Time) (s CLISpend) {
	defer func() {
		if r := recover(); r != nil {
			capture.Panic(r) // its kind and where: nothing of its value leaves
			s = summarizeSpend(src, spendRead{err: codedErr("usage.spend.logs_unreadable", "its logs could not be read")}, now)
		}
	}()
	return summarizeSpend(src, src.read(home, getenv, now.Add(-spendWeek), deadline), now)
}

var spendPrices = sync.OnceValue(func() pricing.Table { return pricing.Load("") })

// summarizeSpend turns one source's records into its card's numbers.
func summarizeSpend(src spendSource, r spendRead, now time.Time) CLISpend {
	y, m, d := now.Date()
	todayFrom := time.Date(y, m, d, 0, 0, 0, 0, now.Location())
	weekFrom := now.Add(-spendWeek)
	s := CLISpend{
		CLI: src.id, SharesQuotaWith: []string{}, UnpricedModels: []string{},
		Today: SpendTotals{Currency: spendCurrency}, Week: SpendTotals{Currency: spendCurrency},
		TodayFrom: todayFrom.UTC().Format(time.RFC3339), WeekFrom: weekFrom.UTC().Format(time.RFC3339),
		CostKnown: true, Partial: r.partial,
	}
	if r.err != nil {
		s.Error = r.err.Error()
		s.ErrorCode, _ = codeOf(r.err)
	}
	hasAPI, hasSub := false, false
	shares, unpriced := map[string]bool{}, map[string]bool{}
	for provider, kind := range r.auth {
		if kind == authOAuth {
			hasSub = true
			if c := src.quota[provider]; c != "" {
				shares[c] = true
			}
		} else {
			hasAPI = true
		}
	}
	table := spendPrices()
	var last time.Time
	for _, rec := range r.records {
		if rec.at.Before(weekFrom) {
			continue
		}
		if rec.at.After(last) {
			last = rec.at
		}
		if r.auth[rec.provider] == authOAuth {
			continue // a subscription's quota, not money
		}
		hasAPI = true
		cost, estimated, priced := priceRecord(table, rec)
		if estimated {
			s.Estimated = true
		}
		if !priced {
			s.CostKnown = false
			unpriced[rec.provider+"/"+rec.model] = true
		}
		addSpend(&s.Week, rec, cost)
		if !rec.at.Before(todayFrom) {
			addSpend(&s.Today, rec, cost)
		}
	}
	s.Today.Cost, s.Week.Cost = roundCost(s.Today.Cost), roundCost(s.Week.Cost)
	switch {
	case hasAPI:
		s.Mode = "api"
	case hasSub:
		s.Mode = "subscription"
	default:
		s.Mode = "unknown"
	}
	s.SharesQuotaWith = sortedKeys(shares)
	s.UnpricedModels = sortedKeys(unpriced)
	if !last.IsZero() {
		s.LastAt = last.UTC().Format(time.RFC3339)
	}
	return s
}

// priceRecord is a message's cost: recorded, else estimated from a price row
// of its own model; priced is false when it has tokens and neither.
func priceRecord(t pricing.Table, rec spendRecord) (cost float64, estimated, priced bool) {
	if rec.cost > 0 {
		return rec.cost, false, true
	}
	if rec.in+rec.out+rec.cacheRead+rec.cacheWrite <= 0 {
		return 0, false, true
	}
	for _, key := range []string{rec.provider + "/" + rec.model, rec.model} {
		if key == "" || key == "/" || key == "default" || !t.Has(key) {
			continue
		}
		return t.ForModel(key).Cost(pricing.Tokens{
			In:         int(rec.in + rec.cacheRead + rec.cacheWrite),
			Out:        int(rec.out),
			CacheRead:  int(rec.cacheRead),
			CacheWrite: int(rec.cacheWrite),
		}), true, true
	}
	return 0, false, false
}

func addSpend(t *SpendTotals, rec spendRecord, cost float64) {
	t.Cost += cost
	t.TokensIn += rec.in
	t.TokensOut += rec.out
	t.TokensCache += rec.cacheRead + rec.cacheWrite
}

func roundCost(c float64) float64 { return math.Round(c*1e6) / 1e6 }

func sortedKeys(m map[string]bool) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Strings(out)
	return out
}

func nonNeg(v float64) int64 {
	if v <= 0 || math.IsNaN(v) || v > math.MaxInt64/4 {
		return 0
	}
	return int64(v)
}

// readCapped reads a whole small file, refusing one above max.
func readCapped(path string, max int64) ([]byte, error) {
	f, err := os.Open(path) // #nosec G304 -- a CLI's own file under its config dir
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()
	b, err := io.ReadAll(io.LimitReader(f, max+1))
	if err != nil {
		return nil, err
	}
	if int64(len(b)) > max {
		return nil, errors.New("too big")
	}
	return b, nil
}

// readAuthKinds is a login file's provider ids and how each is logged in. Only
// each entry's "type" is decoded; the file's other values are dropped with the
// buffer. Nil when there is no file or it is not that shape.
func readAuthKinds(path string) map[string]string {
	b, err := readCapped(path, authFileCap)
	if err != nil {
		return nil
	}
	var raw map[string]json.RawMessage
	if json.Unmarshal(b, &raw) != nil {
		return nil
	}
	out := map[string]string{}
	for provider, entry := range raw {
		var e struct {
			Type string `json:"type"`
		}
		if json.Unmarshal(entry, &e) != nil {
			continue
		}
		switch strings.ToLower(e.Type) {
		case "oauth":
			out[provider] = authOAuth
		case "api", "api_key", "wellknown":
			out[provider] = authAPI
		}
	}
	return out
}

// underHome resolves "~/" against home.
func underHome(home, p string) string {
	if p == "~" {
		return home
	}
	if strings.HasPrefix(p, "~/") {
		return filepath.Join(home, p[2:])
	}
	return p
}

// piDirs are Pi's agent and sessions directories.
func piDirs(home string, getenv func(string) string) (agent, sessions string) {
	agent = underHome(home, getenv("PI_CODING_AGENT_DIR"))
	if agent == "" {
		agent = filepath.Join(home, ".pi", "agent")
	}
	if s := underHome(home, getenv("PI_CODING_AGENT_SESSION_DIR")); s != "" {
		return agent, s
	}
	if b, err := readCapped(filepath.Join(agent, "settings.json"), authFileCap); err == nil {
		var st struct {
			SessionDir string `json:"sessionDir"`
		}
		// A relative sessionDir is per working directory: not one place to read.
		if json.Unmarshal(b, &st) == nil {
			if d := underHome(home, st.SessionDir); filepath.IsAbs(d) {
				return agent, d
			}
		}
	}
	return agent, filepath.Join(agent, "sessions")
}

type piFile struct {
	path string
	mod  time.Time
}

// piSessionFiles are the .jsonl files in dir and its subdirectories (one
// level), touched since notBefore, newest first.
func piSessionFiles(dir string, notBefore time.Time) []piFile {
	var out []piFile
	var add func(d string, depth int)
	add = func(d string, depth int) {
		entries, err := os.ReadDir(d)
		if err != nil {
			return
		}
		for _, e := range entries {
			p := filepath.Join(d, e.Name())
			if e.IsDir() {
				if depth == 0 {
					add(p, 1)
				}
				continue
			}
			if !e.Type().IsRegular() || !strings.HasSuffix(e.Name(), ".jsonl") {
				continue
			}
			if info, err := e.Info(); err == nil && !info.ModTime().Before(notBefore) {
				out = append(out, piFile{p, info.ModTime()})
			}
		}
	}
	add(dir, 0)
	sort.Slice(out, func(i, j int) bool { return out[i].mod.After(out[j].mod) })
	return out
}

// piLine is the part of a Pi session entry the spend needs.
type piLine struct {
	ID        string `json:"id"`
	Timestamp string `json:"timestamp"`
	Message   *struct {
		Role      string  `json:"role"`
		Provider  string  `json:"provider"`
		Model     string  `json:"model"`
		Timestamp float64 `json:"timestamp"` // Unix ms
		Usage     *struct {
			Input      float64 `json:"input"`
			Output     float64 `json:"output"`
			CacheRead  float64 `json:"cacheRead"`
			CacheWrite float64 `json:"cacheWrite"`
			Cost       *struct {
				Total float64 `json:"total"`
			} `json:"cost"`
		} `json:"usage"`
	} `json:"message"`
}

var usageKey = []byte(`"usage"`)

func readPiSpend(home string, getenv func(string) string, since, deadline time.Time) spendRead {
	agent, sessions := piDirs(home, getenv)
	r := spendRead{auth: readAuthKinds(filepath.Join(agent, "auth.json"))}
	seen := map[string]bool{}
	var total int64
	for _, f := range piSessionFiles(sessions, since.Add(-(spendFileAge - spendWeek))) {
		if time.Now().After(deadline) || total >= piTotalCap {
			r.partial = true
			break
		}
		b, _, err := readTail(f.path, piFileCap)
		if err != nil {
			continue // unreadable: the others still count
		}
		total += int64(len(b))
		if info, err := os.Stat(f.path); err == nil && info.Size() > piFileCap {
			r.partial = true
			if i := bytes.IndexByte(b, '\n'); i >= 0 {
				b = b[i+1:] // the cut half line
			}
		}
		for len(b) > 0 {
			line := b
			if i := bytes.IndexByte(b, '\n'); i >= 0 {
				line, b = b[:i], b[i+1:]
			} else {
				b = nil
			}
			if !bytes.Contains(line, usageKey) {
				continue
			}
			var e piLine
			if json.Unmarshal(line, &e) != nil || e.Message == nil || e.Message.Usage == nil || e.Message.Role != "assistant" {
				continue
			}
			var at time.Time
			if e.Message.Timestamp > 0 {
				at = time.UnixMilli(int64(e.Message.Timestamp))
			} else if t, err := time.Parse(time.RFC3339Nano, e.Timestamp); err == nil {
				at = t
			} else {
				continue
			}
			if at.Before(since) {
				continue
			}
			key := fmt.Sprintf("%s|%d|%s|%s", e.ID, at.UnixMilli(), e.Message.Provider, e.Message.Model)
			if seen[key] {
				continue // the same message in a forked session
			}
			seen[key] = true
			u := e.Message.Usage
			rec := spendRecord{
				at: at, provider: e.Message.Provider, model: e.Message.Model,
				in: nonNeg(u.Input), out: nonNeg(u.Output), cacheRead: nonNeg(u.CacheRead), cacheWrite: nonNeg(u.CacheWrite),
			}
			if u.Cost != nil && u.Cost.Total > 0 && !math.IsInf(u.Cost.Total, 0) {
				rec.cost = u.Cost.Total
			}
			r.records = append(r.records, rec)
		}
	}
	return r
}

// sqliteURIPath escapes a path for a "file:" URI: SQLite decodes %XX, and a
// literal ? or # would start the query or the fragment.
func sqliteURIPath(p string) string {
	return strings.NewReplacer("%", "%25", "?", "%3F", "#", "%23").Replace(filepath.ToSlash(p))
}

var errOpenCodeDB = codedErr("usage.spend.db_unreadable", "its database could not be read")

func readOpenCodeSpend(home string, getenv func(string) string, since, deadline time.Time) spendRead {
	data := underHome(home, getenv("XDG_DATA_HOME"))
	if data == "" {
		data = filepath.Join(home, ".local", "share")
	}
	dir := filepath.Join(data, "opencode")
	r := spendRead{auth: readAuthKinds(filepath.Join(dir, "auth.json"))}
	path := filepath.Join(dir, "opencode.db")
	if _, err := os.Stat(path); err != nil {
		if !errors.Is(err, os.ErrNotExist) {
			r.err = errOpenCodeDB
		}
		return r
	}
	if time.Now().After(deadline) {
		r.partial = true
		return r
	}
	ctx, cancel := context.WithDeadline(context.Background(), deadline)
	defer cancel()
	// mode=ro: never written (OpenCode may be writing it: WAL, busy timeout).
	db, err := sql.Open("sqlite", "file:"+sqliteURIPath(path)+"?mode=ro&_pragma=busy_timeout(2000)&_pragma=query_only(1)")
	if err != nil {
		r.err = errOpenCodeDB
		return r
	}
	defer func() { _ = db.Close() }()
	db.SetMaxOpenConns(1)

	tables := map[string]bool{}
	rows, err := db.QueryContext(ctx, "SELECT name FROM sqlite_master WHERE type = 'table' AND name IN ('session_message', 'message', 'credential')")
	if err != nil {
		r.err = openCodeErr(ctx)
		r.partial = ctx.Err() != nil
		return r
	}
	for rows.Next() {
		var name string
		if rows.Scan(&name) == nil {
			tables[name] = true
		}
	}
	_ = rows.Close()

	if tables["credential"] {
		openCodeCredentials(ctx, db, &r)
	}
	seen := map[string]bool{}
	queries := []struct{ table, sql string }{
		{"session_message", `SELECT id, time_created,
			json_extract(data, '$.model.providerID'), json_extract(data, '$.model.id'), json_extract(data, '$.cost'),
			json_extract(data, '$.tokens.input'), json_extract(data, '$.tokens.output'), json_extract(data, '$.tokens.reasoning'),
			json_extract(data, '$.tokens.cache.read'), json_extract(data, '$.tokens.cache.write')
			FROM session_message
			WHERE type = 'assistant' AND time_created >= ? AND json_valid(data)
			ORDER BY time_created DESC LIMIT ?`},
		{"message", `SELECT id, time_created,
			json_extract(data, '$.providerID'), json_extract(data, '$.modelID'), json_extract(data, '$.cost'),
			json_extract(data, '$.tokens.input'), json_extract(data, '$.tokens.output'), json_extract(data, '$.tokens.reasoning'),
			json_extract(data, '$.tokens.cache.read'), json_extract(data, '$.tokens.cache.write')
			FROM message
			WHERE time_created >= ? AND CASE WHEN json_valid(data) THEN json_extract(data, '$.role') END = 'assistant'
			ORDER BY time_created DESC LIMIT ?`},
	}
	for _, q := range queries {
		if !tables[q.table] {
			continue
		}
		if n, err := openCodeRecords(ctx, db, q.sql, since, seen, &r); err != nil {
			r.err = openCodeErr(ctx)
			r.partial = r.partial || ctx.Err() != nil
		} else if n >= openCodeRowCap {
			r.partial = true
		}
	}
	return r
}

func openCodeErr(ctx context.Context) error {
	if ctx.Err() != nil {
		return codedErr("usage.spend.db_timeout", "its database took too long to read")
	}
	return errOpenCodeDB
}

// openCodeRecords appends one query's messages; n is how many rows came back.
func openCodeRecords(ctx context.Context, db *sql.DB, query string, since time.Time, seen map[string]bool, r *spendRead) (int, error) {
	rows, err := db.QueryContext(ctx, query, since.UnixMilli(), openCodeRowCap)
	if err != nil {
		return 0, err
	}
	defer func() { _ = rows.Close() }()
	n := 0
	for rows.Next() {
		n++
		var (
			id                                 string
			ms                                 int64
			provider, model                    sql.NullString
			cost, in, out, reason, read, write sql.NullFloat64
		)
		if rows.Scan(&id, &ms, &provider, &model, &cost, &in, &out, &reason, &read, &write) != nil || seen[id] {
			continue
		}
		seen[id] = true
		rec := spendRecord{
			at: time.UnixMilli(ms), provider: provider.String, model: model.String,
			in: nonNeg(in.Float64), out: nonNeg(out.Float64) + nonNeg(reason.Float64),
			cacheRead: nonNeg(read.Float64), cacheWrite: nonNeg(write.Float64),
		}
		if cost.Float64 > 0 && !math.IsInf(cost.Float64, 0) {
			rec.cost = cost.Float64
		}
		r.records = append(r.records, rec)
	}
	return n, rows.Err()
}

// openCodeCredentials adds the database's stored logins: the provider id and
// the method only, never the value.
func openCodeCredentials(ctx context.Context, db *sql.DB, r *spendRead) {
	rows, err := db.QueryContext(ctx, "SELECT integration_id, method_id FROM credential WHERE integration_id IS NOT NULL AND (active IS NULL OR active != 0)")
	if err != nil {
		return // an older or newer shape: auth.json still counts
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var provider string
		var method sql.NullString
		if rows.Scan(&provider, &method) != nil || provider == "" {
			continue
		}
		if r.auth == nil {
			r.auth = map[string]string{}
		}
		if _, ok := r.auth[provider]; ok {
			continue // auth.json says how; it wins
		}
		if strings.Contains(strings.ToLower(method.String), "oauth") {
			r.auth[provider] = authOAuth
		} else {
			r.auth[provider] = authAPI
		}
	}
}

// validBudget checks a weekly budget amount.
func validBudget(weekly float64) error {
	if math.IsNaN(weekly) || math.IsInf(weekly, 0) || weekly < 0 || weekly > spendBudgetMax {
		return fmt.Errorf("spend budget %v: give 0 (none) to %.0f %s a week", weekly, spendBudgetMax, spendCurrency)
	}
	return nil
}

// SetSpendBudget is bound: sets a pay-per-token CLI's weekly budget in USD; 0
// removes it. A refused one changes nothing.
func (p *Projects) SetSpendBudget(cli string, weekly float64) error {
	cli = strings.TrimSpace(cli)
	if _, ok := spendSourceByID(cli); !ok {
		ids := make([]string, 0, len(spendSources))
		for _, s := range spendSources {
			ids = append(ids, s.id)
		}
		return fmt.Errorf("spend budget: %q has none; give one of %s", cli, strings.Join(ids, ", "))
	}
	if err := validBudget(weekly); err != nil {
		return err
	}
	p.change.Lock()
	defer p.change.Unlock()
	p.mu.RLock()
	s := p.settings
	p.mu.RUnlock()
	budgets := make(map[string]SpendBudget, len(s.SpendBudgets)+1)
	for k, v := range s.SpendBudgets {
		budgets[k] = v
	}
	if weekly == 0 {
		delete(budgets, cli)
	} else {
		budgets[cli] = SpendBudget{Weekly: weekly, Currency: spendCurrency}
	}
	if len(budgets) == 0 {
		budgets = nil
	}
	s.SpendBudgets = budgets
	if err := saveSettings(p.path, s); err != nil {
		return err
	}
	p.mu.Lock()
	p.settings.SpendBudgets = budgets
	p.mu.Unlock()
	return nil
}
