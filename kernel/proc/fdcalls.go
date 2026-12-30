package proc

import (
	"encoding/binary"
	"io"
	"io/fs"
	"path"
	"syscall"
	"time"
)

// Linux numbers of the descriptor and path calls (POSIX_COVERAGE.md).
func init() {
	for nr, h := range map[uint64]handler{
		4: sysStatFn, 6: sysLstatFn, 21: sysAccessFn, 22: sysPipeFn, 32: sysDupFn, 33: sysDup2Fn,
		63: sysUnameFn, 79: sysGetcwdFn, 80: sysChdirFn, 81: sysFchdirFn,
		83: sysMkdirFn, 84: sysRmdirFn, 87: sysUnlinkFn, 217: sysGetdents64Fn, 258: sysMkdiratFn,
		262: sysNewfstatatFn, 263: sysUnlinkatFn, 269: sysFaccessatFn, 292: sysDup3Fn,
		293: sysPipe2Fn, 439: sysFaccessat2Fn,
	} {
		table[nr] = h
	}
}

func sysDupFn(p *Process, a [6]uint64) (int64, bool) {
	f := p.fds.get(a[0])
	if f == nil {
		return ok(-int64(syscall.EBADF))
	}
	n, err := p.fds.add(f.ref(), 0, false)
	if err != nil {
		f.unref()
		return ok(errno(err))
	}
	return ok(int64(n))
}

func sysDup2Fn(p *Process, a [6]uint64) (int64, bool) {
	if a[0] == a[1] { // dup2(fd, fd) only checks fd
		if p.fds.get(a[0]) == nil {
			return ok(-int64(syscall.EBADF))
		}
		return ok(int64(a[1]))
	}
	return ok(p.dup3(a[0], a[1], 0))
}

func sysDup3Fn(p *Process, a [6]uint64) (int64, bool) {
	if a[0] == a[1] || uint32(a[2])&^oCloexec != 0 { // BUG-0298: an unknown flag
		return ok(-int64(syscall.EINVAL))
	}
	return ok(p.dup3(a[0], a[1], int(a[2])))
}

func (p *Process) dup3(oldfd, newfd uint64, flags int) int64 {
	f := p.fds.get(oldfd)
	if f == nil {
		return -int64(syscall.EBADF)
	}
	if err := p.fds.put(int(int32(newfd)), f.ref(), flags&oCloexec != 0); err != nil {
		f.unref()
		return errno(err)
	}
	return int64(int32(newfd))
}

func sysPipeFn(p *Process, a [6]uint64) (int64, bool) { return ok(p.pipe2(a[0], 0)) }

// pipe2's O_DIRECT (a pipe that keeps each write apart) is not served, and
// a program must be told so (BUG-0298).
func sysPipe2Fn(p *Process, a [6]uint64) (int64, bool) {
	if uint32(a[1])&^(oCloexec|oNonblock) != 0 {
		return ok(-int64(syscall.EINVAL))
	}
	return ok(p.pipe2(a[0], int(a[1])))
}

// pipe2(int fds[2], flags): fds[0] reads, fds[1] writes.
func (p *Process) pipe2(fdsVA uint64, flags int) int64 {
	r, w := newPipe()
	rf, wf := newFile(r, nil), newFile(w, nil)
	rf.flags, wf.flags = oRDONLY|flags&oNonblock, oWRONLY|flags&oNonblock
	cloexec := flags&oCloexec != 0
	rn, err := p.fds.add(rf, 0, cloexec)
	if err != nil {
		rf.unref()
		wf.unref()
		return errno(err)
	}
	wn, err := p.fds.add(wf, 0, cloexec)
	if err != nil {
		p.fds.close(uint64(rn))
		wf.unref()
		return errno(err)
	}
	var b [8]byte
	binary.LittleEndian.PutUint32(b[0:], uint32(rn))
	binary.LittleEndian.PutUint32(b[4:], uint32(wn))
	if err := p.mem.CopyOut(fdsVA, b[:]); err != nil {
		p.fds.close(uint64(rn))
		p.fds.close(uint64(wn))
		return errno(err)
	}
	return 0
}

const (
	fDupfd        = 0
	fGetfd        = 1
	fSetfd        = 2
	fGetfl        = 3
	fSetfl        = 4
	fGetlk        = 5 // record locks (W19-S06): see below
	fSetlk        = 6
	fSetlkw       = 7
	fUnlck        = 2 // struct flock's l_type: F_UNLCK
	fDupfdCloexec = 1030
	fSetpipeSz    = 1031 // W29-S03
	fGetpipeSz    = 1032
	fdCloexec     = 1
	oStatusFlags  = oAppend | 0x800 /* O_NONBLOCK */
)

