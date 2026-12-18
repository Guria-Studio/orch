package stream

import (
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"testing"
)

// jsonOf returns a JSON string value whose encoding is exactly n bytes.
func jsonOf(t *testing.T, n int) []byte {
	t.Helper()
	if n < 2 {
		t.Fatalf("jsonOf(%d): a JSON string needs 2 bytes", n)
	}
	return []byte(`"` + strings.Repeat("x", n-2) + `"`)
}

func mustAppend(t *testing.T, l *Log, data []byte) int64 {
	t.Helper()
	seq, err := l.Append(data)
	if err != nil {
		t.Fatalf("Append: %v", err)
	}
	return seq
}

// checkContiguous fails unless the stored events in evs carry consecutive
// sequences, with a leading gap event (if any) covering exactly the hole
// before them.
func checkContiguous(t *testing.T, evs []Event, from int64) {
	t.Helper()
	next := from
	for i, e := range evs {
		if e.Seq != next {
			t.Fatalf("event %d: seq %d, want %d", i, e.Seq, next)
		}
		if e.IsGap() {
			if i != 0 {
				t.Fatalf("event %d is a gap; only the first may be", i)
			}
			next += e.Gap
			continue
		}
		next++
	}
}

func TestLogAppendNumbersFromOne(t *testing.T) {
	l := NewLog()
	for i := int64(1); i <= 3; i++ {
		if got := mustAppend(t, l, []byte(fmt.Sprintf(`{"n":%d}`, i))); got != i {
			t.Fatalf("Append #%d returned seq %d", i, got)
		}
	}
	evs := l.ReadFrom(0)
	if len(evs) != 3 || evs[0].IsGap() {
		t.Fatalf("ReadFrom(0) = %+v, want the 3 events and no gap", evs)
	}
	if string(evs[2].Data) != `{"n":3}` {
		t.Fatalf("third event data %s", evs[2].Data)
	}
	if got := l.ReadFrom(2); len(got) != 2 || got[0].Seq != 2 {
		t.Fatalf("ReadFrom(2) = %+v", got)
	}
	if got := l.ReadFrom(4); got != nil {
		t.Fatalf("ReadFrom past the end = %+v, want nil", got)
	}
}

func TestLogAppendCopiesAndRefusesNonJSON(t *testing.T) {
	l := NewLog()
	buf := []byte(`{"a":1}`)
	mustAppend(t, l, buf)
	buf[5] = '2'
	if got := string(l.ReadFrom(1)[0].Data); got != `{"a":1}` {
		t.Fatalf("stored data changed with the caller's buffer: %s", got)
	}
	if _, err := l.Append([]byte(`{"a":`)); !errors.Is(err, ErrNotJSON) {
		t.Fatalf("Append(invalid) err = %v, want ErrNotJSON", err)
	}
	if l.Last() != 1 {
		t.Fatalf("a refused Append used a sequence: last %d", l.Last())
	}
}

func TestLogAckedEventsAreFreed(t *testing.T) {
	l := NewLog()
	for i := 0; i < 10; i++ {
		mustAppend(t, l, jsonOf(t, 1000))
	}
	before := l.Bytes()
	if err := l.Ack(4); err != nil {
		t.Fatalf("Ack(4): %v", err)
	}
	if l.Len() != 6 {
		t.Fatalf("Len after Ack(4) = %d, want 6", l.Len())
	}
	if want := before - 4*(1000+logEventOverhead); l.Bytes() != want {
		t.Fatalf("Bytes after Ack(4) = %d, want %d", l.Bytes(), want)
	}
	// An acked event is not a gap: reading from before the ack starts after it.
	evs := l.ReadFrom(0)
	if len(evs) != 6 || evs[0].IsGap() || evs[0].Seq != 5 {
		t.Fatalf("ReadFrom(0) after Ack(4) = %d events, first %+v", len(evs), evs[0].Seq)
	}
	// A lower ack does nothing.
	if err := l.Ack(2); err != nil || l.Acked() != 4 || l.Len() != 6 {
		t.Fatalf("Ack(2) after Ack(4): err %v, acked %d, len %d", err, l.Acked(), l.Len())
	}
	if err := l.Ack(10); err != nil {
		t.Fatalf("Ack(10): %v", err)
	}
	if l.Len() != 0 || l.Bytes() != 0 {
		t.Fatalf("after acking everything: len %d, bytes %d", l.Len(), l.Bytes())
	}
	if got := l.ReadFrom(0); got != nil {
		t.Fatalf("ReadFrom(0) with all acked = %+v, want nil", got)
	}
	// Appending after a full ack keeps numbering.
	if seq := mustAppend(t, l, []byte(`1`)); seq != 11 {
		t.Fatalf("Append after full ack = seq %d, want 11", seq)
	}
	if evs := l.ReadFrom(0); len(evs) != 1 || evs[0].Seq != 11 {
		t.Fatalf("ReadFrom(0) = %+v", evs)
	}
}

