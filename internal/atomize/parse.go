// Package atomize ports orchestrator/atomize.py: parsing markdown specs
// (docs/SPEC-FORMAT.md) into tasks, and merging them non-destructively into
// an existing tasks.json. See parse.go (parser), merge.go (merge rules),
// diff.go (human-readable diff), write.go (Apply/backup) and atomize.go
// (the top-level Atomize entry point).
package atomize

import (
	"fmt"
	"io/fs"
	"math"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Header and bullet regexes, ported verbatim from the _RE_* patterns in
// orchestrator/atomize.py. The em/en/hyphen dash class and the tolerance
// for 2-4 space bullet indents are spec requirements (docs/SPEC-FORMAT.md),
// not incidental to the Python implementation. The colon is Go only; orch
// writes a dash.
var (
	rePhase       = regexp.MustCompile(`^#\s+F(\d+)\s*[—\-–:]\s*(.+?)\s*$`)
	rePackage     = regexp.MustCompile(`^##\s+F(\d+)\.(\d+)\s*[—\-–:]\s*(.+?)\s*$`)
	reTask        = regexp.MustCompile(`^###\s+F(\d+)\.(\d+)\.T(\d+)\s*[—\-–:]\s*(.+?)\s*$`)
	reFieldBullet = regexp.MustCompile(`^\s*[-*]\s+\*\*([^*]+)\*\*\s*:\s*(.*?)\s*$`)
	reFileBullet  = regexp.MustCompile("^\\s*[-*]\\s+`([^`]+)`\\s*$")
	reInlineFile  = regexp.MustCompile("`([^`]+)`")
	reEstimate    = regexp.MustCompile(`^\s*([0-9]+(?:\.[0-9]+)?)\s*([dhm]?)`)
	reDepSplit    = regexp.MustCompile(`[,;]`)
)

// What unreadHeader reads: a line of one to three `#` that opens with a
// phase, package or task id, and the separator somebody may have put after it.
// Unlike the patterns above it takes up to three spaces before the `#`, as
// Markdown does, and Unicode spaces after it: Go's \s is ASCII, and a Mac
// types a non-breaking space with Option+Space.
var (
	reHeaderLike  = regexp.MustCompile(`^ {0,3}(#{1,3})([\s\p{Zs}]*)([Ff]\d+(?:\.\d+(?:\.[Tt]\d+)?)?)`)
	reGluedSep    = regexp.MustCompile(`^[—–\-:.)\]|=]+`)
	reDetachedSep = regexp.MustCompile(`^(?:[—–:]+|[\-.)\]|=>/]+(?:\s|$))`)
	// The separators that make a bare phase id surely a header. Not "." or
	// ")": "#f87171)" is a colour that ends a parenthesis.
	rePhaseSep = regexp.MustCompile(`^(?:[—–:]|-(?:\s|$))`)
	// What shows the id goes on, as in F1.1.T2.1, F1.1.2 or F1.T2.
	reIDGoesOn = regexp.MustCompile(`^[._\-][\p{L}\p{N}]`)
	reTaskPart = regexp.MustCompile(`^\.[Tt]\d`)
	// Indexed by the number of dots in an id, or of `#` less one.
	headerForms = [...]struct{ hashes, id string }{
		{"#", "F<n>"}, {"##", "F<n>.<pkg>"}, {"###", "F<n>.<pkg>.T<n>"},
	}
)

const titlePlaceholder = "<título>"

// unreadLine is a line that looks like a header and that no header pattern matched.
type unreadLine struct {
	form string // how to write it
	why  string // a fault the quoted line does not show, "; "-led, or ""
	// sure says it can be nothing but a header, so it ends the task above.
	// "# F1 score" or "# f87171 is the colour" may be that task's own text.
	sure bool
}

// unseenFaults names what is wrong in a line and cannot be seen when it is
// quoted: spaces before the `#`, and a space that only looks like one.
func unseenFaults(indented bool, afterHashes, afterID string) string {
	why := ""
	if indented {
		why = "; tiene espacios antes de los #"
	}
	for _, at := range []struct{ spaces, where string }{{afterHashes, "de los #"}, {afterID, "del id"}} {
		if i := strings.IndexFunc(at.spaces, func(r rune) bool { return r != ' ' && r != '\t' }); i >= 0 {
			r, _ := utf8.DecodeRuneInString(at.spaces[i:])
			why += fmt.Sprintf("; lleva un espacio especial (%U) después %s: escribí uno normal", r, at.where)
		}
	}
	return why
}

// unreadHeader reads line as an unread header. The level comes from the id.
func unreadHeader(line string) (unreadLine, bool) {
	m := reHeaderLike.FindStringSubmatchIndex(line)
	if m == nil {
		return unreadLine{}, false
	}
	hashes, spaced, id := line[m[2]:m[3]], m[5] > m[4], strings.ToUpper(line[m[6]:m[7]])
	rest := line[m[1]:]
	// Checked here and not in the pattern, which would backtrack F1.1.T2b
	// into the id F1.1.
	if next, _ := utf8.DecodeRuneInString(rest); unicode.IsLetter(next) || unicode.IsDigit(next) {
		return unreadLine{}, false
	}
	afterID := rest[:len(rest)-len(strings.TrimLeftFunc(rest, unicode.IsSpace))]
	why := unseenFaults(m[2] > 0, line[m[4]:m[5]], afterID)
	dots := strings.Count(id, ".")
	goesOn := reIDGoesOn.MatchString(rest)
	trimmed := strings.TrimSpace(rest)

	sure := true
	if dots == 0 {
		switch {
		case goesOn:
			sure = reTaskPart.MatchString(rest)
		case !rePhaseSep.MatchString(trimmed):
			// "#f87171" and "#F00" are colours, not headers.
			if !spaced {
				return unreadLine{}, false
			}
			sure = trimmed == ""
		}
		if !sure && !spaced {
			return unreadLine{}, false
		}
	}

	if goesOn {
		// Naming the part of the id that was read would name another task.
		f := headerForms[len(hashes)-1]
		return unreadLine{form: f.hashes + " " + f.id + " — " + titlePlaceholder, why: why, sure: sure}, true
	}
	title := strings.TrimSpace(reGluedSep.ReplaceAllString(rest, ""))
	title = strings.TrimSpace(reDetachedSep.ReplaceAllString(title, ""))
	if title == "" {
		title = titlePlaceholder
	}
	return unreadLine{form: fmt.Sprintf("%s %s — %s", headerForms[dots].hashes, id, title), why: why, sure: sure}, true
}

// fieldMap ports _FIELD_MAP: lower-cased ES/EN bullet labels to the
// ParsedTask field they set.
var fieldMap = map[string]string{
	"modelo": "model", "model": "model",
	"estimación": "estimate_hours", "estimacion": "estimate_hours",
	"estimate": "estimate_hours", "estimation": "estimate_hours",
	"razón": "reason", "razon": "reason", "reason": "reason",
	"dependencies": "dependencies", "dependencias": "dependencies", "deps": "dependencies",
	"files": "files", "archivos": "files",
}

// What dropped looks for: the lines of a task that seem written to be read and
// that no pattern above matched. A bullet is any that Markdown has; the parser
// takes "-" and "*".
var (
	// **Model:** x, **Model**: x, **Model** x and **Model: x**.
	reBoldField     = regexp.MustCompile(`^ {0,3}(?:(?:[-*+]|\d+[.)])\s+)?\*\*\s*([^*:]+?)\s*(?:(:)\s*([^*]*?)\s*)?\*\*\s*(:?)\s*(.*)$`)
	rePlainField    = regexp.MustCompile("^ {0,3}(?:[-*+]|\\d+[.)])\\s+([^*:`]+?)\\s*:\\s*(.*)$")
	reBoldTitle     = regexp.MustCompile(`^ {0,3}\*\*\s*([Ff]\d+\.\d+\.[Tt]\d+)\s*[—\-–:]\s*([^*]*[^*\s])\s*\*\*\s*$`)
	reBullet        = regexp.MustCompile(`^\s*(?:[-*+]|\d+[.)])(?:\s+(.*))?$`)
	reHeading       = regexp.MustCompile(`^ {0,3}#{1,3}\s`)
	reInlineComment = regexp.MustCompile(`<!--.*?-->`)

	// A value of each field, up to where a note may start: "2h (con tests)" is
	// an estimate, and "0 means none" is a sentence.
	reModelValue    = regexp.MustCompile("^`?(?:[\\w.:@-]*[/\\d][\\w.:@/-]*`?" + valueEnd + "|[\\w.:@-]*\\w`?$)")
	reEstimateValue = regexp.MustCompile(`^[^\pL\d]{0,3}\d[\d.,]*(?:\s*[-–]\s*\d[\d.,]*)?\s*(?i:d|h|m|hs|hrs?|min|hours?|horas?|minut[eo]s?|days?|d[ií]as?)?` + valueEnd)
	reDepsValue     = regexp.MustCompile("^`?\\pL+[-.]?\\d[\\w.-]*`?" + valueEnd)
	reParens        = regexp.MustCompile(`\([^)]*\)`)

	// What may follow a path that opens a bullet, when it is not a sentence.
	rePathNote   = regexp.MustCompile("^[`*]*(?:\\s*$|\\s*[,;:(—–]|\\s+-\\s)")
	reWrapped    = regexp.MustCompile(`\*\*([^*]+)\*\*|\[([^\]]+)\]\([^)]*\)`)
	reWord       = regexp.MustCompile("`([^`]+)`|[^\\s`,;]+")
	reLeadingRef = regexp.MustCompile("^`([^`\\s]+)`")
	rePathExt    = regexp.MustCompile(`[^./]\.([A-Za-z][A-Za-z0-9]{0,9})(?::\d[\d-]*)?$`)
	// Files with no extension that need no slash: Makefile, .gitignore.
	reNamedFile = regexp.MustCompile(`^(?:[A-Z][a-z]+file|\.[a-z]{5,})$`)
	reDirectory = regexp.MustCompile(`^[\pL\pN_.@~*-]{2,}(?:/[\pL\pN_.@~*-]{2,})+$`)
	reJoinsList = regexp.MustCompile(`^(?:y|and|[&+—–-])?$`)
)

const valueEnd = `(?:\s*$|\s*[,;(—–]|\s+-\s)`

// taskLine is a line of a task and what the parser did with it.
type taskLine struct {
	no     int // in the file
	text   string
	state  string // the parser's when it got here
	read   bool   // as a field, or as a path under Files
	quoted bool   // in a ~~~ fence or an HTML comment, so it is an example
}

// field is the line as a field that was read.
func (l taskLine) field() (key, label, value string, ok bool) {
	m := reFieldBullet.FindStringSubmatch(l.text)
	if m == nil || !l.read || l.quoted {
		return "", "", "", false
	}
	label, value = strings.TrimSpace(m[1]), strings.TrimSpace(reInlineComment.ReplaceAllString(m[2], ""))
	return fieldMap[strings.ToLower(label)], label, value, true
}

// droppedParts builds a task's warning.
type droppedParts struct {
	line     int // of the first problem
	problems []string
	forms    []string
	shown    map[string]bool // the kinds of problem whose correct form is in forms
}

func (d *droppedParts) add(line int, kind, problem, form string) {
	if len(d.problems) == 0 {
		d.line, d.shown = line, map[string]bool{}
	}
	d.problems = append(d.problems, fmt.Sprintf("línea %d (%s)", line, problem))
	if !d.shown[kind] {
		d.shown[kind] = true
		d.forms = append(d.forms, form)
	}
}

func (d *droppedParts) addPaths(line int, paths []string) {
	what := "archivo "
	if len(paths) > 1 {
		what = "archivos "
	}
	d.addToList(line, what+strings.Join(paths, ", "))
}

func (d *droppedParts) addToList(line int, problem string) {
	d.add(line, "files", problem, "los archivos, uno por línea entre backticks")
}

func (d *droppedParts) text() string {
	return "no se leyó: " + strings.Join(d.problems, ", ") + ". Forma correcta: " + strings.Join(d.forms, "; ")
}

// filesList follows the bullets of a Files field. The parser leaves the list
// at the first line that is not a path; a reader does not.
type filesList struct {
	open    bool
	indent  int  // of the field
	flat    bool // its bullets are at the field's level, not under it
	bullets bool // it has one; until then a line goes on with the field's value
	path    int  // the indent of the last bullet with a path: a deeper one is a note on it
	cut     int  // the line that ended it for the parser, when it names no path
}

const noPathYet = math.MaxInt

// has notes a bullet that gave a path.
func (f *filesList) has(indent int) {
	f.bullets, f.flat, f.path = true, indent <= f.indent, indent
}

// ends notes that l, which names no path, is where the parser left the list.
func (f *filesList) ends(l taskLine) {
	if f.open && l.state == "files" && !l.read {
		f.cut = l.no
	}
}

// take gives the paths that l, which was not read, meant for the list. A line
// that is not of the list closes it.
func (f *filesList) take(l taskLine, text string) []string {
	bullet, indent := reBullet.FindStringSubmatch(text), indentOf(l.text)
	nested := indent > f.indent
	var paths []string
	if bullet == nil {
		if named, only := pathsIn(text); nested && only && !f.bullets {
			paths = named
		}
	} else if m := reFileBullet.FindStringSubmatch(l.text); m != nil && (nested || f.flat) {
		paths = []string{m[1]}
	} else if nested || f.flat {
		paths = listedPaths(bullet[1], nested && indent <= f.path)
	}
	switch {
	case len(paths) == 0 && !nested:
		*f = filesList{}
	case bullet != nil && len(paths) > 0:
		f.has(indent)
	case bullet != nil:
		f.bullets, f.flat = true, false
		if indent <= f.path {
			f.path = noPathYet // the title of a group
		}
	}
	return paths
}

// listedPaths are the paths a bullet of a Files list names: every one when
// there is nothing else, or the first, and the rest is a note on it. A bullet
// that is not surely of the list may be a sentence, so it has to open with the
// path and go on as a note does.
func listedPaths(text string, sure bool) []string {
	paths, only := pathsIn(text)
	if only {
		return paths
	}
	if len(paths) > 0 {
		rest, opens := strings.CutPrefix(strings.TrimLeft(text, "`*"), paths[0])
		if sure || opens && rePathNote.MatchString(rest) {
			return paths[:1]
		}
	} else if m := reLeadingRef.FindStringSubmatch(text); m != nil && sure {
		return []string{m[1]}
	}
	return nil
}

// pathsIn lists the paths text names. only says it holds nothing else, and
// then a word such as internal/atomize is one too: beside others it may be
// "client/server".
func pathsIn(text string) (paths []string, only bool) {
	var all []string
	only = true
	for _, m := range reWord.FindAllStringSubmatch(reWrapped.ReplaceAllString(text, "$1$2"), -1) {
		word, ticked := m[1], m[1] != ""
		if !ticked {
			word = strings.TrimRight(strings.TrimLeft(m[0], `("'`), `)"'.:`)
		}
		switch {
		case isPath(word, ticked):
			paths = append(paths, word)
			all = append(all, word)
		case reDirectory.MatchString(word):
			all = append(all, word)
		case !reJoinsList.MatchString(word):
			only = false
		}
	}
	if only {
		return all, len(all) > 0
	}
	return paths, false
}

// isPath says a word is surely a path. Between backticks a slash is enough.
func isPath(word string, ticked bool) bool {
	if strings.Contains(word, "://") || strings.ContainsAny(word, " \t") {
		return false
	}
	if reNamedFile.MatchString(word) {
		return !importFileExts[word[1:]] // ".proto" is a kind of file
	}
	slash := strings.Contains(word, "/")
	if m := rePathExt.FindStringSubmatch(word); m != nil && (slash || importFileExts[strings.ToLower(m[1])]) {
		return true
	}
	return slash && len(word) > 1 && (strings.HasSuffix(word, "/") || ticked && word[0] != '/')
}

// looksLikeValue says value is what the field holds, and not how a sentence
// that starts with its name goes on. Any text can be a reason, so none is
// surely one.
func looksLikeValue(key, value string) bool {
	value = strings.TrimLeft(value, "—–-= ")
	switch key {
	case "model":
		return reModelValue.MatchString(value)
	case "estimate_hours":
		return reEstimateValue.MatchString(value)
	case "dependencies":
		return reDepsValue.MatchString(value)
	case "files":
		_, only := pathsIn(reParens.ReplaceAllString(value, ""))
		return only
	}
	return false
}

// looseField reads text as a field written in a way the parser does not take.
// A label in bold with its colon is one, while the text is the task's own: a
// heading of the document may open a section about something else. The other
// ways are also how a sentence or a list of the description begins, so they
// need a value of that field, or a colon and a field right above. next is the
// line below.
func looseField(text, next string, own, belowField bool) (key, label string, ok bool) {
	var value string
	sure, colon := false, true
	if m := reBoldField.FindStringSubmatch(text); m != nil {
		label, value = m[1], strings.TrimSpace(m[3]+" "+m[5])
		colon = m[2] != "" || m[4] != ""
		sure = own && colon && m[3] == ""
	} else if m := rePlainField.FindStringSubmatch(text); m != nil {
		label, value = m[1], strings.TrimSpace(m[2])
	}
	key, known := fieldMap[strings.ToLower(label)]
	if !known {
		return "", "", false
	}
	if key == "files" && value == "" {
		if m := reBullet.FindStringSubmatch(next); m != nil && len(listedPaths(m[1], false)) > 0 {
			return key, label, true
		}
	}
	return key, label, sure || colon && belowField || looksLikeValue(key, value)
}

// dropped says what the parser did not read in a task, for one warning: the
// line of the first problem and the text, or "" when there is nothing to say.
// ids are the tasks of the file. It only reads: what the parser takes from a
// spec is decided in ParseText.
func dropped(lines []taskLine, ids map[string]bool) (line int, text string) {
	var d droppedParts
	given := map[string]bool{}
	for _, l := range lines {
		if key, _, _, ok := l.field(); ok {
			given[key] = true
		}
	}

	var list filesList
	last := map[string]int{} // the line that gives each field, so far
	own, belowField := true, false
	for i, l := range lines {
		text := strings.TrimRightFunc(reInlineComment.ReplaceAllString(l.text, ""), unicode.IsSpace)
		if l.text == "" {
			continue
		}
		if l.quoted || text == "" {
			list.ends(l)
			continue
		}
		above := belowField
		belowField = true

		if key, label, value, ok := l.field(); ok {
			if at, twice := last[key]; twice {
				what := "reemplaza al"
				if key == "files" {
					what = "se suma al"
				}
				d.add(l.no, "twice", fmt.Sprintf("campo %s repetido: %s de la línea %d", label, what, at),
					"cada campo, una sola vez por task")
			}
			last[key] = l.no
			list = filesList{}
			switch key {
			case "estimate_hours":
				if value != "" && !reEstimate.MatchString(value) {
					d.add(l.no, "estimate", "campo "+label+" sin un número al inicio", "'- **"+label+"**: 2h'")
				}
			case "files":
				list = filesList{open: true, indent: indentOf(l.text), flat: value == "", path: noPathYet}
				if paths, _ := pathsIn(value); len(paths) > 0 && !reInlineFile.MatchString(value) {
					d.addPaths(l.no, paths)
				}
			}
			continue
		}
		if l.read {
			list.has(indentOf(l.text))
			continue
		}
		if reFieldBullet.MatchString(l.text) && (!list.open || indentOf(l.text) <= list.indent) {
			// An unknown label, which has its own warning.
			list = filesList{}
			continue
		}
		if m := reBoldTitle.FindStringSubmatch(text); m != nil {
			if id := strings.ToUpper(m[1]); !ids[id] {
				d.add(l.no, "title", "título de "+id+" en negrita", fmt.Sprintf("'### %s — %s'", id, m[2]))
			}
			list, belowField = filesList{}, false
			continue
		}
		next := ""
		for _, n := range lines[i+1:] {
			if next = n.text; next != "" {
				break
			}
		}
		if key, label, ok := looseField(text, next, own, above); ok {
			// The description may name a field that the task does give.
			if l.state != "desc" || !given[key] {
				value := "valor"
				if key == "files" {
					value = "`ruta`"
				}
				d.add(l.no, "field", "campo "+label, "'- **"+label+"**: "+value+"'")
			}
			list = filesList{}
			continue
		}
		if reHeading.MatchString(text) {
			own = false
			list = filesList{}
		}
		belowField = false
		if !list.open {
			continue
		}
		paths := list.take(l, text)
		if len(paths) == 0 {
			list.ends(l)
			continue
		}
		belowField = true
		if list.cut != 0 {
			d.addToList(list.cut, "corta la lista de archivos")
			list.cut = 0
		}
		d.addPaths(l.no, paths)
	}
	if len(d.problems) == 0 {
		return 0, ""
	}
	return d.line, d.text()
}

// ParsedTask is one task extracted from a spec markdown file, before merge.
// Field names mirror ParsedTask in orchestrator/atomize.py (snake_case
// Python attributes become Go's exported CamelCase, matched 1:1).
type ParsedTask struct {
	ID            string
	Phase         int
	Package       int
	TaskNum       int
	Title         string
	Description   string
	Model         string
	Reason        string
	EstimateHours float64
	Dependencies  []string
	Files         []string
	SpecRef       string
	// SourceIssue comes from the spec's `source_issue` frontmatter (#525).
	SourceIssue string
	SourceFile  string
	Line        int
}

// ParseResult bundles what parsing one or more spec files produced —
// useful for the CLI's diff/list rendering and for tests.
type ParseResult struct {
	Tasks        []ParsedTask
	FilesScanned []string
	Warnings     []string
}

// parseEstimate parses an estimate string like "8h", "1.5h", "30m", "2d"
// (d = 8 work hours). Empty or unparseable input is 0.0. Ports
// parse_estimate exactly, including that trailing junk after a valid
// number/unit is silently ignored (the regex is unanchored at the end).
func parseEstimate(raw string) float64 {
	if strings.TrimSpace(raw) == "" {
		return 0
	}
	s := strings.ToLower(strings.TrimSpace(raw))
	s = strings.ReplaceAll(s, ",", ".")
	m := reEstimate.FindStringSubmatch(s)
	if m == nil {
		return 0
	}
	val, err := strconv.ParseFloat(m[1], 64)
	if err != nil {
		return 0
	}
	switch m[2] {
	case "d":
		return val * 8.0
	case "m":
		return val / 60.0
	default:
		return val
	}
}

// parseDeps splits a comma/semicolon separated dependency list, trimming
// whitespace and dropping empty entries. Ports parse_deps.
func parseDeps(raw string) []string {
	out := []string{}
	if strings.TrimSpace(raw) == "" {
		return out
	}
	for _, p := range reDepSplit.Split(raw, -1) {
		p = strings.TrimSpace(p)
		if p != "" {
			out = append(out, p)
		}
	}
	return out
}

// finalizeDescription trims leading/trailing blank lines from buf while
// preserving internal blank lines (a description can be multi-paragraph).
// Ports _finalize_description.
func finalizeDescription(buf []string) string {
	for len(buf) > 0 && strings.TrimSpace(buf[0]) == "" {
		buf = buf[1:]
	}
	for len(buf) > 0 && strings.TrimSpace(buf[len(buf)-1]) == "" {
		buf = buf[:len(buf)-1]
	}
	return strings.Join(buf, "\n")
}

// splitLines mirrors Python's str.splitlines(keepends=False) for the line
// endings a markdown spec realistically contains (\n and \r\n); an empty
// body has zero lines, matching Python ("".splitlines() == []) rather than
// strings.Split's single empty-string element.
func splitLines(body string) []string {
	if body == "" {
		return nil
	}
	body = strings.ReplaceAll(body, "\r\n", "\n")
	body = strings.ReplaceAll(body, "\r", "\n")
	return strings.Split(body, "\n")
}

// relpathForSpecRef returns the POSIX relative path from docsRoot to
// specPath, or specPath's basename when specPath falls outside docsRoot
// (the --file edge case). Ports _relpath_for_spec_ref.
func relpathForSpecRef(specPath, docsRoot string) string {
	absSpec, err1 := filepath.Abs(specPath)
	absDocs, err2 := filepath.Abs(docsRoot)
	if err1 != nil || err2 != nil {
		return filepath.Base(specPath)
	}
	rel, err := filepath.Rel(absDocs, absSpec)
	if err != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
		return filepath.Base(specPath)
	}
	return filepath.ToSlash(rel)
}