func sysFcntlFn(p *Process, a [6]uint64) (int64, bool) {
	f := p.fds.get(a[0])
	if f == nil {
		return ok(-int64(syscall.EBADF))
	}
	switch a[1] {
	case fDupfd, fDupfdCloexec:
		if a[2] >= uint64(p.fds.limit()) { // Linux's f_dupfd: a start at or past RLIMIT_NOFILE (or negative) is EINVAL (BUG-0180)
			return ok(-int64(syscall.EINVAL))
		}
		n, err := p.fds.add(f.ref(), int(int32(a[2])), a[1] == fDupfdCloexec)
		if err != nil {
			f.unref()
			return ok(errno(err))
		}
		return ok(int64(n))
	case fGetfd:
		if p.fds.cloexec(int(int32(a[0]))) {
			return ok(fdCloexec)
		}
		return ok(0)
	case fSetfd:
		p.fds.setCloexec(int(int32(a[0])), a[2]&fdCloexec != 0)
		return ok(0)
	case fGetfl:
		f.mu.Lock()
		defer f.mu.Unlock()
		return ok(int64(f.flags))
	case fSetfl:
		if !p.mayClearAppend(f, int(a[2])) { // W37-S04
			return ok(-int64(syscall.EPERM))
		}
		f.mu.Lock()
		f.flags = f.flags&^oStatusFlags | int(a[2])&oStatusFlags
		f.mu.Unlock()
		if w, isW := f.f.(*wfile); isW {
			w.c.mu.Lock()
			w.append = int(a[2])&oAppend != 0
			w.c.mu.Unlock()
		}
		return ok(0)
	case fAddSeals, fGetSeals: // BUG-0230 (seals.go)
		return ok(fcntlSeals(f, a[1], a[2]))
	case fGetpipeSz, fSetpipeSz:
		end, isPipe := f.f.(interface{ pipeOf() *pipe })
		if !isPipe {
			return ok(-int64(syscall.EBADF)) // Linux: not a pipe
		}
		pp := end.pipeOf()
		if a[1] == fGetpipeSz {
			pp.mu.Lock()
			defer pp.mu.Unlock()
			return ok(int64(pp.capacity()))
		}
		c := p.Cred()
		n, err := pp.resize(a[2], c.capable(capSysResource))
		if err != nil {
			return ok(errno(err))
		}
		return ok(int64(n))
	}
	return ok(-int64(syscall.EINVAL))
}

// getdents64: struct linux_dirent64 { u64 ino; s64 off; u16 reclen; u8 type; char name[]; }
func sysGetdents64Fn(p *Process, a [6]uint64) (int64, bool) { return p.getdents(a, dirent64) }

func dirent64(ino, off uint64, e fs.DirEntry) []byte {
	rec := (19 + len(e.Name()) + 1 + 7) &^ 7
	b := make([]byte, rec)
	binary.LittleEndian.PutUint64(b[0:], ino)
	binary.LittleEndian.PutUint64(b[8:], off)
	binary.LittleEndian.PutUint16(b[16:], uint16(rec))
	b[18] = direntType(e.Type())
	copy(b[19:], e.Name())
	return b
}

