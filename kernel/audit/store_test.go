package audit

import (
	"bytes"
	"errors"
	"fmt"
	"strings"
	"sync"
	"syscall"
	"testing"
	"time"
)

// memSink is a log directory in memory: files[0] is audit.log.
type memSink struct {
	mu    sync.Mutex
	files [][]byte
	full  bool // every Append fails with ENOSPC
}

func (m *memSink) setFull(on bool) { m.mu.Lock(); m.full = on; m.mu.Unlock() }

func (m *memSink) cur() *[]byte {
	if len(m.files) == 0 {
		m.files = [][]byte{nil}
	}
	return &m.files[0]
}
func (m *memSink) Size() (int64, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return int64(len(*m.cur())), nil
}
func (m *memSink) LastLine() ([]byte, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	b := bytes.TrimSuffix(*m.cur(), []byte("\n"))
	if len(b) == 0 {
		return nil, nil
	}
	return b[bytes.LastIndexByte(b, '\n')+1:], nil
}
func (m *memSink) Append(p []byte) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.full {
		return syscall.ENOSPC
	}
	*m.cur() = append(*m.cur(), p...)
	return nil
}
func (m *memSink) Rotate() error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.cur()
	m.files = append([][]byte{nil}, m.files...)
	return nil
}

// oldestFirst are the files as Verify takes them.
func (m *memSink) oldestFirst() []File {
	var fs []File
	for i := len(m.files) - 1; i >= 0; i-- {
		fs = append(fs, File{Name: fmt.Sprintf("audit.log.%d", i), R: bytes.NewReader(m.files[i])})
	}
	return fs
}

// run stores records until they are written; emit adds them.
func run(t *testing.T, st *Store, emit func()) {
	t.Helper()
	stop := make(chan struct{})
	done := make(chan error)
	go func() { done <- st.Run(stop) }()
	emit()
	deadline := time.Now().Add(5 * time.Second)
	for {
		st.L.mu.Lock()
		next := st.L.next
		st.L.mu.Unlock()
		time.Sleep(20 * time.Millisecond)
		if s, _ := st.S.Size(); s > 0 && countAll(st.S) >= int(next-1) || time.Now().After(deadline) {
			break
		}
	}
	close(stop)
	if err := <-done; err != nil {
		t.Fatal(err)
	}
}

func countAll(s Sink) int {
	m := s.(*memSink)
	m.mu.Lock()
	defer m.mu.Unlock()
	n := 0
	for _, f := range m.files {
		n += bytes.Count(f, []byte(`"seq":`))
	}
	return n
}

func emitN(l *Log, n int) func() {
	return func() {
		for i := 0; i < n; i++ {
			l.Emit(TypeSyscall, &Subject{PID: 5}, Fields{"syscall": 39, "i": i})
		}
	}
}

func sealedStore(t *testing.T) (*Store, []byte) {
	priv, pub, err := NewVerifierKey()
	if err != nil {
		t.Fatal(err)
	}
	return &Store{L: fixedLog(), S: &memSink{}, Pub: pub}, priv
}

func TestStoredLogVerifiesAcrossEpochsAndBoots(t *testing.T) {
	st, priv := sealedStore(t)
	run(t, st, emitN(st.L, 3*EpochLines))
	st.L = fixedLog() // the next boot, the same file
	run(t, st, emitN(st.L, 10))
	res, err := Verify(st.S.(*memSink).oldestFirst(), priv)
	if err != nil || res.Chains != 2 || !res.Sealed || res.Lines != 3*EpochLines+10+2 {
		t.Fatalf("Verify = %+v, %v", res, err)
	}
	if _, err := Verify(st.S.(*memSink).oldestFirst(), nil); err == nil || !strings.Contains(err.Error(), "private key") {
		t.Fatalf("without the key: %v", err)
	}
	_, other, _ := NewVerifierKey()
	if _, err := Verify(st.S.(*memSink).oldestFirst(), other[:]); err == nil {
		t.Fatal("another key opened the seal")
	}
}

// tamper changes a copy of the log and wants Verify to name line want.
func tamper(t *testing.T, name string, log []byte, priv []byte, change func([][]byte) [][]byte, want int, why string) {
	t.Helper()
	lines := bytes.Split(bytes.TrimSuffix(log, []byte("\n")), []byte("\n"))
	cp := make([][]byte, len(lines))
	for i := range lines {
		cp[i] = append([]byte(nil), lines[i]...)
	}
	out := bytes.Join(change(cp), []byte("\n"))
	_, err := Verify([]File{{Name: "audit.log", R: bytes.NewReader(out)}}, priv)
	var bad *Bad
	if !errors.As(err, &bad) || bad.Line != want || !strings.Contains(bad.Reason, why) {
		t.Errorf("%s: %v, want line %d (%s)", name, err, want, why)
	}
}

