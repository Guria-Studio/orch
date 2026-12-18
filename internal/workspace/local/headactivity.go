package local

import (
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// maxGitFileLine bounds how much of a .git file is read: only its first line
// is a gitdir pointer, so nothing past this is needed.
const maxGitFileLine = 4096

// headActivity is when the git dir's HEAD last moved: the mtime of
// <gitDir>/logs/HEAD, which git appends to on every checkout, commit and
// reset, else the mtime of <gitDir>/HEAD. Zero when neither can be statted.
// No git process runs.
func headActivity(gitDir string) time.Time {
	if gitDir == "" {
		return time.Time{}
	}
	for _, name := range []string{filepath.Join("logs", "HEAD"), "HEAD"} {
		if fi, err := os.Lstat(filepath.Join(gitDir, name)); err == nil {
			return fi.ModTime()
		}
	}
	return time.Time{}
}

// folderHeadAt is the RFC 3339 UTC time of the HEAD activity of the checkout
// or linked worktree at root; "" when unknown.
func folderHeadAt(root string) string {
	t := headActivity(gitDirOf(root))
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(time.RFC3339)
}

// gitDirOf is the git dir of the checkout or linked worktree at root: root's
// .git when that is a directory, or the path its .git file names after
// "gitdir: " (a linked worktree's own dir, <repo>/.git/worktrees/<name>),
// resolved against root when relative. "" when there is no .git or the file
// names no gitdir.
func gitDirOf(root string) string {
	dot := filepath.Join(root, ".git")
	fi, err := os.Lstat(dot)
	if err != nil {
		return ""
	}
	if fi.IsDir() {
		return dot
	}
	if !fi.Mode().IsRegular() {
		return ""
	}
	line, ok := firstLine(dot)
	if !ok {
		return ""
	}
	target, ok := strings.CutPrefix(line, "gitdir: ")
	if !ok {
		return ""
	}
	target = strings.TrimSpace(target)
	if target == "" {
		return ""
	}
	if !filepath.IsAbs(target) {
		target = filepath.Join(root, target)
	}
	return filepath.Clean(target)
}

// firstLine is the first line of the file at path, read at most
// maxGitFileLine bytes in; false when the file cannot be opened.
func firstLine(path string) (string, bool) {
	f, err := os.Open(path) // #nosec G304 -- the .git file of a checkout the caller already admitted as a root
	if err != nil {
		return "", false
	}
	defer func() { _ = f.Close() }()
	buf := make([]byte, maxGitFileLine)
	n, err := io.ReadFull(f, buf)
	if err != nil && err != io.ErrUnexpectedEOF && err != io.EOF {
		return "", false
	}
	s := string(buf[:n])
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	return strings.TrimSpace(s), true
}
