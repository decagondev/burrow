// log.go - the records kept for readers (W37-S02): a ring of the last
// RingRecords lines, numbered by seq from 1. A reader follows with its own
// cursor; one that falls behind the ring's start is told how many records
// it missed, in a record of its own, never silently. The store on disk
// (S04) will be one more reader. Never blocks a writer: Emit only appends.
// Docs: docs/04-plan/waves/WAVE-37-audit.md.
package audit

import (
	"sync"
	"time"
)

// RingRecords is how many records the ring keeps.
const RingRecords = 8192

// Log is safe for concurrent use.
type Log struct {
	Filter
	mu      sync.Mutex
	ring    [RingRecords][]byte
	next    uint64 // the seq the next record gets (the first is 1)
	changed chan struct{}
	now     func() int64
	gate    chan struct{} // non-nil: audit=block holds recorded calls (store.go)
}

// New makes an empty log; now gives Unix nanoseconds (nil: the wall clock).
func New(now func() int64) *Log {
	if now == nil {
		now = func() int64 { return time.Now().UnixNano() }
	}
	return &Log{next: 1, changed: make(chan struct{}), now: now}
}

// Emit appends a record and returns its seq.
func (l *Log) Emit(typ string, subj *Subject, f Fields) uint64 {
	l.mu.Lock()
	seq := l.next
	l.next++
	l.ring[seq%RingRecords] = encode(seq, l.now(), typ, subj, f)
	close(l.changed)
	l.changed = make(chan struct{})
	l.mu.Unlock()
	return seq
}

// Next is the seq the next record will get.
func (l *Log) Next() uint64 {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.next
}

// first is the oldest seq the ring still holds (l.mu).
func (l *Log) first() uint64 {
	if l.next <= RingRecords {
		return 1
	}
	return l.next - RingRecords
}

// read copies whole lines from *cursor into b and moves the cursor past
// them; missed says how many records had gone before the cursor reached
// them. ch changes when the next record comes.
func (l *Log) read(cursor *uint64, b []byte) (n int, missed uint64, ch <-chan struct{}) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if f := l.first(); *cursor < f {
		missed, *cursor = f-*cursor, f
	}
	for *cursor < l.next {
		line := l.ring[*cursor%RingRecords]
		if n+len(line) > len(b) {
			break
		}
		n += copy(b[n:], line)
		*cursor++
	}
	return n, missed, l.changed
}

// setBlocked closes or opens the gate calls wait at in audit=block.
func (l *Log) setBlocked(on bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	switch {
	case on && l.gate == nil:
		l.gate = make(chan struct{})
	case !on && l.gate != nil:
		close(l.gate)
		l.gate = nil
	}
}

// Wait returns at once unless audit=block holds the calls a rule
// records: then when the store writes again.
func (l *Log) Wait() {
	l.mu.Lock()
	g := l.gate
	l.mu.Unlock()
	if g != nil {
		<-g
	}
}
