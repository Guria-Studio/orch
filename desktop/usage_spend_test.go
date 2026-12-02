package main

import (
	"database/sql"
	"encoding/json"
	"fmt"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// Every fixture here is synthetic. secretMarker stands for a credential: it is
// written wherever a real auth.json keeps a token or key, and must never come
// back in anything the spend reader returns.
const secretMarker = "SECRET-MARKER-7f3a9"

// vet is a zone west of UTC, so "today" (local) and the UTC day differ.
var vet = time.FixedZone("VET", -4*3600)

// spendNow is a Wednesday morning in that zone; today starts at 04:00Z.
var spendNow = time.Date(2026, 11, 25, 10, 0, 0, 0, vet)

func approx(a, b float64) bool { return math.Abs(a-b) < 1e-9 }

func spendByCLI(t *testing.T, list []CLISpend, id string) CLISpend {
	t.Helper()
	for _, s := range list {
		if s.CLI == id {
			return s
		}
	}
	t.Fatalf("no spend for %s in %+v", id, list)
	return CLISpend{}
}

// assertNoSecret fails when the marker appears in what the reader returns.
func assertNoSecret(t *testing.T, v any) {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(b), secretMarker) {
		t.Fatalf("a secret leaked into the output: %s", b)
	}
}

// piMsg is one Pi session line for an assistant message with usage.
func piMsg(id, provider, model string, at time.Time, in, out, cacheRead, cacheWrite int, cost float64) string {
	return fmt.Sprintf(`{"type":"message","id":%q,"parentId":"p","timestamp":%q,"message":{"role":"assistant","content":[{"type":"text","text":"synthetic"}],"api":"openai-completions","provider":%q,"model":%q,"usage":{"input":%d,"output":%d,"cacheRead":%d,"cacheWrite":%d,"totalTokens":%d,"cost":{"input":0,"output":0,"cacheRead":0,"cacheWrite":0,"total":%g}},"stopReason":"stop","timestamp":%d}}`,
		id, at.UTC().Format(time.RFC3339Nano), provider, model, in, out, cacheRead, cacheWrite, in+out+cacheRead+cacheWrite, cost, at.UnixMilli()) + "\n"
}

