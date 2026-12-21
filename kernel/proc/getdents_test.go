package proc_test

// getdents_test.go - W52-S06: the old getdents (78) lists what getdents64
// lists, in struct linux_dirent (the type in each record's last byte),
// and goes on from where a small buffer stopped.

import (
	"bytes"
	"strings"
	"testing"
)

func TestGetdentsOld(t *testing.T) {
	r, _ := vfsRig(t)
	p := r.spawn()
	dir := r.call(p, 257, uint64(0xFFFFFF9C), r.str(p, scratch, "/"), 0x10000)
	var names []string
	for calls := 0; ; calls++ {
		n := r.call(p, 78, uint64(dir), scratch+1024, 48) // small buffer: several calls
		if n < 0 {
			t.Fatalf("getdents = %d", n)
		}
		if n == 0 {
			if calls < 2 {
				t.Errorf("listed in %d calls, want several", calls)
			}
			break
		}
		buf := read(p, scratch+1024, int(n))
		for off := 0; off < len(buf); {
			rec := int(le.Uint16(buf[off+16:]))
			name := string(bytes.TrimRight(buf[off+18:off+rec-1], "\x00"))
			names = append(names, name+"/"+string('0'+buf[off+rec-1]))
			off += rec
		}
	}
	if got := strings.Join(names, " "); got != "./4 ../4 bin/4 dev/4 etc/4 tmp/4" {
		t.Errorf("entries %q", got)
	}
}
