// Package stream holds the bounded, resumable output buffers of the remote
// workspace (C5 of docs/arch/002-remote-workspace.md): a byte Ring with
// absolute offsets and a Batcher that coalesces writes before they become a
// DATA frame or a terminal event. Every buffer here has a named cap (NFR-10).
package stream

import "sync"

// TerminalRingSize is the ring a terminal's PTY always drains into, attached
// or not (D14): 1 MiB.
const TerminalRingSize = 1 << 20

// Ring is a fixed-size byte ring addressed by absolute offsets: the n-th byte
// ever written has offset n-1, whatever wrapped since. Write never blocks:
// once the ring is full the oldest bytes are overwritten. A reader that fell
// behind is told how much it missed (the gap) instead of being queued for
// (D14, NFR-10). Safe for concurrent use.
type Ring struct {
	mu  sync.Mutex
	buf []byte
	end int64 // absolute offset one past the last byte written
}

// NewRing returns a ring that keeps the last size bytes. It panics on a
// size below 1, which is a programming error.
func NewRing(size int) *Ring {
	if size < 1 {
		panic("stream: ring size must be positive")
	}
	return &Ring{buf: make([]byte, size)}
}

// Write appends p, overwriting the oldest bytes when the ring is full. It
// never blocks on a reader and never fails; when p is longer than the ring
// only its tail is kept, but End still advances by len(p).
func (r *Ring) Write(p []byte) (int, error) {
	n := len(p)
	if n == 0 {
		return 0, nil
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	size := int64(len(r.buf))
	keep := p
	if int64(len(keep)) > size {
		keep = keep[int64(len(keep))-size:]
	}
	// Where the kept part starts, in absolute and in buffer terms.
	at := r.end + int64(n-len(keep))
	pos := int(at % size)
	c := copy(r.buf[pos:], keep)
	copy(r.buf, keep[c:])
	r.end += int64(n)
	return n, nil
}

// ReadFrom returns the bytes from absolute offset off to the current end.
// start is the offset of the first returned byte and gap = start - off is how
// many requested bytes were already overwritten (0 when none were). An off at
// or past the end returns start = End, no gap and no bytes; a negative off is
// read as 0. The returned slice is a copy the caller owns.
func (r *Ring) ReadFrom(off int64) (start, gap int64, data []byte) {
	if off < 0 {
		off = 0
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if off >= r.end {
		return r.end, 0, nil
	}
	oldest := r.oldestLocked()
	start = off
	if start < oldest {
		start = oldest
	}
	size := int64(len(r.buf))
	data = make([]byte, r.end-start)
	pos := int(start % size)
	c := copy(data, r.buf[pos:])
	copy(data[c:], r.buf)
	return start, start - off, data
}

// End is the absolute offset one past the last byte written: the total
// number of bytes ever written.
func (r *Ring) End() int64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.end
}

// Start is the absolute offset of the oldest byte the ring still holds.
func (r *Ring) Start() int64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.oldestLocked()
}

// Size is the ring's capacity in bytes.
func (r *Ring) Size() int { return len(r.buf) }

func (r *Ring) oldestLocked() int64 {
	if o := r.end - int64(len(r.buf)); o > 0 {
		return o
	}
	return 0
}