func writeAt(t *testing.T, path, body string, mod time.Time) {
	t.Helper()
	touch(t, path, body)
	if err := os.Chmod(path, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(path, mod, mod); err != nil {
		t.Fatal(err)
	}
}

const piAuth = `{"anthropic":{"type":"oauth","refresh":"` + secretMarker + `","access":"` + secretMarker + `","expires":1},"9router":{"type":"api_key","key":"` + secretMarker + `"}}`

// Pi: recorded cost is the truth, a zero cost on a model with a price row is
// estimated, the subscription login's messages are quota (not spend), "today"
// is the local day and the week is the trailing seven days.
func TestPiSpendFromSessions(t *testing.T) {
	home := t.TempDir()
	agent := filepath.Join(home, ".pi", "agent")
	writeAt(t, filepath.Join(agent, "auth.json"), piAuth, spendNow)
	day := 24 * time.Hour
	todayLocal := time.Date(2026, 11, 25, 0, 30, 0, 0, vet) // 04:30Z
	lastNight := time.Date(2026, 11, 24, 23, 30, 0, 0, vet) // 03:30Z: same UTC day, yesterday here
	weekEdge := spendNow.Add(-7*day + time.Hour)            // inside the trailing week
	tooOld := spendNow.Add(-7*day - time.Hour)              // outside it
	s1 := `{"type":"session","version":3,"id":"s1","timestamp":"2026-11-18T00:00:00Z","cwd":"/synthetic"}` + "\n" +
		`{"type":"model_change","id":"m1","provider":"9router","modelId":"m-real","timestamp":"2026-11-18T00:00:00Z"}` + "\n" +
		piMsg("a1", "9router", "m-real", todayLocal, 1000, 200, 500, 100, 0.5) +
		piMsg("a2", "huggingface", "gpt-5", todayLocal.Add(time.Minute), 1_000_000, 0, 0, 0, 0) +
		piMsg("a3", "9router", "m-real", lastNight, 10, 10, 0, 0, 1.25) +
		piMsg("a4", "9router", "m-real", weekEdge, 10, 10, 0, 0, 2.0) +
		piMsg("a5", "9router", "m-real", tooOld, 10, 10, 0, 0, 100) +
		piMsg("a6", "anthropic", "claude-opus-5-5", todayLocal, 10, 10, 0, 0, 9) +
		`{"type":"message","message":{` + "\n" + // cut short
		"not json at all\n" +
		`{"type":"message","id":"u1","message":{"role":"user","content":"synthetic","timestamp":1}}` + "\n"
	writeAt(t, filepath.Join(agent, "sessions", "--synthetic-a--", "2026-11-18T00-00-00-000Z_s1.jsonl"), s1, spendNow)
	// A copy of a3 in a fork of the session is the same message, counted once.
	writeAt(t, filepath.Join(agent, "sessions", "--synthetic-b--", "2026-11-24T00-00-00-000Z_s2.jsonl"),
		piMsg("a3", "9router", "m-real", lastNight, 10, 10, 0, 0, 1.25), spendNow)
	// A file untouched for nine days is not opened, whatever it says.
	writeAt(t, filepath.Join(agent, "sessions", "--synthetic-a--", "2026-11-10T00-00-00-000Z_old.jsonl"),
		piMsg("z1", "9router", "m-real", todayLocal, 1, 1, 0, 0, 1000), spendNow.Add(-9*day))

	got := spendByCLI(t, cliSpend(home, noEnv, spendNow), "pi")
	assertNoSecret(t, got)
	if got.Error != "" {
		t.Fatalf("error = %q", got.Error)
	}
	if got.Mode != "api" || len(got.SharesQuotaWith) != 1 || got.SharesQuotaWith[0] != "claude" {
		t.Errorf("mode = %q, shares = %v; want api, [claude]", got.Mode, got.SharesQuotaWith)
	}
	if !approx(got.Today.Cost, 3.0) || got.Today.TokensIn != 1_001_000 || got.Today.TokensOut != 200 || got.Today.TokensCache != 600 || got.Today.Currency != "USD" {
		t.Errorf("today = %+v, want $3.00 (0.50 real + 2.50 estimated), in 1001000, out 200, cache 600", got.Today)
	}
	if !approx(got.Week.Cost, 6.25) || got.Week.TokensIn != 1_001_020 {
		t.Errorf("week = %+v, want $6.25, in 1001020", got.Week)
	}
	if !got.CostKnown || !got.Estimated || len(got.UnpricedModels) != 0 {
		t.Errorf("costKnown %v estimated %v unpriced %v; want true, true, none", got.CostKnown, got.Estimated, got.UnpricedModels)
	}
	if got.LastAt != todayLocal.Add(time.Minute).UTC().Format(time.RFC3339) {
		t.Errorf("lastAt = %q", got.LastAt)
	}
	if got.TodayFrom != time.Date(2026, 11, 25, 4, 0, 0, 0, time.UTC).Format(time.RFC3339) ||
		got.WeekFrom != spendNow.Add(-7*day).UTC().Format(time.RFC3339) {
		t.Errorf("todayFrom %q weekFrom %q", got.TodayFrom, got.WeekFrom)
	}
}

// Tokens with no recorded cost on a model with no price row are not guessed:
// the cost leaves them out and says so.
func TestSpendUnknownModelIsNotGuessed(t *testing.T) {
	home := t.TempDir()
	agent := filepath.Join(home, ".pi", "agent")
	writeAt(t, filepath.Join(agent, "sessions", "--x--", "s.jsonl"),
		piMsg("b1", "huggingface", "acme/unknown-1", spendNow.Add(-time.Hour), 5000, 500, 0, 0, 0)+
			piMsg("b2", "9router", "m-real", spendNow.Add(-time.Hour), 1, 1, 0, 0, 0.1), spendNow)
	got := spendByCLI(t, cliSpend(home, noEnv, spendNow), "pi")
	if got.CostKnown || got.Estimated || !approx(got.Today.Cost, 0.1) || got.Today.TokensIn != 5001 {
		t.Errorf("got %+v; want costKnown false, not estimated, $0.10 for the priced part, all tokens counted", got)
	}
	if len(got.UnpricedModels) != 1 || got.UnpricedModels[0] != "huggingface/acme/unknown-1" {
		t.Errorf("unpriced = %v", got.UnpricedModels)
	}
	if got.Mode != "api" {
		t.Errorf("a provider without an auth.json entry (an env key) spends money: mode = %q", got.Mode)
	}
}

// openCodeDB writes a synthetic opencode.db with the two message tables.
func openCodeDB(t *testing.T, path string, v2 [][3]any, v1 [][2]any) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", "file:"+sqliteURIPath(path))
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = db.Close() }()
	stmts := []string{
		"CREATE TABLE `session_message` (`id` text PRIMARY KEY, `session_id` text NOT NULL, `type` text NOT NULL, `seq` integer NOT NULL, `time_created` integer NOT NULL, `time_updated` integer NOT NULL, `data` text NOT NULL)",
		"CREATE INDEX `session_message_time_created_idx` ON `session_message` (`time_created`)",
		"CREATE TABLE `message` (`id` text PRIMARY KEY, `session_id` text NOT NULL, `time_created` integer NOT NULL, `time_updated` integer NOT NULL, `data` text NOT NULL)",
	}
	for _, s := range stmts {
		if _, err := db.Exec(s); err != nil {
			t.Fatal(err)
		}
	}
	for i, r := range v2 {
		at := r[1].(time.Time)
		if _, err := db.Exec("INSERT INTO session_message VALUES (?, 's', ?, ?, ?, ?, ?)", fmt.Sprintf("v2-%d", i), r[0], i, at.UnixMilli(), at.UnixMilli(), r[2]); err != nil {
			t.Fatal(err)
		}
	}
	for i, r := range v1 {
		at := r[0].(time.Time)
		if _, err := db.Exec("INSERT INTO message VALUES (?, 's', ?, ?, ?)", fmt.Sprintf("v1-%d", i), at.UnixMilli(), at.UnixMilli(), r[1]); err != nil {
			t.Fatal(err)
		}
	}
}

