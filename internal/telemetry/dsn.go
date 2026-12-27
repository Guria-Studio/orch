package telemetry

import (
	"net"
	"net/url"
	"regexp"
	"strings"
)

// The characters a DSN may hold. They are few on purpose: the release passes
// the built-in one through the linker's flags and a shell.
var (
	reDSNHost = regexp.MustCompile(`^[A-Za-z0-9.:-]+$`)
	reDSNKey  = regexp.MustCompile(`^[A-Za-z0-9]{1,64}$`)
	reDSNPath = regexp.MustCompile(`^((?:/[A-Za-z0-9._-]+)*)/(\d{1,19})$`)
)

// ParseDSN reads a DSN, https://<key>@<host>[:port][/path]/<project number>,
// into the envelope URL and the key. It is the one reader of a DSN. Plain http
// is read for this computer only, which tests use; ValidDSN refuses it.
func ParseDSN(s string) (target, key string, ok bool) {
	u, err := url.Parse(s)
	if err != nil || u.User == nil || u.Hostname() == "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" ||
		!reDSNHost.MatchString(u.Hostname()) {
		return "", "", false
	}
	ip := net.ParseIP(u.Hostname())
	local := u.Hostname() == "localhost" || ip != nil && ip.IsLoopback()
	if u.Scheme != "https" && (u.Scheme != "http" || !local) {
		return "", "", false
	}
	if _, secret := u.User.Password(); secret {
		return "", "", false
	}
	m := reDSNPath.FindStringSubmatch(u.EscapedPath())
	if key = u.User.Username(); m == nil || !reDSNKey.MatchString(key) {
		return "", "", false
	}
	return u.Scheme + "://" + u.Host + strings.TrimSuffix(m[1], "/") + "/api/" + m[2] + "/envelope/", key, true
}

// ValidDSN reports whether s is where error reports can be sent: a DSN over
// https.
func ValidDSN(s string) bool {
	target, _, ok := ParseDSN(s)
	return ok && strings.HasPrefix(target, "https://")
}
