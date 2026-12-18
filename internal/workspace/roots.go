package workspace

import (
	"path"
	"path/filepath"
	"strings"
)

const remotePrefix = "remote://"

// ParseRoot splits a root as the page holds it (D2).
//
//   - A local root is an absolute path on this machine: remote=false and
//     p=root, unchanged.
//   - A remote root is remote://<server-id><abs-path>: the server id is 8
//     lowercase hex and the path absolute and clean (path.Clean leaves it as
//     is: no "..", ".", "//" or trailing "/").
//
// Anything else is remote.bad_target {target}: a NUL byte anywhere (checked
// before either branch, since no path on either side may hold one), a relative
// local path such as "srv/app" or "../etc", an empty string, or a remote://
// root that breaks the form above.
func ParseRoot(root string) (server, p string, remote bool, err error) {
	if strings.IndexByte(root, 0) >= 0 {
		return "", "", false, badTarget(root)
	}
	if !strings.HasPrefix(root, remotePrefix) {
		if !filepath.IsAbs(root) {
			return "", "", false, badTarget(root)
		}
		return "", root, false, nil
	}
	rest := root[len(remotePrefix):]
	if len(rest) < len("ab12cd34/") || !isServerID(rest[:8]) || rest[8] != '/' {
		return "", "", false, badTarget(root)
	}
	p = rest[8:]
	if path.Clean(p) != p {
		return "", "", false, badTarget(root)
	}
	return rest[:8], p, true, nil
}

// QualifyRoot is the remote root of path p on server: the inverse of
// ParseRoot for the server id and the absolute, clean path it returns.
func QualifyRoot(server, p string) string { return remotePrefix + server + p }

// isServerID: exactly 8 lowercase hex digits.
func isServerID(s string) bool {
	if len(s) != 8 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// badTarget is remote.bad_target; its English text is the en message of
// desktop/frontend/src/i18n/parts/remote.ts with {target} filled in.
func badTarget(target string) error {
	return NewCoded("remote.bad_target", "not a valid remote folder: "+target, "target", target)
}
