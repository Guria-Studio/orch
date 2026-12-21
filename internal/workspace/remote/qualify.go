package remote

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"path"
	"strings"

	"github.com/Guria-Studio/orch/internal/workspace"
)

// Qualification (arch 002, C6): an absolute path the server sends back is a
// path on the server, so the page would read it as a local one. The client
// rewrites each to remote://<server><path> (workspace.QualifyRoot) before it
// reaches the desktop. These helpers are pure: no I/O, no Client.

// qualifyPath is p as a remote root of server. A relative path (or "") is
// left alone: it is relative to a root the caller already holds. A root that
// is already qualified is left alone too, so applying this twice is the same
// as once.
func qualifyPath(server, p string) string {
	if !path.IsAbs(p) || strings.HasPrefix(p, "remote://") {
		return p
	}
	return workspace.QualifyRoot(server, p)
}

// qualifyWorktrees qualifies the Root of each task worktree of l.
func qualifyWorktrees(server string, l workspace.WorktreeList) workspace.WorktreeList {
	for i := range l.Worktrees {
		l.Worktrees[i].Root = qualifyPath(server, l.Worktrees[i].Root)
	}
	return l
}

// qualifyOverviews qualifies the Root of each folder of os and of each of its
// worktrees.
func qualifyOverviews(server string, os []workspace.FolderOverview) []workspace.FolderOverview {
	for i := range os {
		os[i].Root = qualifyPath(server, os[i].Root)
		for j := range os[i].Worktrees {
			os[i].Worktrees[j].Root = qualifyPath(server, os[i].Worktrees[j].Root)
		}
	}
	return os
}

// qualifyTaskSource qualifies the worktree root of s.
func qualifyTaskSource(server string, s workspace.TaskSource) workspace.TaskSource {
	s.Root = qualifyPath(server, s.Root)
	return s
}

// qualifyRootFields is body, a JSON document, with every string value of a
// "root" member (at any depth) qualified. Nothing else changes: the other
// bytes are copied as they came. A body that is not valid JSON is returned as
// it is.
func qualifyRootFields(server string, body []byte) []byte {
	if !json.Valid(body) {
		return body
	}
	dec := json.NewDecoder(bytes.NewReader(body))
	var (
		out      []byte
		copied   int    // body[:copied] is already in out
		prevEnd  int    // end offset of the previous token
		stack    []byte // '{' or '[' per open container
		expKey   []bool // per container: the next string is an object key
		rootNext bool   // the previous token was the key "root"
	)
	valueDone := func() {
		if n := len(stack); n > 0 && stack[n-1] == '{' {
			expKey[n-1] = true
		}
	}
	for {
		tok, err := dec.Token()
		if err != nil {
			if errors.Is(err, io.EOF) {
				break
			}
			return body
		}
		end := int(dec.InputOffset())
		switch v := tok.(type) {
		case json.Delim:
			switch v {
			case '{', '[':
				stack = append(stack, byte(v))
				expKey = append(expKey, v == '{')
			default:
				stack = stack[:len(stack)-1]
				expKey = expKey[:len(expKey)-1]
				valueDone()
			}
			rootNext = false
		case string:
			if n := len(stack); n > 0 && stack[n-1] == '{' && expKey[n-1] {
				expKey[n-1] = false
				rootNext = v == "root"
				break
			}
			if rootNext {
				if q := qualifyPath(server, v); q != v {
					// The value's opening quote is the first one after the
					// previous token (past the colon and any blanks).
					start := prevEnd + bytes.IndexByte(body[prevEnd:end], '"')
					out = append(out, body[copied:start]...)
					out = append(out, quoteJSON(q)...)
					copied = end
				}
			}
			rootNext = false
			valueDone()
		default:
			rootNext = false
			valueDone()
		}
		prevEnd = end
	}
	if copied == 0 {
		return body
	}
	return append(out, body[copied:]...)
}

// quoteJSON is s as a JSON string, without HTML escaping.
func quoteJSON(s string) []byte {
	var b bytes.Buffer
	enc := json.NewEncoder(&b)
	enc.SetEscapeHTML(false)
	_ = enc.Encode(s)
	return bytes.TrimRight(b.Bytes(), "\n")
}
