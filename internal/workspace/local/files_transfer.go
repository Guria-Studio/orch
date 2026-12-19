package local

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"strings"
	"sync"
	"syscall"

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
// through a staging name renamed into place last. A move whose rename fails
// with EXDEV (a mount inside the folder) falls back to that staged copy and
// removes the source only once the copy is in place (staged). The context is
// checked between items, and inside a staged copy, where cancelling removes
// the staging entry and leaves the source as it was; a plain rename is not
// interrupted. Items not reached are not in Items.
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
		err := transferRename(t.r, item, target)
		if errors.Is(err, syscall.EXDEV) {
			// A mount inside the folder: no atomic rename across it. Copy
			// whole under a staging name, rename that into place, and only
			// then remove the source (D9, NFR-6). A failure on the way
			// removes the staging entry and leaves the source as it was.
			if err = t.staged(item, name, target, info, true, nil); err != nil {
				return fail(t.cause(item, err))
			}
			out.To, out.Status = target, "moved"
			if err := t.r.RemoveAll(item); err != nil {
				// The item is whole at target; say the original is still there.
				out.Error = "moved, but " + item + " could not be removed: " + err.Error()
			}
			return out
		}
		if err != nil {
			return fail(t.cause(item, err))
		}
		out.To, out.Status = target, "moved"
		return out
	}

	// A copy: whole under a staging name first, so a failure never leaves a
	// half copy under the final name, and the existing entry is trashed only
	// once the copy is complete (NFR-6).
	var skipped []string
	beforeRename := func() error {
		if !replace {
			return nil
		}
		if err := t.trash(target); err != nil {
			return err
		}
		out.Replaced = true
		return nil
	}
	if err := t.staged(item, name, target, info, false, &skipped, beforeRename); err != nil {
		return fail(t.cause(item, err))
	}
	for i, s := range skipped {
		skipped[i] = path.Join(target, s)
	}
	out.To, out.Status, out.Skipped = target, "copied", skipped
	return out
}

// cause turns a not-exist error into files.vanished when the item itself is
// gone; any other error is returned as it is.
func (t transfer) cause(item string, err error) error {
	if errors.Is(err, os.ErrNotExist) {
		if _, lerr := t.r.Lstat(item); errors.Is(lerr, os.ErrNotExist) {
			return vanished(item)
		}
	}
	return err
}

// transferRename is the Root.Rename a move tries first; a variable so tests
// can make it fail with EXDEV, as a mount inside the folder would.
var transferRename = func(r *os.Root, from, to string) error { return r.Rename(from, to) }

// transferWriter wraps the writer of every file a staged copy writes; a
// variable so tests can make a write fail, or cancel, half-way.
var transferWriter = func(w io.Writer) io.Writer { return w }

// staged copies item whole to a fresh staging name in t.dir, runs the before
// funcs (a replace's trash), then renames the staging entry to target. Any
// failure, a cancelled context included, removes the staging entry; item is
// never touched. keepLinks (a move) recreates symlinks as links and refuses
// anything that is not a file, folder or link, so removing the source after
// loses nothing; without it (a copy) symlinks inside a folder are left out
// and listed in skipped. A symlink is never followed either way.
func (t transfer) staged(item, name, target string, info os.FileInfo, keepLinks bool, skipped *[]string, before ...func() error) error {
	staging, err := stagingName(t.dir, name)
	if err != nil {
		return err
	}
	err = t.copyEntry(item, staging, info, keepLinks, skipped)
	for _, b := range before {
		if err == nil {
			err = b()
		}
	}
	if err == nil {
		// staging and target share t.dir, so this rename never crosses a mount.
		err = t.r.Rename(staging, target)
	}
	if err != nil {
		_ = t.r.RemoveAll(staging)
		return err
	}
	return nil
}

// copyEntry copies src (described by info, from Lstat) to dest, both inside
// t.r, failing rather than overwriting.
func (t transfer) copyEntry(src, dest string, info os.FileInfo, keepLinks bool, skipped *[]string) error {
	if err := t.ctx.Err(); err != nil {
		return err
	}
	mode := info.Mode()
	switch {
	case mode&os.ModeSymlink != 0:
		if !keepLinks {
			return fmt.Errorf("%s is a symlink; not copied", src)
		}
		dst, err := t.r.Readlink(src)
		if err != nil {
			return err
		}
		return t.r.Symlink(dst, dest)
	case info.IsDir():
		return t.copyDir(src, dest, mode, keepLinks, skipped)
	case mode.IsRegular():
		return t.copyFile(src, dest, mode)
	default:
		return fmt.Errorf("%s is not a regular file or folder", src)
	}
}

func (t transfer) copyDir(src, dest string, mode os.FileMode, keepLinks bool, skipped *[]string) error {
	d, err := t.r.Open(src)
	if err != nil {
		return err
	}
	entries, err := d.ReadDir(-1)
	_ = d.Close()
	if err != nil {
		return err
	}
	if err := t.r.Mkdir(dest, 0o700); err != nil {
		return err
	}
	for _, e := range entries {
		from, to := path.Join(src, e.Name()), path.Join(dest, e.Name())
		info, err := t.r.Lstat(from)
		if err != nil {
			return err
		}
		m := info.Mode()
		if !keepLinks && (m&os.ModeSymlink != 0 || !info.IsDir() && !m.IsRegular()) {
			// A copy never follows a link inside a folder; it reports it.
			// Other special files (fifos, sockets) are left out as Paste does.
			if m&os.ModeSymlink != 0 && skipped != nil {
				*skipped = append(*skipped, e.Name())
			}
			continue
		}
		var sub []string
		err = t.copyEntry(from, to, info, keepLinks, &sub)
		for _, s := range sub {
			if skipped != nil {
				*skipped = append(*skipped, path.Join(e.Name(), s))
			}
		}
		if err != nil {
			return err
		}
	}
	if keepLinks {
		return t.r.Chmod(dest, mode.Perm())
	}
	return t.r.Chmod(dest, mode.Perm()|0o700)
}

func (t transfer) copyFile(src, dest string, mode os.FileMode) error {
	in, err := t.r.Open(src)
	if err != nil {
		return err
	}
	defer func() { _ = in.Close() }()
	out, err := t.r.OpenFile(dest, os.O_WRONLY|os.O_CREATE|os.O_EXCL, mode.Perm()|0o200)
	if err != nil {
		return err
	}
	_, err = io.Copy(transferWriter(out), ctxReader{t.ctx, in})
	if cerr := out.Close(); err == nil {
		err = cerr
	}
	if err != nil {
		return err
	}
	return t.r.Chmod(dest, mode.Perm())
}

// ctxReader fails its next Read once ctx is done, so a long copy stops
// mid-file when its batch is cancelled.
type ctxReader struct {
	ctx context.Context
	r   io.Reader
}

func (c ctxReader) Read(p []byte) (int, error) {
	if err := c.ctx.Err(); err != nil {
		return 0, err
	}
	return c.r.Read(p)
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
