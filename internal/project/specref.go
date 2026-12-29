package project

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strings"
	"time"
	"unicode"

	"github.com/Guria-Studio/orch/internal/atomize"
	"github.com/Guria-Studio/orch/internal/guard"
)

// SpecRefCheck is what a task's specRef resolves to inside one directory: a
// project root, or the worktree a task is about to run in (#341, #342).
//
// The two directories can disagree, and that disagreement is the bug: `orch
// atomize` reads specs from the operator's working tree, while a task's
// worktree starts from the base branch, so a spec written but never committed
// and pushed is there for the first and missing for the second.
type SpecRefCheck struct {
	// Ref is the specRef as written in tasks.json.
	Ref string
	// File is the spec's path relative to the directory checked, slash
	// separated: the candidate that exists, or spec_root/<file> when none
	// does. Empty when Ref names no file.
	File string
	// Anchor is what follows `#` in Ref, or "".
	Anchor string
	// FileFound says File exists in the directory checked.
	FileFound bool
	// AnchorFound says File has a heading for Anchor. True when there is no
	// anchor to look for, false when the file itself is missing.
	AnchorFound bool
}

// OK is a spec ref an agent can follow: no ref at all, or a file that exists
// and holds its anchor.
func (c SpecRefCheck) OK() bool {
	return c.Ref == "" || (c.FileFound && c.AnchorFound)
}

// CheckSpecRef resolves specRef under dir the way SpecOutline does: under
// spec_root first, then as written, because specs from before bug 12 carry the
// `specs/` prefix themselves. A spec that exists and cannot be read is an
// error; one that is not there is a result.
func CheckSpecRef(dir, specRoot, specRef string) (SpecRefCheck, error) {
	file, anchor, _ := strings.Cut(specRef, "#")
	c := SpecRefCheck{Ref: specRef, Anchor: anchor}
	if file == "" {
		c.AnchorFound = specRef == ""
		return c, nil
	}
	data, rel, found, err := readSpec(dir, specRoot, file)
	if err != nil {
		return c, err
	}
	c.File = rel
	if !found {
		return c, nil
	}
	c.FileFound = true
	c.AnchorFound = anchor == "" || HasAnchor(string(data), anchor)
	return c, nil
}

// SpecCandidates are the paths a specRef's file is looked for at, relative to
// a project root, in order.
func SpecCandidates(specRoot, file string) []string {
	if specRoot == "" {
		return []string{filepath.ToSlash(filepath.Clean(file))}
	}
	return []string{
		filepath.ToSlash(filepath.Join(specRoot, file)),
		filepath.ToSlash(filepath.Clean(file)),
	}
}

// readSpec reads the first candidate for file that exists under dir, and
// returns its path relative to dir. Not found is (nil, spec_root/file, false,
// nil). Its callers send what it reads to no provider.
func readSpec(dir, specRoot, file string) ([]byte, string, bool, error) {
	return readSpecWith(dir, specRoot, file, func(rel string) ([]byte, error) {
		return os.ReadFile(filepath.Join(dir, filepath.FromSlash(rel))) // #nosec G304 -- a spec path inside the operator's own project or a task worktree.
	})
}

// readSpecWith is readSpec through read. A candidate that may not be read
// (guard.ReadRepoFile) is passed over, and is the error when no other one is
// found.
func readSpecWith(dir, specRoot, file string, read func(rel string) ([]byte, error)) ([]byte, string, bool, error) {
	candidates := SpecCandidates(specRoot, file)
	var refused error
	for _, rel := range candidates {
		data, err := read(rel)
		var no *guard.Refused
		switch {
		case errors.Is(err, os.ErrNotExist):
			continue
		case errors.As(err, &no):
			if refused == nil {
				refused = fmt.Errorf("reading spec: %w", no)
			}
			continue
		case err != nil:
			return nil, rel, false, fmt.Errorf("reading spec %s: %w", filepath.Join(dir, filepath.FromSlash(rel)), err)
		}
		return data, rel, true, nil
	}
	return nil, candidates[0], false, refused
}

var (
	headingLine = regexp.MustCompile(`^\s{0,3}#{1,6}\s+(.*?)\s*#*\s*$`)
	explicitID  = regexp.MustCompile(`(?:\{#|\bid="|\bname=")([^"}]+)`)
)

