// Package findings is the path from an agent's report about orch to a public
// issue (#536): redaction before the operator sees it, and sending once they
// approve. orch_report_finding queues; `orch findings` and the dashboard send.
package findings

import (
	"context"
	"fmt"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Guria-Studio/orch/internal/guard"
	"github.com/Guria-Studio/orch/internal/state"
)

// Repo is where a finding is filed. Fixed: the findings are about orch,
// whichever project the agent happened to be working in.
const Repo = "Guria-Studio/orch"

// Label marks an issue an agent reported. `orch sync issues` refuses to
// ingest it, so a report never loops back into a project as a task.
const Label = "auto-reported"

// Redacted replaces whatever Redact removes.
const Redacted = "[redacted]"

// found is Redacted while a text is being cleaned, so that redactPairs tells a
// value that starts with a token just found, whose rest goes too, from one an
// earlier cleaning replaced. It is a code point no text has.
const found = "\uFDD0"

// secretPatterns are the credential shapes an agent's evidence most often
// carries: provider tokens, cloud keys, bearer and JWT values, private key
// blocks, and `key = value` pairs whose key names a secret.
//
// ponytail: a pattern list, not a scanner; the operator's preview is the
// real gate, and a new token shape is one line here.
var secretPatterns = []*regexp.Regexp{
	regexp.MustCompile(`(?s)-----BEGIN [A-Z ]*PRIVATE KEY-----.*?-----END [A-Z ]*PRIVATE KEY-----`),
	regexp.MustCompile(`\b(?:ghp|gho|ghu|ghs|ghr)_[A-Za-z0-9]{20,}`),
	regexp.MustCompile(`\bgithub_pat_[A-Za-z0-9_]{20,}`),
	regexp.MustCompile(`\bglpat-[A-Za-z0-9_-]{16,}`),
	regexp.MustCompile(`\b(?:AKIA|ASIA)[A-Z0-9]{16}\b`),
	regexp.MustCompile(`\bxox[abprs]-[A-Za-z0-9-]{10,}`),
	regexp.MustCompile(`\bAIza[A-Za-z0-9_-]{30,}`),
	regexp.MustCompile(`\beyJ[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}\.[A-Za-z0-9_-]{8,}`),
	regexp.MustCompile(`(?i)\bbearer\s+[A-Za-z0-9._~+/=-]{16,}`),
}

// reSKKey is an sk- key of any vendor, when guard.IsSKKey says it is one.
var reSKKey = regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{20,}`)

// secretName is what a secret's name ends in.
const secretName = `(?:password|passwd|pwd|_pass|(?:\b|_)senha|contrase[ñn]a|token|credentials?` +
	`|secrets?|secret[ _-]?key(?:[_-]?base)?|(?:account|api|access|private|encryption)[ _-]?key)`

// reSecretPair is a secret's name and its value, each in a group: `password: x`,
// `API_KEY=x`, `"token": "x"`, the same with escaped quotes, `pwd := "x"`, the
// flag `--token x`, and Kubernetes' `name: DB_PASSWORD` with `value: x` next.
// The first two groups are a list's, `SECRET_KEYS=x,y`. The value goes and the
// name stays, so the text still reads.
var reSecretPair = func() *regexp.Regexp {
	const (
		quote = `\\*["']?`
		pair  = quote + `[A-Za-z0-9_.-]*` + secretName + quote + `\s*(?::=|=>|=+|:)\s*`
		flag  = `--[A-Za-z0-9-]*` + secretName + `[ \t]+`
		named = `\bname` + quote + `\s*:\s*` + quote + `[A-Za-z0-9_.-]*` + secretName + quote + `\s*,?\s*` + quote + `value` + quote + `\s*:\s*`
		list  = quote + `[A-Za-z0-9_.-]*(?:(?:secret|account|api|access|private|encryption)[_-]?keys|passwords|secrets)` + quote + `\s*(?::=|=>|=+)\s*`
		// A backtick ends a bare value, unless the value goes on after it.
		bare   = "[^\\s,;](?:[^\\s,;`]|`+[A-Za-z0-9$@!#%^&+=])*"
		quoted = `\\+"[^"\n]*"|"(?:\\.|[^"\\\n])*"|'[^'\n]*'|` + "`[^`\\s,;][^`\n]*`"
	)
	return regexp.MustCompile(`(?i)(` + list + `)(\[[^\]\n]*\]|` + quoted + `|` + bare + `(?:,` + bare + `)*)` +
		`|(` + named + `|` + pair + `|` + flag + `)(` + quoted + `|` + bare + `)`)
}()

