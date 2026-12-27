package guard

import (
	"regexp"
	"strings"
)

// published are keys the providers print in their own documentation: nobody's.
var published = []string{
	"AKIAIOSFODNN7EXAMPLE", "ASIAIOSFODNN7EXAMPLE", "AKIAI44QH8DHBEXAMPLE",
	"ghp_16C7e42F292c6912E7710c838347Ae178B4a",
}

// whole matches one of published standing as a word of its own.
var whole = regexp.MustCompile(`(^|[^A-Za-z0-9_])(` + strings.Join(published, "|") + `)\b`)

// MaySendBesidesExamples is MaySend, where a published example key, matched
// exactly, is not a secret.
func MaySendBesidesExamples(texts ...string) bool {
	without := make([]string, len(texts))
	for i, t := range texts {
		without[i] = whole.ReplaceAllString(t, "$1 ")
	}
	return MaySend(without...)
}
