package proc

// inotify.go - inotify_init, inotify_init1, inotify_add_watch and
// inotify_rm_watch (W31-S03: Node's fs.watch, through libuv, and its
// recursive watch built on it; Python's and the shell's watchers). An
// instance is a file whose reads return whole struct inotify_event records
// from a queue, pollable for epoll and O_NONBLOCK, with FIONREAD. Events
// come from the path and descriptor calls through inotifywatch.go; an
// instance's last close drops its watches. Never sees a change made below
// kernel/proc (none is: every change to the tree comes from a process).
// Docs: docs/02-architecture/POSIX_COVERAGE.md (253-255, 294).

import (
	"encoding/binary"
	"io/fs"
	"sync"
	"syscall"
)

// inMaxQueued is Linux's default max_queued_events; past it the queue ends
// in one IN_Q_OVERFLOW.
const inMaxQueued = 16384

// inEvent is one queued event; wd -1 is the overflow.
type inEvent struct {
	wd           int32
	mask, cookie uint32
	name         string
}

// size is the event's struct inotify_event with its name padded with NULs
// to a multiple of 16, as Linux does.
func (e inEvent) size() int {
	if e.name == "" {
		return 16
	}
	return 16 + (len(e.name)+1+15)&^15
}

func (e inEvent) put(b []byte) {
	binary.LittleEndian.PutUint32(b[0:], uint32(e.wd))
	binary.LittleEndian.PutUint32(b[4:], e.mask)
	binary.LittleEndian.PutUint32(b[8:], e.cookie)
	binary.LittleEndian.PutUint32(b[12:], uint32(e.size()-16))
	clear(b[16:e.size()])
	copy(b[16:], e.name)
}

type inotify struct {
	s       *System
	nextWD  int32              // under s.watches.mu
	watches map[int32]*inWatch // under s.watches.mu

	mu      sync.Mutex
	queue   []inEvent
	bytes   int
	changed chan struct{}
}

// push queues e, unless it repeats the last event (Linux merges those) or
// the queue is full.
func (in *inotify) push(e inEvent) {
	in.mu.Lock()
	defer in.mu.Unlock()
	if n := len(in.queue); n > 0 && in.queue[n-1] == e {
		return
	}
	if len(in.queue) >= inMaxQueued {
		if in.queue[len(in.queue)-1].mask != inQOverflow {
			e = inEvent{wd: -1, mask: inQOverflow}
		} else {
			return
		}
	}
	in.queue = append(in.queue, e)
	in.bytes += e.size()
	close(in.changed)
	in.changed = make(chan struct{})
}

func (in *inotify) Read(b []byte) (int, error) { return in.ReadCancel(b, nil) }

// ReadCancel returns the whole events that fit, waiting while there are
// none; EINVAL when the first does not fit, as Linux.
func (in *inotify) ReadCancel(b []byte, cancel <-chan struct{}) (int, error) {
	for {
		in.mu.Lock()
		if len(in.queue) > 0 {
			defer in.mu.Unlock()
			if in.queue[0].size() > len(b) {
				return 0, syscall.EINVAL
			}
			n, k := 0, 0
			for ; k < len(in.queue) && n+in.queue[k].size() <= len(b); k++ {
				in.queue[k].put(b[n:])
				n += in.queue[k].size()
			}
			in.queue = in.queue[k:]
			in.bytes -= n
			return n, nil
		}
		ch := in.changed
		in.mu.Unlock()
		select {
		case <-ch:
		case <-cancel:
			return 0, syscall.EINTR
		}
	}
}

func (in *inotify) Write([]byte) (int, error) { return 0, syscall.EINVAL }
func (in *inotify) WriteCancel([]byte, <-chan struct{}) (int, error) {
	return 0, syscall.EINVAL
}