func TestVerifyNamesTheFirstBadRecord(t *testing.T) {
	st, priv := sealedStore(t)
	run(t, st, emitN(st.L, 40))
	log := st.S.(*memSink).files[0]
	tamper(t, "an edit", log, priv, func(l [][]byte) [][]byte {
		l[9] = bytes.Replace(l[9], []byte(`"syscall":39`), []byte(`"syscall":59`), 1)
		return l
	}, 10, "changed")
	tamper(t, "a deletion", log, priv, func(l [][]byte) [][]byte {
		return append(l[:14], l[15:]...)
	}, 15, "removed or moved")
	tamper(t, "two swapped", log, priv, func(l [][]byte) [][]byte {
		l[20], l[21] = l[21], l[20]
		return l
	}, 21, "removed or moved")
	tamper(t, "the start's seal", log, priv, func(l [][]byte) [][]byte {
		l[0] = bytes.Replace(l[0], []byte(`"epoch_lines":256`), []byte(`"epoch_lines":255`), 1)
		return l
	}, 1, "changed")
}

func TestRotationKeepsTheChain(t *testing.T) {
	st, priv := sealedStore(t)
	st.MaxBytes = 8 << 10
	run(t, st, emitN(st.L, 300))
	m := st.S.(*memSink)
	if len(m.files) < 3 {
		t.Fatalf("%d files", len(m.files))
	}
	for _, f := range m.files {
		if int64(len(f)) > st.MaxBytes {
			t.Fatalf("a file of %d bytes", len(f))
		}
	}
	if _, err := Verify(m.oldestFirst(), priv); err != nil {
		t.Fatal(err)
	}
	if _, err := Verify(m.oldestFirst()[1:], priv); err != nil { // the oldest rotated away
		t.Fatalf("from a rotated file: %v", err)
	}
	fs := m.oldestFirst()
	if _, err := Verify(append(fs[:1:1], fs[2:]...), priv); err == nil { // a middle file gone
		t.Fatal("a missing middle file checked")
	}
}

func TestFullDisk(t *testing.T) {
	for _, mode := range []Mode{Halt, Block, FailOpen} {
		st, priv := sealedStore(t)
		st.Mode, st.Retry = mode, 10*time.Millisecond
		sink := st.S.(*memSink)
		halted := make(chan string, 1)
		st.Halt = func(r string) {
			select {
			case halted <- r:
			default:
			}
		}
		run(t, st, emitN(st.L, 5))
		sink.setFull(true)
		stop := make(chan struct{})
		done := make(chan error)
		go func() { done <- st.Run(stop) }()
		st.L.Emit(TypeAudit, nil, Fields{"op": "x"})
		time.Sleep(100 * time.Millisecond)
		switch mode {
		case Halt:
			select {
			case r := <-halted:
				if !strings.Contains(r, "no space") {
					t.Errorf("halt: %q", r)
				}
			case <-time.After(2 * time.Second):
				t.Error("halt: never halted")
			}
		case Block:
			// the store makes and seals a key before its first write fails:
			// on one busy CPU longer than any fixed sleep (BUG-0267)
			for end := time.Now().Add(5 * time.Second); !st.L.blocked(); time.Sleep(time.Millisecond) {
				if time.Now().After(end) {
					t.Fatal("block: the full disk held nothing")
				}
			}
			waited := make(chan struct{})
			go func() { st.L.Wait(); close(waited) }()
			select {
			case <-waited:
				t.Error("block: a call went on with the disk full")
			case <-time.After(50 * time.Millisecond):
			}
			sink.setFull(false)
			select {
			case <-waited:
			case <-time.After(2 * time.Second):
				t.Error("block: the call stayed held once the disk had room")
			}
		case FailOpen:
			st.L.Emit(TypeAudit, nil, Fields{"op": "y"})
		}
		sink.setFull(false)
		time.Sleep(50 * time.Millisecond)
		close(stop)
		if err := <-done; err != nil {
			t.Fatal(err)
		}
		if _, err := Verify(sink.oldestFirst(), priv); err != nil {
			t.Errorf("%s: %v", mode, err)
		}
	}
}

func TestUnsealed(t *testing.T) {
	st := &Store{L: fixedLog(), S: &memSink{}}
	run(t, st, emitN(st.L, 3))
	res, err := Verify(st.S.(*memSink).oldestFirst(), nil)
	if err != nil || res.Sealed {
		t.Fatalf("%+v %v", res, err)
	}
}

// blocked says whether audit=block holds recorded calls now.
func (l *Log) blocked() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.gate != nil
}
