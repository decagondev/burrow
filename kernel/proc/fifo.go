package proc

// fifo.go - named pipes (W29-S03): mknod(S_IFIFO) and mkfifo make a node
// (memfs and ext2 keep them; mknod.go), and opening one gives an end of a
// pipe the System keeps by name while any end is open (so unread bytes go
// when the last end closes, as Linux). Opening for reading waits for a
// writer, for writing waits for a reader, unless O_NONBLOCK (then a writer
// with no reader is ENXIO); O_RDWR waits for nothing. A wait ends once the
// other side has opened, even if it has closed again since, as Linux's
// counters do, and a signal ends it with EINTR. Never shares one name's
// pipe with another name: a FIFO renamed while open keeps its old pipe.
// Docs: docs/02-architecture/POSIX_COVERAGE.md.

import (
	"io/fs"
	"sync"
	"syscall"
)

// fifo is one named pipe that is open.
type fifo struct {
	p                *pipe
	opens            int    // ends open
	rOpened, wOpened uint64 // readers and writers ever opened
}

// fifoTable is the System's open named pipes by path.
type fifoTable struct {
	mu     sync.Mutex
	byName map[string]*fifo
}

// fifoEnd is an open end; its close lets the table forget the pipe.
type fifoEnd struct {
	*pipeEnd
	release func()
}

func (*fifoEnd) fifoNode() {}
func (*fifoRW) fifoNode()  {}

func (e *fifoEnd) Close() error {
	err := e.pipeEnd.Close()
	e.release()
	return err
}

// fifoRW is an O_RDWR end: it reads and writes the same pipe.
type fifoRW struct {
	r, w    *pipeEnd
	release func()
}

func (e *fifoRW) Read(b []byte) (int, error)  { return e.r.ReadCancel(b, nil) }
func (e *fifoRW) Write(b []byte) (int, error) { return e.w.WriteCancel(b, nil) }
func (e *fifoRW) ReadCancel(b []byte, c <-chan struct{}) (int, error) {
	return e.r.ReadCancel(b, c)
}
func (e *fifoRW) WriteCancel(b []byte, c <-chan struct{}) (int, error) {
	return e.w.WriteCancel(b, c)
}
func (e *fifoRW) WriteNow(b []byte) (int, error) { return e.w.WriteNow(b) }
func (e *fifoRW) Stat() (fs.FileInfo, error)     { return pipeInfo{}, nil }
func (e *fifoRW) pipeOf() *pipe                  { return e.r.p }

// Poll: readable with data, writable with room (never hung up: it is its
// own writer).
func (e *fifoRW) Poll() (int16, <-chan struct{}) {
	rr, ch := e.r.Poll()
	wr, _ := e.w.Poll()
	return rr&pollIn | wr&pollOut, ch
}

func (e *fifoRW) Close() error {
	e.r.Close()
	e.w.Close()
	e.release()
	return nil
}

// open is an end of the named pipe at name for flags, waiting as open(2)
// does (cancel: a signal).
func (ft *fifoTable) open(name string, flags int, cancel <-chan struct{}) (fs.File, error) {
	ft.mu.Lock()
	fi := ft.byName[name]
	if fi == nil {
		fi = &fifo{p: &pipe{changed: make(chan struct{})}}
		if ft.byName == nil {
			ft.byName = map[string]*fifo{}
		}
		ft.byName[name] = fi
	}
	acc, nonblock := flags&oAccMode, flags&oNonblock != 0
	p := fi.p
	p.mu.Lock()
	if acc == oWRONLY && nonblock && p.readers == 0 {
		p.mu.Unlock()
		ft.forgetLocked(name, fi)
		ft.mu.Unlock()
		return nil, syscall.ENXIO
	}
	fi.opens++
	switch acc {
	case oRDONLY:
		p.readers++
		fi.rOpened++
	case oWRONLY:
		p.writers++
		fi.wOpened++
	default:
		p.readers++
		p.writers++
		fi.rOpened++
		fi.wOpened++
	}
	p.notify()
	rSeen, wSeen := fi.rOpened, fi.wOpened
	p.mu.Unlock()
	ft.mu.Unlock()
	release := func() {
		ft.mu.Lock()
		defer ft.mu.Unlock()
		if fi.opens--; fi.opens == 0 {
			ft.forgetLocked(name, fi)
		}
	}
	if acc == oRDWR {
		return &fifoRW{r: &pipeEnd{p: p, reader: true}, w: &pipeEnd{p: p}, release: release}, nil
	}
	end := &fifoEnd{pipeEnd: &pipeEnd{p: p, reader: acc == oRDONLY}, release: release}
	if nonblock {
		return end, nil
	}
	if err := ft.waitPeer(fi, acc == oRDONLY, rSeen, wSeen, cancel); err != nil {
		end.Close()
		return nil, err
	}
	return end, nil
}

// waitPeer waits until the other side has opened (a reader waits for a
// writer: one open now, or one opened since it came).
func (ft *fifoTable) waitPeer(fi *fifo, reader bool, rSeen, wSeen uint64, cancel <-chan struct{}) error {
	p := fi.p
	for {
		p.mu.Lock()
		ready := reader && (p.writers > 0 || fi.wOpened != wSeen) || // a writer is here, or came (and went) since
			!reader && (p.readers > 0 || fi.rOpened != rSeen)
		ch := p.changed
		p.mu.Unlock()
		if ready {
			return nil
		}
		select {
		case <-ch:
		case <-cancel:
			return syscall.EINTR
		}
	}
}

func (ft *fifoTable) forgetLocked(name string, fi *fifo) {
	if ft.byName[name] == fi && fi.opens == 0 {
		delete(ft.byName, name)
	}
}