// ParseText parses spec markdown already read into memory. sourcePath is
// used exactly as Python uses `path`: its basename prefixes warnings, its
// full form (as given) is stored on each ParsedTask.SourceFile, and its
// relation to docsRoot produces SpecRef. expectedProjectID, when non-empty,
// is cross-checked against the frontmatter's project_id (a mismatch is a
// warning, not an error). Ports parse_spec_file.
func ParseText(text, sourcePath, docsRoot, expectedProjectID string) ParseResult {
	result := ParseResult{FilesScanned: []string{sourcePath}}
	relRef := relpathForSpecRef(sourcePath, docsRoot)
	name := filepath.Base(sourcePath)

	fm, body := extractFrontmatter(text)
	for _, w := range fm.Warnings {
		result.Warnings = append(result.Warnings, fmt.Sprintf("%s: %s", name, w))
	}

	if fm.Present && fm.ProjectID != "" && expectedProjectID != "" && fm.ProjectID != expectedProjectID {
		result.Warnings = append(result.Warnings, fmt.Sprintf(
			"%s: frontmatter project_id='%s' no matchea con project activo '%s'",
			name, fm.ProjectID, expectedProjectID))
	}

	var currentPhase *int
	if fm.Present && fm.Phase != nil {
		p := *fm.Phase
		currentPhase = &p
	}

	var currentTask *ParsedTask
	taskState := "desc" // "desc" | "fields" | "files"
	var descBuf []string
	// The lines of the current task and of each one in result.Tasks.
	var taskLines []taskLine
	var linesOf [][]taskLine

	flush := func() {
		if currentTask == nil {
			return
		}
		currentTask.Description = finalizeDescription(descBuf)
		result.Tasks = append(result.Tasks, *currentTask)
		linesOf = append(linesOf, taskLines)
		currentTask = nil
		descBuf = nil
		taskLines = nil
		taskState = "desc"
	}

	// A fenced code block is documentation ABOUT the format, never spec
	// content — orch init's own specs/README.md shows the minimum shape
	// inside a ```markdown fence, and without this check `orch atomize
	// --apply` with no --file on a fresh project imports that example as
	// two real tasks (bug 19; the header/task regexes below match line by
	// line and have no idea a fence exists). Ports the fix in Python's
	// _flush_task loop: `startswith("```")` after stripping leading
	// whitespace toggles fence state; a line inside one is dropped
	// entirely, never reaching the header/task/field matchers below.
	inFence := false
	// A header quoted in a ~~~ fence or in an HTML comment is not reported as
	// unread. Neither hides a header the patterns match, as before.
	inTilde, inComment := false, false
	// In a comment wherever it starts, for the lines a task's warning is about.
	hidden := false
	// Warnings and ParsedTask.Line count from the body, as Python did; the
	// unread-header warning names the line of the file.
	bodyStart := len(splitLines(text[:len(text)-len(body)]+"x")) - 1
	for i, line := range splitLines(body) {
		lineno := i + 1

		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			inFence = !inFence
			continue
		}
		if inFence {
			continue
		}

		quoted := hidden
		visible := reInlineFile.ReplaceAllString(line, "")
		if opens, closes := strings.LastIndex(visible, "<!--"), strings.LastIndex(visible, "-->"); opens != closes {
			hidden = opens > closes
		}

		if m := rePhase.FindStringSubmatch(line); m != nil {
			flush()
			n, _ := strconv.Atoi(m[1])
			currentPhase = &n
			continue
		}

		if m := rePackage.FindStringSubmatch(line); m != nil {
			flush()
			pkgPhase, _ := strconv.Atoi(m[1])
			pkg, _ := strconv.Atoi(m[2])
			if currentPhase == nil {
				currentPhase = &pkgPhase
				result.Warnings = append(result.Warnings, fmt.Sprintf(
					"%s:%d: package F%d.%d sin header de fase previo — asumiendo fase implícita",
					name, lineno, pkgPhase, pkg))
			} else if pkgPhase != *currentPhase {
				result.Warnings = append(result.Warnings, fmt.Sprintf(
					"%s:%d: package F%d.%d no matchea con fase actual F%d",
					name, lineno, pkgPhase, pkg, *currentPhase))
				currentPhase = &pkgPhase
			}
			continue
		}

		if m := reTask.FindStringSubmatch(line); m != nil {
			flush()
			tPhase, _ := strconv.Atoi(m[1])
			tPkg, _ := strconv.Atoi(m[2])
			tNum, _ := strconv.Atoi(m[3])
			title := strings.TrimSpace(m[4])
			tid := fmt.Sprintf("F%d.%d.T%d", tPhase, tPkg, tNum)
			if title == "" {
				result.Warnings = append(result.Warnings, fmt.Sprintf(
					"%s:%d: encabezado sin título '%s'. Forma correcta: '### %s — %s'",
					name, bodyStart+lineno, strings.TrimRight(line, " \t"), tid, titlePlaceholder))
			}
			if currentPhase == nil {
				p := tPhase
				currentPhase = &p
				result.Warnings = append(result.Warnings, fmt.Sprintf(
					"%s:%d: task %s sin fase previa", name, lineno, tid))
			}
			currentTask = &ParsedTask{
				ID: tid, Phase: tPhase, Package: tPkg, TaskNum: tNum, Title: title,
				Dependencies: []string{}, Files: []string{},
				SpecRef:     fmt.Sprintf("%s#%s", relRef, tid),
				SourceIssue: fm.SourceIssue,
				SourceFile:  sourcePath, Line: lineno,
			}
			taskState = "desc"
			continue
		}

		trimmed := strings.TrimSpace(line)
		switch {
		case inComment:
			inComment = !strings.Contains(trimmed, "-->")
		case strings.HasPrefix(trimmed, "~~~"):
			inTilde = !inTilde
		case strings.HasPrefix(trimmed, "<!--"):
			inComment = !strings.Contains(trimmed, "-->")
		case !inTilde:
			if h, ok := unreadHeader(line); ok {
				ignored := "; se ignora con sus campos"
				if !h.sure {
					ignored = ""
				}
				result.Warnings = append(result.Warnings, fmt.Sprintf(
					"%s:%d: encabezado no reconocido '%s'%s. Forma correcta: '%s'",
					name, bodyStart+lineno, strings.TrimRight(line, " \t"), ignored+h.why, h.form))
				if h.sure {
					// Its fields are its own, not the task's above.
					flush()
					continue
				}
			}
		}

		if currentTask == nil {
			// Free text at phase/package level has no destination field.
			continue
		}
		taskLines = append(taskLines, taskLine{
			no: bodyStart + lineno, text: strings.TrimRightFunc(line, unicode.IsSpace), state: taskState, quoted: quoted || inTilde,
		})
		thisLine := &taskLines[len(taskLines)-1]

		if m := reFieldBullet.FindStringSubmatch(line); m != nil {
			taskState = "fields"
			label := strings.ToLower(strings.TrimSpace(m[1]))
			value := strings.TrimSpace(m[2])
			key, ok := fieldMap[label]
			if !ok {
				result.Warnings = append(result.Warnings, fmt.Sprintf(
					"%s:%d: campo desconocido '**%s**' en task %s", name, lineno, m[1], currentTask.ID))
				continue
			}
			thisLine.read = true
			switch key {
			case "model":
				currentTask.Model = value
			case "reason":
				currentTask.Reason = value
			case "estimate_hours":
				currentTask.EstimateHours = parseEstimate(value)
			case "dependencies":
				currentTask.Dependencies = parseDeps(value)
			case "files":
				taskState = "files"
				if inline := strings.TrimSpace(value); inline != "" {
					for _, im := range reInlineFile.FindAllStringSubmatch(inline, -1) {
						currentTask.Files = append(currentTask.Files, im[1])
					}
				}
			}
			continue
		}

		if taskState == "files" {
			if m := reFileBullet.FindStringSubmatch(line); m != nil {
				currentTask.Files = append(currentTask.Files, m[1])
				thisLine.read = true
				continue
			}
			// A non-file, non-blank line ends the Files sub-bullet run;
			// blank lines are tolerated mid-list. Ported as-is: the line
			// itself is then dropped rather than folded into fields/desc.
			if strings.TrimSpace(line) != "" {
				taskState = "fields"
			}
		}

		if taskState == "desc" {
			descBuf = append(descBuf, line)
		}
	}
	flush()

	ids := map[string]bool{}
	for _, t := range result.Tasks {
		ids[t.ID] = true
	}
	for i, t := range result.Tasks {
		if line, what := dropped(linesOf[i], ids); what != "" {
			result.Warnings = append(result.Warnings, fmt.Sprintf("%s:%d: task %s: %s", name, line, t.ID, what))
		}
	}
	return result
}

