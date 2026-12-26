package atomize

import (
	"fmt"
	"math"
	"regexp"
	"strings"
	"unicode"
)

// What dropped looks for: the lines of a task that seem written to be read and
// that no pattern above matched. A bullet is any that Markdown has; the parser
// takes "-" and "*".
var (
	// **Model:** x, **Model**: x, **Model** x and **Model: x**, with or without
	// a note after the label: **Files** (new): x.
	reBoldField = regexp.MustCompile(`^ {0,3}(?:(?:[-*+]|\d+[.)])\s+)?\*\*\s*([^*:(]+?)\s*(?:\([^)*]*\)\s*)?` +
		`(?:(:)\s*([^*]*?)\s*)?\*\*\s*((?:\([^)]*\)\s*)?:)?\s*(.*)$`)
	rePlainField    = regexp.MustCompile("^ {0,3}(?:[-*+]|\\d+[.)])\\s+([^*:`(]+?)\\s*(?:\\([^)]*\\)\\s*)?:\\s*(.*)$")
	reBoldTitle     = regexp.MustCompile(`^ {0,3}\*\*\s*([Ff]\d+\.\d+\.[Tt]\d+)\s*[—\-–:]\s*([^*]*[^*\s])\s*\*\*\s*$`)
	reBullet        = regexp.MustCompile(`^\s*(?:[-*+]|\d+[.)])(?:\s+(.*))?$`)
	reHeading       = regexp.MustCompile(`^ {0,3}#{1,3}\s`)
	reInlineComment = regexp.MustCompile(`<!--.*?-->`)

	// A value of each field, up to where a note may start: "2h (con tests)" is
	// an estimate, and "0 means none" is a sentence.
	reModelValue    = regexp.MustCompile("^`?(?:[\\w.:@-]*[/\\d][\\w.:@/-]*`?" + valueEnd + "|[\\w.:@-]*\\w`?$)")
	reEstimateValue = regexp.MustCompile(`^[^\pL\d]{0,3}\d[\d.,]*(?:\s*[-–]\s*\d[\d.,]*)?\s*(?i:d|h|m|hs|hrs?|min|hours?|horas?|minut[eo]s?|days?|d[ií]as?)?` + valueEnd)
	reDepsValue     = regexp.MustCompile("^`?\\pL+[-.]?\\d[\\w.-]*`?" + valueEnd)
	// A note in parentheses, and not the group of app/(auth)/page.tsx.
	reParens = regexp.MustCompile(`(^|\s)\([^)]*\)`)
	// What is left of **Files** — new: and **Files** [new]: after the label.
	reLabelNote = regexp.MustCompile(`^(?:[(\[]|[—–-]\s).*:$`)

	// What may follow a path that opens a bullet, when it is not a sentence.
	rePathNote   = regexp.MustCompile("^[`*]*(?:\\s*$|\\s*[,;:(—–]|\\s+-\\s)")
	reWrapped    = regexp.MustCompile(`\*\*([^*]+)\*\*|\[([^\]]+)\]\([^)]*\)`)
	reWord       = regexp.MustCompile("`([^`]+)`|[^\\s`,;]+")
	reLeadingRef = regexp.MustCompile("^`([^`\\s]+)`")
	rePathExt    = regexp.MustCompile(`[^./]\.([A-Za-z][A-Za-z0-9]{0,9})(?::\d[\d-]*)?$`)
	// Files with no extension that need no slash: Makefile, .gitignore.
	reNamedFile = regexp.MustCompile(`^(?:[A-Z][a-z]+file|\.[a-z]{5,})$`)
	// Paths only when there is nothing else: internal/atomize, go.sum, .env.example.
	reDirectory = regexp.MustCompile(`^[\pL\pN_.@~*-]{2,}(?:/[\pL\pN_.@~*-]{2,})+$`)
	reDotted    = regexp.MustCompile(`^[\pL\pN_.@~*$()\[\]-]*\.\pL[\pL\pN_-]+$`)
	reJoinsList = regexp.MustCompile(`^(?:y|and|[&+—–-])?$`)
	reJoin      = regexp.MustCompile(`[,;]|\s(?:y|and|[&+])\s`)
)

const valueEnd = `(?:\.?\s*$|\s*[,;(—–]|\s+-\s)`

// taskLine is a line of a task and what the parser did with it.
type taskLine struct {
	no     int // in the file
	text   string
	state  string // the parser's when it got here
	read   bool   // as a field, or as a path under Files
	quoted bool   // in a ~~~ fence or an HTML comment, so it is an example
}

// field is the line as a field that was read, with the value the parser got.
func (l taskLine) field() (key, label, value string, ok bool) {
	m := reFieldBullet.FindStringSubmatch(l.text)
	if m == nil || !l.read || l.quoted {
		return "", "", "", false
	}
	label = strings.TrimSpace(m[1])
	return fieldMap[strings.ToLower(label)], label, m[2], true
}

// plain is the line as a reader sees it: no comments, and every space a space.
// why names the special space that kept the parser from reading it, when that
// is all that is wrong: the line looks right.
func (l taskLine) plain() (text, why string) {
	var special rune
	text = strings.Map(func(r rune) rune {
		if !unicode.Is(unicode.Zs, r) || r == ' ' {
			return r
		}
		if special == 0 {
			special = r
		}
		return ' '
	}, reInlineComment.ReplaceAllString(l.text, ""))
	matches := func(s string) bool { return reFieldBullet.MatchString(s) || reFileBullet.MatchString(s) }
	if special != 0 && matches(text) && !matches(l.text) {
		why = fmt.Sprintf(": lleva un espacio especial (%U), escribí uno normal", special)
	}
	return strings.TrimRightFunc(text, unicode.IsSpace), why
}

