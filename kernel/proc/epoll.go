package proc

// epoll.go - epoll_create1, epoll_ctl, epoll_wait, epoll_pwait (W12-S02):
// poll that remembers. An epoll file holds items (an fd, its open file and
// the events wanted) over files that implement Poller. Level-triggered
// items report while ready; an edge-triggered (EPOLLET) item reports when
// its file's change channel has closed since the last report, i.e. when
// something happened; EPOLLONESHOT disarms an item after one report. The
// Go runtime's network poller is the first user. A blocked wait also wakes
// on epoll_ctl ADD/MOD (the epoll's own change channel), so an item added by
// another thread is seen at once (BUG-0022). An item is its fd and open file:
// one whose file was closed is gone even before a wait drops it, so the fd's
// number may be added again (BUG-0200). A blocked wait counts as a
// reader of every terminal it waits on for input, as poll's does, so the
// console hands it keys (BUG-0084: Node's REPL, libuv's loop over the
// console). Docs: WAVE-12-ports.md.

import (
	"encoding/binary"
	"io/fs"
	"sort"
	"sync"
	"syscall"
	"time"
)

const (
	epollIn      = 0x001
	epollOut     = 0x004
	epollErr     = 0x008
	epollHup     = 0x010
	epollRdhup   = 0x2000
	epollOneshot = 1 << 30
	epollET      = 1 << 31

	epollCtlAdd = 1
	epollCtlDel = 2
	epollCtlMod = 3

	epollEventSize = 12                           // struct epoll_event { uint32 events; uint64 data; } packed on x86-64
	epollMaxEvents = (1<<31 - 1) / epollEventSize // Linux's EP_MAX_EVENTS (BUG-0288: it was 1024)
)

type epollItem struct {
	file     *file
	events   uint32
	data     uint64
	lastSeen <-chan struct{} // edge-triggered: the change channel of the last report
	disarmed bool            // EPOLLONESHOT after a report
}

type epoll struct {
	mu      sync.Mutex
	items   map[int]*epollItem // by fd
	changed chan struct{}      // closed (and replaced) by ADD and MOD
	next    int                // where the next scan starts, after an answer with no room for all
	watch   epollWatch         // BUG-0158: the merged change channel of an epoll in another (epollnest.go)
}

func newEpoll() *epoll {
	return &epoll{items: map[int]*epollItem{}, changed: make(chan struct{})}
}

// touched wakes waits blocked on the old set of items; ep.mu is held.
func (ep *epoll) touched() {
	close(ep.changed)
	ep.changed = make(chan struct{})
}

func (*epoll) Read([]byte) (int, error)   { return 0, syscall.EINVAL }
func (*epoll) Stat() (fs.FileInfo, error) { return anonInfo("eventpoll"), nil }

func sysEpollCreate1Fn(p *Process, a [6]uint64) (int64, bool) {
	if a[0]&^oCloexec != 0 {
		return ok(-int64(syscall.EINVAL))
	}
	f := newFile(newEpoll(), nil)
	n, err := p.fds.add(f, 0, a[0]&oCloexec != 0)
	if err != nil {
		f.unref()
		return ok(errno(err))
	}
	return ok(int64(n))
}

func (p *Process) epollOf(fd uint64) (*epoll, int64) {
	f := p.fds.get(fd)
	if f == nil {
		return nil, -int64(syscall.EBADF)
	}
	ep, isEp := f.f.(*epoll)
	if !isEp {
		return nil, -int64(syscall.EINVAL)
	}
	return ep, 0
}

// epoll_ctl(epfd, op, fd, event)
func sysEpollCtlFn(p *Process, a [6]uint64) (int64, bool) {
	ep, e := p.epollOf(a[0])
	if e != 0 {
		return ok(e)
	}
	fd := int(int32(a[2]))
	f := p.fds.get(uint64(fd))
	if f == nil || fd < 0 {
		return ok(-int64(syscall.EBADF))
	}
	if _, pollable := device(f).(Poller); !pollable {
		return ok(-int64(syscall.EPERM)) // regular files and directories, as Linux
	}
	if a[1] == epollCtlAdd {
		if e := ep.nestCheck(f); e != 0 { // BUG-0158: an epoll in an epoll (epollnest.go)
			return ok(e)
		}
	}
	var ev [epollEventSize]byte
	if a[1] != epollCtlDel {
		if err := p.mem.CopyIn(a[3], ev[:]); err != nil {
			return ok(errno(err))
		}
	}
	events, data := binary.LittleEndian.Uint32(ev[0:]), binary.LittleEndian.Uint64(ev[4:])
	ep.mu.Lock()
	defer ep.mu.Unlock()
	it, exists := ep.items[fd]
	if exists && it.file != f { // BUG-0200: a closed file's item, its number reused
		delete(ep.items, fd)
		exists = false
	}
	switch {
	case a[1] == epollCtlAdd && exists:
		return ok(-int64(syscall.EEXIST))
	case a[1] == epollCtlAdd:
		ep.items[fd] = &epollItem{file: f, events: events, data: data}
		ep.touched()
	case !exists && (a[1] == epollCtlMod || a[1] == epollCtlDel):
		return ok(-int64(syscall.ENOENT))
	case a[1] == epollCtlMod:
		*it = epollItem{file: f, events: events, data: data}
		ep.touched()
	case a[1] == epollCtlDel:
		delete(ep.items, fd)
	default:
		return ok(-int64(syscall.EINVAL))
	}
	return ok(0)
}

