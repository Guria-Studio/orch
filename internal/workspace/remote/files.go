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

// files is the Files of a remote server (C6). List and Read are served end to
// end (F6.1); Write and Upload reach the daemon's stubs, which answer
// remote.protocol {detail: "not implemented"} until F6.2 and F6.3; the other
// methods answer remote.protocol from the embedded unfilled until their phases
// fill them. unfilled also keeps Err for the "this part is not filled" check.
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
	cctx, cancel := context.WithTimeout(ctx, d)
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

// Write asks the server to save text (files.Write); the daemon answers
// remote.protocol until F6.2.
func (f files) Write(ctx context.Context, root, rel, text, expected string) (workspace.WriteResult, error) {
	var out workspace.WriteResult
	params := struct {
		Root     string `json:"root"`
		Rel      string `json:"rel"`
		Text     string `json:"text"`
		Expected string `json:"expected"`
	}{root, rel, text, expected}
	if err := f.c.fileCall(ctx, wire.MethodFilesWrite, params, &out); err != nil {
		return workspace.WriteResult{}, err
	}
	return out, nil
}
