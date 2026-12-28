package verify

// What Open Code Review is told besides the diff: the task, its spec's
// section, the checklist and the project's rules. It is another provider, so
// all of it is read from the base commit's objects, never from the worktree:
// a link there could name any file of the machine, and the change under review
// could write its own brief.

import (
	"context"
	"errors"
	"log/slog"
	"os"
	"path"
	"path/filepath"
	"slices"
	"strings"

	"github.com/Guria-Studio/orch/internal/ci"
	"github.com/Guria-Studio/orch/internal/contract"
	"github.com/Guria-Studio/orch/internal/guard"
	"github.com/Guria-Studio/orch/internal/knowledge"
	"github.com/Guria-Studio/orch/internal/project"
)

// baseFiles reads the files of dir's repository as they are in rev.
type baseFiles struct {
	ctx       context.Context
	dir, rev  string
	protected []string
	from      guard.Checkout
	refused   []contract.UnreadFile
	tree      map[string]treeEntry
}

func (b *baseFiles) refuse(file, why string) {
	if !slices.ContainsFunc(b.refused, func(u contract.UnreadFile) bool { return u.File == file }) {
		b.refused = append(b.refused, contract.UnreadFile{File: file, Reason: why})
	}
}

// treeEntry is one file or folder of a commit.
type treeEntry struct{ mode, kind, id string }

// entry is what rev holds as name; false when it holds nothing. The tree is
// listed once: the review's timeout pays for every git run.
func (b *baseFiles) entry(name string) (treeEntry, bool) {
	if b.tree == nil {
		b.tree = map[string]treeEntry{}
		out, err := git(b.ctx, b.dir, nil, "", "ls-tree", "-r", "-t", "-z", b.rev)
		if err != nil {
			slog.Warn("verify: reading the base commit failed; Open Code Review gets no file of it", "err", err)
		}
		for _, line := range strings.Split(out, "\x00") {
			info, file, found := strings.Cut(line, "\t")
			if f := strings.Fields(info); found && len(f) == 3 {
				b.tree[file] = treeEntry{mode: f[0], kind: f[1], id: f[2]}
			}
		}
	}
	e, ok := b.tree[name]
	return e, ok
}

// linked reports whether name, or a folder on the way to it, is a symbolic
// link in rev.
func (b *baseFiles) linked(name string) bool {
	parts := strings.Split(name, "/")
	for i := range parts {
		if e, ok := b.entry(strings.Join(parts[:i+1], "/")); ok && e.mode == "120000" {
			return true
		}
	}
	return false
}

// read returns the file called name in rev. A file that may not be sent is
// refused and said in refused, as is one that only the worktree has.
func (b *baseFiles) read(name string) (string, bool) {
	clean := path.Clean(filepath.ToSlash(name))
	switch {
	case path.IsAbs(clean) || clean == ".." || strings.HasPrefix(clean, "../"):
		// The person's own choice: no commit holds it.
		text, err := guard.ReadRepoFile(b.dir, clean, b.from)
		var no *guard.Refused
		if errors.As(err, &no) {
			b.refuse(name, no.Why)
		}
		return string(text), err == nil
	case secretPath(clean, b.protected):
		b.refuse(name, "a secret or protected file")
	case b.linked(clean):
		b.refuse(name, "a symbolic link")
	default:
		e, ok := b.entry(clean)
		if !ok || e.kind != "blob" {
			if _, err := os.Lstat(filepath.Join(b.dir, filepath.FromSlash(clean))); err == nil {
				b.refuse(name, "not in the base commit")
			}
			return "", false
		}
		text, err := git(b.ctx, b.dir, nil, "", "cat-file", "blob", e.id)
		if err != nil {
			slog.Warn("verify: reading the base commit failed", "file", name, "err", err)
			return "", false
		}
		return text, true
	}
	return "", false
}

// spec is the section specRef points at.
func (b *baseFiles) spec(specRoot, specRef string) string {
	file, anchor, _ := strings.Cut(specRef, "#")
	if file == "" {
		return ""
	}
	for _, name := range project.SpecCandidates(specRoot, file) {
		if text, ok := b.read(name); ok {
			return project.SectionOf(text, anchor)
		}
	}
	return ""
}

// checklist is checklist, from rev.
func (b *baseFiles) checklist(configured string) string {
	for _, name := range checklists(configured) {
		if text, ok := b.read(name); ok && strings.TrimSpace(text) != "" {
			return text
		}
	}
	return ci.BuiltinChecklist
}

// rules are the operator's rules of rev whose area covers one of changed.
func (b *baseFiles) rules(changed []string) []knowledge.Lesson {
	dir := filepath.ToSlash(knowledge.Dir)
	if b.linked(dir) {
		b.refuse(dir, "a symbolic link")
		return nil
	}
	b.entry(dir) // lists the tree
	var names []string
	for name := range b.tree {
		if path.Dir(name) == dir && path.Ext(name) == ".md" {
			names = append(names, name)
		}
	}
	slices.Sort(names)
	var all []knowledge.Lesson
	for _, name := range names {
		text, ok := b.read(name)
		if !ok {
			continue
		}
		lesson, err := knowledge.Parse([]byte(text))
		if err != nil {
			b.refuse(name, "not a readable rule")
			continue
		}
		all = append(all, lesson)
	}
	return knowledge.Rules(all, changed)
}

// ocrBackground is the background of the change c, and what was left out of it.
func (v Verifier) ocrBackground(ctx context.Context, req contract.VerifyRequest, c ocrChange) (string, []contract.UnreadFile) {
	b := &baseFiles{ctx: ctx, dir: req.Dir, rev: c.base, protected: v.Protected, from: v.checkout(ctx, req.Dir)}
	brief := briefOf(req, b.spec(v.SpecRoot, req.SpecRef))
	list := b.checklist(v.Cfg.Checklist)
	var rules []knowledge.Lesson
	if v.Rules {
		changed := make([]string, len(c.files))
		for i, f := range c.files {
			changed[i] = f.name
		}
		rules = b.rules(changed)
	}
	if v.own.note != "" {
		brief = v.own.note + "\n\n" + brief
	}
	return brief + "\n" + withRules(list, rules), b.refused
}