// quote follows the ~~~ fences and HTML comments of a spec, whose lines are
// examples for a task's warning. The parser reads a header inside one, so the
// task it starts begins with none open.
type quote struct {
	tilde, comment bool
	cut            bool // a task began inside a ~~~ fence, whose end is still to come
}

// taskBegins ends what is open. Of a ~~~ fence it remembers the start: its
// closing mark does not open another.
func (q *quote) taskBegins() { *q = quote{cut: q.tilde || q.cut} }

// holds takes the marks of a line and says whether it is inside a quote.
func (q *quote) holds(line string) bool {
	if mark := strings.TrimSpace(line); !q.comment && strings.HasPrefix(mark, "~~~") {
		closes := q.tilde || q.cut && strings.Trim(mark, "~") == ""
		q.tilde, q.cut = !closes, false
		return true
	}
	if q.tilde {
		return true
	}
	inside, visible := q.comment, reInlineFile.ReplaceAllString(line, "")
	if opens, closes := strings.LastIndex(visible, "<!--"), strings.LastIndex(visible, "-->"); opens != closes {
		q.comment = opens > closes
	}
	return inside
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

func (d *droppedParts) addPaths(line int, paths []string, why string) {
	what := "archivo "
	if len(paths) > 1 {
		what = "archivos "
	}
	d.addToList(line, what+strings.Join(paths, ", ")+why)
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

// take gives the paths that a line which was not read meant for the list. One
// that is not of the list closes it.
func (f *filesList) take(text string) []string {
	bullet, indent := reBullet.FindStringSubmatch(text), indentOf(text)
	nested := indent > f.indent
	var paths []string
	if bullet == nil {
		if named, only := pathsIn(text); nested && only && !f.bullets {
			paths = named
		}
	} else if m := reFileBullet.FindStringSubmatch(text); m != nil && (nested || f.flat) {
		paths = []string{m[1]}
	} else if nested || f.flat {
		paths = listedPaths(bullet[1], nested && indent <= f.path)
		if indent > f.path && len(paths) == 1 && reDotted.MatchString(paths[0]) && !isPath(paths[0], false) {
			paths = nil // fmt.Println, a note on the path above
		}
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
	if paths, only := pathsIn(withoutNotes(text)); only {
		return paths
	}
	if paths, _ := pathsIn(text); len(paths) > 0 {
		rest, opens := strings.CutPrefix(strings.TrimLeft(text, "`*"), paths[0])
		if sure || opens && rePathNote.MatchString(rest) {
			return paths[:1]
		}
	} else if m := reLeadingRef.FindStringSubmatch(text); m != nil && sure {
		return []string{m[1]}
	}
	return nil
}

func withoutNotes(text string) string { return reParens.ReplaceAllString(text, "$1") }

// inlinePaths are the paths in the value of a Files field that the parser did
// not take: it takes what is between backticks. After one of those, the same
// item goes on with a note on it, unless it is another path.
func inlinePaths(value string) []string {
	const taken = "\x00"
	var out []string
	for _, item := range reJoin.Split(reInlineFile.ReplaceAllString(withoutNotes(value), taken), -1) {
		rest := strings.ReplaceAll(item, taken, " ")
		if paths, only := pathsIn(rest); only || rest == item {
			out = append(out, paths...)
		}
	}
	return out
}

// pathsIn lists the paths text names. only says it holds nothing else, and
// then a word such as internal/atomize or go.sum is one too: beside others it
// may be "client/server".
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
		case reDirectory.MatchString(word) || reDotted.MatchString(word):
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
		_, only := pathsIn(withoutNotes(value))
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
	if key == "files" && (value == "" || reLabelNote.MatchString(value)) {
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
		if strings.TrimSpace(l.text) == "" {
			continue
		}
		text, why := l.plain()
		if l.quoted || text == "" {
			list.ends(l)
			continue
		}
		above := belowField
		belowField = true

		if key, label, raw, ok := l.field(); ok {
			value := strings.TrimSpace(reInlineComment.ReplaceAllString(raw, ""))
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
				if value != "" && !reEstimate.MatchString(raw) {
					d.add(l.no, "estimate", "campo "+label+" sin un número al inicio", "'- **"+label+"**: 2h'")
				}
			case "files":
				list = filesList{open: true, indent: indentOf(l.text), flat: value == "", path: noPathYet}
				if paths := inlinePaths(value); len(paths) > 0 {
					d.addPaths(l.no, paths, "")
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
			if next, _ = n.plain(); next != "" {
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
				d.add(l.no, "field", "campo "+label+why, "'- **"+label+"**: "+value+"'")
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
		paths := list.take(text)
		if len(paths) == 0 {
			list.ends(l)
			continue
		}
		belowField = true
		if list.cut != 0 {
			d.addToList(list.cut, "corta la lista de archivos")
			list.cut = 0
		}
		d.addPaths(l.no, paths, why)
	}
	if len(d.problems) == 0 {
		return 0, ""
	}
	return d.line, d.text()
}
