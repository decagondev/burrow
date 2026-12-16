package proc_test

import (
	"encoding/binary"
	"sync"
	"syscall"
	"testing"
	"time"
)

// TestAdjtimex (W50-S01): busybox ntpd's calls. Reading needs nothing and
// starts unsynchronised (TIME_ERROR); root sets the frequency and status
// and reads them back; an offset is applied as a step; ADJ_SETOFFSET steps;
// a user may read but not change; clock_adjtime takes only CLOCK_REALTIME.
func TestAdjtimex(t *testing.T) {
	const nrAdjtimex, nrClockAdjtime, nrSetuid = 159, 305, 105
	const timeError, staUnsync, staPLL, staNano = 5, 0x40, 0x01, 0x2000
	r := newRig(t)
	var mu sync.Mutex
	var steps []time.Time
	r.sys.SetClock(func(tm time.Time) { mu.Lock(); steps = append(steps, tm); mu.Unlock() })
	p := r.spawn()
	tx := func(modes uint32, set func(b []byte)) []byte {
		b := make([]byte, 208)
		binary.LittleEndian.PutUint32(b[0:], modes)
		if set != nil {
			set(b)
		}
		r.put(p, scratch, b)
		return b
	}
	read := func() []byte {
		b := make([]byte, 208)
		if err := p.Mem().CopyIn(scratch, b); err != nil {
			t.Fatal(err)
		}
		return b
	}
	u64 := func(b []byte, off int) int64 { return int64(binary.LittleEndian.Uint64(b[off:])) }
	status := func(b []byte) uint32 { return binary.LittleEndian.Uint32(b[40:]) }

	tx(0, nil)
	if v := r.call(p, nrAdjtimex, scratch); v != timeError {
		t.Errorf("first read: %d, want TIME_ERROR", v)
	}
	if b := read(); status(b)&staUnsync == 0 || u64(b, 88) != 10000 || u64(b, 72) < 1_000_000_000 {
		t.Errorf("first read: status %#x tick %d time %d", status(b), u64(b, 88), u64(b, 72))
	}
	tx(0x0002|0x0010, func(b []byte) { // frequency and status: PLL on, synchronised
		binary.LittleEndian.PutUint64(b[16:], 1786097)
		binary.LittleEndian.PutUint32(b[40:], staPLL)
	})
	if v := r.call(p, nrAdjtimex, scratch); v != 0 {
		t.Errorf("set: %d, want TIME_OK", v)
	}
	if b := read(); u64(b, 16) != 1786097 || status(b) != staPLL {
		t.Errorf("read back freq %d status %#x", u64(b, 16), status(b))
	}
	before := time.Now()
	tx(0x0001|0x2000, func(b []byte) { binary.LittleEndian.PutUint64(b[8:], 250_000_000) }) // 0.25 s in nanoseconds
	if v := r.call(p, nrAdjtimex, scratch); v != 0 {
		t.Errorf("offset: %d", v)
	}
	if b := read(); status(b)&staNano == 0 {
		t.Errorf("ADJ_NANO left status %#x", status(b))
	}
	tx(0x0100|0x2000, func(b []byte) { binary.LittleEndian.PutUint64(b[72:], 10) }) // ADJ_SETOFFSET +10 s
	if v := r.call(p, nrClockAdjtime, 0, scratch); v != 0 {
		t.Errorf("clock_adjtime SETOFFSET: %d", v)
	}
	mu.Lock()
	if len(steps) != 2 || steps[0].Sub(before) < 240*time.Millisecond || steps[0].Sub(before) > 2*time.Second ||
		steps[1].Sub(before) < 10*time.Second || steps[1].Sub(before) > 12*time.Second {
		t.Errorf("steps %v from %v", steps, before)
	}
	mu.Unlock()
	if v := r.call(p, nrClockAdjtime, 1, scratch); v != -int64(syscall.EINVAL) {
		t.Errorf("clock_adjtime(MONOTONIC): %d", v)
	}
	tx(0x4000, func(b []byte) { binary.LittleEndian.PutUint64(b[88:], 9000) })
	if v := r.call(p, nrAdjtimex, scratch); v != -int64(syscall.EINVAL) {
		t.Errorf("a new tick: %d", v)
	}
	if r.call(p, nrSetuid, 1000) != 0 {
		t.Fatal("setuid")
	}
	tx(0, nil)
	if v := r.call(p, nrAdjtimex, scratch); v != 0 {
		t.Errorf("a user's read: %d", v)
	}
	tx(0x0002, nil)
	if v := r.call(p, nrAdjtimex, scratch); v != -int64(syscall.EPERM) {
		t.Errorf("a user's change: %d", v)
	}
}
