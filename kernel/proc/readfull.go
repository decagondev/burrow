package proc

// readfull.go - BUG-0154: a read(2) or pread64(2) of a regular file returns
// the whole count, or what is left before the end of the file, as Linux's
// does: only the end of the file makes it short. One kernel read moves at
// most maxIO bytes, so a larger read goes on in pieces of maxIO, each
// copied out before the next is read. HotSpot reads its class-data-sharing
// archive's heap region in one read() of several MB and gives up on any
// short count. Pipes, sockets, terminals and devices keep their short
// reads: their callers expect them. Must never read past what was asked.
// Docs: docs/living/BUGS_AND_MITIGATIONS.md (BUG-0154).

import (
	"io"
	"syscall"
)

// regularData says whether f is a regular file (or a shared object), whose
// reads Linux never makes short before the end. Anything that can wait
// (a Poller or a Canceller: inotify, eventfd, devices) is not, whatever its
// Stat says.
func regularData(f *file) bool {
	if f == nil || f.f == nil || f.console != nil {
		return false
	}
	switch device(f).(type) {
	case Poller, Canceller:
		return false
	}
	st, err := f.f.Stat()
	return err == nil && st.Mode().IsRegular()
}

// readRest goes on with a read of a regular file that has moved done of n
// bytes into va, until n or the end; it returns the new total.
func (t *Thread) readRest(fd, va, n, done uint64) uint64 {
	if done == 0 || done >= n || !regularData(t.p.fds.get(fd)) {
		return done
	}
	for done < n {
		b, e := t.readFile(fd, n-done)
		if e < 0 || len(b) == 0 {
			return done // what was read stands, as Linux's partial read
		}
		if err := t.p.mem.CopyOut(va+done, b); err != nil {
			return done
		}
		done += uint64(len(b))
	}
	return done
}

// preadAll is pread64's read: pieces of maxIO at off until n or the end.
func (p *Process) preadAll(r io.ReaderAt, va, n uint64, off int64) int64 {
	var done uint64
	for done < n {
		b := make([]byte, min(n-done, maxIO))
		k, err := r.ReadAt(b, off+int64(done))
		if err != nil && err != io.EOF {
			if done > 0 {
				return int64(done)
			}
			return errno(err)
		}
		if err := p.mem.CopyOut(va+done, b[:k]); err != nil {
			if done > 0 {
				return int64(done)
			}
			return -int64(syscall.EFAULT)
		}
		done += uint64(k)
		if k < len(b) {
			break
		}
	}
	return int64(done)
}