// reSecretBlock is a secret's name over a YAML block, `password: |`: how deep
// the name is, and the block's mark.
var reSecretBlock = regexp.MustCompile(`(?im)^([ \t]*(?:- +)*)["']?[A-Za-z0-9_.-]*` + secretName + `["']?:[ \t]*([|>][-+0-9]*)[ \t]*\n`)

// secretValues are the other places a password sits: the value goes, what is
// captured around it stays.
var secretValues = []*regexp.Regexp{
	regexp.MustCompile(`(?i)(authorization\\*["']?\s*[:=]\s*\\*["']?basic\s+)[A-Za-z0-9+/=_-]+`),
	// Over lines that end in \, and not a password that is a variable: $PASS,
	// ${PASS}, $(cat pass).
	regexp.MustCompile(`(\bcurl\b(?:\\\n|[^\n|;])*?\s(?:-[A-Za-z]*u|--user\b)(?:[ \t=]|\\\n)*["']?[^\s:"']+:)` +
		`(?:[^\s"'$]|\$[A-Z0-9_]*[^A-Z0-9_\s"'{(])[^\s"']*`),
	// Up to the last @ before the path: a password may hold one.
	regexp.MustCompile(`(?i)(\b[a-z][a-z0-9+.-]*://[^\s/:?#"'<>]*:)[^\s/?#"'<>]+(@)`),
}

// reCookie is a cookie's name=value pairs, right after the header's name: a
// sentence about one has none there. It goes after redactPairs, or it would take
// the name in `Cookie: a=b; X-Auth-Token: x` and leave the value.
var reCookie = regexp.MustCompile(`(?i)(\b(?:set-)?cookie\\*["']?[ \t]*:[ \t]*\\*["']?)[^\s=;,:"'\\]+=(?:"[^"\n]*")?[^\s;"'\\]*` +
	`(?:;[ \t]*[^\s=;,"'\\]+(?:=(?:"[^"\n]*")?[^\s;"'\\]*)?)*`)

// reURLUser is a URL whose user part is long enough to be a token, which it is
// taken for when it has a digit.
var reURLUser = regexp.MustCompile(`(?i)\bhttps?://[^\s/:@?#"'<>]{16,}@`)

// Redact keeps the operator's machine and credentials out of a report: the
// project root becomes `<project>`, the home directory `~`, and secrets
// Redacted. It cannot know what else is private — client names, code — which
// is why the operator previews every report before it is sent.
func Redact(text, projectRoot string) string {
	return redactPairs(redactKnown(text, projectRoot), func(_, _, _ string) bool { return true })
}

// RedactMessage is Redact for a message to the operator's own channel, which
// has to stay readable: `needs secret: STRIPE_API_KEY` tells them what to
// set. Paths and known formats go as in Redact, and the value after a
// secret's name only when it looks like a credential (looksSecret).
func RedactMessage(text string) string {
	return redactPairs(redactKnown(text, ""), looksSecret)
}

// maxJudged is how long a value may be and still be told from a credential by
// how it reads. A longer one goes whole, which also keeps redactPairs from
// reading the same text again for every pair inside a pair.
const maxJudged = 256

