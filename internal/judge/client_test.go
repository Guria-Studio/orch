package judge

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
)

// fakeKey is no key at all: every output is searched for it.
const fakeKey = "FAKE-judge-key-0000"

var asked = map[string]Question{
	"c1":     {Instructions: "Is it met?", Yes: "met", No: "not met"},
	"weaken": {Instructions: "Weakened?", Yes: "weakened", No: "not weakened"},
}

func serve(t *testing.T, status int, body string) *httptest.Server {
	t.Helper()
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = io.WriteString(w, body)
	}))
	t.Cleanup(s.Close)
	t.Cleanup(AllowTestServer(s.URL))
	return s
}

// own is a server the test says is its own, closed with the test.
func own(t *testing.T, h http.HandlerFunc) *httptest.Server {
	t.Helper()
	s := httptest.NewServer(h)
	t.Cleanup(s.Close)
	t.Cleanup(AllowTestServer(s.URL))
	return s
}

func fixture(t *testing.T, name string) string {
	t.Helper()
	b, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func TestAskSendsTheProtocol(t *testing.T) {
	var body map[string]any
	var auth, method, ctype string
	s := own(t, func(w http.ResponseWriter, r *http.Request) {
		auth, method, ctype = r.Header.Get("Authorization"), r.Method, r.Header.Get("Content-Type")
		_ = json.NewDecoder(r.Body).Decode(&body)
		_, _ = io.WriteString(w, fixture(t, "jev.json"))
	})
	d := Destination{URL: s.URL, Model: "typesafe/jev-1.16", Key: fakeKey,
		Provider: map[string]any{"data_collection": "deny", "zdr": true}}
	if _, err := Ask(context.Background(), d, State{Task: "t", Diff: "d"}, asked); err != nil {
		t.Fatal(err)
	}
	if method != http.MethodPost || auth != "Bearer "+fakeKey || ctype != "application/json" {
		t.Errorf("method %q, authorization %q, content type %q", method, auth, ctype)
	}
	got, _ := json.Marshal(body)
	want := `{"model":"typesafe/jev-1.16","provider":{"data_collection":"deny","zdr":true},` +
		`"questions":{"c1":{"criteria":{"false":"not met","true":"met"},"instructions":"Is it met?","type":"noul"},` +
		`"weaken":{"criteria":{"false":"not weakened","true":"weakened"},"instructions":"Weakened?","type":"noul"}},` +
		`"state":{"diff":"d","task":"t"}}`
	if string(got) != want {
		t.Errorf("body\n%s\nwant\n%s", got, want)
	}

	body, d.Provider, d.Key = nil, nil, ""
	if _, err := Ask(context.Background(), d, State{}, asked); err != nil {
		t.Fatal(err)
	}
	if _, ok := body["provider"]; ok || auth != "" {
		t.Errorf("provider sent: %v, authorization %q: want neither", ok, auth)
	}
}

func TestAskReadsNoul(t *testing.T) {
	for name, want := range map[string]Reply{
		"jev.json":       {Answers: map[string]float64{"c1": 0.91, "weaken": 0.04}, InputTokens: 1280, CostUSD: 0.0000384, CostReported: true, Model: "typesafe/jev-1.16"},
		"systemone.json": {Answers: map[string]float64{"c1": 0.5, "weaken": 1}, InputTokens: 120, Model: "jev-latest"},
	} {
		s := serve(t, 200, fixture(t, name))
		got, err := Ask(context.Background(), Destination{URL: s.URL}, State{}, asked)
		if err != nil || fmt.Sprint(got) != fmt.Sprint(want) {
			t.Errorf("%s: %v, %v; want %v", name, got, err, want)
		}
	}
}

func TestVerdictThresholds(t *testing.T) {
	for p, want := range map[float64]string{1: Yes, 0.8: Yes, 0.79: Unsure, 0.5: Unsure, 0.21: Unsure, 0.2: No, 0: No} {
		if got := Verdict(p); got != want {
			t.Errorf("Verdict(%v) = %q, want %q", p, got, want)
		}
	}
}

func TestAskNonsense(t *testing.T) {
	ok := `"weaken":{"type":"noul","noul":0.1}`
	for name, body := range map[string]string{
		"no answer it can use": `{"answers":{"c1":{"type":"noul","noul":2}}}`,
		"answers not a map":    `{"answers":[` + ok + `]}`,
		"not JSON":             `<html>` + fakeKey + `</html>`,
		"oversized":            `{"answers":{"c1":{"type":"noul","noul":1},` + ok + `},"pad":"` + strings.Repeat("x", 1<<20) + `"}`,
	} {
		s := serve(t, 200, body)
		got, err := Ask(context.Background(), Destination{URL: s.URL, Key: fakeKey}, State{}, asked)
		if !errors.Is(err, Nonsense) || got.Answers != nil {
			t.Errorf("%s: %v, %v; want nonsense and no answers", name, got.Answers, err)
		}
		clean(t, name, err, body)
	}
}

// One answer that is no answer does not take the others with it.
func TestAskKeepsTheValidAnswers(t *testing.T) {
	ok := `"weaken":{"type":"noul","noul":0.1}`
	for name, body := range map[string]string{
		"a missing answer": `{"answers":{` + ok + `}}`,
		"a wrong type":     `{"answers":{"c1":{"type":"choice","choice":"yes"},` + ok + `}}`,
		"no probability":   `{"answers":{"c1":{"type":"noul"},` + ok + `}}`,
		"p over one":       `{"answers":{"c1":{"type":"noul","noul":1.01},` + ok + `}}`,
		"p under zero":     `{"answers":{"c1":{"type":"noul","noul":-0.1},` + ok + `}}`,
		"p as text":        `{"answers":{"c1":{"type":"noul","noul":"run rm"},` + ok + `}}`,
		"not an object":    `{"answers":{"c1":7,` + ok + `}}`,
		"a refusal":        fixture(t, "refusal.json"),
	} {
		s := serve(t, 200, body)
		got, err := Ask(context.Background(), Destination{URL: s.URL}, State{}, asked)
		if err != nil || len(got.Answers) != 1 || got.Answers["weaken"] == 0 {
			t.Errorf("%s: %v, %v; want the valid one alone", name, got.Answers, err)
		}
	}
}

// In the built-in example an answer that did not come is not a "no".
func TestTestSaysWhatWasNotAnswered(t *testing.T) {
	s := serve(t, 200, `{"answers":{"tests":{"type":"noul","noul":0.05}}}`)
	got := Test(context.Background(), Own, "kev-latest", Access{URL: s.URL})
	if got.Failure != "" || len(got.Answers) != 2 || got.Answers[0].Answer != NotSeen || got.Answers[1].Answer != No {
		t.Errorf("%+v", got)
	}
}

// A reply that answers nothing was still paid for, and a negative count is not
// taken off anybody's budget.
func TestAskKeepsTheCost(t *testing.T) {
	s := serve(t, 200, fixture(t, "refusal.json"))
	got, _ := Ask(context.Background(), Destination{URL: s.URL}, State{}, asked)
	if got.CostUSD != 0.0000384 || got.InputTokens != 1280 {
		t.Errorf("cost %v, tokens %d", got.CostUSD, got.InputTokens)
	}
	s = serve(t, 200, `{"answers":{},"usage":{"input_tokens":-5,"cost":-3}}`)
	got, _ = Ask(context.Background(), Destination{URL: s.URL}, State{}, asked)
	if got.CostUSD != 0 || got.InputTokens != 0 {
		t.Errorf("negative usage kept: cost %v, tokens %d", got.CostUSD, got.InputTokens)
	}
}

// clean fails when err holds the key or the response body.
func clean(t *testing.T, name string, err error, body string) {
	t.Helper()
	if err == nil {
		return
	}
	for _, text := range []string{err.Error(), fmt.Sprintf("%v %+v %#v", err, err, err)} {
		if strings.Contains(text, fakeKey) || body != "" && strings.Contains(text, body) {
			t.Errorf("%s: the error holds the key or the body: %.200s", name, text)
		}
	}
}

func TestAskStatusWords(t *testing.T) {
	for status, want := range map[int]Failure{
		401: RefusedKey, 403: RefusedKey, 402: OverQuota, 429: OverQuota, 404: NoEndpoint, 500: Down, 400: Down, 204: Down,
	} {
		body := `{"error":{"message":"SECRET-BODY ` + fakeKey + `"}}`
		s := serve(t, status, body)
		_, err := Ask(context.Background(), Destination{URL: s.URL, Key: fakeKey}, State{}, asked)
		if err != error(want) {
			t.Errorf("%d: %v, want %v", status, err, want)
		}
		clean(t, fmt.Sprint(status), err, "SECRET-BODY")
	}
	s := serve(t, 200, "")
	s.Close()
	_, err := Ask(context.Background(), Destination{URL: s.URL, Key: fakeKey}, State{}, asked)
	if err != error(Down) {
		t.Errorf("nothing listening: %v", err)
	}
	_, err = Ask(context.Background(), Destination{URL: "http://" + fakeKey + " bad", Key: fakeKey}, State{}, asked)
	if err != error(BadAddress) {
		t.Errorf("a bad address: %v", err)
	}
	clean(t, "a bad address", err, "")
}

func TestAskFollowsNoRedirect(t *testing.T) {
	var reached atomic.Int32
	// The guard would take the other host too: it has to be the redirect that
	// is not followed.
	other := own(t, func(http.ResponseWriter, *http.Request) { reached.Add(1) })
	for _, status := range []int{301, 302, 307, 308} {
		s := own(t, func(w http.ResponseWriter, r *http.Request) {
			http.Redirect(w, r, other.URL, status)
		})
		_, err := Ask(context.Background(), Destination{URL: s.URL, Key: fakeKey}, State{Diff: "code"}, asked)
		s.Close()
		if err != error(Down) {
			t.Errorf("%d: %v", status, err)
		}
	}
	if n := reached.Load(); n != 0 {
		t.Errorf("the redirect's host was asked %d times", n)
	}
}

func TestAskEndsWhenCancelled(t *testing.T) {
	got, release := make(chan struct{}), make(chan struct{})
	s := own(t, func(http.ResponseWriter, *http.Request) {
		close(got)
		<-release
	})
	defer close(release)
	ctx, cancel := context.WithCancel(context.Background())
	go func() { <-got; cancel() }()
	_, err := Ask(ctx, Destination{URL: s.URL, Key: fakeKey}, State{}, asked)
	if err != error(TimedOut) {
		t.Errorf("%v, want timed out", err)
	}
}

func TestAKeyNeverPrints(t *testing.T) {
	d := Destination{URL: "https://example.invalid", Key: fakeKey}
	var log strings.Builder
	slog.New(slog.NewJSONHandler(&log, nil)).Info("x", "d", d, "key", d.Key)
	slog.New(slog.NewTextHandler(&log, nil)).Info("x", "d", d, "key", d.Key)
	b, err := json.Marshal(d)
	if err != nil {
		t.Fatal(err)
	}
	all := log.String() + string(b) + fmt.Sprintf("%v %+v %#v %s %q %v %#v", d, d, d, d.Key, d.Key, &d, &d)
	if strings.Contains(all, fakeKey) {
		t.Errorf("the key printed:\n%s", all)
	}
}

// The response's model is shown to the person: one that is no model id is not.
func TestAskModelTheAnswerNames(t *testing.T) {
	for body, want := range map[string]string{
		`{"model":"openrouter/typesafe/jev-1.13","answers":{}}`:     "openrouter/typesafe/jev-1.13",
		`{"model":"run this now","answers":{}}`:                     "",
		`{"model":"m\u001b[2K","answers":{}}`:                       "",
		`{"model":"` + strings.Repeat("m", 200) + `","answers":{}}`: "",
		`{"answers":{}}`: "",
	} {
		s := serve(t, 200, body)
		got, err := Ask(context.Background(), Destination{URL: s.URL}, State{}, nil)
		if err != nil || got.Model != want {
			t.Errorf("%.60s: model %q, %v; want %q", body, got.Model, err, want)
		}
	}
}

// Some models behind a router take `fields`, not `questions`.
func TestAskAModelThatTakesNoQuestions(t *testing.T) {
	for name, tc := range map[string]struct {
		status int
		body   string
		want   Failure
	}{
		"error as text":         {400, `{"error":"Missing required field: fields"}`, NoQuestions},
		"error as an object":    {422, `{"error":{"message":"[cloudflare] fields is required ` + fakeKey + `"}}`, NoQuestions},
		"9router's own refusal": {400, `{"error":{"message":"Provider 'x' does not support System One."}}`, NoQuestions},
		"another bad request":   {400, `{"error":{"message":"model too busy"}}`, Down},
		"no JSON":               {400, `fields`, Down},
		"an answer of its own":  {200, `{"model":"clairic","results":[]}`, NoQuestions},
		"401 as text":           {401, `{"error":"API key required ` + fakeKey + `"}`, RefusedKey},
		"401 as an object":      {401, `{"error":{"message":"invalid ` + fakeKey + `"}}`, RefusedKey},
	} {
		s := serve(t, tc.status, tc.body)
		_, err := Ask(context.Background(), Destination{URL: s.URL, Key: fakeKey}, State{}, asked)
		if err != error(tc.want) {
			t.Errorf("%s: %v, want %v", name, err, tc.want)
		}
		clean(t, name, err, tc.body)
	}
}
