// inotify_test.go - W31-S03: inotify's events as Linux gives them for the
// changes Node's fs.watch tests make (inotify.go, inotifywatch.go).
package proc_test

import (
	"fmt"
	"strings"
	"syscall"
	"testing"
	"time"

	"burrow/kernel/proc"
)

const (
	nrInotifyInit1, nrInotifyAddWatch, nrInotifyRmWatch = 294, 254, 255
	inNonblock                                          = 0o4000
	inAll                                               = 0xfff
)

// inotifyEvent is one struct inotify_event as read back.
type inotifyEvent struct {
	wd           int32
	mask, cookie uint32
	name         string
}

func (e inotifyEvent) String() string {
	return fmt.Sprintf("%d %#x %q", e.wd, e.mask, e.name)
}

// events reads what fd has (non-blocking) and decodes it.
func (r *rig) events(p *proc.Process, fd int64) []inotifyEvent {
	r.t.Helper()
	n := r.call(p, 0, uint64(fd), scratch+4096, 4096)
	if n == -int64(syscall.EAGAIN) {
		return nil
	}
	if n < 0 {
		r.t.Fatalf("read inotify = %d", n)
	}
	b := make([]byte, n)
	p.Mem().CopyIn(scratch+4096, b)
	var out []inotifyEvent
	for len(b) >= 16 {
		l := le.Uint32(b[12:])
		out = append(out, inotifyEvent{int32(le.Uint32(b[0:])), le.Uint32(b[4:]), le.Uint32(b[8:]), strings.TrimRight(string(b[16:16+l]), "\x00")})
		b = b[16+l:]
	}
	return out
}

func (r *rig) watch(p *proc.Process, fd int64, path string, mask uint64) int64 {
	return r.call(p, nrInotifyAddWatch, uint64(fd), r.str(p, scratch, path), mask)
}

func (r *rig) wantEvents(p *proc.Process, fd int64, what string, want ...inotifyEvent) []inotifyEvent {
	r.t.Helper()
	got := r.events(p, fd)
	if fmt.Sprint(got) != fmt.Sprint(want) {
		r.t.Errorf("%s:\n got %v\nwant %v", what, got, want)
	}
	return got
}

// A watched directory hears what happens to its entries, in order, with
// a rename's two halves sharing a cookie and repeats merged.
func TestInotifyDirectory(t *testing.T) {
	r, _ := vfsRig(t)
	p := r.spawn()
	r.call(p, 83, r.str(p, scratch, "/tmp/w"), 0o755) // mkdir
	fd := r.call(p, nrInotifyInit1, inNonblock)
	if fd < 0 {
		t.Fatalf("inotify_init1 = %d", fd)
	}
	r.wantEvents(p, fd, "nothing yet")
	wd := r.watch(p, fd, "/tmp/w", inAll)
	if wd != 1 {
		t.Fatalf("add_watch = %d, want 1", wd)
	}
	w := int32(wd)
	f := r.call(p, nrOpen, r.str(p, scratch, "/tmp/w/a"), oWRONLY|oCREAT, 0o644)
	r.put(p, scratch+512, []byte("hello"))
	r.call(p, 1, uint64(f), scratch+512, 5)
	r.call(p, 1, uint64(f), scratch+512, 5)
	r.call(p, nrClose, uint64(f))
	r.call(p, nrChmod, r.str(p, scratch, "/tmp/w/a"), 0o600)
	r.wantEvents(p, fd, "create, write twice, close, chmod",
		inotifyEvent{w, 0x100, 0, "a"}, inotifyEvent{w, 0x20, 0, "a"}, inotifyEvent{w, 0x2, 0, "a"},
		inotifyEvent{w, 0x8, 0, "a"}, inotifyEvent{w, 0x4, 0, "a"})
	r.put(p, scratch+600, append([]byte("/tmp/w/b"), 0))
	r.call(p, 82, r.str(p, scratch, "/tmp/w/a"), scratch+600) // rename
	got := r.events(p, fd)
	if len(got) != 2 || got[0].mask != 0x40 || got[0].name != "a" || got[1].mask != 0x80 || got[1].name != "b" ||
		got[0].cookie == 0 || got[0].cookie != got[1].cookie {
		t.Errorf("rename: %v (cookies %d %d), want IN_MOVED_FROM a, IN_MOVED_TO b with one cookie", got, cookie(got, 0), cookie(got, 1))
	}
	r.call(p, nrUnlink, r.str(p, scratch, "/tmp/w/b"))
	r.call(p, 83, r.str(p, scratch, "/tmp/w/d"), 0o755)
	r.call(p, 84, r.str(p, scratch, "/tmp/w/d")) // rmdir
	r.wantEvents(p, fd, "unlink, mkdir, rmdir",
		inotifyEvent{w, 0x200, 0, "b"}, inotifyEvent{w, 0x40000100, 0, "d"}, inotifyEvent{w, 0x40000200, 0, "d"})
	if e := r.call(p, nrInotifyRmWatch, uint64(fd), uint64(wd)); e != 0 {
		t.Errorf("rm_watch = %d", e)
	}
	r.wantEvents(p, fd, "rm_watch", inotifyEvent{w, 0x8000, 0, ""})
	if e := r.call(p, nrInotifyRmWatch, uint64(fd), uint64(wd)); e != -int64(syscall.EINVAL) {
		t.Errorf("second rm_watch = %d, want EINVAL", e)
	}
}

