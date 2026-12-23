package findings

import (
	"context"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/Guria-Studio/orch/internal/state"
)

// TestRedactRemovesSecretsAndPaths (#536): the old redaction replaced the
// project root and $HOME only. A report is redacted of the token shapes an
// agent's evidence most often carries before the operator previews it, so
// the preview is exactly what leaves.
func TestRedactRemovesSecretsAndPaths(t *testing.T) {
	in := strings.Join([]string{
		"root /work/client-x/app/main.go",
		"gh ghp_" + strings.Repeat("a", 36),
		"pat github_pat_" + strings.Repeat("B", 40),
		"openai sk-proj-" + strings.Repeat("c", 30),
		"anthropic sk-ant-api03-" + strings.Repeat("d", 30),
		"aws AKIAIOSFODNN7EXAMPLE",
		"slack xoxb-123456789012-abcdefghij",
		"auth: Bearer eyJhbGciOiJIUzI1NiJ9.eyJzdWIiOiIxIn0.c2lnbmF0dXJl",
		"API_KEY=hunter2hunter2",
		`"password": "s3cr3t-value"`,
		"-----BEGIN OPENSSH PRIVATE KEY-----\nAAAA\n-----END OPENSSH PRIVATE KEY-----",
	}, "\n")
	got := Redact(in, "/work/client-x")
	for _, leak := range []string{"/work/client-x", "ghp_", "github_pat_", "sk-proj-", "sk-ant-", "AKIAIOSFODNN7EXAMPLE",
		"xoxb-", "eyJhbGci", "hunter2", "s3cr3t", "AAAA"} {
		if strings.Contains(got, leak) {
			t.Errorf("redacted text still holds %q:\n%s", leak, got)
		}
	}
	if !strings.Contains(got, "<project>/app/main.go") || !strings.Contains(got, Redacted) {
		t.Errorf("redacted text = %q", got)
	}
	if Redact("orch run --max-tasks 2 failed with exit 1", "") != "orch run --max-tasks 2 failed with exit 1" {
		t.Error("ordinary text was changed")
	}
}

// Django, Flask, Rails and Stripe name their secret SECRET_KEY, not SECRET:
// both rules know it, whatever separates it from its value.
func TestRedactKnowsASecretKey(t *testing.T) {
	const value = "django-insecure-abc123def456"
	for _, name := range []string{"SECRET_KEY", "STRIPE_SECRET_KEY", "SECRET_KEY_BASE", "secretKey", "secret-key"} {
		for _, pair := range [][2]string{
			{name + "=" + value, name + "=" + Redacted},
			{name + ": " + value + " was rejected", name + ": " + Redacted + " was rejected"},
			{name + " = '" + value + "'", name + " = " + Redacted},
			{`{"` + name + `": "` + value + `"}`, `{"` + name + `": ` + Redacted + `}`},
		} {
			if got := Redact(pair[0], ""); got != pair[1] {
				t.Errorf("Redact(%q) = %q, want %q", pair[0], got, pair[1])
			}
			if got := RedactMessage(pair[0]); got != pair[1] {
				t.Errorf("RedactMessage(%q) = %q, want %q", pair[0], got, pair[1])
			}
		}
	}
	// The name alone, or a longer word that starts like it, is not a pair.
	for _, in := range []string{"set SECRET_KEY in .env, then retry", "see secret_keyring: abc123def456"} {
		if got := Redact(in, ""); got != in {
			t.Errorf("Redact(%q) = %q, want it unchanged", in, got)
		}
	}
}

