// Package guard checks a task's diff before orch publishes it (#484): secrets
// that must never reach a PR, and debug leftovers a reviewer should see. It
// reads the diff only; what to do with a finding (block, warn, nothing) is
// config's guard section, applied by the engine.
package guard

import (
	"fmt"
	"os"
	"path"
	"regexp"
	"slices"
	"strconv"
	"strings"
)

// The rules, as config's guard keys name them.
const (
	RuleSecrets   = "secrets"
	RuleDebug     = "debug"
	RuleProtected = "protected"
)

// Finding is one thing the guard saw. It never holds the matched text, so a
// secret cannot leak through a log line, an event or a block reason.
type Finding struct {
	Rule string
	File string
	Line int // 0 for a finding about the whole file
	What string
}

func (f Finding) String() string {
	if f.Line == 0 {
		return fmt.Sprintf("%s: %s", f.File, f.What)
	}
	return fmt.Sprintf("%s:%d: %s", f.File, f.Line, f.What)
}

// pattern is one rule's regexp, tried only on lines holding one of its hints:
// Go's regexp is linear but slow, and a diff is mostly lines matching nothing.
type pattern struct {
	rule, what string
	hints      []string
	re         interface{ MatchString(string) bool }
}

// ponytail: known token formats only, no entropy check — entropy flags every
// hash and fixture. Add one when a real leak slips past these.
var patterns = []pattern{
	{RuleSecrets, "a private key", []string{"PRIVATE KEY"}, regexp.MustCompile(`-----BEGIN [A-Z ]*PRIVATE KEY-----`)},
	{RuleSecrets, "a GitHub token", []string{"ghp_", "gho_", "ghu_", "ghs_", "ghr_", "github_pat_"}, regexp.MustCompile(`\b(gh[pousr]_[A-Za-z0-9]{36}|github_pat_[A-Za-z0-9_]{50,})\b`)},
	{RuleSecrets, "an AWS access key", []string{"AKIA", "ASIA"}, regexp.MustCompile(`\b(AKIA|ASIA)[0-9A-Z]{16}\b`)},
	{RuleSecrets, "a Slack token", []string{"xox"}, regexp.MustCompile(`\bxox[abposr]-[A-Za-z0-9-]{10,}`)},
	{RuleSecrets, "an Anthropic API key", []string{"sk-ant-"}, regexp.MustCompile(`\bsk-ant-[A-Za-z0-9_-]{20,}`)},
	{RuleSecrets, "an OpenAI API key", []string{"sk-"}, skKeys{regexp.MustCompile(`\bsk-[A-Za-z0-9_-]{32,}`)}},
	{RuleSecrets, "a Google API key", []string{"AIza"}, regexp.MustCompile(`\bAIza[0-9A-Za-z_-]{35}\b`)},
	{RuleSecrets, "a Stripe live key", []string{"k_live_"}, regexp.MustCompile(`\b[sr]k_live_[0-9A-Za-z]{20,}`)},
	{RuleDebug, "console.log", []string{"console.log("}, regexp.MustCompile(`\bconsole\.log\(`)},
	{RuleDebug, "a debugger statement", []string{"debugger"}, regexp.MustCompile(`^\s*debugger;?\s*$`)},
	{RuleDebug, "a Python breakpoint", []string{"pdb.set_trace()", "breakpoint()"}, regexp.MustCompile(`\b(pdb\.set_trace|breakpoint)\(\)`)},
	{RuleDebug, "binding.pry", []string{"binding.pry"}, regexp.MustCompile(`\bbinding\.pry\b`)},
	{RuleDebug, "dbg!", []string{"dbg!("}, regexp.MustCompile(`\bdbg!\(`)},
}

func (p pattern) matches(line string) bool {
	for _, h := range p.hints {
		if strings.Contains(line, h) {
			return p.re.MatchString(line)
		}
	}
	return false
}

// skKeys is a pattern of runs that start with sk-, less the ones IsSKKey says
// are a name.
type skKeys struct{ run *regexp.Regexp }

func (k skKeys) MatchString(line string) bool {
	return slices.ContainsFunc(k.run.FindAllString(line, -1), IsSKKey)
}

