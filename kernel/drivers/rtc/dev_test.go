package rtc

import (
	"encoding/binary"
	"errors"
	"syscall"
	"testing"
	"time"
)

// W50-S01: the CMOS written in the form status B names reads back the same.
func TestWriteReadBack(t *testing.T) {
	when := time.Date(2031, 7, 14, 23, 59, 58, 0, time.UTC)
	for _, b := range []byte{status24h, 0, statusBinary | status24h, statusBinary} {
		c := cmos()
		c.Regs[regStatusB] = b
		if err := Write(c, when); err != nil {
			t.Fatalf("B %#x: Write: %v", b, err)
		}
		if c.Regs[regStatusB] != b {
			t.Errorf("B %#x: status B left %#x", b, c.Regs[regStatusB])
		}
		if got, err := Read(c); err != nil || !got.Equal(when) {
			t.Errorf("B %#x: read back %v, %v", b, got, err)
		}
	}
	c := cmos()
	if err := Write(c, time.Date(1850, 1, 1, 0, 0, 0, 0, time.UTC)); err == nil {
		t.Error("wrote the year 1850")
	}
}

// fakeUser is a process's memory for Ioctl: one buffer at address 0x1000.
type fakeUser struct{ b []byte }

func (u *fakeUser) in(va uint64, b []byte) error {
	if va != 0x1000 {
		return syscall.EFAULT
	}
	copy(b, u.b)
	return nil
}

func (u *fakeUser) out(va uint64, b []byte) error {
	if va != 0x1000 {
		return syscall.EFAULT
	}
	u.b = append([]byte(nil), b...)
	return nil
}

func rtcTime(v ...int) []byte {
	b := make([]byte, rtcTimeLen)
	for i, n := range v {
		binary.LittleEndian.PutUint32(b[i*4:], uint32(int32(n)))
	}
	return b
}

func field(b []byte, i int) int { return int(int32(binary.LittleEndian.Uint32(b[i*4:]))) }

func TestDeviceIoctls(t *testing.T) {
	c := cmos()
	d, u := NewDevice(c), &fakeUser{}
	if _, err := d.Ioctl(RTC_RD_TIME, 0x1000, u.in, u.out); err != nil {
		t.Fatal(err)
	}
	// 2026-11-03 21:07:45, a Tuesday, day 306 of the year
	for i, w := range []int{45, 7, 21, 3, 10, 126, 2, 306, 0} {
		if field(u.b, i) != w {
			t.Errorf("rtc_time[%d] = %d, want %d", i, field(u.b, i), w)
		}
	}
	u.b = rtcTime(30, 15, 8, 29, 1, 128, 0, 0, 0) // 2028-02-29 08:15:30
	if _, err := d.Ioctl(RTC_SET_TIME, 0x1000, u.in, u.out); err != nil {
		t.Fatal(err)
	}
	if got, _ := Read(c); !got.Equal(time.Date(2028, 2, 29, 8, 15, 30, 0, time.UTC)) {
		t.Errorf("set, read %v", got)
	}
	for _, bad := range [][]byte{rtcTime(0, 0, 0, 30, 1, 127), rtcTime(60, 0, 0, 1, 0, 126), rtcTime(0, 0, 0, 1, 12, 126), rtcTime(0, 0, 0, 1, 0, 60)} {
		u.b = bad
		if _, err := d.Ioctl(RTC_SET_TIME, 0x1000, u.in, u.out); !errors.Is(err, syscall.EINVAL) {
			t.Errorf("set %v: %v, want EINVAL", bad, err)
		}
	}
	if _, err := d.Ioctl(RTC_RD_TIME, 0x2000, u.in, u.out); !errors.Is(err, syscall.EFAULT) {
		t.Errorf("bad address: %v", err)
	}
	if _, err := d.Ioctl(0x7001, 0x1000, u.in, u.out); !errors.Is(err, syscall.ENOTTY) {
		t.Errorf("unknown request: %v", err)
	}
	if d.IoctlCap(RTC_SET_TIME) != capSysTime || d.IoctlCap(RTC_RD_TIME) != -1 {
		t.Error("capabilities")
	}
}
