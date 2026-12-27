package report

import (
	"bytes"
	"context"
	"net"
	"net/http"
	"net/http/httptrace"
	"net/url"
	"os"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"time"

	"github.com/Guria-Studio/orch/internal/telemetry"
)

const (
	defaultTimeout = 2 * time.Second
	// retryIn is the wait after a send that failed, rateWait after a 429 that
	// does not say how long.
	retryIn  = time.Hour
	rateWait = time.Minute
)

var (
	reKey     = regexp.MustCompile(`^[A-Za-z0-9]{1,64}$`)
	reProject = regexp.MustCompile(`^(.*)/(\d{1,19})$`)
)

// endpoint reads a DSN, https://<key>@<host>[/<path>]/<project>, into the
// envelope URL and the key. Plain http is only for this computer.
func endpoint(dsn string) (target, key string, ok bool) {
	u, err := url.Parse(dsn)
	if err != nil || u.User == nil || u.Hostname() == "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" {
		return "", "", false
	}
	ip := net.ParseIP(u.Hostname())
	local := u.Hostname() == "localhost" || ip != nil && ip.IsLoopback()
	if u.Scheme != "https" && (u.Scheme != "http" || !local) {
		return "", "", false
	}
	m := reProject.FindStringSubmatch(u.EscapedPath())
	if key = u.User.Username(); m == nil || !reKey.MatchString(key) {
		return "", "", false
	}
	return u.Scheme + "://" + u.Host + strings.TrimSuffix(m[1], "/") + "/api/" + m[2] + "/envelope/", key, true
}

// Flush sends what is queued to dsn, oldest first, and returns how many were
// accepted. It takes at most Timeout, and stops at the first failure that the
// next report would meet too. may is asked about each report's projects just
// before it goes; one it refuses stays queued.
func (r Reporter) Flush(ctx context.Context, may func(projects []string) Permission, dsn string) int {
	target, key, ok := endpoint(dsn)
	if may == nil || !ok || r.Dir == "" || !Usable(r.Dir) || !reID.MatchString(r.InstallID) {
		return 0
	}
	if _, err := os.Stat(r.path(telemetry.QueueDir)); err != nil {
		return 0
	}
	timeout := r.Timeout
	if timeout <= 0 {
		timeout = defaultTimeout
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	// One sender at a time, so a report does not go twice. No waiting: the
	// other one is doing the job.
	done, err := lock(r.path(sendLock), 0)
	if err != nil {
		return 0
	}
	defer done()
	if !r.due() {
		return 0
	}

	sent := 0
	for ctx.Err() == nil {
		rec, body, ok := r.next(may)
		if !ok {
			break
		}
		status, left, after := r.post(ctx, target, key, body)
		accepted := status >= 200 && status < 300
		if accepted {
			sent++
		}
		if !r.settle(rec, body, status, left, after) {
			break
		}
	}
	return sent
}

// due reports whether it is time to send and there is something to, and if so
// takes note.
func (r Reporter) due() bool {
	if r.Every <= 0 {
		return true
	}
	unlock, err := lock(r.path(queueLock), lockWait)
	if err != nil {
		return false
	}
	defer unlock()
	now, st := r.now(), r.state()
	if now.Sub(st.Flushed).Abs() < r.Every || len(r.pending()) == 0 {
		return false
	}
	st.Flushed = now
	return r.writeJSON(r.path(stateFile), st) == nil
}

// next is the report to send now. It first writes down when to try again, so
// that a disk that takes no notes sends nothing rather than the same report
// every time.
func (r Reporter) next(may func([]string) Permission) (record, []byte, bool) {
	unlock, err := lock(r.path(queueLock), lockWait)
	if err != nil {
		return record{}, nil, false
	}
	defer unlock()
	now, st := r.now(), r.state()
	// A wait longer than a day is a clock that was set back.
	if wait := st.NotBefore.Sub(now); wait > 0 && wait <= day {
		return record{}, nil, false
	}
	for _, rec := range r.pending() {
		if !may(rec.Projects) {
			continue
		}
		e := rec.Event
		e.User = &user{r.InstallID}
		body, ok := e.envelope()
		if !ok {
			_ = os.Remove(r.file(rec))
			continue
		}
		st.NotBefore = now.Add(retryIn)
		if r.writeJSON(r.path(stateFile), st) != nil || r.writeJSON(r.file(rec), rec) != nil {
			break
		}
		return rec, body, true
	}
	return record{}, nil, false
}

// settle records how a send went, and says whether to go on with the next.
func (r Reporter) settle(rec record, body []byte, status int, left bool, after time.Duration) bool {
	unlock, err := lock(r.path(queueLock), lockWait)
	if err != nil {
		return false
	}
	defer unlock()
	// Gone means reports were turned off while this one was on the wire: then
	// nothing is written back.
	if _, err := os.Stat(r.file(rec)); err != nil {
		return false
	}
	if left {
		_ = writeFile(r.path(telemetry.LastSentFile), body)
	}
	st := r.state()
	switch {
	case status == 0: // unreachable: it waits, up to maxAge
		return false
	case status >= 200 && status < 300,
		// Refused for what it is: it will not be taken later either.
		status >= 400 && status < 500 && status != http.StatusRequestTimeout && status != http.StatusTooManyRequests:
		if os.Remove(r.file(rec)) != nil {
			return false
		}
		st.NotBefore = time.Time{}
		return r.writeJSON(r.path(stateFile), st) == nil
	}
	if rec.Attempts++; rec.Attempts >= maxAttempts {
		_ = os.Remove(r.file(rec))
	} else {
		_ = r.writeJSON(r.file(rec), rec)
	}
	if status == http.StatusTooManyRequests {
		st.NotBefore = r.now().Add(after)
		_ = r.writeJSON(r.path(stateFile), st)
	}
	return false
}

// post sends one envelope. status is 0 when nobody answered, left whether the
// report went out, after what a 429 asks to wait.
func (r Reporter) post(ctx context.Context, target, key string, body []byte) (status int, left bool, after time.Duration) {
	var wrote atomic.Bool
	ctx = httptrace.WithClientTrace(ctx, &httptrace.ClientTrace{
		WroteRequest: func(i httptrace.WroteRequestInfo) { wrote.Store(i.Err == nil) },
	})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, target, bytes.NewReader(body))
	if err != nil {
		return 0, false, 0
	}
	agent := "orch/" + release(r.Version)
	req.Header.Set("User-Agent", agent)
	req.Header.Set("Content-Type", "application/x-sentry-envelope")
	req.Header.Set("X-Sentry-Auth", "Sentry sentry_version=7, sentry_key="+key+", sentry_client="+agent)
	client := &http.Client{
		Transport: r.Transport,
		// A redirect would take the report to a host nobody chose.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}
	resp, err := client.Do(req) // #nosec G704 -- the caller's DSN, checked by endpoint
	if err != nil {
		return 0, wrote.Load(), 0
	}
	_ = resp.Body.Close()
	after = rateWait
	if n, err := strconv.Atoi(resp.Header.Get("Retry-After")); err == nil && n > 0 {
		after = time.Duration(min(n, int(day/time.Second))) * time.Second
	}
	return resp.StatusCode, true, after
}