// getdents lists the directory a[0] into a[1] (a[2] bytes) from the
// description's position, each entry as rec makes it.
func (p *Process) getdents(a [6]uint64, rec func(ino, off uint64, e fs.DirEntry) []byte) (int64, bool) {
	f := p.fds.get(a[0])
	if f == nil || f.f == nil {
		return ok(-int64(syscall.EBADF))
	}
	rd, isDir := f.f.(fs.ReadDirFile)
	if !isDir {
		return ok(-int64(syscall.ENOTDIR))
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.dirRead {
		ents, err := rd.ReadDir(-1) // the handle lists its entries once
		if f.dirListed && f.getPath() != "" {
			ents, err = fs.ReadDir(p.files(), f.getPath()) // after a rewind: the directory as it is now
		}
		f.dirListed = true
		if err != nil {
			return ok(errno(err))
		}
		f.dirents = append([]fs.DirEntry{dotEntry("."), dotEntry("..")}, ents...)
		f.dirRead = true
	}
	var out []byte
	for f.dirPos < len(f.dirents) {
		e := f.dirents[f.dirPos]
		b := rec(p.direntIno(f, e), uint64(f.dirPos+1), e) // d_off: where the next entry is, for lseek
		if uint64(len(out)+len(b)) > a[2] {
			break
		}
		out = append(out, b...)
		f.dirPos++
	}
	if len(out) == 0 && f.dirPos < len(f.dirents) {
		return ok(-int64(syscall.EINVAL)) // buffer smaller than one entry
	}
	if err := p.mem.CopyOut(a[1], out); err != nil {
		return ok(errno(err))
	}
	return ok(int64(len(out)))
}

func direntType(m fs.FileMode) byte {
	switch {
	case m.IsDir():
		return 4 // DT_DIR
	case m&fs.ModeSymlink != 0: // BUG-0183: links were DT_UNKNOWN, so ls stat'ed them
		return 10 // DT_LNK
	case m&fs.ModeDevice != 0 && m&fs.ModeCharDevice == 0:
		return 6 // DT_BLK
	case m&fs.ModeCharDevice != 0:
		return 2 // DT_CHR
	case m&fs.ModeNamedPipe != 0:
		return 1 // DT_FIFO
	case m&fs.ModeSocket != 0:
		return 12 // DT_SOCK
	case m.IsRegular():
		return 8 // DT_REG
	}
	return 0
}

type dotInfo string

func (d dotInfo) Name() string       { return string(d) }
func (d dotInfo) Size() int64        { return 0 }
func (d dotInfo) Mode() fs.FileMode  { return fs.ModeDir | 0o755 }
func (d dotInfo) ModTime() time.Time { return time.Time{} }
func (d dotInfo) IsDir() bool        { return true }
func (d dotInfo) Sys() any           { return nil }

func dotEntry(name string) fs.DirEntry { return fs.FileInfoToDirEntry(dotInfo(name)) }

// consoleInfo is what fstat says about fds 0-2 before the TTY.
type consoleInfo struct{}

func (consoleInfo) Name() string       { return "console" }
func (consoleInfo) Size() int64        { return 0 }
func (consoleInfo) Mode() fs.FileMode  { return fs.ModeDevice | fs.ModeCharDevice | 0o620 }
func (consoleInfo) ModTime() time.Time { return time.Time{} }
func (consoleInfo) IsDir() bool        { return false }
func (consoleInfo) Sys() any           { return nil }

// uname: struct utsname, six 65-byte strings.
func sysUnameFn(p *Process, a [6]uint64) (int64, bool) {
	b := make([]byte, 6*65)
	node, domain := p.jail().uts.host()
	for i, s := range []string{unameSys, node, unameRelease, unameVersion, unameMachine, domain} {
		copy(b[i*65:], s)
	}
	return ok(errno(p.mem.CopyOut(a[0], b)))
}

// direntIno is the inode number stat gives e in f's directory (BUG-0045:
// getdents64 made one up, so os.scandir's inode() differed from stat's).
func (p *Process) direntIno(f *file, e fs.DirEntry) uint64 {
	name := path.Join(f.getPath(), e.Name())
	var info fs.FileInfo
	var err error
	switch e.Name() {
	case ".":
		info, err = f.f.Stat()
	case "..":
		name = path.Dir(f.getPath())
		info, err = fs.Stat(p.files(), name)
	default:
		info, err = e.Info()
	}
	if err != nil {
		return inoOf(name, nil)
	}
	return inoOf(name, info)
}

// seekDir is lseek on a directory (BUG-0045): SEEK_SET to a position
// getdents64 gave as d_off (0 reads the directory again, as rewinddir
// expects), SEEK_CUR 0 tells where it is; anything else is EINVAL.
func seekDir(f *file, off int64, whence int) int64 {
	f.mu.Lock()
	defer f.mu.Unlock()
	switch {
	case whence == io.SeekStart && off == 0:
		f.dirRead, f.dirents, f.dirPos = false, nil, 0
		return 0
	case whence == io.SeekStart && off > 0:
		f.dirPos = int(min(off, 1<<30))
		return off
	case whence == io.SeekCurrent && off == 0:
		return int64(f.dirPos)
	}
	return -int64(syscall.EINVAL)
}

// fcntl: the lock commands (locks.go) need the calling thread, as
// F_SETLKW waits; everything else is sysFcntlFn.
func sysFcntlThreadFn(t *Thread, a [6]uint64) (int64, bool) {
	switch a[1] {
	case fGetlk, fSetlk, fSetlkw, fOfdGetlk, fOfdSetlk, fOfdSetlkw:
		f := t.p.fds.get(a[0])
		if f == nil {
			return ok(-int64(syscall.EBADF))
		}
		return ok(t.fcntlLock(f, a[1], a[2]))
	}
	return sysFcntlFn(t.p, a)
}

func init() { ttable[72] = sysFcntlThreadFn }
