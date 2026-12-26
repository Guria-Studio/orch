package providers

// A route's model server (F29): where it is, whether it answers, and how to
// name it without showing what its address may hold.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/Guria-Studio/orch/internal/model"
)

const (
	probeTimeout = 5 * time.Second
	// maxProbeReason bounds the text a probe's error takes from the answer:
	// the transport quotes what a broken server sent.
	maxProbeReason = 200
	// minSecretPiece is the shortest path segment or query value removed on
	// its own: a shorter one ("v1", "1") is an ordinary word of the text.
	minSecretPiece = 8
)

var httpURL = regexp.MustCompile("(?i)https?://[^\\s\"<>]+")

// ServerURL is the address of the route's model server, "" when it has none.
// Only what the route writes counts.
func ServerURL(route model.RouteEntry) string {
	if route.Server == nil || *route.Server == model.ServerNone {
		return ""
	}
	return *route.Server
}

// Probe asks the server for /models; nil is up. A 2xx, a 401 or a 403 is up:
// something answered. It sends no credential, follows no redirect and reads no
// body. A nil client is http.DefaultClient. The error names the server only as
// RedactServer does.
func Probe(ctx context.Context, client *http.Client, server string) error {
	u, err := url.Parse(server)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return errors.New("model server: not an http or https URL")
	}
	name := RedactServer(server)
	u.User = nil // the client would send it as Basic auth
	u.Fragment, u.RawFragment = "", ""
	if u.RawPath != "" {
		u.RawPath = strings.TrimRight(u.RawPath, "/") + "/models"
	}
	u.Path = strings.TrimRight(u.Path, "/") + "/models"

	ctx, cancel := context.WithTimeout(ctx, probeTimeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return fmt.Errorf("model server %s: the request cannot be built", name)
	}
	if client == nil {
		client = http.DefaultClient
	}
	c := *client
	c.Jar = nil
	c.CheckRedirect = func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }
	resp, err := c.Do(req)
	if err != nil {
		return probeError(name, server, err)
	}
	_ = resp.Body.Close() // only the status counts
	switch {
	case resp.StatusCode >= 200 && resp.StatusCode < 300,
		resp.StatusCode == http.StatusUnauthorized, resp.StatusCode == http.StatusForbidden:
		return nil
	}
	return fmt.Errorf("model server %s: answered %d", name, resp.StatusCode)
}

// probeError words a failed request. It wraps only the context's own errors:
// the transport's error holds the address, and it would come back by Unwrap.
func probeError(name, server string, err error) error {
	for _, sentinel := range []error{context.DeadlineExceeded, context.Canceled} {
		if errors.Is(err, sentinel) {
			return fmt.Errorf("model server %s: %w", name, sentinel)
		}
	}
	var urlErr *url.Error
	if errors.As(err, &urlErr) {
		err = urlErr.Err
	}
	reason := err.Error()
	// An error about a proxy may quote its address, credentials included,
	// with no scheme to find it by.
	if strings.Contains(strings.ToLower(reason), "proxy") {
		reason = "the proxy failed"
	}
	reason = ScrubServer(reason, server)
	if r := []rune(reason); len(r) > maxProbeReason {
		reason = string(r[:maxProbeReason])
	}
	return fmt.Errorf("model server %s: %s", name, reason)
}

// RedactServer is scheme://host[:port] of the address and nothing else, "" for
// what is not an http or https URL. notify's quotedServer cuts the same way.
func RedactServer(server string) string {
	server, _, _ = strings.Cut(strings.TrimSpace(server), "\n")
	u, err := url.Parse(strings.TrimSpace(server))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return ""
	}
	return u.Scheme + "://" + u.Host
}

// ScrubServer makes a text from elsewhere safe to print: every http(s) URL in
// it is redacted, and the server's userinfo, path and query are removed
// wherever they appear.
func ScrubServer(text, server string) string {
	text = httpURL.ReplaceAllStringFunc(text, func(found string) string {
		// Punctuation after a URL belongs to the sentence.
		trimmed := strings.TrimRight(found, ".,:;)}'`")
		redacted := RedactServer(trimmed)
		if redacted == "" {
			redacted = "<url>"
		}
		return redacted + found[len(trimmed):]
	})
	for _, secret := range serverSecrets(server) {
		text = strings.ReplaceAll(text, secret, "")
	}
	return text
}

// serverSecrets are the spellings of the address's userinfo, path and query,
// the longest first. The address is cut by hand so that one url.Parse refuses
// is covered too.
func serverSecrets(server string) []string {
	_, rest, found := strings.Cut(strings.TrimSpace(server), "://")
	if !found {
		return nil
	}
	rest, _, _ = strings.Cut(rest, "#")
	rest, query, _ := strings.Cut(rest, "?")
	authority, path, _ := strings.Cut(rest, "/")

	var secrets []string
	add := func(s string) {
		if s == "" {
			return
		}
		secrets = append(secrets, s)
		if decoded, err := url.PathUnescape(s); err == nil && decoded != s {
			secrets = append(secrets, decoded)
		}
	}
	piece := func(s string) {
		if len(s) >= minSecretPiece {
			add(s)
		}
	}
	if at := strings.LastIndex(authority, "@"); at >= 0 {
		userinfo := authority[:at]
		user, password, _ := strings.Cut(userinfo, ":")
		add(userinfo)
		add(user)
		add(password)
	}
	if strings.Trim(path, "/") != "" { // a bare slash is every slash of the text
		add("/" + strings.TrimRight(path, "/"))
		for _, segment := range strings.Split(path, "/") {
			piece(segment)
		}
	}
	add(query)
	for _, pair := range strings.Split(query, "&") {
		_, value, _ := strings.Cut(pair, "=")
		piece(value)
	}
	slices.SortStableFunc(secrets, func(a, b string) int { return len(b) - len(a) })
	return secrets
}
