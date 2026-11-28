// store.go - the record kept on disk (W37-S04): one more reader of the
// ring, a goroutine of its own, that chains every record (chain.go) and
// appends it to a Sink (the kernel's /var/log/audit/audit.log on the ext2
// root, cmd/kernel/auditstore.go). A boot starts a new chain with a
// log-start line tied to the file's last line; past MaxBytes the file is
// rotated and the chain goes on in the next one. A failed write keeps the
// lines and, as Mode says: Halt stops the machine with the reason,
// Block holds every call a rule records until a write succeeds, FailOpen
// keeps up to pendingMax bytes and, past them, drops them and starts a new
// chain that counts them. Never holds a lock a recorded call waits on
// (PIT-153): calls wait only in Block, before they run.
// Docs: docs/04-plan/waves/WAVE-37-audit.md.
package audit

import (
	"crypto/rand"
	"fmt"
	"io"
	"sync/atomic"
	"time"
)

// Sink is where stored lines go.
type Sink interface {
	Size() (int64, error)
	LastLine() ([]byte, error) // the file's last line, nil when empty
	Append(p []byte) error     // whole lines; all or an error
	Rotate() error             // the file becomes .1 (and so on), a new one empty
}

// Mode is what a failed write does (kargs audit=).
type Mode int

const (
	FailOpen Mode = iota
	Block
	Halt
)

const (
	pendingMax = 4 << 20
	chainBytes = 200 // what chaining adds to a line: chain, prev, mac
)

// Store writes the log; set its fields, then Run.
type Store struct {
	L        *Log
	S        Sink
	Mode     Mode
	MaxBytes int64
	Pub      []byte              // the verifier's X25519 key (nil: unsealed)
	Halt     func(reason string) // Mode Halt's end; never returns
	Rand     io.Reader           // K(0) (nil: crypto/rand)
	Retry    time.Duration       // between failed writes (0: a second)
	Warn     func(format string, a ...any)

	chain   *Chain
	seal    map[string]string
	size    int64 // the file's, as written
	pending []byte
	dropped int
	failing bool
	written atomic.Uint64 // the last seq on disk
	read    uint64        // the last seq chained
}

// Drain waits up to d for every record emitted so far to be on disk
// (before a power-off), and says whether they are.
func (s *Store) Drain(d time.Duration) bool {
	want := s.L.Next() - 1
	for end := time.Now().Add(d); s.written.Load() < want; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(end) {
			return false
		}
	}
	return true
}

// Run follows the ring until stop is closed.
func (s *Store) Run(stop <-chan struct{}) error {
	size, err := s.S.Size()
	if err != nil {
		return err
	}
	s.size = size
	if err := s.newChain(); err != nil {
		return err
	}
	s.L.mu.Lock()
	cursor := s.L.first()
	s.L.mu.Unlock()
	buf := make([]byte, 256<<10)
	for {
		n, missed, ch := s.L.read(&cursor, buf)
		if missed > 0 {
			s.L.Emit(TypeAudit, nil, Fields{"op": "lost", "count": missed, "reader": "store"})
		}
		for line := buf[:n]; len(line) > 0; {
			i := indexNL(line)
			if err := s.add(line[:i]); err != nil {
				return err
			}
			line = line[i+1:]
		}
		if n > 0 {
			s.read = cursor - 1
		}
		s.flush()
		if n > 0 && !s.failing {
			continue
		}
		wait := (<-chan time.Time)(nil)
		if s.failing {
			wait = time.After(s.retry())
		}
		select {
		case <-ch:
		case <-wait:
		case <-stop:
			s.flush()
			return nil
		}
	}
}

func indexNL(b []byte) int {
	for i, c := range b {
		if c == '\n' {
			return i
		}
	}
	return len(b) - 1
}

func (s *Store) retry() time.Duration {
	if s.Retry > 0 {
		return s.Retry
	}
	return time.Second
}

// newChain starts a chain with a fresh K(0), tied to the file's last line.
func (s *Store) newChain() error {
	var k0 [32]byte
	rnd := s.Rand
	if rnd == nil {
		rnd = rand.Reader
	}
	if _, err := io.ReadFull(rnd, k0[:]); err != nil {
		return err
	}
	seal, err := Seal(s.Pub, k0, rnd)
	if err != nil {
		return err
	}
	s.chain, s.seal = NewChain(k0), seal
	wipe(k0[:])
	after := ""
	if last, err := s.S.LastLine(); err == nil && last != nil {
		after = LineHash(last)
	}
	line, err := s.chain.Start(s.L.now(), seal, after)
	s.chain.Forget()
	if err != nil {
		return err
	}
	s.pending = append(append(s.pending, line...), '\n')
	return nil
}

// add chains one record; past MaxBytes the file is rotated first (what
// is pending written to the old one) and the chain goes on after a
// log-start in the new one. A rotation that cannot happen waits.
func (s *Store) add(rec []byte) error {
	if s.MaxBytes > 0 && s.size+int64(len(s.pending)+len(rec)+chainBytes) > s.MaxBytes && s.size+int64(len(s.pending)) > 0 {
		if s.flush(); !s.failing {
			if err := s.S.Rotate(); err != nil {
				s.setFailing(true, err)
			} else {
				s.size = 0
				start, err := s.chain.Start(s.L.now(), s.seal, "")
				if err != nil {
					return err
				}
				s.pending = append(append(s.pending, start...), '\n')
			}
		}
	}
	out, err := s.chain.Add(rec)
	if err != nil {
		return err
	}
	s.pending = append(append(s.pending, out...), '\n')
	return nil
}

// flush writes what is pending, rotating first when it would pass MaxBytes.
func (s *Store) flush() {
	if len(s.pending) == 0 {
		s.written.Store(s.read)
		s.setFailing(false, nil)
		return
	}
	err := s.S.Append(s.pending)
	if err == nil {
		s.size += int64(len(s.pending))
		s.pending = s.pending[:0]
		s.written.Store(s.read)
		if s.dropped > 0 {
			s.L.Emit(TypeAudit, nil, Fields{"op": "lost", "count": s.dropped, "reader": "store"})
			s.dropped = 0
		}
		s.setFailing(false, nil)
		return
	}
	s.setFailing(true, err)
	if s.Mode == FailOpen && len(s.pending) > pendingMax {
		s.dropped += countLines(s.pending)
		s.pending = s.pending[:0]
		if err := s.newChain(); err != nil && s.Warn != nil {
			s.Warn("audit: a new chain: %v", err)
		}
	}
}

func countLines(b []byte) int {
	n := 0
	for _, c := range b {
		if c == '\n' {
			n++
		}
	}
	return n
}

func (s *Store) setFailing(on bool, err error) {
	if on == s.failing {
		return
	}
	s.failing = on
	switch {
	case on && s.Mode == Halt && s.Halt != nil:
		s.Halt(fmt.Sprintf("the audit log cannot be written (%v)", err))
	case s.Mode == Block:
		s.L.setBlocked(on)
	}
	if on && s.Warn != nil {
		s.Warn("audit: the log cannot be written (%v); audit=%s", err, s.Mode)
	}
}

func (m Mode) String() string {
	return [...]string{"fail-open", "block", "halt"}[m]
}

// ParseMode reads kargs audit=.
func ParseMode(s string) (Mode, bool) {
	for m, n := range []string{"fail-open", "block", "halt"} {
		if s == n {
			return Mode(m), true
		}
	}
	return FailOpen, false
}