// ParseFile reads path and parses it with ParseText.
func ParseFile(path, docsRoot, expectedProjectID string) (ParseResult, error) {
	data, err := os.ReadFile(path) // #nosec G304 -- caller-supplied spec path, the normal shape of this CLI's file I/O
	if err != nil {
		return ParseResult{}, fmt.Errorf("atomize: read %s: %w", path, err)
	}
	return ParseText(string(data), path, docsRoot, expectedProjectID), nil
}

// WalkSpecFiles lists the *.md files under root in the same deterministic
// (lexicographic) order Python's `sorted(root.rglob("*.md"))` produces. A
// missing root is not an error — it returns no files, matching
// _iter_spec_files's `if not root.exists(): return []`.
func WalkSpecFiles(root string) ([]string, error) {
	info, err := os.Stat(root)
	if err != nil {
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("atomize: stat %s: %w", root, err)
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("atomize: %s is not a directory", root)
	}
	var out []string
	err = filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return fmt.Errorf("atomize: walk %s: %w", p, err)
		}
		if !d.IsDir() && strings.HasSuffix(d.Name(), ".md") {
			out = append(out, p)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	sort.Strings(out)
	return out, nil
}

// ParseFiles parses every file in paths (in the given order — callers pass
// WalkSpecFiles's output for the deterministic on-disk walk) and aggregates
// the results. A task ID defined in more than one file keeps the LAST
// file's definition and records a warning; ordering paths lexicographically
// makes "last" mean "alphabetically last", matching parse_specs.
func ParseFiles(paths []string, docsRoot, expectedProjectID string) (ParseResult, error) {
	return ParseFilesWith(paths, nil, docsRoot, expectedProjectID)
}

