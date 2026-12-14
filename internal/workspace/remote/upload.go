package remote

import (
	"context"

	"github.com/Guria-Studio/orch/internal/workspace"
	"github.com/Guria-Studio/orch/internal/workspace/wire"
)

// Upload begins an upload of size bytes to rel of root (upload.begin, FR-28).
// The daemon answers remote.protocol {detail: "not implemented"} until F6.3
// fills the upload streaming.
func (f files) Upload(ctx context.Context, root, rel string, size int64) (workspace.Upload, error) {
	var out workspace.Upload
	params := struct {
		Root string `json:"root"`
		Rel  string `json:"rel"`
		Size int64  `json:"size"`
	}{root, rel, size}
	if err := f.c.fileCall(ctx, wire.MethodUploadBegin, params, &out); err != nil {
		return workspace.Upload{}, err
	}
	return out, nil
}