func ocV2(provider, model string, cost float64, in, out, reasoning, read, write int) string {
	return fmt.Sprintf(`{"agent":"build","model":{"id":%q,"providerID":%q},"cost":%g,"tokens":{"input":%d,"output":%d,"reasoning":%d,"cache":{"read":%d,"write":%d}},"time":{"created":1},"finish":"stop","error":{"message":"synthetic"}}`,
		model, provider, cost, in, out, reasoning, read, write)
}

const ocAuth = `{"anthropic":{"type":"oauth","refresh":"` + secretMarker + `","access":"` + secretMarker + `","expires":1},"deepseek":{"type":"api","key":"` + secretMarker + `"}}`

// OpenCode keeps its messages in a SQLite database (session_message, and the
// older message table); it is opened read-only, in a path with odd characters.
func TestOpenCodeSpendFromDatabase(t *testing.T) {
	home := filepath.Join(t.TempDir(), "a home ?#")
	data := filepath.Join(home, ".local", "share", "opencode")
	writeAt(t, filepath.Join(data, "auth.json"), ocAuth, spendNow)
	todayLocal := time.Date(2026, 11, 25, 0, 30, 0, 0, vet)
	lastNight := time.Date(2026, 11, 24, 23, 30, 0, 0, vet)
	dbPath := filepath.Join(data, "opencode.db")
	openCodeDB(t, dbPath, [][3]any{
		{"assistant", todayLocal, ocV2("opencode", "deepseek-v4-pro", 0, 1_000_000, 0, 0, 0, 0)}, // priced: $0.50
		{"assistant", todayLocal, ocV2("openrouter", "acme/unknown-1", 0, 100, 0, 0, 0, 0)},      // no price
		{"assistant", lastNight, ocV2("deepseek", "deepseek-chat", 0.75, 10, 100, 50, 0, 0)},
		{"assistant", todayLocal, ocV2("anthropic", "claude-opus-5-5", 3, 10, 10, 0, 0, 0)}, // the login's quota
		{"assistant", todayLocal, "{not json " + secretMarker},
		{"user", todayLocal, `{"time":{"created":1}}`},
		{"assistant", spendNow.Add(-8 * 24 * time.Hour), ocV2("deepseek", "deepseek-chat", 50, 1, 1, 0, 0, 0)},
	}, [][2]any{
		{todayLocal, `{"role":"assistant","providerID":"deepseek","modelID":"deepseek-chat","cost":0.25,"tokens":{"input":10,"output":0,"reasoning":0,"cache":{"read":5,"write":0}},"time":{"created":1}}`},
		{todayLocal, `{"role":"user","time":{"created":1}}`},
	})
	before, err := os.ReadFile(dbPath)
	if err != nil {
		t.Fatal(err)
	}

	got := spendByCLI(t, cliSpend(home, noEnv, spendNow), "opencode")
	assertNoSecret(t, got)
	if got.Error != "" {
		t.Fatalf("error = %q", got.Error)
	}
	if !approx(got.Today.Cost, 0.75) || got.Today.TokensIn != 1_000_110 || got.Today.TokensCache != 5 {
		t.Errorf("today = %+v, want $0.75 (0.50 estimated + 0.25 real), in 1000110, cache 5", got.Today)
	}
	if !approx(got.Week.Cost, 1.5) || got.Week.TokensOut != 150 {
		t.Errorf("week = %+v, want $1.50 and the reasoning tokens in the output", got.Week)
	}
	if got.CostKnown || !got.Estimated || len(got.UnpricedModels) != 1 || got.UnpricedModels[0] != "openrouter/acme/unknown-1" {
		t.Errorf("costKnown %v estimated %v unpriced %v", got.CostKnown, got.Estimated, got.UnpricedModels)
	}
	if got.Mode != "api" || len(got.SharesQuotaWith) != 1 || got.SharesQuotaWith[0] != "claude" {
		t.Errorf("mode %q shares %v", got.Mode, got.SharesQuotaWith)
	}
	after, err := os.ReadFile(dbPath)
	if err != nil || string(after) != string(before) {
		t.Error("the database was written to")
	}
}

