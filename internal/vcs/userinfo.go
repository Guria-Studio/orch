package vcs

import "regexp"

// userinfo is what comes between a URL's scheme and its host: a user, and
// often a token. An scp-like git@host:path has no scheme and is not one.
var userinfo = regexp.MustCompile(`([a-zA-Z][a-zA-Z0-9+.-]*://)[^/\s]*@`)

// HideUserinfo is text as it may be printed: the userinfo of every URL in it
// replaced by mark ("" drops it). Scheme, host and path stay, so the
// repository is still recognised.
func HideUserinfo(text, mark string) string {
	return userinfo.ReplaceAllString(text, "${1}"+mark)
}
