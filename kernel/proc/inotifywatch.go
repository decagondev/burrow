package proc

// inotifywatch.go - the watches of every inotify instance and the events
// the path and descriptor calls raise on them (W31-S03; inotify.go has the
// calls, the queue and the file). A watch names an io/fs path, not an inode:
// not every file system here keeps inode numbers across a rename, so a rename
// moves the watches on the old name, and on everything under it, to the new
// one, which is what following the inode gives on Linux for a file with one
// name. A second hard link to a watched file is not seen. Never blocks: an
// event only goes into a queue, and with no watch at all every note returns
// at once (writes are hot). Lock order: watchTable.mu before inotify.mu.
// Docs: docs/02-architecture/POSIX_COVERAGE.md (253-255, 294).

import (
	"path"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
)

// The inotify event bits and watch flags (Linux's include/uapi/linux/inotify.h).
const (
	inAccess       = 0x1
	inModify       = 0x2
	inAttrib       = 0x4
	inCloseWrite   = 0x8
	inCloseNowrite = 0x10
	inOpen         = 0x20
	inMovedFrom    = 0x40
	inMovedTo      = 0x80
	inCreate       = 0x100
	inDelete       = 0x200
	inDeleteSelf   = 0x400
	inMoveSelf     = 0x800
	inUnmount      = 0x2000 // never sent: Burrow unmounts nothing under a watch
	inQOverflow    = 0x4000
	inIgnored      = 0x8000
	inAllEvents    = 0xfff
	inOnlydir      = 0x01000000
	inDontFollow   = 0x02000000
	inExclUnlink   = 0x04000000
	inMaskCreate   = 0x10000000
	inMaskAdd      = 0x20000000
	inIsdir        = 0x40000000
	inOneshot      = 0x80000000
	// inWatchFlags is Linux's ALL_INOTIFY_BITS, what add_watch takes
	// (BUG-0097: glib's file monitor asks for IN_UNMOUNT); inEventBits are
	// the bits of which at least one must be there.
	inWatchFlags = inAllEvents | inUnmount | inQOverflow | inIgnored | inOnlydir | inDontFollow | inExclUnlink |
		inMaskCreate | inMaskAdd | inIsdir | inOneshot
	inEventBits = inAllEvents | inUnmount | inQOverflow | inIgnored
)

// inWatch is one watch: an instance's wd on a path, with the events it wants.
type inWatch struct {
	in   *inotify
	wd   int32
	mask uint32
	path string
}

// watchTable is every watch on the System, by path.
type watchTable struct {
	count  atomic.Int32 // watches on every instance; 0 makes every note free
	mu     sync.Mutex
	byPath map[string][]*inWatch
	cookie uint32 // the last rename's cookie
}

// add puts a watch for in on name, or changes the one it has there (the
// same wd, as Linux: a second add_watch of one file replaces its mask, or
// adds to it with IN_MASK_ADD; IN_MASK_CREATE wants a new one).
func (w *watchTable) add(in *inotify, name string, mask uint32) (int32, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	keep := mask &^ (inMaskAdd | inMaskCreate | inOnlydir | inDontFollow)
	for _, x := range w.byPath[name] {
		if x.in != in {
			continue
		}
		switch {
		case mask&inMaskCreate != 0:
			return 0, syscall.EEXIST
		case mask&inMaskAdd != 0:
			x.mask |= keep
		default:
			x.mask = keep
		}
		return x.wd, nil
	}
	if w.byPath == nil {
		w.byPath = map[string][]*inWatch{}
	}
	in.nextWD++
	x := &inWatch{in: in, wd: in.nextWD, mask: keep, path: name}
	w.byPath[name] = append(w.byPath[name], x)
	in.watches[x.wd] = x
	w.count.Add(1)
	return x.wd, nil
}

// dropLocked forgets x; it says IN_IGNORED to its instance when told to.
func (w *watchTable) dropLocked(x *inWatch, ignored bool) {
	list := w.byPath[x.path]
	for i, y := range list {
		if y == x {
			list = append(list[:i:i], list[i+1:]...)
			break
		}
	}
	if len(list) == 0 {
		delete(w.byPath, x.path)
	} else {
		w.byPath[x.path] = list
	}
	delete(x.in.watches, x.wd)
	w.count.Add(-1)
	if ignored {
		x.in.push(inEvent{wd: x.wd, mask: inIgnored})
	}
}

// remove is inotify_rm_watch: EINVAL for a wd in has not got.
func (w *watchTable) remove(in *inotify, wd int32) error {
	w.mu.Lock()
	defer w.mu.Unlock()
	x := in.watches[wd]
	if x == nil {
		return syscall.EINVAL
	}
	w.dropLocked(x, true)
	return nil
}

