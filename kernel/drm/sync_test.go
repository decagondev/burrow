package drm

import (
	"syscall"
	"testing"
	"time"
)

type fakeEventfd struct{ told chan []byte }

func (e fakeEventfd) Read([]byte) (int, error)    { return 0, nil }
func (e fakeEventfd) Write(b []byte) (int, error) { e.told <- b; return len(b), nil }
func (fakeEventfd) IsEventfd()                    {}

func in(d time.Duration) int64 { return int64(Now() + d) }

func TestSyncobjWaits(t *testing.T) {
	d, _, p, _ := newCard(t)
	c := d.open(true)
	a, b := must(p, c, ioSyncobjCreate, SyncobjCreate{}).Handle, must(p, c, ioSyncobjCreate, SyncobjCreate{}).Handle
	both := array(p, a, b)
	wait := func(flags uint32, d time.Duration) (uint32, error) {
		q := SyncobjWait{Handles: both, Count_handles: 2, Timeout_nsec: in(d), Flags: flags}
		err := ask(p, c, ioSyncobjWait, &q)
		return q.First_signaled, err
	}
	if _, err := wait(0, 0); err != syscall.EINVAL {
		t.Errorf("empty ones: %v", err)
	}
	if _, err := wait(SyncobjWaitFlagsWaitForSubmit, 20*time.Millisecond); err != syscall.ETIME {
		t.Errorf("nobody fills them: %v", err)
	}
	work := NewFence("fake", "work", 1, 1)
	c.Syncobj(a).Replace(work)
	time.AfterFunc(20*time.Millisecond, func() { c.Syncobj(b).Replace(signalled()) })
	if first, err := wait(SyncobjWaitFlagsWaitForSubmit, time.Second); err != nil || first != 1 {
		t.Errorf("any: %d, %v", first, err)
	}
	if _, err := wait(SyncobjWaitFlagsWaitAll, 20*time.Millisecond); err != syscall.ETIME {
		t.Errorf("all, one not over: %v", err)
	}
	time.AfterFunc(20*time.Millisecond, func() { work.Signal(nil) })
	if _, err := wait(SyncobjWaitFlagsWaitAll, time.Second); err != nil {
		t.Errorf("all: %v", err)
	}
	must(p, c, ioSyncobjReset, SyncobjArray{Handles: both, Count_handles: 2})
	if _, err := wait(0, 0); err != syscall.EINVAL {
		t.Errorf("after a reset: %v", err)
	}
	refused(p, c, ioSyncobjSignal, SyncobjArray{Handles: array(p, uint32(77)), Count_handles: 1}, syscall.ENOENT)
	close(p.sig)
	if _, err := wait(SyncobjWaitFlagsWaitForSubmit, time.Minute); err != syscall.EINTR {
		t.Errorf("a signal: %v", err)
	}
}

func TestSyncobjShared(t *testing.T) {
	d, _, p, _ := newCard(t)
	a, b := d.open(true), d.open(true)
	h := must(p, a, ioSyncobjCreate, SyncobjCreate{}).Handle
	refused(p, a, ioSyncobjHandleToFd, SyncobjHandle{Handle: h, Flags: 1}, syscall.EINVAL) // no fence in it
	fd := must(p, a, ioSyncobjHandleToFd, SyncobjHandle{Handle: h}).Fd
	theirs := must(p, b, ioSyncobjFdToHandle, SyncobjHandle{Fd: fd}).Handle
	work := NewFence("fake", "work", 1, 1)
	b.Syncobj(theirs).Replace(work)
	sync := must(p, a, ioSyncobjHandleToFd, SyncobjHandle{Handle: h, Flags: 1}).Fd
	f := p.fds[sync].(*SyncFile)
	if rev, _ := f.Poll(); rev != 0 {
		t.Error("ready before the work is done")
	}
	if fs := must2[SyncFileInfo](p, f, ioSyncFileInfo, SyncFileInfo{}); fs.Num_fences != 1 || fs.Status != 0 {
		t.Errorf("%+v", fs)
	}
	m := must2(p, f, ioSyncMerge, SyncMergeData{Fd2: sync})
	if n := len(p.fds[m.Fence].(*SyncFile).fences); n != 1 {
		t.Errorf("a file merged with itself has %d fences", n)
	}
	work.Signal(nil)
	if rev, _ := f.Poll(); rev != pollIn {
		t.Error("not ready after it")
	}
	must(p, b, ioSyncobjFdToHandle, SyncobjHandle{Handle: theirs, Fd: sync, Flags: 1})
}