// ParseFilesWith is ParseFiles where a path in overrides is parsed from
// that text instead of from disk (the file need not exist): the preview of
// an import, whose specs are not written yet, diffs exactly what --apply
// would.
func ParseFilesWith(paths []string, overrides map[string]string, docsRoot, expectedProjectID string) (ParseResult, error) {
	agg := ParseResult{}
	seen := map[string]string{} // task id -> source file that currently owns it
	for _, p := range paths {
		var r ParseResult
		if text, ok := overrides[p]; ok {
			r = ParseText(text, p, docsRoot, expectedProjectID)
		} else {
			var err error
			if r, err = ParseFile(p, docsRoot, expectedProjectID); err != nil {
				return ParseResult{}, err
			}
		}
		agg.FilesScanned = append(agg.FilesScanned, p)
		agg.Warnings = append(agg.Warnings, r.Warnings...)
		for _, t := range r.Tasks {
			if prevFile, dup := seen[t.ID]; dup {
				agg.Warnings = append(agg.Warnings, fmt.Sprintf(
					"task %s duplicada — primero en %s, ahora en %s (gana el segundo)",
					t.ID, prevFile, t.SourceFile))
				kept := agg.Tasks[:0]
				for _, x := range agg.Tasks {
					if x.ID != t.ID {
						kept = append(kept, x)
					}
				}
				agg.Tasks = kept
			}
			seen[t.ID] = t.SourceFile
			agg.Tasks = append(agg.Tasks, t)
		}
	}
	return agg, nil
}
