package proc

import (
	"errors"
	"io"
	"io/fs"
	"path"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
)

// file is an open file description: a VFS file or the console. fork and
// dup share it (and its offset); the last close closes it.
type file struct {
	f       fs.File   // nil for the console
	console io.Writer // non-nil for the console
	refs    atomic.Int32
	pathAt  atomic.Pointer[string] // io/fs path it was opened at (nil for pipes, the console); getPath, setPath
	flags   int                    // O_ACCMODE and the status flags F_GETFL reports

	mu        sync.Mutex
	dirents   []fs.DirEntry // getdents64: the directory's entries, "." and ".." first
	dirRead   bool          // ...and whether they were read
	dirPos    int           // the next entry getdents64 returns (lseek sets it: BUG-0045)
	dirListed bool          // the handle has listed its entries (a rewind lists by path again)

	locked  atomic.Pointer[lockTable]  // set once it takes an OFD lock: its last close drops them (locks.go)
	flocked atomic.Pointer[flockTable] // set once it takes a flock lock: its last close drops it (flock.go, W43-S02)

	notes   *System // set for a file opened by path: its last close is IN_CLOSE_* (inotifywatch.go)
	noteDir bool    // ...and whether it is a directory

	llNo uint64 // Landlock rights decided at open and refused (TRUNCATE, IOCTL_DEV; landlockcheck.go)

	id      fileID // its file's device and inode, once found (readshared.go, f.mu)
	idKnown bool
}

func newFile(f fs.File, console io.Writer) *file {
	d := &file{f: f, console: console, flags: oRDWR}
	d.refs.Store(1)
	return d
}

func (d *file) ref() *file { d.refs.Add(1); return d }

// getPath is the path d was opened at, as renames since have moved it
// ("" for pipes and the console). A description follows its file, as a
// Linux one follows its dentry: renaming a directory, or one above it,
// moves the paths of the descriptions open in it (BUG-0202, movedpaths.go).
func (d *file) getPath() string {
	if v := d.pathAt.Load(); v != nil {
		return *v
	}
	return ""
}

// setPath sets the path getPath answers.
func (d *file) setPath(name string) { d.pathAt.Store(&name) }

func (d *file) unref() error {
	if d.refs.Add(-1) != 0 {
		return nil
	}
	if lt := d.locked.Load(); lt != nil {
		lt.drop(d, nil)
	}
	if ft := d.flocked.Load(); ft != nil {
		ft.release(d)
	}
	if d.notes != nil {
		d.notes.noteClosed(d)
	}
	if d.f != nil {
		return d.f.Close()
	}
	return nil
}

// fd is one descriptor: a description plus the per-descriptor flag.
type fd struct {
	file    *file
	cloexec bool
}

// fdTable is a process's file descriptors.
type fdTable struct {
	mu      sync.Mutex
	fds     map[int]fd
	max     atomic.Int32 // RLIMIT_NOFILE's soft limit (W41-S05); 0: defaultNofile
	onClose func(*file)  // run for every descriptor dropped (the owner's locks: locks.go)
	owner   int          // the pid its record locks belong to, whoever shares it (BUG-0251)
	sharers atomic.Int32 // processes beyond the first using it (W41-S09: CLONE_FILES, sharevm.go)
}

// dropped runs the close hook for f, a descriptor going away.
func (t *fdTable) dropped(f *file) {
	if t.onClose != nil {
		t.onClose(f)
	}
}

// W41-S05: RLIMIT_NOFILE as Linux's: a soft limit of 1024 and a hard one
// of 4096 by default, and root may raise both up to fs.nr_open (podman's
// containers ask for 1048576). The table is a map, so only what is open
// costs anything; its soft limit bounds the descriptors it hands out.
const (
	defaultNofile     = 1024
	defaultNofileHard = 4096
	nrOpen            = 1 << 20
)

// limit is the number of descriptors the table may hold.
func (t *fdTable) limit() int {
	if m := t.max.Load(); m > 0 {
		return int(m)
	}
	return defaultNofile
}

func newFDTable(console io.Writer) *fdTable {
	c := newFile(nil, console)
	c.refs.Store(3)
	return &fdTable{fds: map[int]fd{0: {file: c}, 1: {file: c}, 2: {file: c}}}
}