// The shapes a failed command, a config file or a log line gives a credential,
// in a published report and in a message to the operator's channel.
func TestRedactKnowsTheUsualShapes(t *testing.T) {
	basic := "dXNlcjpwYXNz" + "d29yZA=="
	for _, tt := range [][2]string{
		{`password := "correct horse"`, `password := [redacted]`},
		{`if token == 'abc123def456' {`, `if token == [redacted] {`},
		{`{\"password\":\"hunter2\",\"user\":\"ana\"}`, `{\"password\":[redacted],\"user\":\"ana\"}`},
		{`{"password":"a\"b c"}`, `{"password":[redacted]}`},
		{"pwd=hunter2", "pwd=[redacted]"},
		{"API key: abc123def456", "API key: [redacted]"},
		{"mysql --password hunter2 --host db", "mysql --password [redacted] --host db"},
		{"mysql --password correcthorse failed", "mysql --password [redacted] failed"},
		{"`deploy --token abc123def456` failed", "`deploy --token [redacted]` failed"},
		{"Authorization: Basic " + basic, "Authorization: Basic [redacted]"},
		{`{"authorization":"Basic ` + basic + `"}`, `{"authorization":"Basic [redacted]"}`},
		{"curl -s -u ana:hunter2 https://api.example", "curl -s -u ana:[redacted] https://api.example"},
		{"curl --user 'ana:hunter2' https://api.example", "curl --user 'ana:[redacted]' https://api.example"},
		{"DB_PASS=hunter2", "DB_PASS=[redacted]"},
		{"MYSQL_PWD=hunter2", "MYSQL_PWD=[redacted]"},
		{"MYSQL_PWD=$hunter2", "MYSQL_PWD=[redacted]"},
		{"ENCRYPTION_KEY=abc123def456", "ENCRYPTION_KEY=[redacted]"},
		{"credentials: abc123def456", "credentials: [redacted]"},
		{"secrets=abc123def456", "secrets=[redacted]"},
		{"secrets => abc123def456", "secrets => [redacted]"},
		{"Cookie: theme=dark; X-Auth-Token: abc123def456", "Cookie: [redacted] [redacted]"},
		// A value that only starts like a token goes whole.
		{"password=AKIAABCDEFGHIJKLMNOP/hunter2", "password=[redacted]"},
		{`SECRET_KEYS=["AKIAABCDEFGHIJKLMNOP", "abc123def456"]`, "SECRET_KEYS=[redacted]"},
		{"senha: hunter2", "senha: [redacted]"},
		{"db_senha=hunter2", "db_senha=[redacted]"},
		{"contraseña: hunter2", "contraseña: [redacted]"},
		{"clone https://ana:hunter2@git.example/x failed", "clone https://ana:[redacted]@git.example/x failed"},
		{"postgres://app:s3cr3t@db:5432/app", "postgres://app:[redacted]@db:5432/app"},
		{"clone https://ana:p@ss1w0rd@git.example/x failed", "clone https://ana:[redacted]@git.example/x failed"},
		{"clone https://ana@corp.example:hunter2@git.example/x", "clone https://ana@corp.example:[redacted]@git.example/x"},
		{"Server=db;Uid=ana;Pwd=$ecret123;", "Server=db;Uid=ana;Pwd=[redacted];"},
		{"DRIVER=x;UID=ana;PWD=/hunter2;", "DRIVER=x;UID=ana;PWD=[redacted];"},
		{"PWD=$ecret123", "PWD=[redacted]"},
		{"curl -su ana:hunter2 https://api.example", "curl -su ana:[redacted] https://api.example"},
		{"curl -s \\\n  -u ana:hunter2 \\\n  https://api.example", "curl -s \\\n  -u ana:[redacted] \\\n  https://api.example"},
		{"curl -u \\\n  ana:hunter2 https://api.example", "curl -u \\\n  ana:[redacted] https://api.example"},
		{"curl -u ana:$ecret123 https://api.example", "curl -u ana:[redacted] https://api.example"},
		{"curl -u ana:$Ecret123 https://api.example", "curl -u ana:[redacted] https://api.example"},
		{"password=ab`cd1234 failed", "password=[redacted] failed"},
		{"DB_PASS=12345678", "DB_PASS=[redacted]"},
		{"deploy --token " + strings.Repeat("abcdefgh", 3) + "1", "deploy --token [redacted]"},
		{"Cookie: session=abc123def456; theme=dark", "Cookie: [redacted]"},
		{"curl -H 'Cookie: session=abc123def456' https://api.example", "curl -H 'Cookie: [redacted]' https://api.example"},
		{`{"cookie":"session=abc123def456","user":"ana"}`, `{"cookie":"[redacted]","user":"ana"}`},
		{"Set-Cookie: session=abc123def456; Path=/; HttpOnly\nHost: x", "Set-Cookie: [redacted]\nHost: x"},
		{"AccountName=ana;AccountKey=abc123def456AA==;Suffix=x", "AccountName=ana;AccountKey=[redacted];Suffix=x"},
		{"clone https://abc123def456abc123@git.example/x failed", "clone https://[redacted]@git.example/x failed"},
		{"SECRET_KEYS=abc123def456,ghi789jkl012 make", "SECRET_KEYS=[redacted] make"},
		{`API_KEYS = ["abc123def456", "ghi789jkl012"]`, `API_KEYS = [redacted]`},
		{"PASSWORDS='hunter2,hunter3'", "PASSWORDS=[redacted]"},
		{"db:\n  password: |\n    hunter2\n\n    more\n  user: ana", "db:\n  password: [redacted]\n  user: ana"},
		{"- api_key: >-\n    abc123def456\n  user: ana", "- api_key: [redacted]\n  user: ana"},
		{"env:\n  - name: DB_PASSWORD\n    value: hunter2\n  - name: PORT\n    value: 80", "env:\n  - name: DB_PASSWORD\n    value: [redacted]\n  - name: PORT\n    value: 80"},
		{`{"name":"API_TOKEN","value":"abc123def456"}`, `{"name":"API_TOKEN","value":[redacted]}`},
		{"key sk-or-v1-" + strings.Repeat("0a1b", 16), "key [redacted]"},
		{"key sk-lf-" + "1a2b3c4d-5e6f-7a8b-9c0d-1e2f3a4b5c6d", "key [redacted]"},
		{"key sk-helicone-" + "abc12de-fgh34ij-klm56no", "key [redacted]"},
	} {
		if got := Redact(tt[0], ""); got != tt[1] {
			t.Errorf("Redact(%q)\n got %q\nwant %q", tt[0], got, tt[1])
		}
		if got := RedactMessage(tt[0]); got != tt[1] {
			t.Errorf("RedactMessage(%q)\n got %q\nwant %q", tt[0], got, tt[1])
		}
	}
}