// Poll: readable with an event queued; never writable.
func (in *inotify) Poll() (int16, <-chan struct{}) {
	in.mu.Lock()
	defer in.mu.Unlock()
	if len(in.queue) > 0 {
		return pollIn, in.changed
	}
	return 0, in.changed
}

// Ioctl: FIONREAD is the bytes queued.
func (in *inotify) Ioctl(req, arg uint64, _, out func(va uint64, b []byte) error) (int64, error) {
	if req != fionread {
		return 0, syscall.ENOTTY
	}
	in.mu.Lock()
	n := in.bytes
	in.mu.Unlock()
	var b [4]byte
	binary.LittleEndian.PutUint32(b[:], uint32(n))
	return 0, out(arg, b[:])
}

func (in *inotify) Close() error               { in.s.watches.dropAll(in); return nil }
func (in *inotify) Stat() (fs.FileInfo, error) { return anonInfo("inotify"), nil }

// inotify_init1(flags): IN_NONBLOCK and IN_CLOEXEC, which are O_NONBLOCK
// and O_CLOEXEC.
func sysInotifyInit1Fn(p *Process, a [6]uint64) (int64, bool) {
	flags := int(a[0])
	if flags&^(oNonblock|oCloexec) != 0 {
		return ok(-int64(syscall.EINVAL))
	}
	f := newFile(&inotify{s: p.sys, watches: map[int32]*inWatch{}, changed: make(chan struct{})}, nil)
	f.flags = oRDONLY | flags&oNonblock
	n, err := p.fds.add(f, 0, flags&oCloexec != 0)
	if err != nil {
		f.unref()
		return ok(errno(err))
	}
	return ok(int64(n))
}

// instance is fd's inotify: EBADF for no file, EINVAL for another kind.
func (p *Process) instance(fd uint64) (*inotify, int64) {
	f := p.fds.get(fd)
	if f == nil {
		return nil, -int64(syscall.EBADF)
	}
	in, isIn := device(f).(*inotify)
	if !isIn {
		return nil, -int64(syscall.EINVAL)
	}
	return in, 0
}

// inotify_add_watch(fd, path, mask): the path must exist and be readable
// by the caller; IN_DONT_FOLLOW watches a link itself, IN_ONLYDIR wants a
// directory.
func sysInotifyAddWatchFn(p *Process, a [6]uint64) (int64, bool) {
	in, e := p.instance(a[0])
	mask := uint32(a[2])
	switch {
	case e != 0:
		return ok(e)
	case mask&inAllEvents == 0, mask&^inWatchFlags != 0,
		mask&inMaskAdd != 0 && mask&inMaskCreate != 0:
		return ok(-int64(syscall.EINVAL))
	}
	follow := mask&inDontFollow == 0
	name, err := p.atFollow(atFDCWDArg, a[1], follow)
	if err != nil {
		return ok(errno(err))
	}
	info, err := p.statPath(name, follow)
	if err != nil {
		return ok(errno(err))
	}
	if mask&inOnlydir != 0 && !info.IsDir() {
		return ok(-int64(syscall.ENOTDIR))
	}
	if c := p.Cred(); !c.allows(info, mayRead) {
		return ok(-int64(syscall.EACCES))
	}
	wd, err := p.sys.watches.add(in, name, mask)
	if err != nil {
		return ok(errno(err))
	}
	return ok(int64(wd))
}

// inotify_rm_watch(fd, wd): the watch goes with an IN_IGNORED.
func sysInotifyRmWatchFn(p *Process, a [6]uint64) (int64, bool) {
	in, e := p.instance(a[0])
	if e != 0 {
		return ok(e)
	}
	return ok(errno(p.sys.watches.remove(in, int32(a[1]))))
}

func init() {
	table[294] = sysInotifyInit1Fn
	table[253] = func(p *Process, a [6]uint64) (int64, bool) { return sysInotifyInit1Fn(p, [6]uint64{}) }
	table[254] = sysInotifyAddWatchFn
	table[255] = sysInotifyRmWatchFn
}