// redactPairs replaces the value of each reSecretPair that isSecret says is
// one, given the name (its separator included), the value and what follows; and
// then the cookies.
func redactPairs(text string, isSecret func(name, value, rest string) bool) string {
	var b strings.Builder
	for {
		m := reSecretPair.FindStringSubmatchIndex(text)
		if m == nil {
			b.WriteString(text)
			return reCookie.ReplaceAllString(strings.ReplaceAll(b.String(), found, Redacted), "${1}"+Redacted)
		}
		if m[2] >= 0 { // a list
			m = m[:6]
		} else {
			m = append(m[:2], m[6:]...)
		}
		name, valueAt, end := text[m[2]:m[3]], m[4], m[5]
		b.WriteString(text[:valueAt])
		if strings.HasPrefix(text[valueAt:], Redacted) {
			// Cleaned before: what follows it, `}` or `)`, is not the value.
			end = valueAt + len(Redacted)
		}
		value := strings.ReplaceAll(text[valueAt:end], found, Redacted)
		if len(value) > maxJudged || !neverSecret(name, value) && isSecret(name, value, text[end:]) {
			b.WriteString(Redacted)
			text = text[end:]
		} else {
			// The value may itself be a pair: `needs secret: password=x`.
			text = text[valueAt:]
		}
	}
}

// neverSecret is what follows a secret's name without being its value, in a
// report too: the next flag of a command, or the next word of a sentence about
// one (`the --token flag is`); the directory in PWD; a count or an outcome
// (`first_pass: 12`); and markdown (the end of `password=`) or a mask
// (***). Not a YAML block's mark, a list's or a quote's: the secret comes after
// it, and marking the place is what holds the report for the operator.
func neverSecret(name, value string) bool {
	switch {
	case strings.Trim(value, "`*/") == "":
		return true
	case isFlag(name):
		return value[0] == '-' || !rePasswordKey.MatchString(name) && len(value) < 16 && !reDigit.MatchString(value)
	case rePwd.MatchString(name):
		return reDirectory.MatchString(value)
	}
	return rePassCount.MatchString(name) && reOutcome.MatchString(value)
}

// isFlag reports whether name is `--password ` rather than `password=`.
func isFlag(name string) bool {
	return strings.HasPrefix(name, "--") && !strings.ContainsAny(name, ":=")
}

// systemDirs is where the paths of a report start.
const systemDirs = `etc|home|opt|private|root|run|srv|tmp|usr|var|Users`

var (
	// rePwd is the shell's variable. Pwd= and pwd= are a connection string's.
	rePwd = regexp.MustCompile(`^\W*(?:OLD)?PWD\W*$`)
	// reDirectory is what the shell writes there; one it does not know, or
	// PWD=/hunter2 in a connection string, is taken for a password.
	reDirectory = regexp.MustCompile(`^(?:~|\.\.?|<project>|\$HOME|/(?:app|builds|github|workspace|Volumes|` + systemDirs + `))(?:/[\w./@-]*)?$`)
	// rePassCount is `first_pass: `, and `DB_PASS=`, so only a count of three
	// digits is let through.
	rePassCount   = regexp.MustCompile(`(?i)_pass\W*$`)
	reOutcome     = regexp.MustCompile(`(?i)^(?:\d{1,3}|true|false|ok)\W*$`)
	rePasswordKey = regexp.MustCompile(`(?i)password|passwd|pwd|_pass|senha|contrase[ñn]a`)
	// reNotSecret is a value that names something: a variable (with an
	// underscore, so a base32 secret is not one), a file, or a "3/5" count.
	// Without an extension a file has to start like a path: base64 has
	// slashes, and may start with one.
	reNotSecret = regexp.MustCompile(`^\$?\{?[A-Z][A-Z0-9]*(?:_[A-Z0-9]+)+$` +
		`|^[\w.~@-]*(?:/[\w.@-]+)*/[\w.@-]+\.[A-Za-z]{1,5}(?::\d+)*$` +
		`|^[\w.-]+\.[A-Za-z]{1,5}(?::\d+)+$` +
		`|^(?:~|\.\.?|/(?:` + systemDirs + `))/[\w./@-]+$` +
		`|^\d+/\d+$`)
	// reVariable is a variable without an underscore, PGPASSWORD. Only after a
	// colon: `password=PASSWORD123` is a password.
	reVariable = regexp.MustCompile(`^[A-Z0-9]*(?:PASS|PWD|KEY|TOKEN|SECRET)[A-Z0-9]*$`)
	// reResource is a hyphenated name, stripe-webhook-v2: words and short
	// numbers, never the two mixed in one part.
	reResource = regexp.MustCompile(`^[a-z]+(?:-(?:[a-z]+|v?\d{1,4}))+$`)
	reWord     = regexp.MustCompile(`^\p{L}+$`)
	reNextWord = regexp.MustCompile(`^[ \t]+\p{L}`)
	reLetter   = regexp.MustCompile(`[A-Za-z]`)
	reDigit    = regexp.MustCompile(`[0-9]`)
)

