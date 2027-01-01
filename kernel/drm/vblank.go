package drm

// vblank.go - a screen's clock. Programs pace themselves by the gap between
// two pictures. Neither the firmware's framebuffer nor a virtual machine
// tells when it is, so each screen has one of its own at its mode's rate;
// one that does know (Intel, Beat) has it set right at every change.

import (
	"syscall"
	"time"

	"burrow/kernel/fs/devfs"
)

const defaultHz = 60

// ticker counts pictures: number n starts at epoch + (n - base) * period.
type ticker struct {
	epoch, period time.Duration
	base          uint64
}

// start has t go on from count with m's rate.
func (t *ticker) start(count uint64, m ModeInfo, now time.Duration) {
	t.base, t.epoch, t.period = count, now, time.Second/defaultHz
	if m.Clock > 0 && m.Htotal > 0 && m.Vtotal > 0 {
		t.period = time.Duration(uint64(m.Htotal) * uint64(m.Vtotal) * 1e6 / uint64(m.Clock))
	}
}

func (t *ticker) at(now time.Duration) uint64 { return t.base + uint64(max(now-t.epoch, 0)/t.period) }

func (t *ticker) when(n uint64) time.Duration { return t.epoch + time.Duration(n-t.base)*t.period }

// set has t go by the screen's own beat; its count goes on.
func (t *ticker) set(last, period time.Duration) {
	if period <= 0 {
		return
	}
	n := t.base
	if gone := last - t.epoch; gone > 0 {
		n += uint64((gone + t.period/2) / t.period)
	}
	t.base, t.epoch, t.period = n, last, period
}

// beat sets n's ticker right, if its screen says when its pictures begin.
func (k *kms) beat(n *out) {
	b, ok := n.o.(Beat)
	if !ok {
		return
	}
	last, period := b.Beat()
	k.mu.Lock()
	n.tick.set(last, period)
	k.mu.Unlock()
}

// clock is out n's ticker, and whether it runs.
func (k *kms) clock(n *out) (ticker, bool) {
	k.mu.Lock()
	defer k.mu.Unlock()
	return n.tick, k.cur[n.index].active
}

// after runs f when picture seq starts; at once if it has.
func (t ticker) after(seq uint64, f func(when time.Duration)) {
	when := t.when(seq)
	if left := when - Now(); left > 0 {
		time.AfterFunc(left, func() { f(when) })
		return
	}
	f(when)
}

func (c *Client) waitVblank(q *WaitVblankReply, u devfs.Caller) error {
	const late = 1 << 23 // a target this far back is meant to be over
	typ, seq, user := q.Type, q.Sequence, uint64(q.Sec)
	if typ&^(VblankTypesMask|VblankFlagsMask|VblankHighCrtcMask) != 0 {
		return syscall.EINVAL
	}
	pipe := int(typ & VblankHighCrtcMask >> VblankHighCrtcShift)
	if typ&(1<<29) != 0 { // _DRM_VBLANK_SECONDARY
		pipe = 1
	}
	if pipe >= len(c.d.kms.outs) {
		return syscall.EINVAL
	}
	n := c.d.kms.outs[pipe]
	t, on := c.d.kms.clock(n)
	if !on {
		return syscall.EINVAL
	}
	now := t.at(Now())
	target := now + uint64(seq)
	if typ&VblankTypesMask == 0 { // absolute, in 32 bits that wrap
		target = now + uint64(int64(int32(seq-uint32(now))))
	}
	missed := uint32(now)-uint32(target) <= late
	if missed && typ&VblankNextonmiss != 0 {
		target, missed = now+1, false
	}
	if typ&VblankEvent != 0 {
		if err := c.reserve(32); err != nil {
			return err
		}
		if missed {
			target = now
		}
		t.after(target, func(when time.Duration) { c.post(vblankEvent(TypeVblank, user, int64(when), target, n.crtc)) })
		q.Sequence = uint32(target)
		return nil
	}
	if !missed {
		ready := make(chan struct{})
		t.after(target, func(time.Duration) { close(ready) })
		if err := u.Wait(ready); err != nil {
			return err
		}
		now = target
	}
	when := t.when(now)
	q.Sequence, q.Sec, q.Usec = uint32(now), int64(when/time.Second), int64(when%time.Second/time.Microsecond)
	return nil
}

func (c *Client) getSequence(q *CrtcGetSequence, _ devfs.Caller) error {
	n, err := c.crtc(q.Crtc_id)
	if err != nil {
		return err
	}
	t, on := c.d.kms.clock(n)
	now := t.at(Now())
	q.Active, q.Sequence, q.Sequence_ns = uint32(bool64(on)), now, int64(t.when(now))
	return nil
}

func (c *Client) queueSequence(q *CrtcQueueSequence, _ devfs.Caller) error {
	n, err := c.crtc(q.Crtc_id)
	if err != nil {
		return err
	}
	t, on := c.d.kms.clock(n)
	if q.Flags&^(CrtcSequenceRelative|CrtcSequenceNextOnMiss) != 0 || !on {
		return syscall.EINVAL
	}
	now, target := t.at(Now()), q.Sequence
	if q.Flags&CrtcSequenceRelative != 0 {
		target += now
	}
	if target <= now {
		target = now
		if q.Flags&CrtcSequenceNextOnMiss != 0 {
			target++
		}
	}
	if err := c.reserve(32); err != nil {
		return err
	}
	user := q.User_data
	t.after(target, func(when time.Duration) { c.post(sequenceEvent(user, int64(when), target)) })
	q.Sequence = target
	return nil
}
