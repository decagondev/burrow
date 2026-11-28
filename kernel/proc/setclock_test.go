package proc_test

import (
	"encoding/binary"
	"sync"
	"syscall"
	"testing"
	"time"
)

// TestSetClock: root sets the wall clock with clock_settime(CLOCK_REALTIME)
// and settimeofday; a user gets EPERM, another clock or a bad part EINVAL,
// and none of those reaches the kernel's SetClock (W37-S05).
func TestSetClock(t *testing.T) {
	const nrClockSettime, nrSettimeofday, nrSetuid = 227, 164, 105
	r := newRig(t)
	var mu sync.Mutex
	var got []time.Time
	r.sys.SetClock(func(tm time.Time) { mu.Lock(); got = append(got, tm); mu.Unlock() })
	p := r.spawn()
	pair := func(sec, part uint64) uint64 {
		var b [16]byte
		binary.LittleEndian.PutUint64(b[0:], sec)
		binary.LittleEndian.PutUint64(b[8:], part)
		r.put(p, scratch, b[:])
		return scratch
	}
	inval, perm := -int64(syscall.EINVAL), -int64(syscall.EPERM)
	if v := r.call(p, nrClockSettime, 0, pair(1_800_000_000, 5)); v != 0 {
		t.Errorf("clock_settime(REALTIME): %d", v)
	}
	if v := r.call(p, nrSettimeofday, pair(1_800_000_100, 7), 0); v != 0 {
		t.Errorf("settimeofday: %d", v)
	}
	if v := r.call(p, nrSettimeofday, 0, 0); v != 0 {
		t.Errorf("settimeofday(NULL, tz): %d", v)
	}
	if v := r.call(p, nrClockSettime, 1, pair(5, 0)); v != inval {
		t.Errorf("clock_settime(MONOTONIC): %d", v)
	}
	if v := r.call(p, nrClockSettime, 0, pair(5, 1e9)); v != inval {
		t.Errorf("nanoseconds out of range: %d", v)
	}
	if v := r.call(p, nrSettimeofday, pair(5, 1e6), 0); v != inval {
		t.Errorf("microseconds out of range: %d", v)
	}
	if r.call(p, nrSetuid, 1000) != 0 {
		t.Fatal("setuid")
	}
	if v := r.call(p, nrClockSettime, 0, pair(5, 0)); v != perm {
		t.Errorf("a user's clock_settime: %d", v)
	}
	if v := r.call(p, nrSettimeofday, pair(5, 0), 0); v != perm {
		t.Errorf("a user's settimeofday: %d", v)
	}
	mu.Lock()
	defer mu.Unlock()
	want := []time.Time{time.Unix(1_800_000_000, 5), time.Unix(1_800_000_100, 7000)}
	if len(got) != len(want) || !got[0].Equal(want[0]) || !got[1].Equal(want[1]) {
		t.Fatalf("clock set to %v, want %v", got, want)
	}
}
