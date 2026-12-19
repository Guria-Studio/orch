package local

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path"
	"strings"
	"sync"

	"github.com/Guria-Studio/orch/internal/workspace"
)

// Transfer moves (or, with Copy, copies) Items into Dir of root (C8, C9; D7,
// D8, D9). One Admit for the batch, CleanRel on every path, nothing leaves
// the folder, a symlink is moved as a link and never followed.
//
// Validation first: no items, a Dir that is not a folder, an item that is
// Dir or above it refuse the whole call. Items are normalised (duplicates
// once, an item inside another selected item dropped). Then the preflight
// (D8): every item whose name is taken in Dir and has no Resolve entry is a
// TransferConflict; any conflict and the call returns them all and touches
// nothing. Then each item, in order, gets one TransferItem: skip, keep_both
// (Paste's copyName), replace (the existing entry to the Trash first;
// TrashDir unset → files.replace_unsupported), a move by Root.Rename, a copy
// through a staging name renamed into place last. The context is checked
// between items only; items not reached are not in Items.
//
// Batches on one root are serialised (transfer_lock.go).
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
	items = normaliseItems(items)

	unlock, err := lockTransfer(ctx, root)
	if err != nil {
		return workspace.TransferResult{}, err
	}
	defer unlock()

	t := transfer{f: f, ctx: ctx, root: root, r: r, dir: dir, req: req}
	if conflicts := t.preflight(items); len(conflicts) > 0 {
		return workspace.TransferResult{Conflicts: conflicts}, nil
	}
	var res workspace.TransferResult
	for _, it := range items {
		if err := ctx.Err(); err != nil {
			return res, err
		}
		if hook, ok := transferBeforeItem.Load(root); ok {
			hook.(func(string))(it)
		}
		res.Items = append(res.Items, t.one(it))
	}
	return res, nil
}

// transferBeforeItem holds, by root, a func tests run just before each item's
// turn (after the preflight), to delete an item or hold a batch. Keyed by
// root so tests on other roots running in parallel never see it.
var transferBeforeItem sync.Map // root -> func(item string)

// normaliseItems keeps the first of each path, in order, and drops a path
// inside another selected one (moving the folder moves it already).
func normaliseItems(items []string) []string {
	seen := make(map[string]bool, len(items))
	for _, it := range items {
		seen[it] = true
	}
	out := make([]string, 0, len(items))
	kept := make(map[string]bool, len(items))
	for _, it := range items {
		if kept[it] || insideAny(it, seen) {
			continue
		}
		kept[it] = true
		out = append(out, it)
	}
	return out
}

// insideAny says whether a proper ancestor of p is in set.
func insideAny(p string, set map[string]bool) bool {
	for d := path.Dir(p); d != "." && d != "/"; d = path.Dir(d) {
		if set[d] {
			return true
		}
	}
	return false
}

type transfer struct {
	f    Files
	ctx  context.Context
	root string
	r    *os.Root
	dir  string
	req  workspace.TransferRequest
}

// preflight is D8: a conflict for every item whose name is taken in dir —
// by an entry already there, or by an earlier item of this batch — and that
// has no resolution. An item already in dir is not a conflict (it is
// skipped as files.same_folder); an item that is gone already is left to
// its turn (files.vanished).
func (t transfer) preflight(items []string) []workspace.TransferConflict {
	var out []workspace.TransferConflict
	claimed := map[string]bool{} // targets earlier items of the batch will take
	for _, it := range items {
		if path.Dir(it) == t.dir {
			continue
		}
		info, err := t.r.Lstat(it)
		if err != nil {
			continue
		}
		target := path.Join(t.dir, path.Base(it))
		existing, err := t.r.Lstat(target)
		taken := err == nil || claimed[target]
		if taken && t.req.Resolve[it] == "" {
			out = append(out, workspace.TransferConflict{
				Item:        it,
				Existing:    target,
				ItemDir:     info.IsDir(),
				ExistingDir: err == nil && existing.IsDir(),
			})
		}
		claimed[target] = true
	}
	return out
}

