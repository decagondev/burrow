// dev.go - /dev/rtc0 (W50-S01): Linux's RTC_RD_TIME and RTC_SET_TIME on the
// CMOS clock, which busybox `hwclock` (and ntpd's script writing the time
// back) use, so a real PC keeps the time across restarts. struct rtc_time is
// nine ints: seconds, minutes, hours, day of the month, month from 0, years
// since 1900, weekday, day of the year, isdst; the last three are answered
// and ignored when set. Setting needs CAP_SYS_TIME, as on Linux (IoctlCap,
// checked by kernel/proc). One request at a time: the CMOS index register
// is shared. Reading and writing the device file itself is EINVAL.
// Docs: docs/04-plan/waves/WAVE-50-everyday-basics.md (S01);
// Linux's Documentation/admin-guide/rtc.rst.
package rtc

import (
	"encoding/binary"
	"io"
	"sync"
	"syscall"
	"time"

	"burrow/kernel/hal"
)

const (
	RTC_RD_TIME  = 0x80247009 // _IOR('p', 0x09, struct rtc_time)
	RTC_SET_TIME = 0x4024700a // _IOW('p', 0x0a, struct rtc_time)

	rtcTimeLen = 9 * 4
	capSysTime = 25
)

// Device is /dev/rtc0 over the CMOS behind ports.
type Device struct {
	mu    sync.Mutex
	ports hal.PortIO
}

func NewDevice(ports hal.PortIO) *Device { return &Device{ports: ports} }

func (d *Device) Read([]byte) (int, error)  { return 0, syscall.EINVAL }
func (d *Device) Write([]byte) (int, error) { return 0, syscall.EINVAL }

// IoctlCap is the capability a request needs (proc's CapIoctler); -1 none.
func (d *Device) IoctlCap(req uint64) int {
	if req == RTC_SET_TIME {
		return capSysTime
	}
	return -1
}

// Ioctl answers RTC_RD_TIME and RTC_SET_TIME (proc.Ioctler).
func (d *Device) Ioctl(req, arg uint64, in, out func(va uint64, b []byte) error) (int64, error) {
	d.mu.Lock()
	defer d.mu.Unlock()
	switch req {
	case RTC_RD_TIME:
		t, err := Read(d.ports)
		if err != nil {
			return 0, syscall.EIO
		}
		return 0, out(arg, packTime(t))
	case RTC_SET_TIME:
		b := make([]byte, rtcTimeLen)
		if err := in(arg, b); err != nil {
			return 0, err
		}
		t, ok := unpackTime(b)
		if !ok {
			return 0, syscall.EINVAL
		}
		if err := Write(d.ports, t); err != nil {
			return 0, syscall.EINVAL
		}
		return 0, nil
	}
	return 0, syscall.ENOTTY
}

func packTime(t time.Time) []byte {
	v := [9]int{t.Second(), t.Minute(), t.Hour(), t.Day(), int(t.Month()) - 1, t.Year() - 1900, int(t.Weekday()), t.YearDay() - 1, 0}
	b := make([]byte, rtcTimeLen)
	for i, n := range v {
		binary.LittleEndian.PutUint32(b[i*4:], uint32(int32(n)))
	}
	return b
}

// unpackTime reads a struct rtc_time; false for fields out of range, as
// Linux's rtc_valid_tm refuses them.
func unpackTime(b []byte) (time.Time, bool) {
	var v [9]int
	for i := range v {
		v[i] = int(int32(binary.LittleEndian.Uint32(b[i*4:])))
	}
	sec, min, hour, mday, mon, year := v[0], v[1], v[2], v[3], v[4], v[5]+1900
	if sec < 0 || sec > 59 || min < 0 || min > 59 || hour < 0 || hour > 23 || mon < 0 || mon > 11 || year < 1970 || year > 9999 {
		return time.Time{}, false
	}
	t := time.Date(year, time.Month(mon+1), mday, hour, min, sec, 0, time.UTC)
	if mday < 1 || t.Day() != mday { // February 30th and the like
		return time.Time{}, false
	}
	return t, true
}

var _ io.ReadWriter = (*Device)(nil)
