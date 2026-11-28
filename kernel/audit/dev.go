// dev.go - /dev/audit (W37-S02, S03, S06): each open reads the record from
// the oldest line the ring holds, waiting for more at its end (or EAGAIN
// with O_NONBLOCK through Poll); a reader that fell behind gets one "lost"
// record first. Writing takes auditctl's control lines (filter.go), each
// change recorded as a config record with its writer's subject, and user
// records (user.go: "user TYPE key=value ...", "-m text"); a query's
// answer (-l, -s) or a refusal's reason is the handle's next read, before
// any record, as a netlink reply would be. Who may open it is devfs's
// mode (root's alone); this file never checks a caller.
// Docs: docs/04-plan/waves/WAVE-37-audit.md.
package audit

import (
	"errors"
	"fmt"
	"strings"
	"sync"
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
func (d Device) Write(b []byte) (int, error) { return d.WriteAs(b, nil) }

// WriteAs is Write by a known writer (SubjectWriter).
func (d Device) WriteAs(b []byte, s *Subject) (int, error) {
	n, _, err := control(d.L, b, s)
	return n, err
}

type reader struct {
	l      *Log
	cursor uint64
	mu     sync.Mutex
	reply  string // the last write's answer, read before records
}

func (h *reader) Read(b []byte) (int, error) { return h.ReadCancel(b, nil) }

// ReadCancel returns a pending reply, else whole lines, waiting for at
// least one (EINVAL if b cannot hold the next, EINTR on cancel).
func (h *reader) ReadCancel(b []byte, cancel <-chan struct{}) (int, error) {
	h.mu.Lock()
	if r := h.reply; r != "" {
		if len(b) < len(r) {
			h.mu.Unlock()
			return 0, syscall.EINVAL
		}
		h.reply = ""
		h.mu.Unlock()
		return copy(b, r), nil
	}
	h.mu.Unlock()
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

func (h *reader) Write(b []byte) (int, error) { return h.WriteAs(b, nil) }

// WriteAs is Write by a known writer (SubjectWriter): kernel/proc passes
// the calling thread's subject, which config and user records carry.
func (h *reader) WriteAs(b []byte, s *Subject) (int, error) {
	n, reply, err := control(h.l, b, s)
	h.mu.Lock()
	h.reply = reply
	h.mu.Unlock()
	return n, err
}

func (h *reader) WriteCancel(b []byte, _ <-chan struct{}) (int, error) { return h.Write(b) }

// Poll: always writable (a control line never waits), readable with a
// reply or a record past the cursor (proc.Poller).
func (h *reader) Poll() (int16, <-chan struct{}) {
	const pollIn, pollOut = 0x1, 0x4
	h.mu.Lock()
	replied := h.reply != ""
	h.mu.Unlock()
	h.l.mu.Lock()
	defer h.l.mu.Unlock()
	if replied || h.cursor < h.l.next {
		return pollIn | pollOut, h.l.changed
	}
	return pollOut, h.l.changed
}

// control applies each line of b; the first it refuses ends the write
// with its errno, the lines before it staying applied, each recorded
// with who wrote it (subj, nil when unknown).
func control(l *Log, b []byte, subj *Subject) (int, string, error) {
	var reply strings.Builder
	for _, line := range strings.Split(string(b), "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if line == "-s" {
			reply.WriteString(l.status())
			continue
		}
		if f, isUser, err := userLine(line); isUser {
			if err == nil && !subj.may(capAuditWrite) {
				err = fmt.Errorf("%w: a user record needs CAP_AUDIT_WRITE", ErrPerm)
			}
			if err != nil {
				reply.WriteString("error: " + err.Error() + "\n")
				return 0, reply.String(), errnoOf(err)
			}
			if l.Enabled() != 0 { // -e 0: dropped, as Linux drops them
				l.Emit(TypeUser, subj, f)
			}
			continue
		}
		var out string
		err := fmt.Errorf("%w: a control line needs CAP_AUDIT_CONTROL", ErrPerm)
		if subj.may(capAuditControl) {
			out, err = l.Control(line)
		}
		if err != nil {
			l.Emit(TypeAudit, subj, Fields{"op": "config", "line": line, "error": err.Error()})
			reply.WriteString("error: " + err.Error() + "\n")
			return 0, reply.String(), errnoOf(err)
		}
		reply.WriteString(out)
		if out == "" { // a change, not a query
			l.Emit(TypeAudit, subj, Fields{"op": "config", "line": line, "rules": l.Rules(), "enabled": l.Enabled()})
		}
	}
	return len(b), reply.String(), nil
}

func errnoOf(err error) syscall.Errno {
	switch {
	case errors.Is(err, ErrLocked), errors.Is(err, ErrPerm):
		return syscall.EPERM
	case errors.Is(err, ErrExists):
		return syscall.EEXIST
	case errors.Is(err, ErrNoRule):
		return syscall.ENOENT
	}
	return syscall.EINVAL
}

// status is auditctl -s's block, for what Burrow has.
func (l *Log) status() string {
	l.mu.Lock()
	backlog := l.next - l.first()
	l.mu.Unlock()
	return fmt.Sprintf("enabled %d\nfailure 1\npid 0\nrate_limit 0\nbacklog_limit %d\nlost 0\nbacklog %d\nrules %d\n",
		l.Enabled(), RingRecords, backlog, l.Rules())
}