func sysEpollWaitFn(t *Thread, a [6]uint64) (int64, bool) {
	return ok(t.epollWait(a[0], a[1], int(int32(a[2])), int32(a[3])))
}

// epoll_pwait: epoll_wait with the signal mask it names (sigtemp.go, BUG-0069).
func sysEpollPwaitFn(t *Thread, a [6]uint64) (int64, bool) {
	if e := t.tempMask(a[4], a[5]); e < 0 {
		return ok(e)
	}
	return sysEpollWaitFn(t, a)
}

// epollWait reports up to max ready items at va, waiting up to timeoutMs
// (negative: forever) for one; EINTR on a signal.
func (t *Thread) epollWait(epfd, va uint64, max int, timeoutMs int32) int64 {
	p := t.p
	ep, e := p.epollOf(epfd)
	if e != 0 {
		return e
	}
	if max <= 0 || max > epollMaxEvents {
		return -int64(syscall.EINVAL)
	}
	var deadline <-chan time.Time
	if timeoutMs > 0 {
		tm := time.NewTimer(time.Duration(timeoutMs) * time.Millisecond)
		defer tm.Stop()
		deadline = tm.C
	}
	for {
		out, waits, waiters := ep.scan(p, max)
		if len(out) > 0 || timeoutMs == 0 {
			if err := p.mem.CopyOut(va, out); err != nil {
				return errno(err)
			}
			return int64(len(out) / epollEventSize)
		}
		for _, w := range waiters {
			w.WaitInput(1)
		}
		chosen := waitAny(t.cancel(), deadline, waits) // W25-S04: a plain select for a few files
		for _, w := range waiters {
			w.WaitInput(-1)
		}
		switch chosen {
		case 0:
			return -int64(syscall.EINTR)
		case 1:
			return 0
		}
	}
}

// scan collects up to max ready items as epoll_events and the channels to
// wait on otherwise (the epoll's own first), and the files of armed items
// that want input and must know someone waits for it (inputWaiter, the
// terminal: BUG-0084). Items whose fd was closed or reused are dropped.
func (ep *epoll) scan(p *Process, max int) ([]byte, []<-chan struct{}, []inputWaiter) {
	ep.mu.Lock()
	defer ep.mu.Unlock()
	fds := make([]int, 0, len(ep.items))
	for fd := range ep.items {
		fds = append(fds, fd)
	}
	sort.Ints(fds)
	if k := sort.SearchInts(fds, ep.next); k < len(fds) { // on from where a full answer stopped (BUG-0322)
		fds = append(fds[k:len(fds):len(fds)], fds[:k]...)
	}
	ep.next = 0
	var out []byte
	waits := []<-chan struct{}{ep.changed}
	var waiters []inputWaiter
	for _, fd := range fds {
		it := ep.items[fd]
		if it.file.refs.Load() <= 0 { // closed everywhere: another process of a fork may hold it still
			delete(ep.items, fd) // (BUG-0322: the first that did not dropped it for both)
			continue
		}
		if it.disarmed {
			continue
		}
		rev, ch := device(it.file).(Poller).Poll()
		waits = append(waits, ch)
		if w, isW := device(it.file).(inputWaiter); isW && it.events&epollIn != 0 {
			waiters = append(waiters, w)
		}
		ready := uint32(uint16(withNorm(rev))) & (it.events | epollErr | epollHup)
		if rev&pollHup != 0 && it.events&epollRdhup != 0 {
			ready |= epollRdhup
		}
		if ready != 0 && len(out)/epollEventSize >= max && ep.next == 0 {
			ep.next = fd
		}
		if ready == 0 || len(out)/epollEventSize >= max {
			continue
		}
		if it.events&epollET != 0 {
			if it.lastSeen != nil && !closed(it.lastSeen) {
				continue // nothing happened since the last report
			}
			it.lastSeen = ch
		}
		if it.events&epollOneshot != 0 {
			it.disarmed = true
		}
		var ev [epollEventSize]byte
		binary.LittleEndian.PutUint32(ev[0:], ready)
		binary.LittleEndian.PutUint64(ev[4:], it.data)
		out = append(out, ev[:]...)
	}
	return out, waits, waiters
}

func closed(ch <-chan struct{}) bool {
	select {
	case <-ch:
		return true
	default:
		return false
	}
}

func init() {
	table[291] = sysEpollCreate1Fn
	table[213] = func(p *Process, a [6]uint64) (int64, bool) { // epoll_create(size)
		if int32(a[0]) <= 0 {
			return ok(-int64(syscall.EINVAL))
		}
		return sysEpollCreate1Fn(p, [6]uint64{})
	}
	table[233] = sysEpollCtlFn
	ttable[232] = sysEpollWaitFn
	ttable[281] = sysEpollPwaitFn
}