// one does one item's turn and says what became of it.
func (t transfer) one(item string) workspace.TransferItem {
	out := workspace.TransferItem{From: item}
	fail := func(err error) workspace.TransferItem {
		out.Status = "failed"
		out.Code, out.Params = workspace.CodeOf(err)
		out.Error = err.Error()
		return out
	}
	if path.Dir(item) == t.dir {
		err := workspace.NewCoded("files.same_folder", path.Base(item)+" is already in that folder", "path", item)
		out.Status, out.Error = "skipped", err.Error()
		out.Code, out.Params = workspace.CodeOf(err)
		return out
	}
	info, err := t.r.Lstat(item)
	if errors.Is(err, os.ErrNotExist) {
		return fail(vanished(item))
	} else if err != nil {
		return fail(err)
	}
	isLink := info.Mode()&os.ModeSymlink != 0
	if t.req.Copy {
		switch {
		case isLink:
			return fail(workspace.NewCoded("files.symlink_not_copied", item+" is a symlink; not copied", "path", item))
		case !info.IsDir() && !info.Mode().IsRegular():
			return fail(fmt.Errorf("%s is not a regular file or folder", item))
		}
	}

	name := path.Base(item)
	target := path.Join(t.dir, name)
	taken, err := exists(t.r, target)
	if err != nil {
		return fail(err)
	}
	replace := false
	if taken {
		switch res := t.req.Resolve[item]; res {
		case "skip":
			out.Status = "skipped"
			return out
		case "keep_both":
			if target, err = freeCopyName(t.r, t.dir, name, info.IsDir()); err != nil {
				return fail(err)
			}
		case "replace":
			if t.f.opts.TrashDir == "" {
				return fail(workspace.NewCoded("files.replace_unsupported", "replacing is not supported here"))
			}
			if strings.HasPrefix(item, target+"/") {
				return fail(fmt.Errorf("cannot replace %s: it holds %s", name, item))
			}
			replace = true
		default:
			// Taken since the preflight (by another writer): never overwrite.
			return fail(fmt.Errorf("%s already exists", target))
		}
	}

	if !t.req.Copy {
		if replace {
			if err := t.trash(target); err != nil {
				return fail(err)
			}
			out.Replaced = true
		}
		if err := t.r.Rename(item, target); err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return fail(vanished(item))
			}
			return fail(err)
		}
		out.To, out.Status = target, "moved"
		return out
	}

	// A copy: whole under a staging name first, so a failure never leaves a
	// half copy under the final name, and the existing entry is trashed only
	// once the copy is complete (NFR-6).
	staging, err := stagingName(t.dir, name)
	if err != nil {
		return fail(err)
	}
	var skipped []string
	if info.IsDir() {
		err = copyTreeIn(t.r, item, staging, info.Mode(), &skipped)
	} else {
		err = copyFileIn(t.r, item, staging, info.Mode())
	}
	if err == nil && replace {
		if err = t.trash(target); err == nil {
			out.Replaced = true
		}
	}
	if err == nil {
		err = t.r.Rename(staging, target)
	}
	if err != nil {
		_ = t.r.RemoveAll(staging)
		if errors.Is(err, os.ErrNotExist) {
			if _, lerr := t.r.Lstat(item); errors.Is(lerr, os.ErrNotExist) {
				return fail(vanished(item))
			}
		}
		return fail(err)
	}
	for i, s := range skipped {
		skipped[i] = path.Join(target, s)
	}
	out.To, out.Status, out.Skipped = target, "copied", skipped
	return out
}

// trash sends the existing entry rel to the local Trash (Options.TrashDir).
// It runs to the end even if the batch's context is cancelled meanwhile: the
// context is only checked between items.
func (t transfer) trash(rel string) error {
	return t.f.Trash(context.WithoutCancel(t.ctx), t.root, rel)
}

func vanished(item string) error {
	return workspace.NewCoded("files.vanished", item+" disappeared before it could be moved", "path", item)
}

// freeCopyName is the first of "name copy.ext", "name copy 2.ext"... free in dir.
func freeCopyName(r *os.Root, dir, name string, isDir bool) (string, error) {
	for n := 1; n <= 10000; n++ {
		cand := path.Join(dir, copyName(name, isDir, n))
		taken, err := exists(r, cand)
		if err != nil {
			return "", err
		}
		if !taken {
			return cand, nil
		}
	}
	return "", fmt.Errorf("no free name for %s", name)
}

// stagingName is ".<name>.orch-partial-<8 hex>" in dir.
func stagingName(dir, name string) (string, error) {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return path.Join(dir, "."+name+".orch-partial-"+hex.EncodeToString(b[:])), nil
}
