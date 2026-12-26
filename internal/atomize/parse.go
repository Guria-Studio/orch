// Package atomize ports orchestrator/atomize.py: parsing markdown specs
// (docs/SPEC-FORMAT.md) into tasks, and merging them non-destructively into
// an existing tasks.json. See parse.go (parser), dropped.go (what the parser
// did not read in a task), merge.go (merge rules), diff.go (human-readable
// diff), write.go (Apply/backup) and atomize.go (the top-level Atomize entry
// point).
package atomize

import (
	"fmt"
	"io/fs"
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

// IsField says line is a bullet that gives a task one of its fields, as
// ParseText reads it. A bold label that names no field is not one.
func IsField(line string) bool {
	m := reFieldBullet.FindStringSubmatch(line)
	if m == nil {
		return false
	}
	_, ok := fieldMap[strings.ToLower(strings.TrimSpace(m[1]))]
	return ok
}

// TaskEnds reads the lines of one spec in order and says which end the task
// above them, as ParseText does: unlike EndsTask it knows the `~~~` fences and
// HTML comments, where ParseText passes over a malformed header. The lines of
// a ``` fence are not for it. The zero value is the start of a file.
type TaskEnds struct{ tilde, comment bool }

// Read takes the next line. quoted says it is in such a fence or comment.
func (e *TaskEnds) Read(line string) (ends, quoted bool) {
	if rePhase.MatchString(line) || rePackage.MatchString(line) || reTask.MatchString(line) {
		return true, false
	}
	if e.quotes(line) {
		return false, true
	}
	h, ok := unreadHeader(line)
	return ok && h.sure, false
}

// quotes takes the marks of a line that is no well-formed header, and says
// whether it is one or is inside what they open.
func (e *TaskEnds) quotes(line string) bool {
	trimmed := strings.TrimSpace(line)
	switch {
	case e.comment:
		e.comment = !strings.Contains(trimmed, "-->")
	case strings.HasPrefix(trimmed, "~~~"):
		e.tilde = !e.tilde
	case strings.HasPrefix(trimmed, "<!--"):
		e.comment = !strings.Contains(trimmed, "-->")
	default:
		return e.tilde
	}
	return true
}

// EndsTask says line ends the task above it: it is the header of a phase, a
// package or a task, or surely meant to be one. ParseText keeps any other
// heading in the task. It reads the line alone, not the fence it may be in, nor
// the HTML comment: ParseText passes over a malformed header inside one.
func EndsTask(line string) bool {
	if rePhase.MatchString(line) || rePackage.MatchString(line) || reTask.MatchString(line) {
		return true
	}
	h, ok := unreadHeader(line)
	return ok && h.sure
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
	var marks TaskEnds
	// The same for the lines a task's warning is about, with its own end.
	var quoted quote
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

		isQuoted := quoted.holds(line)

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
			quoted.taskBegins()
			continue
		}

		if !marks.quotes(line) {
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
		taskLines = append(taskLines, taskLine{no: bodyStart + lineno, text: line, state: taskState, quoted: isQuoted})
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