func TestLogCapDropsOldestWithGap(t *testing.T) {
	l := NewLog()
	const eventSize = 64 << 10 // 64 KiB of JSON per event
	total := 0
	var n int64
	for total < 12<<20 {
		mustAppend(t, l, jsonOf(t, eventSize))
		total += eventSize
		n++
		if l.Bytes() > AgentLogSize {
			t.Fatalf("after %d bytes the log holds %d, over the %d cap", total, l.Bytes(), AgentLogSize)
		}
	}
	held := int64(0)
	evs := l.ReadFrom(0)
	if len(evs) == 0 || !evs[0].IsGap() {
		t.Fatalf("ReadFrom(0) after 12 MiB does not start with a gap: %+v", evs[:1])
	}
	gap := evs[0]
	if gap.Seq != 1 || gap.Data != nil {
		t.Fatalf("gap event %+v, want seq 1 and no data", gap)
	}
	for _, e := range evs[1:] {
		held += int64(len(e.Data))
	}
	if held > AgentLogSize {
		t.Fatalf("kept %d bytes of events, over the cap", held)
	}
	kept := int64(len(evs) - 1)
	if gap.Gap+kept != n {
		t.Fatalf("gap %d + kept %d != appended %d", gap.Gap, kept, n)
	}
	if gap.Gap < 1 {
		t.Fatalf("12 MiB in a 10 MiB log dropped nothing")
	}
	checkContiguous(t, evs, 1)
	if last := evs[len(evs)-1].Seq; last != n {
		t.Fatalf("last kept seq %d, want %d", last, n)
	}
	// Reading from inside the dropped range counts only what is missing from there.
	if part := l.ReadFrom(3); !part[0].IsGap() || part[0].Seq != 3 || part[0].Gap != gap.Gap-2 {
		t.Fatalf("ReadFrom(3) first = %+v, want gap at 3 of %d", part[0], gap.Gap-2)
	}
	// Reading from a kept sequence has no gap.
	first := evs[1].Seq
	if part := l.ReadFrom(first); part[0].IsGap() || part[0].Seq != first {
		t.Fatalf("ReadFrom(%d) first = %+v", first, part[0])
	}
}

func TestLogBoundHoldsForLargeEvents(t *testing.T) {
	l := NewLog()
	sizes := []int{3 << 20, 4 << 20, 5 << 20, 1 << 10, 9 << 20, 11 << 20, 2 << 20}
	for i, size := range sizes {
		seq := mustAppend(t, l, jsonOf(t, size))
		if seq != int64(i+1) {
			t.Fatalf("seq %d, want %d", seq, i+1)
		}
		if l.Bytes() > AgentLogSize {
			t.Fatalf("after a %d-byte event the log holds %d, over the cap", size, l.Bytes())
		}
	}
	// The 11 MiB event alone is over the cap: it is numbered, then dropped.
	evs := l.ReadFrom(0)
	if !evs[0].IsGap() {
		t.Fatalf("no gap after events larger than the cap")
	}
	checkContiguous(t, evs, 1)
	if got := evs[len(evs)-1]; got.Seq != 7 || len(got.Data) != 2<<20 {
		t.Fatalf("last event seq %d len %d, want seq 7 of 2 MiB", got.Seq, len(got.Data))
	}
	if gap := evs[0].Gap; gap != 6 {
		t.Fatalf("gap %d, want 6 (only the last event fits after the 11 MiB one)", gap)
	}
	// One event over the cap into an empty log: nothing kept, a gap of one.
	l2 := NewLogSize(1 << 10)
	mustAppend(t, l2, jsonOf(t, 2<<10))
	if l2.Len() != 0 || l2.Bytes() != 0 {
		t.Fatalf("oversized event kept: len %d bytes %d", l2.Len(), l2.Bytes())
	}
	if got := l2.ReadFrom(0); len(got) != 1 || got[0].Seq != 1 || got[0].Gap != 1 {
		t.Fatalf("ReadFrom(0) = %+v, want one gap of 1 at seq 1", got)
	}
}