var (
	reSKVendor = regexp.MustCompile(`^sk-(proj|svcacct|admin|ant)-`)
	reSKName   = regexp.MustCompile(`^sk(-[a-z]{1,20})+(-v?[0-9]{1,4}){0,3}$`)
)

// IsSKKey reports whether match, a run that starts with sk-, is an API key and
// not a name: sk-learn-pipeline-v2 is plain words, then a version or a date.
// Anything else is taken for a key, and so is whatever follows a vendor's own
// prefix.
func IsSKKey(match string) bool {
	return reSKVendor.MatchString(match) || !reSKName.MatchString(match)
}

// Sort words the findings that keep work from being published and the ones to
// warn about, as mode ("block", "warn", or neither) says for their rule.
func Sort(found []Finding, mode func(rule string) string) (blocked, warned []string) {
	for _, f := range found {
		switch mode(f.Rule) {
		case "block":
			blocked = append(blocked, f.String())
		case "warn":
			warned = append(warned, f.String())
		}
	}
	return blocked, warned
}

// Secret is what the first line of text holding a known secret format
// holds ("an AWS access key"), or "" when none does: the token formats Scan
// blocks a pull request for, applied to free text.
func Secret(text string) string {
	for _, line := range strings.Split(text, "\n") {
		for _, p := range patterns {
			if p.rule == RuleSecrets && p.matches(line) {
				return p.what
			}
		}
	}
	return ""
}

// MaySend reports whether texts can be handed to a reviewer: none holds a
// known secret format on any line. For a diff that is every line that goes
// out, removed and context ones too, where Scan asks only what the diff
// publishes.
func MaySend(texts ...string) bool {
	return !slices.ContainsFunc(texts, func(t string) bool { return Secret(t) != "" })
}

// Scan reads a unified diff (`git diff`) and returns what its added lines and
// changed files hold, in diff order: at most one finding per line. A file the
// diff adds, changes, deletes or renames that matches one of protected
// (guard.protected_paths, #504) is one finding for the whole file.
func Scan(diff string, protected ...string) []Finding {
	var out []Finding
	file, line, prev := "", 0, ""
	named := func(old string) {
		if glob := protectedBy(protected, file, old); glob != "" {
			out = append(out, Finding{Rule: RuleProtected, File: file, What: "a protected file (guard.protected_paths: " + glob + ")"})
		}
		if isEnvFile(file) {
			out = append(out, Finding{Rule: RuleSecrets, File: file, What: "an environment file"})
		}
	}
	moved, from := false, "" // a file renamed as it was has no "+++" line
	for _, l := range strings.Split(diff, "\n") {
		header := strings.HasPrefix(prev, "--- ")
		old := strings.TrimPrefix(strings.Trim(strings.TrimPrefix(prev, "--- "), "\t\""), "a/")
		prev = l
		switch {
		case header && strings.HasPrefix(l, "+++ "):
			// Git ends a name that holds a space with a tab, and quotes one
			// that holds anything odder.
			file = strings.TrimPrefix(strings.Trim(strings.TrimPrefix(l, "+++ "), "\t\""), "b/")
			if file == "/dev/null" {
				file = old // deleted
			}
			named(old)
		case strings.HasPrefix(l, "similarity index "):
			moved = l == "similarity index 100%"
		case moved && strings.HasPrefix(l, "rename from "):
			from = strings.Trim(strings.TrimPrefix(l, "rename from "), `"`)
		case moved && strings.HasPrefix(l, "rename to "):
			file, moved = strings.Trim(strings.TrimPrefix(l, "rename to "), `"`), false
			named(from)
		case strings.HasPrefix(l, "@@"):
			line = hunkStart(l)
		case strings.HasPrefix(l, "+"):
			for _, p := range patterns {
				if p.matches(l[1:]) {
					out = append(out, Finding{Rule: p.rule, File: file, Line: line, What: p.what})
					break
				}
			}
			line++
		case strings.HasPrefix(l, " "):
			line++
		}
	}
	return out
}

// protectedBy is the first of globs that names one of files, or "".
func protectedBy(globs []string, files ...string) string {
	for _, g := range globs {
		for _, f := range files {
			if f != "/dev/null" && MatchPath(g, f) {
				return g
			}
		}
	}
	return ""
}