// Text that only looks like one of those shapes stays, in a report too.
func TestRedactLeavesOrdinaryText(t *testing.T) {
	t.Setenv("HOME", "/home/you")
	for _, in := range []string{
		"tests pass: 12, fail: 1",
		"max_tokens: 4000 and tokens=481200",
		"orch run --max-tokens 5 --token-file ./token",
		"docker run -u 1000:1000 app",
		"PWD=/srv/app OLDPWD=/srv",
		"Cookie: the session one is missing",
		"the cookie: a = b",
		"git clone https://ana@git.example/x and https://some-long-user-name@git.example/x",
		"https://ana2026web@git.example/x",
		"- name: DB_PASSWORD\n  valueFrom:\n    secretKeyRef: x",
		"PWD=$HOME PWD=~ PWD=/workspace/orch",
		"first_pass: 12, all_pass: true, lint_pass=ok",
		"The --token flag is ignored",
		"curl -u ana:$PASS https://api.example",
		"curl -u ana:${PASS} https://api.example",
		"mysql --password --host db",
		"set `password=`, `api_key:` or `token=` in it",
		"**Credentials:** they are read once",
		"password=*** in the log",
		"a função desenha: um quadro",
		"basic functionality is missing",
		"see http://localhost:8080/a?to=x@y.example",
		"ssh://git@github.com/o/r",
		"sk-learn-pipeline-with-a-very-long-kebab-name-here",
		"/home/youssef/x is not ours",
	} {
		if got := Redact(in, ""); got != in {
			t.Errorf("Redact(%q) = %q, want it unchanged", in, got)
		}
		if got := RedactMessage(in); got != in {
			t.Errorf("RedactMessage(%q) = %q, want it unchanged", in, got)
		}
	}
	if got, want := Redact("/home/you/a /home/you: /home/you.bak", ""), "~/a ~: ~.bak"; got != want {
		t.Errorf("Redact = %q, want %q", got, want)
	}
}

