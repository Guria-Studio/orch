package local

import (
	"context"
	"path/filepath"
	"sync"
)

// transferLocks serialises Transfer batches per root (C9): a second batch on
// one root waits for the first, so its preflight sees what the first did.
// The daemon runs local.Files.Transfer too, so this covers a server folder.
// One entry per root ever transferred into; roots are few.
var transferLocks sync.Map // canonical root -> chan struct{} (capacity 1)

// lockTransfer takes root's transfer lock, or gives up when ctx is done.
// The returned func releases it.
func lockTransfer(ctx context.Context, root string) (func(), error) {
	key := filepath.Clean(root)
	if real, err := filepath.EvalSymlinks(key); err == nil {
		key = real // two spellings of one folder share one lock
	}
	v, _ := transferLocks.LoadOrStore(key, make(chan struct{}, 1))
	sem := v.(chan struct{})
	select {
	case sem <- struct{}{}:
		return func() { <-sem }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}
