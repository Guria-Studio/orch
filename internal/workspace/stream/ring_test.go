package stream

import (
	"bytes"
	"sync"
	"testing"
)

// pattern returns n bytes whose value at absolute offset i is byte(i % 251),
// so any slice of it says where it came from.
func pattern(from, n int64) []byte {
	p := make([]byte, n)
	for i := range p {
		p[i] = byte((from + int64(i)) % 251) // #nosec G115 -- % 251 keeps a non-negative offset in byte range
	}
	return p
}

func TestRingThreeMiBIntoOneMiB(t *testing.T) {
	const mib = 1 << 20
	r := NewRing(TerminalRingSize)
	// Write in uneven chunks so the wrap point never lines up with a write.
	var off int64
	for off < 3*mib {
		n := int64(77_777)
		if off+n > 3*mib {
			n = 3*mib - off
		}
		if w, err := r.Write(pattern(off, n)); err != nil || int64(w) != n {
			t.Fatalf("Write = %d, %v; want %d, nil", w, err, n)
		}
		off += n
	}

	start, gap, data := r.ReadFrom(0)
	if gap != 2*mib {
		t.Fatalf("gap = %d, want %d", gap, 2*mib)
	}
	if start != 2*mib {
		t.Fatalf("start = %d, want %d", start, 2*mib)
	}
	if !bytes.Equal(data, pattern(2*mib, mib)) {
		t.Fatalf("data is not the last 1 MiB (len %d)", len(data))
	}
	if r.End() != 3*mib || r.Start() != 2*mib {
		t.Fatalf("End, Start = %d, %d; want %d, %d", r.End(), r.Start(), 3*mib, 2*mib)
	}
}

func TestRingOneWriteLargerThanTheRing(t *testing.T) {
	r := NewRing(10)
	write(t, r, pattern(0, 25))
	start, gap, data := r.ReadFrom(0)
	if start != 15 || gap != 15 || !bytes.Equal(data, pattern(15, 10)) {
		t.Fatalf("ReadFrom(0) = %d, %d, %v", start, gap, data)
	}
}

func TestRingReadFromEndGivesNothing(t *testing.T) {
	r := NewRing(16)
	if start, gap, data := r.ReadFrom(0); start != 0 || gap != 0 || data != nil {
		t.Fatalf("empty ring: ReadFrom(0) = %d, %d, %v", start, gap, data)
	}
	write(t, r, pattern(0, 40))
	end := r.End()
	if start, gap, data := r.ReadFrom(end); start != end || gap != 0 || len(data) != 0 {
		t.Fatalf("ReadFrom(End) = %d, %d, %v; want %d, 0, nothing", start, gap, data, end)
	}
	// Past the end reads as the end, never a negative gap.
	if start, gap, data := r.ReadFrom(end + 100); start != end || gap != 0 || len(data) != 0 {
		t.Fatalf("ReadFrom(End+100) = %d, %d, %v", start, gap, data)
	}
}

func TestRingOffsetsStayAbsoluteAcrossWraps(t *testing.T) {
	const size = 64
	r := NewRing(size)
	var off int64
	for i := 0; i < 50; i++ {
		n := int64(1 + i%23) // uneven writes, many wraps
		write(t, r, pattern(off, n))
		off += n
		if r.End() != off {
			t.Fatalf("End = %d, want %d", r.End(), off)
		}
		// A reader caught up to some point inside the window gets exactly the rest.
		for _, from := range []int64{off - 1, off - size/2, off - size} {
			if from < 0 {
				continue
			}
			start, gap, data := r.ReadFrom(from)
			if start != from || gap != 0 || !bytes.Equal(data, pattern(from, off-from)) {
				t.Fatalf("after %d bytes, ReadFrom(%d) = %d, %d, %d bytes", off, from, start, gap, len(data))
			}
		}
		// A reader behind the window gets a gap and the whole window.
		if off >= size+5 {
			from := off - size - 5
			start, gap, data := r.ReadFrom(from)
			if start != off-size || gap != 5 || !bytes.Equal(data, pattern(off-size, size)) {
				t.Fatalf("after %d bytes, ReadFrom(%d) = %d, %d, %d bytes", off, from, start, gap, len(data))
			}
		}
	}
	if off <= 4*size {
		t.Fatalf("test wrote %d bytes, too few to wrap several times", off)
	}
}

func TestRingReadIsACopy(t *testing.T) {
	r := NewRing(8)
	write(t, r, []byte("abcd"))
	_, _, data := r.ReadFrom(0)
	data[0] = 'X'
	if _, _, again := r.ReadFrom(0); string(again) != "abcd" {
		t.Fatalf("ring changed through a returned slice: %q", again)
	}
}

func TestRingConcurrentWritersAndReaders(t *testing.T) {
	r := NewRing(1 << 10)
	var wg sync.WaitGroup
	for w := 0; w < 4; w++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := 0; i < 1000; i++ {
				write(t, r, []byte("0123456789"))
			}
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		for i := 0; i < 1000; i++ {
			start, gap, data := r.ReadFrom(int64(i * 7))
			if gap < 0 || start+int64(len(data)) > r.End() || len(data) > r.Size() {
				t.Errorf("ReadFrom(%d) = %d, %d, %d bytes", i*7, start, gap, len(data))
				return
			}
		}
	}()
	wg.Wait()
	if r.End() != 4*1000*10 {
		t.Fatalf("End = %d, want %d", r.End(), 4*1000*10)
	}
}