// Cleaning a text again changes nothing: a report is cleaned when it is queued
// and each time it is shown or sent.
func TestRedactTwiceIsRedactOnce(t *testing.T) {
	for _, in := range []string{
		"password=hunter2.", `it said "password: hunter2".`, "`password=hunter2`,", "(token: abc123def456)", "**token: abc123def456**",
		`{\"password\":\"hunter2\",\"user\":\"ana\"}`, "deploy --password hunter2, then", "https://ana:hunter2@git.example/x",
		"Cookie: session=abc123def456; theme=dark", "SECRET_KEYS=abc123def456,ghi789jkl012", "password: |\n  hunter2\nuser: ana",
		"name: DB_PASSWORD\nvalue: hunter2", "Authorization: Basic YWJjMTIzZGVm", "curl -u ana:hunter2 x", "password=hunter2)", "https://abc123def456abc123@git.example/x",
		`{"password":"hunter2"}`, `[{"token": "abc123def456"}] and more`, `{'password': 'hunter2'}</code>`, `f(password="hunter2")(x)`,
		"password: |", "password:\n  - hunter2", `Cookie: a="abc123def456"=hunter2`, "secrets => abc123def456",
	} {
		once := Redact(in, "")
		if !strings.Contains(once, Redacted) {
			t.Errorf("Redact(%q) = %q, want something gone", in, once)
		}
		if twice := Redact(once, ""); twice != once {
			t.Errorf("Redact(%q) = %q, and again %q", in, once, twice)
		}
	}
}

// PWD of the project itself, which Redact has just written as <project>.
func TestRedactKeepsTheProjectsPWD(t *testing.T) {
	if got, want := Redact("PWD=/work/acme/web", "/work/acme"), "PWD=<project>/web"; got != want {
		t.Errorf("Redact = %q, want %q", got, want)
	}
}

// A value is judged by its start only so far: past that it goes whole, tail
// included, and a line of pairs inside pairs costs no more than its length.
func TestRedactTakesALongValueWhole(t *testing.T) {
	long := strings.Repeat("abcdefgh", 200)
	for _, in := range []string{"token=" + long, "pwd=/" + long, "password=\"" + long + "\"", "deploy --token " + long} {
		for name, got := range map[string]string{"Redact": Redact(in, ""), "RedactMessage": RedactMessage(in)} {
			if strings.Contains(got, "abcdefgh") || !strings.HasSuffix(got, Redacted) {
				t.Errorf("%s left part of a %d character value: %.80q", name, len(long), got)
			}
		}
	}
	// Half a minute before the limit, 50 ms with it: the bound leaves room for
	// -race on a loaded machine.
	start := time.Now()
	Redact(strings.Repeat("pwd=/", 32<<10/5), "")
	RedactMessage(strings.Repeat("token:", 32<<10/6))
	if took := time.Since(start); took > 10*time.Second {
		t.Errorf("32 KB of pairs inside pairs took %v", took)
	}
}

// A published report loses the value whatever it looks like; only a message
// to the operator's own channel (RedactMessage) keeps the readable ones.
func TestRedactStaysStricterThanRedactMessage(t *testing.T) {
	for _, in := range []string{"Uid=ana;pwd=/srv/app", "deploy --token abcdefghijklmnopqrst", "needs secret: STRIPE_API_KEY in .env", "Missing API_KEY: set it in .env", "Unexpected token: '}' at src/app.ts:14"} {
		if got := Redact(in, ""); !strings.Contains(got, Redacted) {
			t.Errorf("Redact(%q) = %q, want the value gone", in, got)
		}
		if got := RedactMessage(in); got != in {
			t.Errorf("RedactMessage(%q) = %q, want it unchanged", in, got)
		}
	}
}

