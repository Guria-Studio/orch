package local

import (
	"context"
	"io/fs"
	"strings"

	"github.com/Guria-Studio/orch/internal/workspace"
)

// MaxMentions is how many matches FindMentions returns.
const MaxMentions = 50

// FindMentions is the files and folders below root to @-mention for query,
// in walk order, up to 50: those whose name contains it, ignoring case, or,
// for a query with a slash, whose path does. .git and node_modules are
// skipped, as Find skips them. The walk runs inside the os.Root, so a
// symlink resolving outside root is never followed.
func (f Files) FindMentions(ctx context.Context, root, query string) ([]workspace.Entry, error) {
	q := strings.ToLower(strings.TrimSpace(query))
	if q == "" {
		return nil, nil
	}
	r, err := f.Admit(ctx, root)
	if err != nil {
		return nil, err
	}
	defer func() { _ = r.Close() }()
	byPath := strings.Contains(q, "/")
	var out []workspace.Entry
	err = fs.WalkDir(r.FS(), ".", func(p string, d fs.DirEntry, err error) error {
		if err != nil || p == "." {
			return nil
		}
		if ctx.Err() != nil {
			return fs.SkipAll
		}
		if d.IsDir() && skipFind[d.Name()] {
			return fs.SkipDir
		}
		hay := strings.ToLower(d.Name())
		if byPath {
			hay = strings.ToLower(p)
		}
		if strings.Contains(hay, q) {
			out = append(out, workspace.Entry{Name: d.Name(), Path: p, Dir: d.IsDir()})
			if len(out) >= MaxMentions {
				return fs.SkipAll
			}
		}
		return nil
	})
	if err == nil {
		err = ctx.Err()
	}
	return out, err
}
