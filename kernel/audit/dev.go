// dev.go - /dev/audit (W37-S02): each open reads the record from the
// oldest line the ring holds, waiting for more at its end (or EAGAIN with
// O_NONBLOCK through Poll); a reader that fell behind gets one "lost"
// record first. Writing takes control lines (filter.go), each change
// recorded. Who may open it is devfs's mode (root's alone); this file
// never checks a caller. Docs: docs/04-plan/waves/WAVE-37-audit.md.
package audit

import (
	"strings"
	"syscall"

	"burrow/kernel/fs/devfs"
)

// Device is the log as a devfs device.
type Device struct{ L *Log }

// Open gives each open its own cursor (devfs.Opener).
func (d Device) Open() (devfs.Device, error) {
	h := &reader{l: d.L}
	d.L.mu.Lock()
	h.cursor = d.L.first()
	d.L.mu.Unlock()
	return h, nil
}

func (d Device) Read([]byte) (int, error)    { return 0, syscall.EAGAIN }
func (d Device) Write(b []byte) (int, error) { return control(d.L, b) }

type reader struct {
	l      *Log
	cursor uint64
}

func (h *reader) Read(b []byte) (int, error) { return h.ReadCancel(b, nil) }

// ReadCancel returns whole lines, waiting for at least one (EINVAL if b
// cannot hold the next, EINTR on cancel).
func (h *reader) ReadCancel(b []byte, cancel <-chan struct{}) (int, error) {
	for {
		n, missed, ch := h.l.read(&h.cursor, b)
		if missed > 0 {
			h.l.Emit(TypeAudit, nil, Fields{"op": "lost", "count": missed})
		}
		if n > 0 {
			return n, nil
		}
		if h.cursor < h.l.Next() { // the next line is longer than b
			return 0, syscall.EINVAL
		}
		select {
		case <-ch:
		case <-cancel:
			return 0, syscall.EINTR
		}
	}
}

func (h *reader) Write(b []byte) (int, error)                          { return control(h.l, b) }
func (h *reader) WriteCancel(b []byte, _ <-chan struct{}) (int, error) { return h.Write(b) }

// Poll: always writable (a control line never waits), readable with a
// record past the cursor (proc.Poller).
func (h *reader) Poll() (int16, <-chan struct{}) {
	const pollIn, pollOut = 0x1, 0x4
	h.l.mu.Lock()
	defer h.l.mu.Unlock()
	if h.cursor < h.l.next {
		return pollIn | pollOut, h.l.changed
	}
	return pollOut, h.l.changed
}

// control applies each line of b; the first it refuses is EINVAL, and the
// lines before it stay applied, each one recorded.
func control(l *Log, b []byte) (int, error) {
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if err := l.Apply(line); err != nil {
			l.Emit(TypeAudit, nil, Fields{"op": "config", "line": line, "error": err.Error()})
			return 0, syscall.EINVAL
		}
		l.Emit(TypeAudit, nil, Fields{"op": "config", "line": line, "rules": l.Rules()})
	}
	return len(b), nil
}
