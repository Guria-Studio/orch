package remote

import (
	"context"
	"errors"
	"time"

	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// fileDeadline is how long a file call may take before the client gives up
// and sends $/cancel (NFR-5): the server's handler sees its context cancelled.
const fileDeadline = 10 * time.Second

// files is the Files of a remote server (C6). Everything but Upload (the
// client's own upload.go) and Capabilities (what this Mac's menu offers) is
// served end to end; those two answer remote.protocol from the embedded
// unfilled, which also keeps Err for the "this part is not filled" check.
type files struct {
	unfilled
	c *Client
}

var _ workspace.Files = files{}

func newFiles(c *Client) files { return files{unfilled: unfilled{"files"}, c: c} }

// fileCall is conn.Call bounded by the client's file deadline. When the
// deadline ends it, wire.Conn sends $/cancel and the call fails with
// remote.timeout; a ctx the caller ended keeps its own error.
func (c *Client) fileCall(ctx context.Context, method string, params, result any) error {
	d := c.fileTimeout
	if d <= 0 {
		d = fileDeadline
	}
	cctx, cancel := c.bound(ctx, d)
	defer cancel()
	err := c.conn.Call(cctx, method, params, result)
	if err != nil && ctx.Err() == nil && errors.Is(err, context.DeadlineExceeded) {
		return timeoutErr(d)
	}
	return err
}

type relParams struct {
	Root string `json:"root"`
	Rel  string `json:"rel"`
}

// List is the server's entries of rel in root (files.List).
func (f files) List(ctx context.Context, root, rel string) ([]workspace.Entry, error) {
	var out []workspace.Entry
	if err := f.c.fileCall(ctx, wire.MethodFilesList, relParams{root, rel}, &out); err != nil {
		return nil, err
	}
	return out, nil
}

// Read is the server's file rel of root (files.Read).
func (f files) Read(ctx context.Context, root, rel string) (workspace.FileContent, error) {
	var out workspace.FileContent
	if err := f.c.fileCall(ctx, wire.MethodFilesRead, relParams{root, rel}, &out); err != nil {
		return workspace.FileContent{}, err
	}
	return out, nil
}

// Fresh says which of the server's files and folders of root changed
// (files.Fresh); stamps and times are the server's. A server without the method
// answers an error, passed on as it came, and never an empty result.
func (f files) Fresh(ctx context.Context, root string, req workspace.FreshRequest) (workspace.FreshResult, error) {
	return call[workspace.FreshResult](ctx, f, wire.MethodFilesFresh, struct {
		Root string                 `json:"root"`
		Req  workspace.FreshRequest `json:"req"`
	}{root, req})
}

// Browse is the server's directories of path (fs.browse); "" is the SSH
// user's home. It reads outside any folder the Mac added, for the picker.
func (f files) Browse(ctx context.Context, path string) (workspace.DirList, error) {
	var out workspace.DirList
	params := struct {
		Path string `json:"path"`
	}{path}
	if err := f.c.fileCall(ctx, wire.MethodFsBrowse, params, &out); err != nil {
		return workspace.DirList{}, err
	}
	return out, nil
}

// FolderRefusal is one folder folders.sync did not admit, with the code why.
type FolderRefusal struct {
	Path string `json:"path"`
	Code string `json:"code"`
}

// SyncFolders replaces the folders this Mac (client) has on the server with
// folders (folders.sync): the server admits the ones it can read and says why
// it refused the others.
func (c *Client) SyncFolders(ctx context.Context, client string, folders []string) (admitted []string, refused []FolderRefusal, err error) {
	if folders == nil {
		folders = []string{}
	}
	var out struct {
		Admitted []string        `json:"admitted"`
		Refused  []FolderRefusal `json:"refused"`
	}
	params := struct {
		Client  string   `json:"client"`
		Folders []string `json:"folders"`
	}{client, folders}
	if err := c.fileCall(ctx, wire.MethodFoldersSync, params, &out); err != nil {
		return nil, nil, err
	}
	return out.Admitted, out.Refused, nil
}

// call is one file call: the method's params in, its result out.
func call[R any](ctx context.Context, f files, method string, params any) (R, error) {
	var out R
	if err := f.c.fileCall(ctx, method, params, &out); err != nil {
		var zero R
		return zero, err
	}
	return out, nil
}

type rootParams struct {
	Root string `json:"root"`
}

// Write asks the server to save text (files.Write); a stale expected is the
// result's Conflict, as on the local side.
func (f files) Write(ctx context.Context, root, rel, text, expected string) (workspace.WriteResult, error) {
	return call[workspace.WriteResult](ctx, f, wire.MethodFilesWrite, struct {
		Root     string `json:"root"`
		Rel      string `json:"rel"`
		Text     string `json:"text"`
		Expected string `json:"expected"`
	}{root, rel, text, expected})
}

// Branch is the server folder's branch (files.Branch).
func (f files) Branch(ctx context.Context, root string) (string, error) {
	return call[string](ctx, f, wire.MethodFilesBranch, rootParams{root})
}

// Checkout is what the server folder's checkout is (files.Checkout).
func (f files) Checkout(ctx context.Context, root string) (workspace.Checkout, error) {
	return call[workspace.Checkout](ctx, f, wire.MethodFilesCheckout, rootParams{root})
}

// Worktrees are the task worktrees of an orch project on the server
// (files.Worktrees).
func (f files) Worktrees(ctx context.Context, projectRoot string) (workspace.WorktreeList, error) {
	l, err := call[workspace.WorktreeList](ctx, f, wire.MethodFilesWorktrees, rootParams{projectRoot})
	if err != nil {
		return l, err
	}
	return qualifyWorktrees(f.c.server, l), nil
}

// Find is the server's entries of root whose path matches query (files.Find).
func (f files) Find(ctx context.Context, root, query string) ([]workspace.Entry, error) {
	return call[[]workspace.Entry](ctx, f, wire.MethodFilesFind, struct {
		Root  string `json:"root"`
		Query string `json:"query"`
	}{root, query})
}

// Image is the server's image rel of root as a data URL (files.Image).
func (f files) Image(ctx context.Context, root, rel string) (string, error) {
	return call[string](ctx, f, wire.MethodFilesImage, relParams{root, rel})
}

// Create makes a file or folder on the server (files.Create).
func (f files) Create(ctx context.Context, root, rel, name string, isDir bool) (string, error) {
	return call[string](ctx, f, wire.MethodFilesCreate, struct {
		Root  string `json:"root"`
		Rel   string `json:"rel"`
		Name  string `json:"name"`
		IsDir bool   `json:"isDir"`
	}{root, rel, name, isDir})
}

// Rename renames an entry on the server (files.Rename).
func (f files) Rename(ctx context.Context, root, rel, newName string) (string, error) {
	return call[string](ctx, f, wire.MethodFilesRename, struct {
		Root    string `json:"root"`
		Rel     string `json:"rel"`
		NewName string `json:"newName"`
	}{root, rel, newName})
}

// Duplicate copies an entry beside itself on the server (files.Duplicate).
func (f files) Duplicate(ctx context.Context, root, rel string) (workspace.CopyResult, error) {
	return call[workspace.CopyResult](ctx, f, wire.MethodFilesDuplicate, relParams{root, rel})
}

// Transfer moves or copies a batch of entries into a folder on the server
// (files.Transfer).
func (f files) Transfer(ctx context.Context, root string, req workspace.TransferRequest) (workspace.TransferResult, error) {
	return call[workspace.TransferResult](ctx, f, wire.MethodFilesTransfer, struct {
		Root string                    `json:"root"`
		Req  workspace.TransferRequest `json:"req"`
	}{root, req})
}

// Trash moves an entry into the server's trash (files.Trash, D18): a rename
// on the server, or a coded refusal with nothing moved.
func (f files) Trash(ctx context.Context, root, rel string) error {
	return f.c.fileCall(ctx, wire.MethodFilesTrash, relParams{root, rel}, nil)
}

// Trashed lists what is in the server's trash and where each item came from
// (files.Trashed).
func (f files) Trashed(ctx context.Context) ([]workspace.TrashItem, error) {
	return call[[]workspace.TrashItem](ctx, f, wire.MethodFilesTrashed, nil)
}

// Paste copies srcRel into the folder dirRel on the server (files.Paste).
func (f files) Paste(ctx context.Context, root, srcRel, dirRel string) (workspace.CopyResult, error) {
	return call[workspace.CopyResult](ctx, f, wire.MethodFilesPaste, struct {
		Root   string `json:"root"`
		SrcRel string `json:"srcRel"`
		DirRel string `json:"dirRel"`
	}{root, srcRel, dirRel})
}