// dropAll forgets every watch of in (its last close).
func (w *watchTable) dropAll(in *inotify) {
	w.mu.Lock()
	defer w.mu.Unlock()
	for _, x := range in.watches {
		w.dropLocked(x, false)
	}
}

// emitLocked gives the event to every watch on at that wants it; an
// IN_ONESHOT watch goes after its first.
func (w *watchTable) emitLocked(at string, e inEvent) {
	for _, x := range append([]*inWatch(nil), w.byPath[at]...) {
		if x.mask&e.mask&inAllEvents == 0 {
			continue
		}
		ev := e
		ev.wd = x.wd
		x.in.push(ev)
		if x.mask&inOneshot != 0 {
			w.dropLocked(x, true)
		}
	}
}

// isDirBit is IN_ISDIR for an event about a directory.
func isDirBit(dir bool) uint32 {
	if dir {
		return inIsdir
	}
	return 0
}

// note raises mask on name itself and, with its name, in its directory:
// IN_ACCESS, IN_MODIFY, IN_ATTRIB, IN_OPEN and IN_CLOSE_*.
func (s *System) note(name string, mask uint32, dir bool) {
	w := &s.watches
	if name == "" || w.count.Load() == 0 {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.emitLocked(name, inEvent{mask: mask | isDirBit(dir)})
	if name != "." {
		w.emitLocked(path.Dir(name), inEvent{mask: mask | isDirBit(dir), name: path.Base(name)})
	}
}

// onOK runs then when r, a call's answer, is a success: the note after a change.
func (s *System) onOK(r int64, then func()) int64 {
	if r == 0 {
		then()
	}
	return r
}

// modified is IN_MODIFY after n bytes went into the file (or a truncate).
func (d *file) modified(n int) {
	if n > 0 && d.notes != nil {
		d.notes.note(d.getPath(), inModify, false)
	}
}

// noteClosed is a description's last close: IN_CLOSE_WRITE when it could
// write, else IN_CLOSE_NOWRITE.
func (s *System) noteClosed(d *file) {
	mask := uint32(inCloseNowrite)
	if d.flags&oAccMode != oRDONLY {
		mask = inCloseWrite
	}
	s.note(d.getPath(), mask, d.noteDir)
}

// noteCreated is IN_CREATE in name's directory.
func (s *System) noteCreated(name string, dir bool) {
	w := &s.watches
	if w.count.Load() == 0 {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.emitLocked(path.Dir(name), inEvent{mask: inCreate | isDirBit(dir), name: path.Base(name)})
}

// noteRemoved is IN_DELETE in name's directory, then IN_DELETE_SELF and
// IN_IGNORED on name's own watches, which go.
func (s *System) noteRemoved(name string, dir bool) {
	w := &s.watches
	if w.count.Load() == 0 {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.emitLocked(path.Dir(name), inEvent{mask: inDelete | isDirBit(dir), name: path.Base(name)})
	w.goneLocked(name)
}

func (w *watchTable) goneLocked(name string) {
	w.emitLocked(name, inEvent{mask: inDeleteSelf})
	for _, x := range append([]*inWatch(nil), w.byPath[name]...) {
		w.dropLocked(x, true)
	}
}

// noteMoved is a rename: a file that was at to goes first, then
// IN_MOVED_FROM and IN_MOVED_TO with one cookie, IN_MOVE_SELF, and the
// watches on from and below it move to to.
func (s *System) noteMoved(from, to string, dir, replaced bool) {
	w := &s.watches
	if w.count.Load() == 0 {
		return
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if replaced {
		w.goneLocked(to)
	}
	w.cookie++
	bit := isDirBit(dir)
	w.emitLocked(path.Dir(from), inEvent{mask: inMovedFrom | bit, cookie: w.cookie, name: path.Base(from)})
	w.emitLocked(path.Dir(to), inEvent{mask: inMovedTo | bit, cookie: w.cookie, name: path.Base(to)})
	w.emitLocked(from, inEvent{mask: inMoveSelf})
	var keys []string
	for key := range w.byPath {
		if key == from || strings.HasPrefix(key, from+"/") {
			keys = append(keys, key)
		}
	}
	for _, key := range keys {
		list := w.byPath[key]
		moved := to + key[len(from):]
		delete(w.byPath, key)
		for _, x := range list {
			x.path = moved
		}
		w.byPath[moved] = append(w.byPath[moved], list...)
	}
}

// DeviceNode is IN_CREATE or IN_DELETE for a device file the kernel made or
// removed under /dev (W40-S03: input devices that come and go, which SDL's
// joystick code watches /dev/input for; no process made the change, so no
// call notes it). name is below /dev ("input/event3").
func (s *System) DeviceNode(name string, added bool) {
	if added {
		s.noteCreated(path.Join("dev", name), false)
	} else {
		s.noteRemoved(path.Join("dev", name), false)
	}
}