// HasAnchor reports whether markdown has a heading for anchor.
//
// Three spellings count, because three kinds of spec reach tasks.json: a
// heading that starts with the anchor as its own word (`### F11.1.T1 — Load
// the dataset`, which is what `orch atomize` writes specRefs from; the next
// character must not continue the id, so F1.1.T1 does not match F1.1.T10), a
// GitHub-style slug of the whole heading (`#load-the-dataset`), and an
// explicit `{#id}` or `<a id="...">`. Fenced code blocks are skipped: a spec
// showing the format in an example is not a spec that has the section.
func HasAnchor(markdown, anchor string) bool {
	anchor = strings.TrimSpace(anchor)
	if anchor == "" {
		return true
	}
	inFence := false
	for _, line := range strings.Split(markdown, "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.HasPrefix(strings.TrimSpace(line), "```") {
			inFence = !inFence
			continue
		}
		if inFence {
			continue
		}
		for _, m := range explicitID.FindAllStringSubmatch(line, -1) {
			if m[1] == anchor {
				return true
			}
		}
		m := headingLine.FindStringSubmatch(line)
		if m == nil {
			continue
		}
		text := m[1]
		if rest, ok := strings.CutPrefix(text, anchor); ok && !continuesID(rest) {
			return true
		}
		if slug(text) == strings.ToLower(anchor) {
			return true
		}
	}
	return false
}

// SpecSection is the part of the spec specRef points at, read under dir as
// CheckSpecRef resolves it: the anchor's heading down to the next heading of
// the same level or higher, or the whole file without an anchor. "" when the
// file or the anchor is not there (#539: what the reviewer is shown).
//
// A task's section is what `orch atomize` reads as that task: a heading of its
// own level ends it only when atomize ends the task there, so `### Contract`
// is part of it. A higher heading that is no header of the format ends it only
// after the task's first field bullet, as a `## Notes` that follows the fields
// does: before them, what comes under it is still the task's, code and all.
//
// Where code starts and ends has two readings. atomize, like HasAnchor, goes in
// or out at every ``` line and knows no ~~~; Markdown pairs the fences. They
// part on a fence inside another, or on one that never closes. So the header
// that ends a task counts when either puts it outside code, or one stray fence
// would run a task into the next ones, and any other heading only when both do,
// or a comment in a script would cut the task. An anchor that is not a task has
// the first reading alone.
func SpecSection(dir, specRoot, specRef string, from guard.Checkout) (string, error) {
	file, anchor, _ := strings.Cut(specRef, "#")
	if file == "" {
		return "", nil
	}
	data, _, found, err := readSpecWith(dir, specRoot, file, func(rel string) ([]byte, error) {
		return guard.ReadRepoFile(dir, rel, from)
	})
	if err != nil || !found {
		return "", err
	}
	return SectionOf(string(data), anchor), nil
}

// SectionOf is SpecSection of a spec already read.
func SectionOf(markdown, anchor string) string {
	if strings.TrimSpace(anchor) == "" {
		return markdown
	}
	var (
		lines        = strings.Split(markdown, "\n")
		start, level int
		isTask       bool
		inFence      bool      // as atomize reads it
		fence        codeFence // as Markdown does, from the section's heading on
		marks        atomize.TaskEnds
		field        bool // the task has given one
	)
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if strings.HasPrefix(trimmed, "```") {
			inFence = !inFence
		}
		var header, quoted bool
		if !inFence {
			header, quoted = marks.Read(line)
		}
		n := 0
		if !inFence && headingLine.MatchString(line) {
			n = len(trimmed) - len(strings.TrimLeft(trimmed, "#"))
		}
		if level == 0 {
			if n > 0 && HasAnchor(line, anchor) {
				start, level = i, n
				isTask = PackageKey(strings.TrimSpace(anchor)) != "" && atomize.EndsTask(line)
			}
			continue
		}
		ends := n > 0 && n <= level
		if isTask {
			inCode := fence.holds(line)
			// Code to Markdown; headingLine takes a tab for a space.
			tabbed := strings.HasPrefix(strings.TrimLeft(line, " "), "\t")
			ends = header || inFence && !inCode && atomize.EndsTask(line) ||
				field && n > 0 && n < level && !inCode && !tabbed
			field = field || !inFence && !inCode && !quoted && atomize.IsField(line)
		}
		if ends {
			return strings.Join(lines[start:i], "\n")
		}
	}
	if level == 0 {
		return ""
	}
	return strings.Join(lines[start:], "\n")
}

// codeFence follows the fenced code blocks of a Markdown file: its value is
// the fence that is open, or "".
type codeFence string

// holds reads the file's next line and says it is part of a fenced block, the
// two fences included. A fence closes with the same character, at least as
// many times, and nothing after it. Its indent is not looked at, since a list
// moves it, as `orch atomize` does.
func (f *codeFence) holds(line string) bool {
	line = strings.TrimSpace(line)
	if *f != "" {
		if strings.HasPrefix(line, string(*f)) && strings.Trim(line, string((*f)[:1])) == "" {
			*f = ""
		}
		return true
	}
	for _, char := range []string{"`", "~"} {
		info := strings.TrimLeft(line, char)
		// A backtick after a run of them closes code inside the line.
		if n := len(line) - len(info); n >= 3 && (char == "~" || !strings.Contains(info, char)) {
			*f = codeFence(line[:n])
			return true
		}
	}
	return false
}

// continuesID says the text right after a matched prefix is still part of the
// same identifier: `F1.1.T1` followed by `0`, or by `.2`.
func continuesID(rest string) bool {
	if rest == "" {
		return false
	}
	r := []rune(rest)
	if unicode.IsLetter(r[0]) || unicode.IsDigit(r[0]) || r[0] == '_' {
		return true
	}
	return (r[0] == '.' || r[0] == '-') && len(r) > 1 && (unicode.IsLetter(r[1]) || unicode.IsDigit(r[1]))
}

// slug is GitHub's heading anchor: lower-cased, punctuation dropped, spaces
// to hyphens.
func slug(text string) string {
	var b strings.Builder
	for _, r := range strings.ToLower(text) {
		switch {
		case unicode.IsLetter(r) || unicode.IsDigit(r) || r == '-' || r == '_':
			b.WriteRune(r)
		case r == ' ':
			b.WriteByte('-')
		}
	}
	return b.String()
}

// SpecGitState is where a spec file stands in git, relative to the branch a
// task's worktree starts from.
type SpecGitState struct {
	// InRepo is false when the directory is not inside a git work tree; the
	// other fields are then meaningless.
	InRepo bool
	// Untracked and Modified describe the working tree against HEAD.
	Untracked bool
	Modified  bool
	// BaseRef is the ref the file was looked for in: origin/<base> when the
	// remote-tracking branch exists, else the local <base>, else "" (no base
	// to compare against, and OnBase is meaningless).
	BaseRef string
	// OnBase says the file exists in BaseRef.
	OnBase bool
}

// gitTimeout bounds each git command here. They are local reads; a git that
// takes this long is hung, and a warning is not worth hanging a command for.
const gitTimeout = 10 * time.Second

// BaseRef is the ref a task's worktree starts from, as far as the local
// repository knows: origin/<base> when that remote-tracking branch exists,
// else the local <base>, else "". dir must be inside the repository.
func BaseRef(dir, base string) string {
	if base == "" {
		base = "main"
	}
	for _, ref := range []string{"origin/" + base, base} {
		if _, err := git(dir, "rev-parse", "--verify", "--quiet", ref+"^{commit}"); err == nil {
			return ref
		}
	}
	return ""
}

// InGitRepo says dir is inside a git work tree.
func InGitRepo(dir string) bool {
	out, err := git(dir, "rev-parse", "--is-inside-work-tree")
	return err == nil && strings.TrimSpace(out) == "true"
}

// ExistsAtRef says relPath (relative to dir, slash separated) exists in ref.
func ExistsAtRef(dir, ref, relPath string) bool {
	_, err := git(dir, "cat-file", "-e", ref+":./"+relPath)
	return err == nil
}

// ReadAtRef reads relPath (relative to dir) as it is in ref.
func ReadAtRef(dir, ref, relPath string) (string, error) {
	return git(dir, "show", ref+":./"+relPath)
}

// GitStateOf reports where relPath (relative to dir) stands against base.
func GitStateOf(dir, relPath, base string) SpecGitState {
	if !InGitRepo(dir) {
		return SpecGitState{}
	}
	st := SpecGitState{InRepo: true}
	if _, err := git(dir, "ls-files", "--error-unmatch", "--", relPath); err != nil {
		st.Untracked = true
	} else if _, err := git(dir, "diff", "--quiet", "HEAD", "--", relPath); err != nil {
		st.Modified = true
	}
	st.BaseRef = BaseRef(dir, base)
	if st.BaseRef != "" {
		st.OnBase = ExistsAtRef(dir, st.BaseRef, relPath)
	}
	return st
}

// git runs one read-only git command in dir.
func git(dir string, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(context.Background(), gitTimeout)
	defer cancel()
	// #nosec G204 -- fixed git subcommands; the only variable parts are a ref and a path from the operator's own project.
	cmd := exec.CommandContext(ctx, "git", append([]string{"-C", dir}, args...)...)
	cmd.Env = guard.ReadOnly(os.Environ())
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git %s: %w", strings.Join(args, " "), err)
	}
	return string(out), nil
}
