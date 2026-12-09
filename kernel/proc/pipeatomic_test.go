package proc

// pipeatomic_test.go - BUG-0189: a pipe write of at most PIPE_BUF bytes
// is never split, so writers sharing a pipe never mix their lines.

import (
	"bytes"
	"testing"
	"time"
)

func TestSmallPipeWriteIsWholeBUG0189(t *testing.T) {
	r, w := newPipe()
	fill := bytes.Repeat([]byte{'a'}, PipeSize-10)
	if n, err := w.Write(fill); n != len(fill) || err != nil {
		t.Fatalf("fill = %d, %v", n, err)
	}
	done := make(chan int, 1)
	go func() {
		n, _ := w.Write(bytes.Repeat([]byte{'b'}, 100)) // room for 10: must wait for 100
		done <- n
	}()
	time.Sleep(20 * time.Millisecond)
	r.p.mu.Lock()
	held := len(r.p.buf)
	r.p.mu.Unlock()
	if held != len(fill) {
		t.Fatalf("a 100-byte write put %d bytes in before there was room for all of it", held-len(fill))
	}
	got := make([]byte, PipeSize)
	if n, _ := r.Read(got[:200]); n != 200 {
		t.Fatalf("read = %d", n)
	}
	if n := <-done; n != 100 {
		t.Fatalf("the waiting write = %d, want 100", n)
	}
	rest, _ := r.Read(got)
	if tail := got[:rest]; !bytes.HasSuffix(tail, bytes.Repeat([]byte{'b'}, 100)) || bytes.Count(tail, []byte{'b'}) != 100 {
		t.Errorf("the 100 bytes are not whole at the end: %q", tail[len(tail)-110:])
	}
}
