package update

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strconv"
	"testing"
	"time"
)

func TestReleasesExplainASpentRequestLimit(t *testing.T) {
	// A fixed clock in a fixed zone: the message gives a local time of day.
	now := time.Date(2026, 12, 26, 14, 20, 0, 0, time.FixedZone("BRT", -3*60*60))
	in := func(d time.Duration) string { return strconv.FormatInt(now.Add(d).Unix(), 10) }
	spent := func(remaining, limit, reset string) map[string]string {
		return map[string]string{"X-RateLimit-Remaining": remaining, "X-RateLimit-Limit": limit, "X-RateLimit-Reset": reset}
	}
	const (
		prefix = "asking GitHub for orch's releases: "
		hourly = prefix + "GitHub's limit of 60 requests an hour without an account is used up. " +
			"It is counted per internet connection, so other machines and programs on the same network share it. "
		burst = prefix + "GitHub is refusing requests from this internet connection for now, after too many in a short time. " +
			"Other machines and programs on the same network share the connection. "
	)
	cases := []struct {
		name    string
		status  int
		headers map[string]string
		want    string
		limited bool
	}{
		{"403 spent", 403, spent("0", "60", in(23*time.Minute)), hourly + "It renews at 14:43 (in 23 minutes).", true},
		{"429 spent", 429, spent("0", "60", in(23*time.Minute)), hourly + "It renews at 14:43 (in 23 minutes).", true},
		{"part of a minute rounds up", 403, spent("0", "60", in(30*time.Second)), hourly + "It renews at 14:21 (in 1 minute).", true},
		{"reset already past", 403, spent("0", "60", in(-time.Minute)), hourly + "It renews at 14:21 (in 1 minute).", true},
		{"429 asking to wait", 429, map[string]string{"Retry-After": "90"}, burst + "Try again at 14:22 (in 2 minutes).", true},
		{"403 asking to wait", 403, map[string]string{"Retry-After": "60", "X-RateLimit-Remaining": "41"}, burst + "Try again at 14:21 (in 1 minute).", true},
		{"403 with no headers", 403, nil, prefix + "HTTP 403", false},
		{"403 with requests left", 403, spent("12", "60", in(time.Hour)), prefix + "HTTP 403", false},
		{"no reset", 403, map[string]string{"X-RateLimit-Remaining": "0", "X-RateLimit-Limit": "60"}, prefix + "HTTP 403", false},
		{"malformed reset", 403, spent("0", "60", "soon"), prefix + "HTTP 403", false},
		{"reset of zero", 403, spent("0", "60", "0"), prefix + "HTTP 403", false},
		{"reset days away", 403, spent("0", "60", in(72*time.Hour)), prefix + "HTTP 403", false},
		{"malformed limit", 403, spent("0", "many", in(time.Minute)), prefix + "HTTP 403", false},
		{"malformed wait", 429, map[string]string{"Retry-After": "later"}, prefix + "HTTP 429", false},
		{"wait days long", 429, map[string]string{"Retry-After": "999999999999"}, prefix + "HTTP 429", false},
		{"another status", 500, spent("0", "60", in(time.Minute)), prefix + "HTTP 500", false},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				for k, v := range c.headers {
					w.Header().Set(k, v)
				}
				w.WriteHeader(c.status)
			}))
			defer srv.Close()
			_, err := Client{API: srv.URL, Now: func() time.Time { return now }}.Releases(context.Background())
			if err == nil || err.Error() != c.want {
				t.Errorf("err  = %v\nwant = %s", err, c.want)
			}
			var limit *RateLimitError
			if got := errors.As(err, &limit); got != c.limited {
				t.Errorf("errors.As(*RateLimitError) = %v, want %v", got, c.limited)
			}
		})
	}
}