// looksSecret reports whether value, found after name (its separator
// included) and before rest, is a credential and not the words of a sentence.
//
// A password is often a plain word, so any value counts but one: a word after
// a colon with another word behind it, as in `wrong password: user admin`. A
// token, secret or key is machine-made, so it takes 8 characters with both
// letters and digits; a shorter or letters-only one gets through.
func looksSecret(name, value, rest string) bool {
	bare := strings.Trim(value, "\\\"'`()[]{}<>.,:;")
	if strings.HasPrefix(value, ".") { // ./file, ../file
		bare = value[:strings.Index(value, bare)] + bare
	}
	colon := strings.Contains(name, ":") && !strings.Contains(name, "=")
	if bare == "" || reNotSecret.MatchString(bare) || colon && reVariable.MatchString(bare) {
		return false
	}
	if rePasswordKey.MatchString(name) {
		quoted := strings.ContainsAny(value[:1], "\\\"'")
		return !colon || quoted || !reWord.MatchString(bare) || !reNextWord.MatchString(rest)
	}
	return len(bare) >= 8 && reLetter.MatchString(bare) && reDigit.MatchString(bare) && !reResource.MatchString(bare)
}

// redactKnown is the part of Redact that cannot take an ordinary word: paths,
// the known token formats and secretValues.
func redactKnown(text, projectRoot string) string {
	if projectRoot != "" && projectRoot != "/" {
		text = strings.ReplaceAll(text, projectRoot, "<project>")
	}
	if home, err := os.UserHomeDir(); err == nil && home != "" && home != "/" {
		text = replaceHome(text, home)
	}
	for _, re := range secretPatterns {
		text = re.ReplaceAllString(text, found)
	}
	text = reSKKey.ReplaceAllStringFunc(text, func(match string) string {
		if guard.IsSKKey(match) {
			return found
		}
		return match
	})
	for _, re := range secretValues {
		text = re.ReplaceAllString(text, "${1}"+found+"${2}")
	}
	text = reURLUser.ReplaceAllStringFunc(text, func(match string) string {
		if !reDigit.MatchString(match) {
			return match
		}
		return match[:strings.Index(match, "//")+2] + found + "@"
	})
	return redactBlocks(text)
}

// redactBlocks replaces the lines of each reSecretBlock, which are the ones
// deeper than its name.
func redactBlocks(text string) string {
	var b strings.Builder
	for {
		m := reSecretBlock.FindStringSubmatchIndex(text)
		if m == nil {
			b.WriteString(text)
			return b.String()
		}
		end := m[1] // of the block's last line that is not blank
		for at := m[1]; at < len(text); {
			line, _, _ := strings.Cut(text[at:], "\n")
			body := strings.TrimLeft(line, " \t")
			if body != "" && len(line)-len(body) <= m[3]-m[2] {
				break
			}
			if body != "" {
				end = at + len(line)
			}
			at += len(line) + 1
		}
		if end == m[1] {
			b.WriteString(text[:end])
		} else {
			b.WriteString(text[:m[4]] + found)
		}
		text = text[end:]
	}
}

