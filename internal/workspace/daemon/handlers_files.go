package daemon

import (
	"context"
	"encoding/json"
	"os"
	"slices"

	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/local"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// files.<Method> (F6.1, F6.2): 1:1 with the bound methods of workspace.Files,
// params by name. Every one is served by the local host's Files, whose paths
// go through Admit over the daemon's folder registry, so confinement is the
// server's. A registered folder that vanished or cannot be read answers
// remote.not_a_folder {path} (FR-30) instead of a bare OS error. Uploads are
// handlers_upload.go's.

type filesRootParams struct {
	Root string `json:"root"`
}

type filesRelParams struct {
	Root string `json:"root"`
	Rel  string `json:"rel"`
}

type filesQueryParams struct {
	Root  string `json:"root"`
	Query string `json:"query"`
}

type filesWriteParams struct {
	Root     string `json:"root"`
	Rel      string `json:"rel"`
	Text     string `json:"text"`
	Expected string `json:"expected"`
}

type filesCreateParams struct {
	Root  string `json:"root"`
	Rel   string `json:"rel"`
	Name  string `json:"name"`
	IsDir bool   `json:"isDir"`
}

type filesRenameParams struct {
	Root    string `json:"root"`
	Rel     string `json:"rel"`
	NewName string `json:"newName"`
}

type filesPasteParams struct {
	Root   string `json:"root"`
	SrcRel string `json:"srcRel"`
	DirRel string `json:"dirRel"`
}

type filesTransferParams struct {
	Root string                    `json:"root"`
	Req  workspace.TransferRequest `json:"req"`
}

type filesFreshParams struct {
	Root string                 `json:"root"`
	Req  workspace.FreshRequest `json:"req"`
}

func (c *conn) filesHandlers()map[string]wire.Handler {
	return map[string]wire.Handler{
		wire.MethodFilesList:      filesCall(c, func(ctx context.Context, f workspace.Files, p filesRelParams) (any, error) { return f.List(ctx, p.Root, p.Rel) }, rootOf[filesRelParams]),
		wire.MethodFilesRead:      filesCall(c, func(ctx context.Context, f workspace.Files, p filesRelParams) (any, error) { return f.Read(ctx, p.Root, p.Rel) }, rootOf[filesRelParams]),
		wire.MethodFilesImage:     filesCall(c, func(ctx context.Context, f workspace.Files, p filesRelParams) (any, error) { return f.Image(ctx, p.Root, p.Rel) }, rootOf[filesRelParams]),
		wire.MethodFilesDuplicate: filesCall(c, func(ctx context.Context, f workspace.Files, p filesRelParams) (any, error) { return f.Duplicate(ctx, p.Root, p.Rel) }, rootOf[filesRelParams]),
		wire.MethodFilesWrite: filesCall(c, func(ctx context.Context, f workspace.Files, p filesWriteParams) (any, error) {
			return f.Write(ctx, p.Root, p.Rel, p.Text, p.Expected)
		}, rootOf[filesWriteParams]),
		wire.MethodFilesFind: filesCall(c, func(ctx context.Context, f workspace.Files, p filesQueryParams) (any, error) {
			return f.Find(ctx, p.Root, p.Query)
		}, rootOf[filesQueryParams]),
		wire.MethodFilesCreate: filesCall(c, func(ctx context.Context, f workspace.Files, p filesCreateParams) (any, error) {
			return f.Create(ctx, p.Root, p.Rel, p.Name, p.IsDir)
		}, rootOf[filesCreateParams]),
		wire.MethodFilesRename: filesCall(c, func(ctx context.Context, f workspace.Files, p filesRenameParams) (any, error) {
			return f.Rename(ctx, p.Root, p.Rel, p.NewName)
		}, rootOf[filesRenameParams]),
		wire.MethodFilesPaste: filesCall(c, func(ctx context.Context, f workspace.Files, p filesPasteParams) (any, error) {
			return f.Paste(ctx, p.Root, p.SrcRel, p.DirRel)
		}, rootOf[filesPasteParams]),
		// A batch that is half done when the client goes away leaves some items
		// moved and some not, and the page never learns which: it runs to its
		// end whatever happens to the request's context (D10).
		wire.MethodFilesTransfer: filesCall(c, func(ctx context.Context, f workspace.Files, p filesTransferParams) (any, error) {
			return f.Transfer(context.WithoutCancel(ctx), p.Root, p.Req)
		}, rootOf[filesTransferParams]),
		wire.MethodFilesFresh: filesCall(c, func(ctx context.Context, f workspace.Files, p filesFreshParams) (any, error) {
			return f.Fresh(ctx, p.Root, p.Req)
		}, rootOf[filesFreshParams]),
		wire.MethodFilesTrash: filesCall(c, func(ctx context.Context, f workspace.Files, p filesRelParams) (any, error) {
			return gitDone(f.Trash(ctx, p.Root, p.Rel))
		}, rootOf[filesRelParams]),
		// The whole server's trash: it names no folder, as sessions.list does not.
		wire.MethodFilesTrashed: func(ctx context.Context, _ json.RawMessage) (any, error) {
			return c.d.host.Files().Trashed(ctx)
		},
		wire.MethodFilesBranch: filesCall(c, func(ctx context.Context, f workspace.Files, p filesRootParams) (any, error) {
			return f.Branch(ctx, p.Root)
		}, rootOf[filesRootParams]),
		wire.MethodFilesCheckout: filesCall(c, func(ctx context.Context, f workspace.Files, p filesRootParams) (any, error) {
			return f.Checkout(ctx, p.Root)
		}, rootOf[filesRootParams]),
		// The local host's Worktrees is not filled; the registry's roots are
		// what the daemon admits, so the listing is local.ListWorktrees over it.
		wire.MethodFilesWorktrees: filesCall(c, func(ctx context.Context, _ workspace.Files, p filesRootParams) (any, error) {
			return local.ListWorktrees(ctx, c.d.folders.roots, p.Root, local.MaxWorktrees)
		}, rootOf[filesRootParams]),
	}
}

func rootOf[P interface{ root() string }](p P) string { return p.root() }

func (p filesRootParams) root() string   { return p.Root }
func (p filesRelParams) root() string    { return p.Root }
func (p filesQueryParams) root() string  { return p.Root }
func (p filesWriteParams) root() string  { return p.Root }
func (p filesCreateParams) root() string { return p.Root }
func (p filesRenameParams) root() string { return p.Root }
func (p filesPasteParams) root() string  { return p.Root }

func (p filesTransferParams) root() string { return p.Root }
func (p filesFreshParams) root() string    { return p.Root }

// filesCall decodes P, refuses a vanished registered folder, and runs fn on
// the host's Files.
func filesCall[P any](c *conn, fn func(context.Context, workspace.Files, P) (any, error), root func(P) string) wire.Handler {
	return func(ctx context.Context, params json.RawMessage) (any, error) {
		var p P
		if err := decode(params, &p); err != nil {
			return nil, err
		}
		if err := c.d.checkRegistered(root(p)); err != nil {
			return nil, err
		}
		return fn(ctx, c.d.host.Files(), p)
	}
}

// checkRegistered is remote.not_a_folder {path} when root is a folder a
// client registered and it is gone, is no longer a folder or cannot be read
// now (FR-30). Any other root passes: Admit decides about it.
func (d *Daemon) checkRegistered(root string) error {
	if d.folders == nil || !slices.Contains(d.folders.union(), root) {
		return nil
	}
	fi, err := os.Stat(root)
	if err != nil || !fi.IsDir() {
		return errNotAFolder(root)
	}
	dir, err := os.Open(root) // #nosec G304 -- root is a folder a client registered, checked above
	if err != nil {
		return errNotAFolder(root)
	}
	_ = dir.Close()
	return nil
}