func cookie(e []inotifyEvent, i int) uint32 {
	if i < len(e) {
		return e[i].cookie
	}
	return 0
}

// A watch on a file follows it through a rename, and goes when it is
// unlinked: IN_DELETE_SELF, then IN_IGNORED.
func TestInotifyFileFollowsRename(t *testing.T) {
	r, _ := vfsRig(t)
	p := r.spawn()
	r.create(p, "/tmp/f", 0o644)
	fd := r.call(p, nrInotifyInit1, inNonblock)
	w := int32(r.watch(p, fd, "/tmp/f", 0x2|0x400|0x800)) // MODIFY, DELETE_SELF, MOVE_SELF
	r.put(p, scratch+600, append([]byte("/tmp/g"), 0))
	r.call(p, 82, r.str(p, scratch, "/tmp/f"), scratch+600)
	f := r.call(p, nrOpen, r.str(p, scratch, "/tmp/g"), oWRONLY, 0)
	r.put(p, scratch+512, []byte("x"))
	r.call(p, 1, uint64(f), scratch+512, 1)
	r.call(p, nrClose, uint64(f))
	r.call(p, nrUnlink, r.str(p, scratch, "/tmp/g"))
	r.wantEvents(p, fd, "rename, write, unlink",
		inotifyEvent{w, 0x800, 0, ""}, inotifyEvent{w, 0x2, 0, ""}, inotifyEvent{w, 0x400, 0, ""}, inotifyEvent{w, 0x8000, 0, ""})
}

// TestInotifyUnmountBitBug0097: glib's file monitor asks for IN_UNMOUNT
// (0x2000) beside the events and got EINVAL, over and over; Linux takes
// every bit of ALL_INOTIFY_BITS, and IN_UNMOUNT alone is an event too.
func TestInotifyUnmountBitBug0097(t *testing.T) {
	r, _ := vfsRig(t)
	p := r.spawn()
	fd := r.call(p, nrInotifyInit1, inNonblock)
	glib := uint64(0x2 | 0x4 | 0x8 | 0x40 | 0x80 | 0x100 | 0x200 | 0x400 | 0x800 | 0x2000 | 0x01000000)
	if wd := r.watch(p, fd, "/tmp", glib); wd != 1 {
		t.Errorf("add_watch(/tmp, glib's mask %#x) = %d, want 1", glib, wd)
	}
	if wd := r.watch(p, fd, "/tmp", 0x2000); wd != 1 {
		t.Errorf("add_watch(/tmp, IN_UNMOUNT) = %d, want 1", wd)
	}
}