// MatchPath reports whether pattern names file, as a repository path: the
// same path, a directory ending in "/" that holds it, or a glob whose `**`
// segment matches any number of directories (path.Match for the rest).
func MatchPath(pattern, file string) bool {
	pattern, file = strings.TrimPrefix(pattern, "./"), strings.TrimPrefix(file, "./")
	if pattern == file || strings.HasSuffix(pattern, "/") && strings.HasPrefix(file, pattern) {
		return true
	}
	return matchSegments(strings.Split(pattern, "/"), strings.Split(file, "/"))
}

func matchSegments(pattern, file []string) bool {
	for len(pattern) > 0 {
		if pattern[0] == "**" {
			for i := range len(file) + 1 {
				if matchSegments(pattern[1:], file[i:]) {
					return true
				}
			}
			return false
		}
		if len(file) == 0 {
			return false
		}
		if ok, _ := path.Match(pattern[0], file[0]); !ok {
			return false
		}
		pattern, file = pattern[1:], file[1:]
	}
	return len(file) == 0
}

// hunkStart is the new-file line a hunk header (`@@ -a,b +c,d @@`) starts at.
func hunkStart(h string) int {
	_, after, _ := strings.Cut(h, "+")
	f := strings.FieldsFunc(after, func(r rune) bool { return r == ',' || r == ' ' })
	if len(f) == 0 {
		return 0
	}
	n, _ := strconv.Atoi(f[0])
	return n
}

// isEnvFile is a dotenv file, leaving out the templates repositories commit
// on purpose.
func isEnvFile(file string) bool {
	base := path.Base(file)
	if base != ".env" && !strings.HasPrefix(base, ".env.") {
		return false
	}
	switch strings.TrimPrefix(base, ".env.") {
	case "example", "sample", "template", "dist":
		return false
	}
	return true
}

// SecretFile reports whether file names one that usually holds secrets: an
// environment file other than a template, a private key, a credential file.
// Its text is copied nowhere and its change is sent to no Open Code Review.
func SecretFile(file string) bool {
	name := strings.ToLower(path.Base(file))
	switch name {
	case ".env.example", ".env.sample", ".env.template":
		return false
	case ".env", ".envrc", "id_rsa", "id_ecdsa", "id_ed25519", "id_ed25519_sk",
		".netrc", ".npmrc", ".pgpass", ".git-credentials", "credentials":
		return true
	}
	if strings.HasPrefix(name, ".env.") {
		return true
	}
	// prod.env is one; example.env and app.sample.env are templates.
	if stem, ok := strings.CutSuffix(name, ".env"); ok {
		return !slices.Contains([]string{"example", "sample", "template"}, stem[strings.LastIndexByte(stem, '.')+1:])
	}
	return slices.Contains([]string{".pem", ".key", ".p12", ".pfx"}, path.Ext(name))
}

// GitAsStored is the environment a git command that reads a change for a
// secret scan runs with: replace refs and grafts, which the task's agent can
// write, would show it other content and other history than a push sends.
var GitAsStored = []string{"GIT_NO_REPLACE_OBJECTS=1", "GIT_GRAFT_FILE=" + os.DevNull}

// GitAsStoredArgs go before the subcommand with GitAsStored: the graft
// variable makes git print a deprecation hint into every error.
var GitAsStoredArgs = []string{"-c", "advice.graftFileDeprecated=false"}

// NoMonitor is env with core.fsmonitor off for the git commands run with it.
// The monitor is a program the repository names that only says where to look,
// so leaving it out changes no answer.
func NoMonitor(env []string) []string { return GitConfig(env, "core.fsmonitor", "false") }

// GitConfig is env with git settings, each a key and its value, added after
// those env already carries, which they override.
func GitConfig(env []string, pairs ...string) []string {
	n := 0
	for _, e := range env {
		if v, ok := strings.CutPrefix(e, "GIT_CONFIG_COUNT="); ok {
			n, _ = strconv.Atoi(v)
		}
	}
	for i := 0; i+1 < len(pairs); i += 2 {
		k := strconv.Itoa(n)
		env = append(env, "GIT_CONFIG_KEY_"+k+"="+pairs[i], "GIT_CONFIG_VALUE_"+k+"="+pairs[i+1])
		n++
	}
	return append(env, "GIT_CONFIG_COUNT="+strconv.Itoa(n))
}
