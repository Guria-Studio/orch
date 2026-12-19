package local

import (
	"context"
	"errors"
	"path"
	"strings"

	"github.com/Guria-Studio/orch/internal/workspace"
)

// Transfer moves Items into Dir of root (C8, D7): one Admit for the batch,
// CleanRel on every path, nothing leaves the folder.
//
// STUB until F19.2.T1: only the simplest request is done here: one item, a
// move, no name clash, by a single Root.Rename. Several items, Copy and a
// clash answer a plain, uncoded "transfer: not implemented yet"; F19.2.T1
// replaces that with the batch engine (normalising, the preflight, copies,
// Resolve).
func (f Files) Transfer(ctx context.Context, root string, req workspace.TransferRequest) (workspace.TransferResult, error) {
	if len(req.Items) == 0 {
		return workspace.TransferResult{}, workspace.NewCoded("files.no_items", "there is nothing to move")
	}
	dir, err := CleanRel(req.Dir, true)
	if err != nil {
		return workspace.TransferResult{}, err
	}
	items := make([]string, len(req.Items))
	for i, it := range req.Items {
		if items[i], err = CleanRel(it, false); err != nil {
			return workspace.TransferResult{}, err
		}
	}
	r, err := f.Admit(ctx, root)
	if err != nil {
		return workspace.TransferResult{}, err
	}
	defer func() { _ = r.Close() }()

	if info, err := r.Stat(dir); err != nil || !info.IsDir() {
		shown := dir
		if shown == "." {
			shown = ""
		}
		return workspace.TransferResult{}, workspace.NewCoded("files.not_a_folder", shown+" is not a folder", "path", shown)
	}
	for _, it := range items {
		if dir == it || strings.HasPrefix(dir, it+"/") {
			name := path.Base(it)
			return workspace.TransferResult{}, workspace.NewCoded("files.into_itself", "cannot move "+name+" into itself", "name", name)
		}
	}

	if len(items) != 1 || req.Copy {
		return workspace.TransferResult{}, errTransferTodo
	}
	from := items[0]
	to := path.Join(dir, path.Base(from))
	if _, err := r.Lstat(from); err != nil {
		return workspace.TransferResult{}, err
	}
	if taken, err := exists(r, to); err != nil {
		return workspace.TransferResult{}, err
	} else if taken {
		return workspace.TransferResult{}, errTransferTodo
	}
	if err := r.Rename(from, to); err != nil {
		return workspace.TransferResult{}, err
	}
	return workspace.TransferResult{Items: []workspace.TransferItem{{From: from, To: to, Status: "moved"}}}, ctx.Err()
}

// errTransferTodo is what the unfinished cases answer until F19.2.T1.
var errTransferTodo = errors.New("transfer: not implemented yet")
