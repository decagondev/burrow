package proc_test

// inetbuf_test.go - SO_SNDBUF and SO_RCVBUF on inet sockets (inetopts.go,
// W45-S04): twice what was asked, within the stack's limits, never smaller
// than before for INT_MAX (OpenJDK's MinimumRcvBufferSize and the
// asynchronous channels' Basic tests).

import (
	"encoding/binary"
	"testing"
)

func TestInetBufferSizesClamped(t *testing.T) {
	r := netRig(t)
	p := r.spawn()
	for _, typ := range []uint64{sockStream, 2} { // TCP, UDP
		s := uint64(r.call(p, 41, afInet, typ, 0))
		for _, name := range []uint64{7, 8} { // SO_SNDBUF, SO_RCVBUF
			before := int32(r.intOpt(p, s, 1, name))
			r.put(p, scratch, binary.LittleEndian.AppendUint32(nil, 1<<31-1))
			if e := r.call(p, 54, s, 1, name, scratch, 4); e != 0 {
				t.Fatalf("setsockopt(%d, INT_MAX) = %d", name, e)
			}
			if after := int32(r.intOpt(p, s, 1, name)); after < before {
				t.Errorf("type %d option %d: INT_MAX made it %d, was %d", typ, name, after, before)
			}
			r.put(p, scratch, binary.LittleEndian.AppendUint32(nil, 0))
			r.call(p, 54, s, 1, name, scratch, 4)
			if v := int32(r.intOpt(p, s, 1, name)); v <= 0 {
				t.Errorf("type %d option %d: 0 made it %d, want the minimum", typ, name, v)
			}
		}
	}
}