// A CLI logged in only with a Claude or ChatGPT subscription spends quota, not
// money: it says whose, by the auth entry's type, never its value.
func TestSpendSubscriptionSharesQuota(t *testing.T) {
	home := t.TempDir()
	writeAt(t, filepath.Join(home, ".pi", "agent", "auth.json"),
		`{"openai":{"type":"oauth","access":"`+secretMarker+`","refresh":"`+secretMarker+`","expires":1}}`, spendNow)
	writeAt(t, filepath.Join(home, ".pi", "agent", "sessions", "--x--", "s.jsonl"),
		piMsg("c1", "openai", "gpt-5", spendNow.Add(-time.Hour), 100, 100, 0, 0, 0.4), spendNow)
	writeAt(t, filepath.Join(home, ".local", "share", "opencode", "auth.json"),
		`{"anthropic":{"type":"oauth","access":"`+secretMarker+`","refresh":"`+secretMarker+`","expires":1}}`, spendNow)

	all := cliSpend(home, noEnv, spendNow)
	assertNoSecret(t, all)
	pi := spendByCLI(t, all, "pi")
	if pi.Mode != "subscription" || len(pi.SharesQuotaWith) != 1 || pi.SharesQuotaWith[0] != "codex" || pi.Week.Cost != 0 || pi.Week.TokensIn != 0 {
		t.Errorf("pi = %+v; want subscription sharing codex, no API spend", pi)
	}
	if pi.LastAt == "" {
		t.Error("lastAt should still say when it last ran")
	}
	oc := spendByCLI(t, all, "opencode")
	if oc.Mode != "subscription" || len(oc.SharesQuotaWith) != 1 || oc.SharesQuotaWith[0] != "claude" || oc.Error != "" {
		t.Errorf("opencode = %+v; want subscription sharing claude, no database is no error", oc)
	}
}

// Nothing to go on is "unknown", not a guess.
func TestSpendUnknownMode(t *testing.T) {
	home := t.TempDir()
	touch(t, filepath.Join(home, ".pi", "agent", "settings.json"), "{}")
	got := spendByCLI(t, cliSpend(home, noEnv, spendNow), "pi")
	if got.Mode != "unknown" || got.SharesQuotaWith == nil || len(got.SharesQuotaWith) != 0 || got.Error != "" {
		t.Errorf("got %+v", got)
	}
}

// One CLI's broken source never blanks another's, and an error says what
// failed without quoting the file.
func TestSpendSourcesAreIsolated(t *testing.T) {
	home := t.TempDir()
	writeAt(t, filepath.Join(home, ".pi", "agent", "sessions", "--x--", "s.jsonl"),
		piMsg("d1", "9router", "m-real", spendNow.Add(-time.Hour), 1, 1, 0, 0, 0.3), spendNow)
	writeAt(t, filepath.Join(home, ".pi", "agent", "auth.json"), `{"9router":{"type":"api_key","key":"`+secretMarker+`"`, spendNow) // cut short
	data := filepath.Join(home, ".local", "share", "opencode")
	writeAt(t, filepath.Join(data, "opencode.db"), "this is not a database "+secretMarker, spendNow)
	writeAt(t, filepath.Join(data, "auth.json"), "{"+secretMarker, spendNow)

	all := cliSpend(home, noEnv, spendNow)
	assertNoSecret(t, all)
	pi := spendByCLI(t, all, "pi")
	if !approx(pi.Today.Cost, 0.3) || pi.Mode != "api" {
		t.Errorf("pi = %+v; a bad auth.json should not hide its spend", pi)
	}
	oc := spendByCLI(t, all, "opencode")
	if oc.Error == "" || oc.ErrorCode != "usage.spend.db_unreadable" {
		t.Errorf("opencode = %+v; want an error for the unreadable database, with its code", oc)
	}
}