type fakeStore struct {
	queue  []state.QueuedFinding
	filed  []state.FiledFinding
	status map[int64]string
}

func (f *fakeStore) QueuedFindings(context.Context) ([]state.QueuedFinding, error) { return f.queue, nil }
func (f *fakeStore) SetFindingStatus(_ context.Context, id int64, status, url string) error {
	f.status[id] = status + " " + url
	return nil
}
func (f *fakeStore) RecordFiledFinding(_ context.Context, ff state.FiledFinding) error {
	f.filed = append(f.filed, ff)
	return nil
}

type fakeGitHub struct{ created []string }

func (g *fakeGitHub) CreateIssue(repo, title, body string, labels []string) (string, error) {
	g.created = append(g.created, fmt.Sprintf("%s|%s|%s|%v", repo, title, body, labels))
	return "https://github.com/Guria-Studio/orch/issues/1234", nil
}

// TestSendFilesExactlyThePreview (#536): sending files the queued title and
// body as stored — what the operator previewed — remembers the issue for
// de-duplication, and marks the row sent. A row already sent is not filed
// twice.
func TestSendFilesExactlyThePreview(t *testing.T) {
	// Queued by an orch that did not know these shapes: the preview shows them
	// cleaned by today's rules, and that is what is filed and remembered.
	const old = "deploy --token abc123def456 fails"
	old1 := &fakeStore{status: map[int64]string{}, queue: []state.QueuedFinding{
		{ID: 1, Title: old, Body: "b: " + old, Summary: "s: " + old, Status: state.FindingQueued},
		{ID: 2, Title: old, Body: old, Status: state.FindingSent},
	}}
	rows, err := Queued(context.Background(), old1)
	if err != nil || len(rows) != 2 {
		t.Fatalf("Queued = %+v, %v", rows, err)
	}
	if want := "deploy --token [redacted] fails"; rows[0].Title != want || rows[0].Body != "b: "+want || rows[0].Summary != "s: "+want {
		t.Errorf("preview = %+v", rows[0])
	}
	if rows[1].Title != old || rows[1].Body != old {
		t.Errorf("a report already sent reads %+v, want it as it was filed", rows[1])
	}
	hub := &fakeGitHub{}
	if _, err := Send(context.Background(), old1, hub, 1); err != nil {
		t.Fatal(err)
	}
	if want := Repo + "|" + rows[0].Title + "|" + rows[0].Body + "|[" + Label + "]"; len(hub.created) != 1 || hub.created[0] != want {
		t.Errorf("filed %q, want the preview %q", hub.created, want)
	}
	if len(old1.filed) != 1 || old1.filed[0].Title != rows[0].Title || old1.filed[0].Summary != rows[0].Summary {
		t.Errorf("remembered %+v, want the preview", old1.filed)
	}

	store := &fakeStore{status: map[int64]string{}, queue: []state.QueuedFinding{
		{ID: 1, Title: "t", Body: "b", Summary: "s", Status: state.FindingQueued, QueuedAt: time.Now()},
		{ID: 2, Title: "old", Body: "x", Status: state.FindingSent},
	}}
	gh := &fakeGitHub{}
	url, err := Send(context.Background(), store, gh, 1)
	if err != nil || url != "https://github.com/Guria-Studio/orch/issues/1234" {
		t.Fatalf("Send = %q, %v", url, err)
	}
	if len(gh.created) != 1 || gh.created[0] != Repo+"|t|b|["+Label+"]" {
		t.Errorf("created = %v", gh.created)
	}
	if len(store.filed) != 1 || store.filed[0].Number != 1234 || store.filed[0].Summary != "s" {
		t.Errorf("filed = %+v", store.filed)
	}
	if store.status[1] != state.FindingSent+" "+url {
		t.Errorf("status = %q", store.status[1])
	}
	if _, err := Send(context.Background(), store, gh, 2); err == nil || len(gh.created) != 1 {
		t.Errorf("a sent row was filed again (err %v)", err)
	}
}
