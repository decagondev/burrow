package drm

// fence.go - a fence is work of the device's that will be over: signalled
// once, with an error or none, and never again. A Resv keeps the fences of
// the work on one buffer, so that programs which pass no fences about still
// wait for each other.

import (
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"burrow/kernel/fs/devfs"
)

// Fence is one piece of work.
type Fence struct {
	Driver, Timeline string
	Context, Seq     uint64 // of one context, a later Seq is done later

	mu   sync.Mutex
	done chan struct{}
	over bool
	err  error
	when time.Duration
}

var contexts atomic.Uint64

// NewContext is a number for a row of fences done in order.
func NewContext() uint64 { return contexts.Add(1) }

func NewFence(driver, timeline string, context, seq uint64) *Fence {
	return &Fence{Driver: driver, Timeline: timeline, Context: context, Seq: seq, done: make(chan struct{})}
}

// signalled is a fence that is over already.
func signalled() *Fence {
	f := NewFence("stub", "signaled", 0, 0)
	f.Signal(nil)
	return f
}

// Signal ends f; the first time counts.
func (f *Fence) Signal(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.over {
		return
	}
	f.over, f.err, f.when = true, err, Now()
	close(f.done)
}

// Done closes when f is over.
func (f *Fence) Done() <-chan struct{} { return f.done }

// Err is how the work ended; nil while it goes on.
func (f *Fence) Err() error { f.mu.Lock(); defer f.mu.Unlock(); return f.err }

func (f *Fence) IsDone() bool { f.mu.Lock(); defer f.mu.Unlock(); return f.over }

// status is 1 when over, 0 when not, or the work's error as a negative
// number, and when.
func (f *Fence) status() (int32, time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if e, ok := f.err.(syscall.Errno); ok {
		return -int32(e), f.when
	}
	if f.over {
		return 1, f.when
	}
	return 0, 0
}

func done(fs []*Fence) bool {
	for _, f := range fs {
		if !f.IsDone() {
			return false
		}
	}
	return true
}

// anyDone closes when one of fs that is not over yet is; never for none.
func anyDone(fs []*Fence) <-chan struct{} {
	var left []*Fence
	for _, f := range fs {
		if !f.IsDone() {
			left = append(left, f)
		}
	}
	switch len(left) {
	case 0:
		return make(chan struct{})
	case 1:
		return left[0].done
	}
	any := make(chan struct{})
	var once sync.Once
	for _, f := range left {
		go func() { <-f.done; once.Do(func() { close(any) }) }()
	}
	return any
}

// WaitAll is waitAll for a driver's requests.
func WaitAll(fs []*Fence, u devfs.Caller) error { return waitAll(fs, u) }

// Over says whether all of fs are.
func Over(fs []*Fence) bool { return done(fs) }

// waitAll waits for every one of fs, or a signal.
func waitAll(fs []*Fence, u devfs.Caller) error {
	for _, f := range fs {
		if f.IsDone() {
			continue
		}
		if err := u.Wait(f.done); err != nil {
			return err
		}
	}
	return nil
}

// Resv is the work on one buffer: who writes it, who reads it.
type Resv struct {
	mu     sync.Mutex
	writes []*Fence
	reads  []*Fence
}

// Add notes f's work; a later fence of a context stands for its earlier ones.
func (r *Resv) Add(f *Fence, write bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	to := &r.reads
	if write {
		to = &r.writes
	}
	keep := (*to)[:0]
	for _, g := range *to {
		if !g.IsDone() && (f.Context == 0 || g.Context != f.Context) {
			keep = append(keep, g)
		}
	}
	*to = append(keep, f)
}

// fences are those one who would write (all of them) or read (the writers'
// alone) waits for.
func (r *Resv) fences(toWrite bool) []*Fence {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := append([]*Fence(nil), r.writes...)
	if toWrite {
		out = append(out, r.reads...)
	}
	return out
}

// Fences is that for a driver.
func (r *Resv) Fences(toWrite bool) []*Fence { return r.fences(toWrite) }
