package stream

import (
	"context"
	"errors"
	"io"
	"os"
)

// FileTail caps (C5, NFR-10).
const (
	// FileTailWindow is how far before the end of the file a tail starts at
	// most: a client that is further behind (or new) gets the last 1 MiB and
	// a gap marker for what it skips.
	FileTailWindow = 1 << 20
	// FileTailChunk is the most one chunk carries.
	FileTailChunk = 64 << 10
)

// TailChunk is one piece of an append-only file. Gap is how many bytes of the
// file the tail skipped before Offset; it is set on the first chunk only.
type TailChunk struct {
	Offset int64
	Gap    int64
	Data   []byte
}

// FileTail reads the append-only file at path by absolute offset and follows
// it: it delivers what is there from from (at most FileTailWindow bytes
// before the end, with the skipped bytes as the first chunk's Gap), then
// waits on wake for the file to have grown and delivers the rest, in order,
// until ctx ends. A from past the end of the file (the file was replaced by a
// shorter one) is read as 0.
//
// wake is the notifier: every receive means "look again". Wakes that come
// while it reads are not lost (it reads until end of file after each one), so
// a sender may coalesce them. Production feeds it from a ticker; tests send
// on it, so nothing here sleeps. sink is called from FileTail's goroutine, one
// chunk at a time; a slow sink only delays this tail. FileTail returns
// ctx.Err() when ctx ends, or the first read error.
func FileTail(ctx context.Context, path string, from int64, wake <-chan struct{}, sink func(TailChunk)) error {
	f, err := os.Open(path) // #nosec G304 -- the caller names a log it chose
	if err != nil {
		return err
	}
	defer func() { _ = f.Close() }()

	off, gap := from, int64(0)
	if off < 0 {
		off = 0
	}
	fi, err := f.Stat()
	if err != nil {
		return err
	}
	if off > fi.Size() {
		off = 0
	}
	if start := fi.Size() - FileTailWindow; off < start {
		gap = start - off
		off = start
	}

	buf := make([]byte, FileTailChunk)
	for {
		for { // to the end of the file as it is now
			if err := ctx.Err(); err != nil {
				return err
			}
			n, err := f.ReadAt(buf, off)
			if n > 0 {
				sink(TailChunk{Offset: off, Gap: gap, Data: append([]byte(nil), buf[:n]...)})
				off += int64(n)
				gap = 0
			}
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				return err
			}
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-wake:
		}
	}
}