func (t *fdTable) get(n uint64) *file {
	t.mu.Lock()
	defer t.mu.Unlock()
	if e, ok := t.fds[int(int32(n))]; ok {
		return e.file
	}
	return nil
}

// add takes the lowest free descriptor >= min, as POSIX requires; the table
// owns the reference passed in.
func (t *fdTable) add(f *file, min int, cloexec bool) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	for n, lim := min, t.limit(); n < lim; n++ {
		if _, used := t.fds[n]; !used {
			t.fds[n] = fd{f, cloexec}
			return n, nil
		}
	}
	return 0, syscall.EMFILE
}

// put installs f at n, closing what was there (dup2).
func (t *fdTable) put(n int, f *file, cloexec bool) error {
	if n < 0 || n >= t.limit() {
		return syscall.EBADF
	}
	t.mu.Lock()
	old, had := t.fds[n]
	t.fds[n] = fd{f, cloexec}
	t.mu.Unlock()
	if had {
		t.dropped(old.file)
		old.file.unref()
	}
	return nil
}

func (t *fdTable) close(n uint64) error { return t.closeAs(n, t.dropped) }

// closeQuietly closes a descriptor the kernel opened for itself: the
// process's record locks on the file stay.
func (t *fdTable) closeQuietly(n uint64) error { return t.closeAs(n, func(*file) {}) }

func (t *fdTable) closeAs(n uint64, dropped func(*file)) error {
	t.mu.Lock()
	e, ok := t.fds[int(int32(n))]
	delete(t.fds, int(int32(n)))
	t.mu.Unlock()
	if !ok {
		return syscall.EBADF
	}
	dropped(e.file)
	return e.file.unref()
}

func (t *fdTable) closeAll() {
	t.mu.Lock()
	fds := t.fds
	t.fds = map[int]fd{}
	t.mu.Unlock()
	for _, e := range fds {
		t.dropped(e.file)
		e.file.unref()
	}
}

// clone is fork's copy: the same descriptions, one more reference each.
func (t *fdTable) clone() *fdTable {
	t.mu.Lock()
	defer t.mu.Unlock()
	c := &fdTable{fds: make(map[int]fd, len(t.fds))}
	c.max.Store(t.max.Load())
	for n, e := range t.fds {
		c.fds[n] = fd{e.file.ref(), e.cloexec}
	}
	return c
}

func (t *fdTable) cloexec(n int) bool {
	t.mu.Lock()
	defer t.mu.Unlock()
	return t.fds[n].cloexec
}

func (t *fdTable) setCloexec(n int, on bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if e, ok := t.fds[n]; ok {
		e.cloexec = on
		t.fds[n] = e
	}
}

// closeOnExec drops every descriptor marked FD_CLOEXEC (execve).
func (t *fdTable) closeOnExec() {
	t.mu.Lock()
	var drop []*file
	for n, e := range t.fds {
		if e.cloexec {
			drop = append(drop, e.file)
			delete(t.fds, n)
		}
	}
	t.mu.Unlock()
	for _, f := range drop {
		t.dropped(f)
		f.unref()
	}
}

// cleanPath is a path's text cleaned: the fallback of trees without the
// walker (lookup.go; W19-S05 resolves links and ".." physically).
func cleanPath(name string) string {
	if c := strings.TrimPrefix(path.Clean("/"+name), "/"); c != "" {
		return c
	}
	return "."
}

// errno turns a Go error into the negative Linux errno a syscall returns.
func errno(err error) int64 {
	var e syscall.Errno
	switch {
	case err == nil:
		return 0
	case errors.As(err, &e):
		return -int64(e)
	case errors.Is(err, ErrFault):
		return -int64(syscall.EFAULT)
	case errors.Is(err, fs.ErrNotExist):
		return -int64(syscall.ENOENT)
	case errors.Is(err, fs.ErrPermission):
		return -int64(syscall.EACCES)
	case errors.Is(err, fs.ErrExist):
		return -int64(syscall.EEXIST)
	case errors.Is(err, fs.ErrInvalid):
		return -int64(syscall.EINVAL)
	}
	return -int64(syscall.EIO)
}
