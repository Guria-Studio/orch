package remote

import (
	"context"

	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// The client half of an upload (FR-28): upload.begin opens the temporary on
// the server and names the DATA channel; the caller takes the channel with
// UploadStream, writes the file's bytes to it (the wire's credit paces it),
// and ends with CommitUpload or CancelUpload. A connection that drops midway
// leaves nothing on the server: it removes the temporary itself.

// Upload begins an upload of size bytes to rel of root (upload.begin, FR-28).
func (f files) Upload(ctx context.Context, root, rel string, size int64) (workspace.Upload, error) {
	var out struct {
		Channel uint32 `json:"channel"`
		Upload  string `json:"upload"`
	}
	params := struct {
		Root string `json:"root"`
		Rel  string `json:"rel"`
		Size int64  `json:"size"`
	}{root, rel, size}
	if err := f.c.fileCall(ctx, wire.MethodUploadBegin, params, &out); err != nil {
		return workspace.Upload{}, err
	}
	return workspace.Upload{ID: out.Upload, Channel: out.Channel}, nil
}

// UploadStream is the DATA channel an upload's bytes go up on.
func (c *Client) UploadStream(u workspace.Upload) (*wire.Stream, error) {
	return c.conn.AcceptStream(u.Channel)
}

// UploadResult is where a committed upload landed.
type UploadResult struct {
	// Path is the file's rel path in its folder.
	Path string `json:"path"`
	// Renamed is true when the name was taken and Path has a " (n)".
	Renamed bool `json:"renamed"`
}

// CommitUpload ends upload id: the server checks the bytes' sha256 (hex) and
// gives the file its final name, or refuses and leaves nothing. The channel's
// bytes must all have been written first.
func (c *Client) CommitUpload(ctx context.Context, id, sha256 string) (UploadResult, error) {
	var out UploadResult
	params := struct {
		Upload string `json:"upload"`
		Sha256 string `json:"sha256"`
	}{id, sha256}
	if err := c.fileCall(ctx, wire.MethodUploadCommit, params, &out); err != nil {
		return UploadResult{}, err
	}
	return out, nil
}

// CancelUpload abandons upload id: the server removes its temporary.
func (c *Client) CancelUpload(ctx context.Context, id string) error {
	params := struct {
		Upload string `json:"upload"`
	}{id}
	return c.fileCall(ctx, wire.MethodUploadCancel, params, nil)
}