// replaceHome writes home as `~`, but not where a longer name starts like it:
// /home/youssef is not inside /home/you. What follows a `.` or a `-` goes too,
// since /home/you.bak still names the operator.
func replaceHome(text, home string) string {
	var b strings.Builder
	for {
		i := strings.Index(text, home)
		if i < 0 {
			b.WriteString(text)
			return b.String()
		}
		b.WriteString(text[:i])
		text = text[i+len(home):]
		if next, _ := utf8.DecodeRuneInString(text); next == '_' || unicode.IsLetter(next) || unicode.IsDigit(next) {
			b.WriteString(home)
		} else {
			b.WriteString("~")
		}
	}
}

// Store is the slice of state.Backend sending needs.
type Store interface {
	QueuedFindings(ctx context.Context) ([]state.QueuedFinding, error)
	SetFindingStatus(ctx context.Context, id int64, status, url string) error
	RecordFiledFinding(ctx context.Context, f state.FiledFinding) error
}

// Filer creates the issue; *vcs.GitHubProvider is one.
type Filer interface {
	CreateIssue(repo, title, body string, labels []string) (string, error)
}

// Queued is the whole queue as sending would file it: a report still waiting is
// cleaned again, since the orch that queued it may have known fewer shapes. What
// shows a report to the operator reads it here, as Send does, so what they see
// is what is filed. One already sent or dismissed comes as it was stored, which
// may not be the text that was filed: Send does not rewrite it.
func Queued(ctx context.Context, store interface {
	QueuedFindings(ctx context.Context) ([]state.QueuedFinding, error)
}) ([]state.QueuedFinding, error) {
	all, err := store.QueuedFindings(ctx)
	if err != nil {
		return nil, err
	}
	out := slices.Clone(all)
	for i, f := range out {
		if f.Status == state.FindingQueued {
			out[i].Title, out[i].Body, out[i].Summary = Redact(f.Title, ""), Redact(f.Body, ""), Redact(f.Summary, "")
		}
	}
	return out, nil
}

// Find returns the queued finding id, in any status, as Queued does.
func Find(ctx context.Context, store Store, id int64) (state.QueuedFinding, error) {
	all, err := Queued(ctx, store)
	if err != nil {
		return state.QueuedFinding{}, err
	}
	for _, f := range all {
		if f.ID == id {
			return f, nil
		}
	}
	return state.QueuedFinding{}, fmt.Errorf("no finding %d in this project's queue", id)
}

// Send files the queued finding id as Queued has it — the text the operator
// previewed — remembers the issue for de-duplication, and marks it sent.
func Send(ctx context.Context, store Store, filer Filer, id int64) (string, error) {
	f, err := Find(ctx, store, id)
	if err != nil {
		return "", err
	}
	if f.Status != state.FindingQueued {
		return "", fmt.Errorf("finding %d is already %s", id, f.Status)
	}
	url, err := filer.CreateIssue(Repo, f.Title, f.Body, []string{Label})
	if err != nil {
		return "", fmt.Errorf("filing finding %d in %s: %w", id, Repo, err)
	}
	if err := store.SetFindingStatus(ctx, id, state.FindingSent, url); err != nil {
		return url, fmt.Errorf("filed %s, but could not mark finding %d sent: %w", url, id, err)
	}
	// An issue whose number cannot be read from its URL is not remembered;
	// de-duplication then relies on GitHub's search alone.
	if n, err := strconv.Atoi(url[strings.LastIndex(url, "/")+1:]); err == nil {
		_ = store.RecordFiledFinding(ctx, state.FiledFinding{Number: n, URL: url, Title: f.Title,
			Summary: f.Summary, FiledAt: time.Now()})
	}
	return url, nil
}

// Dismiss drops the queued finding id without sending it.
func Dismiss(ctx context.Context, store Store, id int64) error {
	f, err := Find(ctx, store, id)
	if err != nil {
		return err
	}
	if f.Status != state.FindingQueued {
		return fmt.Errorf("finding %d is already %s", id, f.Status)
	}
	return store.SetFindingStatus(ctx, id, state.FindingDismissed, "")
}

// Pending counts the findings waiting for the operator.
func Pending(all []state.QueuedFinding) int {
	n := 0
	for _, f := range all {
		if f.Status == state.FindingQueued {
			n++
		}
	}
	return n
}