// add_watch's rules: one wd per file per instance, IN_MASK_ADD and
// IN_MASK_CREATE, IN_ONLYDIR, a missing path, a bad mask, another kind of
// file; IN_ONESHOT; a read too small for the first event; FIONREAD.
func TestInotifyAddWatchRules(t *testing.T) {
	r, _ := vfsRig(t)
	p := r.spawn()
	r.create(p, "/tmp/f", 0o644)
	fd := r.call(p, nrInotifyInit1, inNonblock)
	for _, c := range []struct {
		path string
		mask uint64
		want int64
	}{
		{"/tmp/f", 0x2, 1},
		{"/tmp/f", 0x4, 1}, // the same file: the same wd
		{"/tmp/f", 0x4 | 0x10000000, -int64(syscall.EEXIST)}, // IN_MASK_CREATE
		{"/tmp/f", 0x2 | 0x10000000 | 0x20000000, -int64(syscall.EINVAL)},
		{"/tmp/f", 0x2 | 0x01000000, -int64(syscall.ENOTDIR)}, // IN_ONLYDIR
		{"/tmp", 0x2 | 0x01000000, 2},
		{"/tmp/none", 0x2, -int64(syscall.ENOENT)},
		{"/tmp/f", 0, -int64(syscall.EINVAL)},
	} {
		if got := r.watch(p, fd, c.path, c.mask); got != c.want {
			t.Errorf("add_watch(%s, %#x) = %d, want %d", c.path, c.mask, got, c.want)
		}
	}
	efd := r.call(p, 290, 0, 0) // an eventfd is not an instance
	if e := r.watch(p, efd, "/tmp/f", 0x2); e != -int64(syscall.EINVAL) {
		t.Errorf("add_watch on an eventfd = %d, want EINVAL", e)
	}
	// /tmp/f's mask is IN_ATTRIB now, so a write says nothing on wd 1; /tmp hears it
	f := r.call(p, nrOpen, r.str(p, scratch, "/tmp/f"), oWRONLY, 0)
	r.put(p, scratch+512, []byte("x"))
	r.call(p, 1, uint64(f), scratch+512, 1)
	r.call(p, nrClose, uint64(f))
	r.wantEvents(p, fd, "a write after the mask changed", inotifyEvent{2, 0x2, 0, "f"})
	one := r.call(p, nrInotifyInit1, inNonblock)
	ow := int32(r.watch(p, one, "/tmp/f", 0x4|0x80000000)) // IN_ATTRIB | IN_ONESHOT
	r.call(p, nrChmod, r.str(p, scratch, "/tmp/f"), 0o600)
	r.call(p, nrChmod, r.str(p, scratch, "/tmp/f"), 0o644)
	r.wantEvents(p, one, "a one-shot watch", inotifyEvent{ow, 0x4, 0, ""}, inotifyEvent{ow, 0x8000, 0, ""})
	r.call(p, nrChmod, r.str(p, scratch, "/tmp/f"), 0o600)
	if n := r.call(p, 16, uint64(fd), 0x541B, scratch+64); n != 0 { // FIONREAD
		t.Fatalf("FIONREAD = %d", n)
	}
	b := make([]byte, 4)
	p.Mem().CopyIn(scratch+64, b)
	if q := le.Uint32(b); q != 16 { // the three chmods' IN_ATTRIB on wd 1, merged into one (wd 2 wants IN_MODIFY only)
		t.Errorf("FIONREAD = %d, want 16", q)
	}
	if n := r.call(p, 0, uint64(fd), scratch+4096, 8); n != -int64(syscall.EINVAL) {
		t.Errorf("an 8-byte read = %d, want EINVAL", n)
	}
}

// A blocking read waits for an event; epoll sees the instance readable;
// closing it drops its watches.
func TestInotifyBlockingReadAndEpoll(t *testing.T) {
	r, _ := vfsRig(t)
	p := r.spawn()
	r.call(p, 83, r.str(p, scratch, "/tmp/w"), 0o755)
	fd := r.call(p, nrInotifyInit1, 0)
	r.watch(p, fd, "/tmp/w", 0x100)
	ep := r.call(p, 291, 0) // epoll_create1
	if e := r.epollCtl(p, ep, 1, fd, 1, 9); e != 0 {
		t.Fatalf("epoll_ctl = %d", e)
	}
	if n := r.call(p, 232, uint64(ep), scratch+2048, 4, 0); n != 0 { // epoll_wait, timeout 0
		t.Errorf("epoll_wait before an event = %d", n)
	}
	r.nu.Inject(proc.Request{TID: p.TID(), Nr: 0, Args: [6]uint64{uint64(fd), scratch + 4096, 4096}})
	time.Sleep(10 * time.Millisecond) // blocked
	_, nt := r.spawnThread(p, scratch+0x800, 0, 0, 0)
	r.put(p, scratch+0x900, append([]byte("/tmp/w/new"), 0))
	f := r.callAs(nt, nrOpen, scratch+0x900, oWRONLY|oCREAT, 0o644)
	if n := r.await(p.TID()); n != 32 { // 16 + "new" padded to 16
		t.Errorf("blocked read woke with %d, want 32", n)
	}
	r.callAs(nt, nrClose, uint64(f))
	r.callAs(nt, nrUnlink, scratch+0x900)
	r.callAs(nt, nrOpen, scratch+0x900, oWRONLY|oCREAT, 0o644)
	if n := r.call(p, 232, uint64(ep), scratch+2048, 4, 0); n != 1 {
		t.Errorf("epoll_wait after an event = %d, want 1", n)
	}
	r.call(p, nrClose, uint64(fd))
	r.call(p, nrClose, uint64(ep))
	if n := r.call(p, nrInotifyAddWatch, uint64(fd), r.str(p, scratch, "/tmp/w"), 0x100); n != -int64(syscall.EBADF) {
		t.Errorf("add_watch after close = %d, want EBADF", n)
	}
}
