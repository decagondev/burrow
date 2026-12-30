package proc

// fsize.go - RLIMIT_FSIZE on writes to regular files (BUG-0091: Node's
// test-fs-write-sigxfsz runs under `ulimit -f 1` and wants EFBIG): a write
// that would start at or past the soft limit raises SIGXFSZ and fails with
// EFBIG; one that would cross it is cut short at the limit, as Linux's
// generic_write_check_limits. Applies to the regular files every writable
// file system serves through wfile; pipes, sockets and devices have no
// size. Never blocks. Docs: POSIX_COVERAGE.md (rlimits).

import "syscall"

const (
	rlimitFsize = 1
	sigXFSZ     = 25
)

// fsizeLimited is b cut to what p's RLIMIT_FSIZE lets into f at off (-1:
// at f's own offset), or -EFBIG with SIGXFSZ sent to p for nothing at all.
func (p *Process) fsizeLimited(f *file, b []byte, off int64) ([]byte, int64) {
	w, isW := f.f.(*wfile)
	if !isW || len(b) == 0 {
		return b, 0
	}
	p.mu.Lock()
	soft, _ := p.limits(rlimitFsize)
	p.mu.Unlock()
	if soft == rlimInfinity || soft > 1<<62 {
		return b, 0
	}
	if off < 0 {
		off = w.position()
	}
	limit := int64(soft)
	if off >= limit {
		p.send(sigXFSZ, sigInfo{signo: sigXFSZ, code: siKernel})
		return nil, -int64(syscall.EFBIG)
	}
	if off+int64(len(b)) > limit {
		b = b[:limit-off]
	}
	return b, 0
}

// position is where w's next write lands: its offset, or its end when it
// appends.
func (w *wfile) position() int64 {
	w.c.mu.Lock()
	defer w.c.mu.Unlock()
	if w.append {
		return w.c.sizeLocked() // a file in place has no data here (BUG-0322)
	}
	return w.off
}
