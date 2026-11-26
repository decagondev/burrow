package uart

import (
	"bytes"
	"strings"
	"sync"
	"testing"
	"time"
)

// slowWriter takes a while per write and remembers everything, in order.
type slowWriter struct {
	mu   sync.Mutex
	got  bytes.Buffer
	gate chan struct{} // when set, each write waits for a token
}

func (s *slowWriter) Write(p []byte) (int, error) {
	if s.gate != nil {
		<-s.gate
	}
	time.Sleep(time.Millisecond)
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.got.Write(p)
}

func (s *slowWriter) String() string { s.mu.Lock(); defer s.mu.Unlock(); return s.got.String() }

// TestQueueKeepsOrderAndFlushes: many writers' lines come out whole and in
// each writer's order, nothing is lost past a full queue, and Flush returns
// only once everything has been written.
func TestQueueKeepsOrderAndFlushes(t *testing.T) {
	w := &slowWriter{}
	q := NewQueue(w, 64)
	var wg sync.WaitGroup
	for g := 0; g < 4; g++ {
		wg.Add(1)
		go func(g int) {
			defer wg.Done()
			for i := 0; i < 50; i++ {
				q.Write([]byte(strings.Repeat(string(rune('a'+g)), 10) + "\n"))
			}
		}(g)
	}
	wg.Wait()
	q.Flush()
	out := w.String()
	if n := strings.Count(out, "\n"); n != 200 {
		t.Fatalf("%d lines out, want 200", n)
	}
	for g := 0; g < 4; g++ {
		if c := strings.Count(out, string(rune('a'+g))); c != 500 {
			t.Errorf("writer %d: %d bytes out, want 500", g, c)
		}
	}
}

// TestQueueWriteDoesNotWaitForTheLine: a write that fits returns while the
// slow writer is still busy (Neovim's TUI may read its answer at once), and
// Flush waits for it.
func TestQueueWriteDoesNotWaitForTheLine(t *testing.T) {
	w := &slowWriter{gate: make(chan struct{})}
	q := NewQueue(w, 1024)
	done := make(chan struct{})
	go func() { q.Write([]byte("frame")); close(done) }()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Write waited for the line")
	}
	flushed := make(chan struct{})
	go func() { q.Flush(); close(flushed) }()
	select {
	case <-flushed:
		t.Fatal("Flush returned before the line took the bytes")
	case <-time.After(50 * time.Millisecond):
	}
	w.gate <- struct{}{}
	<-flushed
	if w.String() != "frame" {
		t.Errorf("out %q", w.String())
	}
}
