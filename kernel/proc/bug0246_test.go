package proc_test

// bug0246_test.go - BUG-0246: closing a socket held its pair's lock while
// it closed the descriptors its unread messages carried; when one was the
// last reference to the other end of the same pair, that end's Close
// waited for the lock forever. Firefox's sandbox broker client sends one
// end of a fresh socketpair and closes the other, so every content
// process hung in close(2). Docs: docs/living/BUGS_AND_MITIGATIONS.md.

import (
	"testing"
	"time"
)

func TestBUG0246CloseWithItsPeerInFlight(t *testing.T) {
	for _, typ := range []uint64{sockStream, sockDgram, sockSeqpacket} {
		r, _ := vfsRig(t)
		p := r.spawn()
		a, b := r.pair(p, typ)
		if n := r.sendFDs(p, b, uint32(b)); n != 1 { // b rides in a's queue
			t.Fatalf("type %d: sendmsg = %d", typ, n)
		}
		if e := r.call(p, 3, b); e != 0 {
			t.Fatalf("type %d: close(b) = %d", typ, e)
		}
		done := make(chan int64, 1)
		go func() { done <- r.call(p, 3, a) }() // the last reference to b goes with a's queue
		select {
		case e := <-done:
			if e != 0 {
				t.Errorf("type %d: close(a) = %d", typ, e)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("type %d: close(a) hangs", typ)
		}
	}
}
