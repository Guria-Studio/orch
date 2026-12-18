package stream

import (
	"encoding/json"
	"errors"
	"fmt"
	"sync"
)

// AgentLogSize is the most an agent session's Log keeps unacked: 10 MiB
// (C5, *Named caps*). Past it the oldest events go and a reader is told how
// many with a gap event (NFR-10).
const AgentLogSize = 10 << 20

// logEventOverhead is what one kept event is charged on top of its JSON
// bytes: the Event header (sequence, gap, slice header) and the slot in the
// log's slice. Charging it keeps the bound honest for many tiny events.
const logEventOverhead = 64

// ErrAckBeyondEnd refuses an ack of a sequence the log never handed out.
var ErrAckBeyondEnd = errors.New("stream: ack beyond the last sequence")

// ErrNotJSON refuses an Append whose data is not one valid JSON value.
var ErrNotJSON = errors.New("stream: event is not valid JSON")

// Event is one entry of a Log. Seq numbers events from 1, contiguously, and
// a dropped event keeps its number. A gap event (Gap > 0, no Data) is never
// stored: ReadFrom puts it first when the events from Seq to Seq+Gap-1 were
// dropped by the cap before the reader got them.
type Event struct {
	Seq  int64           `json:"seq"`
	Gap  int64           `json:"gap,omitempty"`
	Data json.RawMessage `json:"data,omitempty"`
}

// IsGap reports whether e is a gap event rather than a stored one.
func (e Event) IsGap() bool { return e.Gap > 0 }

// Log is an append-only list of JSON events with sequence numbers, kept
// until a client acks them and capped at a byte size (C5's Log). Append
// never blocks and never fails for size: past the cap the oldest unacked
// events are dropped, whatever their sizes, so the memory held stays at or
// under the cap. Safe for concurrent use.
type Log struct {
	mu     sync.Mutex
	limit  int64
	events []Event // events[head:] are kept, in sequence order
	head   int
	bytes  int64 // charged size of events[head:]
	last   int64 // last sequence handed out (0 before the first Append)
	acked  int64 // highest sequence acked
	// firstKept is the sequence of events[head] when any is kept, else
	// last+1. Sequences in (acked, firstKept) were dropped by the cap.
	firstKept int64
}

// NewLog returns a log capped at AgentLogSize.
func NewLog() *Log { return NewLogSize(AgentLogSize) }

// NewLogSize returns a log capped at limit bytes. It panics on a limit below
// 1, which is a programming error.
func NewLogSize(limit int64) *Log {
	if limit < 1 {
		panic("stream: log size must be positive")
	}
	return &Log{limit: limit, firstKept: 1}
}

// Append stores a copy of data as the next event and returns its sequence.
// data must be one valid JSON value. An event larger than the whole cap is
// numbered and immediately dropped, so a reader sees it as a gap.
func (l *Log) Append(data []byte) (int64, error) {
	if !json.Valid(data) {
		return 0, ErrNotJSON
	}
	owned := make(json.RawMessage, len(data))
	copy(owned, data)
	l.mu.Lock()
	defer l.mu.Unlock()
	l.last++
	seq := l.last
	if len(l.events) == l.head {
		l.firstKept = seq
	}
	l.events = append(l.events, Event{Seq: seq, Data: owned})
	l.bytes += charge(owned)
	for l.bytes > l.limit && l.head < len(l.events) {
		l.dropOldestLocked()
	}
	return seq, nil
}

// Ack frees every event up to and including seq: a client has emitted them.
// An ack at or below an earlier one does nothing; an ack beyond the last
// sequence handed out is refused with ErrAckBeyondEnd and changes nothing.
func (l *Log) Ack(seq int64) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if seq > l.last {
		return fmt.Errorf("%w: ack %d, last %d", ErrAckBeyondEnd, seq, l.last)
	}
	if seq <= l.acked {
		return nil
	}
	l.acked = seq
	for l.head < len(l.events) && l.events[l.head].Seq <= seq {
		l.dropOldestLocked()
	}
	return nil
}

// ReadFrom returns the kept events with a sequence at or after from, in
// order. When some of those were dropped by the cap, the first returned
// event is a gap event whose Seq is the first missing sequence and whose Gap
// counts the missing ones. Acked events are not a gap: a from at or below
// the last ack reads from the event after it. A from of 0 or less reads from
// the start; a from past the last sequence returns nothing. The returned
// events' Data is shared with the log and must not be modified.
func (l *Log) ReadFrom(from int64) []Event {
	l.mu.Lock()
	defer l.mu.Unlock()
	if from <= l.acked {
		from = l.acked + 1
	}
	if from > l.last {
		return nil
	}
	kept := l.events[l.head:]
	var out []Event
	if from < l.firstKept {
		out = make([]Event, 0, len(kept)+1)
		out = append(out, Event{Seq: from, Gap: l.firstKept - from})
		return append(out, kept...)
	}
	i := int(from - l.firstKept) // kept sequences are contiguous
	out = make([]Event, len(kept)-i)
	copy(out, kept[i:])
	return out
}

// Last is the last sequence handed out, 0 before the first Append.
func (l *Log) Last() int64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.last
}

// Acked is the highest sequence acked, 0 before the first Ack.
func (l *Log) Acked() int64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.acked
}

// Len is the number of events kept.
func (l *Log) Len() int {
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.events) - l.head
}

// Bytes is the size charged for the kept events: their JSON bytes plus a
// fixed overhead each. It never exceeds the cap.
func (l *Log) Bytes() int64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.bytes
}

// Size is the log's cap in bytes.
func (l *Log) Size() int64 { return l.limit }

func charge(data json.RawMessage) int64 { return int64(len(data)) + logEventOverhead }

// dropOldestLocked frees events[head], whether acked or cut by the cap, and
// compacts the slice once the freed prefix is the larger part, so freed
// events' Data is released to the collector and the slice does not grow
// without bound.
func (l *Log) dropOldestLocked() {
	l.bytes -= charge(l.events[l.head].Data)
	l.events[l.head] = Event{}
	l.head++
	if l.head == len(l.events) {
		l.events = l.events[:0]
		l.head = 0
		l.firstKept = l.last + 1
		return
	}
	l.firstKept = l.events[l.head].Seq
	if l.head >= 64 && l.head*2 >= len(l.events) {
		n := copy(l.events, l.events[l.head:])
		clear(l.events[n:])
		l.events = l.events[:n]
		l.head = 0
	}
}