// The reader stops at its time budget and says the numbers are partial.
func TestSpendTimeBudget(t *testing.T) {
	home := t.TempDir()
	writeAt(t, filepath.Join(home, ".pi", "agent", "sessions", "--x--", "s.jsonl"),
		piMsg("e1", "9router", "m-real", spendNow.Add(-time.Hour), 1, 1, 0, 0, 0.3), spendNow)
	got := spendByCLI(t, cliSpendBy(home, noEnv, spendNow, time.Now().Add(-time.Second)), "pi")
	if !got.Partial || got.Today.Cost != 0 {
		t.Errorf("past deadline = %+v; want partial, nothing read", got)
	}
}

// Pi's own overrides of where it keeps things are honoured.
func TestPiSpendHonoursItsEnv(t *testing.T) {
	home, agent, sessions := t.TempDir(), t.TempDir(), t.TempDir()
	writeAt(t, filepath.Join(agent, "auth.json"), `{"anthropic":{"type":"oauth","access":"`+secretMarker+`"}}`, spendNow)
	writeAt(t, filepath.Join(sessions, "--x--", "s.jsonl"),
		piMsg("f1", "9router", "m-real", spendNow.Add(-time.Hour), 1, 1, 0, 0, 0.7), spendNow)
	env := func(k string) string {
		switch k {
		case "PI_CODING_AGENT_DIR":
			return agent
		case "PI_CODING_AGENT_SESSION_DIR":
			return sessions
		}
		return ""
	}
	got := spendByCLI(t, cliSpend(home, env, spendNow), "pi")
	if !approx(got.Today.Cost, 0.7) || len(got.SharesQuotaWith) != 1 {
		t.Errorf("got %+v", got)
	}
}

// Weekly budgets: one per spend CLI, kept in desktop.json beside the rest; an
// old file has none, a refused one changes nothing, 0 removes it, and the
// Settings page's SetPrefs never drops them.
func TestSpendBudgetPrefs(t *testing.T) {
	path := filepath.Join(t.TempDir(), "desktop.json")
	if err := os.WriteFile(path, []byte(`{"projects":["~/a"],"fontSize":13,"usageOff":["codex"]}`), 0o600); err != nil {
		t.Fatal(err)
	}
	s, err := loadSettings(path)
	if err != nil || s.SpendBudgets != nil {
		t.Fatalf("old file = %+v, %v", s, err)
	}
	p := &Projects{path: path, settings: s}

	if err := p.SetSpendBudget(" pi ", 20); err != nil {
		t.Fatal(err)
	}
	if b := p.Prefs().SpendBudgets["pi"]; b.Weekly != 20 || b.Currency != "USD" {
		t.Errorf("pi budget = %+v", b)
	}
	for _, bad := range []struct {
		id string
		v  float64
	}{{"opencode", -1}, {"opencode", math.NaN()}, {"opencode", math.Inf(1)}, {"opencode", 2e6}, {"claude", 10}, {"nope", 10}} {
		if err := p.SetSpendBudget(bad.id, bad.v); err == nil {
			t.Errorf("SetSpendBudget(%q, %v) was accepted", bad.id, bad.v)
		}
	}
	if got := p.Prefs().SpendBudgets; len(got) != 1 {
		t.Errorf("refused budgets changed them to %v", got)
	}
	if err := p.SetPrefs(Prefs{FontSize: 14}); err != nil {
		t.Fatal(err)
	}
	re, err := loadSettings(path)
	if err != nil || re.SpendBudgets["pi"].Weekly != 20 || re.FontSize != 14 || len(re.Projects) != 1 {
		t.Errorf("read back %+v, %v", re, err)
	}
	if err := p.SetSpendBudget("pi", 0); err != nil {
		t.Fatal(err)
	}
	if re, _ := loadSettings(path); len(re.SpendBudgets) != 0 {
		t.Errorf("0 should remove the budget: %v", re.SpendBudgets)
	}
}

// The bound list holds the spend CLIs that are connected and on, each with its
// budget.
func TestUsageSpendListsConnectedWithBudget(t *testing.T) {
	home := t.TempDir()
	t.Setenv("PATH", t.TempDir())
	touch(t, filepath.Join(home, ".pi", "agent", "settings.json"), "{}")
	b := map[string]SpendBudget{"pi": {Weekly: 15, Currency: "USD"}}
	got := usageSpend(home, noEnv, spendNow, nil, b)
	if len(got) != 1 || got[0].CLI != "pi" || got[0].Budget == nil || got[0].Budget.Weekly != 15 {
		t.Errorf("got %+v; want pi alone (opencode is not connected) with its budget", got)
	}
	if got := usageSpend(home, noEnv, spendNow, map[string]bool{"pi": true}, b); len(got) != 0 {
		t.Errorf("a CLI switched off is read anyway: %+v", got)
	}
}