func TestLogSequencesContiguousAcrossDrops(t *testing.T) {
	l := NewLogSize(10 * (100 + logEventOverhead)) // room for 10 events of 100 bytes
	var acked int64
	for i := int64(1); i <= 500; i++ {
		if seq := mustAppend(t, l, jsonOf(t, 100)); seq != i {
			t.Fatalf("Append #%d returned seq %d", i, seq)
		}
		if l.Len() > 10 {
			t.Fatalf("after %d appends the log keeps %d events, over the cap", i, l.Len())
		}
		if i%37 == 0 { // a client acking now and then, behind the drops
			acked = i - 3
			if err := l.Ack(acked); err != nil {
				t.Fatalf("Ack(%d): %v", acked, err)
			}
		}
		evs := l.ReadFrom(0)
		checkContiguous(t, evs, evs[0].Seq)
		if evs[len(evs)-1].Seq != i {
			t.Fatalf("after append %d the last read seq is %d", i, evs[len(evs)-1].Seq)
		}
		if evs[0].Seq != acked+1 {
			t.Fatalf("after append %d ReadFrom(0) starts at %d, want %d (after ack)", i, evs[0].Seq, acked+1)
		}
	}
}

func TestLogAckBeyondLastIsRefused(t *testing.T) {
	l := NewLog()
	if err := l.Ack(1); !errors.Is(err, ErrAckBeyondEnd) {
		t.Fatalf("Ack(1) on an empty log: err %v, want ErrAckBeyondEnd", err)
	}
	mustAppend(t, l, []byte(`1`))
	mustAppend(t, l, []byte(`2`))
	if err := l.Ack(3); !errors.Is(err, ErrAckBeyondEnd) {
		t.Fatalf("Ack(3) with last 2: err %v, want ErrAckBeyondEnd", err)
	}
	if l.Acked() != 0 || l.Len() != 2 {
		t.Fatalf("a refused ack changed the log: acked %d len %d", l.Acked(), l.Len())
	}
	if err := l.Ack(2); err != nil {
		t.Fatalf("Ack(last): %v", err)
	}
}

func TestLogGapEventJSON(t *testing.T) {
	b, err := json.Marshal(Event{Seq: 4, Gap: 7})
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != `{"seq":4,"gap":7}` {
		t.Fatalf("gap event JSON %s", b)
	}
	b, _ = json.Marshal(Event{Seq: 5, Data: json.RawMessage(`{"k":"v"}`)})
	if string(b) != `{"seq":5,"data":{"k":"v"}}` {
		t.Fatalf("event JSON %s", b)
	}
}

func TestLogCompactionKeepsOrder(t *testing.T) {
	l := NewLogSize(1 << 20)
	for i := 1; i <= 1000; i++ {
		mustAppend(t, l, []byte(fmt.Sprintf("%d", i)))
	}
	if err := l.Ack(900); err != nil {
		t.Fatal(err)
	}
	evs := l.ReadFrom(950)
	if len(evs) != 51 || string(evs[0].Data) != "950" || string(evs[50].Data) != "1000" {
		t.Fatalf("after compaction ReadFrom(950) = %d events, first %s", len(evs), evs[0].Data)
	}
	if len(l.events) > 200 {
		t.Fatalf("freed prefix not compacted: slice len %d for %d kept", len(l.events), l.Len())
	}
}
