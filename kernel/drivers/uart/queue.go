package uart

// queue.go - the serial line written from a goroutine of its own (W34-S04).
// Every console byte also goes out on COM1, and a UART takes a port write
// per byte (about 0.2 ms under nested KVM; 115200 baud is 87 us a byte on a
// real PC), so a program that drew a screen waited for all of it before its
// write returned: Neovim's TUI read the console's answer to its query only
// after its frame had gone out, too late (PIT-141). A Queue takes the bytes
// at once and hands them on in order. It never drops a byte: a writer
// waits while maxBytes are pending. Flush waits until everything is out;
// whoever stops the machine calls it first. What a crash cuts short (the
// Go runtime's own panic output goes to the nucleus directly) may lose the
// pending tail. The drainer writes a FIFO's worth at a time and then yields,
// to Go's goroutines and to the nucleus's other threads: a port write never
// enters the scheduler, so on one CPU a frame going out would otherwise keep
// the dispatcher, the console's answer and the program waiting on it off
// the CPU for whole time slices. BUG-0218: it yields to Go's goroutines
// after every FIFO but to the nucleus's threads only once per millisecond
// of writing: beside a busy program on its CPU each nucleus yield costs a
// whole time slice, and once per 16 bytes held COM1 to about 3 KB/s.
// Docs: docs/04-plan/waves/WAVE-34-dev-tools.md (S04), BUG-0218.

import (
	"io"
	"runtime"
	"sync"
	"syscall"
	"time"
)

// drainSliceBytes is what the drainer writes between yields: a 16550A's FIFO.
const drainSliceBytes = 16

// threadYieldAfter is how long the drainer writes before it lets the
// nucleus's other threads run (BUG-0218).
const threadYieldAfter = time.Millisecond

// The yields and the clock, replaced by the tests.
var (
	goYield     = runtime.Gosched
	threadYield = func() { syscall.RawSyscall(syscall.SYS_SCHED_YIELD, 0, 0, 0) }
	clock       = time.Now
)

// Queue is an io.Writer in front of a slow one.
type Queue struct {
	mu       sync.Mutex
	changed  *sync.Cond // bytes queued, bytes taken, the drainer idle
	pending  []byte
	maxBytes int
	busy     bool // the drainer is writing bytes it took
	w        io.Writer
}

// NewQueue starts the goroutine that writes to w.
func NewQueue(w io.Writer, maxBytes int) *Queue {
	q := &Queue{w: w, maxBytes: maxBytes, pending: make([]byte, 0, maxBytes)}
	q.changed = sync.NewCond(&q.mu)
	go q.drain()
	return q
}

// Write queues p, waiting only while the queue is full.
func (q *Queue) Write(p []byte) (int, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	total := len(p)
	for len(p) > 0 {
		for len(q.pending) >= q.maxBytes {
			q.changed.Wait()
		}
		n := min(len(p), q.maxBytes-len(q.pending))
		q.pending = append(q.pending, p[:n]...)
		p = p[n:]
		q.changed.Broadcast()
	}
	return total, nil
}

// TryWrite queues as much of p as fits now and never waits: what does not
// fit is left out (BUG-0221: a full-screen program's redraws).
func (q *Queue) TryWrite(p []byte) int {
	q.mu.Lock()
	defer q.mu.Unlock()
	n := min(len(p), q.maxBytes-len(q.pending))
	if n > 0 {
		q.pending = append(q.pending, p[:n]...)
		q.changed.Broadcast()
	}
	return n
}

// Flush waits until every byte written so far has been handed to w.
func (q *Queue) Flush() {
	q.mu.Lock()
	defer q.mu.Unlock()
	for len(q.pending) > 0 || q.busy {
		q.changed.Wait()
	}
}

func (q *Queue) drain() {
	chunk := make([]byte, 0, q.maxBytes)
	for {
		q.mu.Lock()
		for len(q.pending) == 0 {
			q.busy = false
			q.changed.Broadcast()
			q.changed.Wait()
		}
		chunk = append(chunk[:0], q.pending...)
		q.pending = q.pending[:0]
		q.busy = true
		q.changed.Broadcast()
		q.mu.Unlock()
		since := clock()
		for off := 0; off < len(chunk); off += drainSliceBytes {
			q.w.Write(chunk[off:min(off+drainSliceBytes, len(chunk))])
			goYield()
			if now := clock(); now.Sub(since) >= threadYieldAfter {
				threadYield()
				since = clock()
			}
		}
	}
}