// must2 is must for a file that is no Client.
func must2[T any](p *program, f *SyncFile, code uint32, q T) T {
	p.t.Helper()
	va := array(p, q)
	if _, err := f.IoctlFor(uint64(code), va, p); err != nil {
		p.t.Fatalf("request %#x: %v", code, err)
	}
	return read[T](p, va, 1)[0]
}

func TestTimeline(t *testing.T) {
	d, _, p, _ := newCard(t)
	c := d.open(true)
	h := must(p, c, ioSyncobjCreate, SyncobjCreate{}).Handle
	hs := array(p, h)
	query := func(flags uint32) uint64 {
		va := p.alloc(8)
		must(p, c, ioSyncobjQuery, SyncobjTimelineArray{Handles: hs, Points: va, Count_handles: 1, Flags: flags})
		return read[uint64](p, va, 1)[0]
	}
	wait := func(point uint64, flags uint32, d time.Duration) error {
		return ask(p, c, ioSyncobjTimelineWait, &SyncobjTimelineWait{Handles: hs, Points: array(p, point), Count_handles: 1, Flags: flags, Timeout_nsec: in(d)})
	}
	one, two := NewFence("fake", "work", 1, 1), NewFence("fake", "work", 1, 2)
	s := c.Syncobj(h)
	s.AddPoint(5, one)
	s.AddPoint(10, two)
	if query(0) != 0 || query(SyncobjQueryFlagsLastSubmitted) != 10 {
		t.Errorf("%d over, %d put in", query(0), query(1))
	}
	if err := wait(11, 0, 0); err != syscall.EINVAL {
		t.Errorf("a point nobody put in: %v", err)
	}
	if err := wait(10, SyncobjWaitFlagsWaitAvailable, 0); err != nil {
		t.Errorf("is it there: %v", err)
	}
	two.Signal(nil) // but not one: 10 is over when all before it are
	if err := wait(10, 0, 20*time.Millisecond); err != syscall.ETIME || query(0) != 0 {
		t.Errorf("before the point below: %v, %d over", err, query(0))
	}
	told := make(chan []byte, 1)
	fd, _ := p.Install(fakeEventfd{told}, "", false, false)
	must(p, c, ioSyncobjEventfd, SyncobjEventfd{Handle: h, Point: 7, Fd: fd})
	one.Signal(nil)
	if err := wait(7, 0, time.Second); err != nil || query(0) != 10 {
		t.Errorf("point 7: %v, %d over", err, query(0))
	}
	select {
	case <-told:
	case <-time.After(time.Second):
		t.Error("the eventfd was not told")
	}
	must(p, c, ioSyncobjTimelineSignal, SyncobjTimelineArray{Handles: hs, Points: array(p, uint64(20)), Count_handles: 1})
	if query(0) != 20 {
		t.Errorf("signalled to 20, says %d", query(0))
	}
	plain := must(p, c, ioSyncobjCreate, SyncobjCreate{}).Handle
	must(p, c, ioSyncobjTransfer, SyncobjTransfer{Src_handle: h, Src_point: 20, Dst_handle: plain})
	if fs, ok := c.Syncobj(plain).Find(0); !ok || !done(fs) {
		t.Error("the point did not go over")
	}
}

func TestResvKeepsTheLatest(t *testing.T) {
	var r Resv
	a1, a2, b := NewFence("x", "a", 1, 1), NewFence("x", "a", 1, 2), NewFence("x", "b", 2, 1)
	r.Add(a1, true)
	r.Add(a2, true)
	r.Add(b, false)
	if w, all := r.fences(false), r.fences(true); len(w) != 1 || w[0] != a2 || len(all) != 2 {
		t.Errorf("%d to read, %d to write", len(w), len(all))
	}
}
