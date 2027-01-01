package drm

// syncwait.go - waiting for sync objects, and the requests on many at once.

import (
	"io"
	"syscall"
	"time"

	"burrow/kernel/fs/devfs"
)

const allWaitFlags = SyncobjWaitFlagsWaitAll | SyncobjWaitFlagsWaitForSubmit | SyncobjWaitFlagsWaitAvailable | SyncobjWaitFlagsWaitDeadline

func (c *Client) syncobjWait(q *SyncobjWait, u devfs.Caller) error {
	if q.Flags&^(allWaitFlags&^SyncobjWaitFlagsWaitAvailable) != 0 {
		return syscall.EINVAL
	}
	if q.Count_handles == 0 {
		return nil
	}
	objs, err := c.syncobjsAt(q.Handles, q.Count_handles, u)
	if err != nil {
		return err
	}
	q.First_signaled, err = waitSyncobjs(objs, make([]uint64, len(objs)), q.Flags, q.Timeout_nsec, u)
	return err
}

func (c *Client) syncobjTimelineWait(q *SyncobjTimelineWait, u devfs.Caller) error {
	if q.Flags&^allWaitFlags != 0 {
		return syscall.EINVAL
	}
	if q.Count_handles == 0 {
		return nil
	}
	objs, err := c.syncobjsAt(q.Handles, q.Count_handles, u)
	if err != nil {
		return err
	}
	points, err := pointsAt(u, q.Points, q.Count_handles)
	if err != nil {
		return err
	}
	q.First_signaled, err = waitSyncobjs(objs, points, q.Flags, q.Timeout_nsec, u)
	return err
}

// pointsAt are the n values at va; none there: all 0.
func pointsAt(u devfs.Caller, va uint64, n uint32) ([]uint64, error) {
	if va == 0 {
		return make([]uint64, n), nil
	}
	return inSlice[uint64](u, va, n, maxSyncHandles)
}

// look is whether point value of s is there, whether it is over (or, with
// available, only there), and what closes when that may change.
func (s *Syncobj) look(value uint64, available bool) (there, ready bool, next <-chan struct{}) {
	s.mu.Lock()
	defer s.mu.Unlock()
	fences, there := s.findLocked(value)
	switch {
	case !there:
		return false, false, s.changed
	case available || done(fences):
		return true, true, nil
	}
	for _, f := range fences {
		if !f.IsDone() {
			return true, false, f.done // they are all needed: wait for one at a time
		}
	}
	return true, true, nil
}

// waitSyncobjs waits for one of objs, or all, until the clock says until
// (ETIME), and tells which was first seen over.
func waitSyncobjs(objs []*Syncobj, points []uint64, flags uint32, until int64, u devfs.Caller) (uint32, error) {
	available, all := flags&SyncobjWaitFlagsWaitAvailable != 0, flags&SyncobjWaitFlagsWaitAll != 0
	submit := flags&(SyncobjWaitFlagsWaitForSubmit|SyncobjWaitFlagsWaitAvailable) != 0
	first := -1
	for {
		var next []<-chan struct{}
		for i, s := range objs {
			there, ready, ch := s.look(points[i], available)
			if !there && !submit {
				return 0, syscall.EINVAL
			}
			if !ready {
				next = append(next, ch)
				continue
			}
			if first < 0 {
				first = i
			}
			if !all {
				return uint32(first), nil
			}
		}
		if len(next) == 0 {
			return uint32(first), nil
		}
		left := time.Duration(until) - Now()
		if left <= 0 {
			return 0, syscall.ETIME
		}
		if all {
			next = next[:1]
		}
		if err := waitFirst(next, left, u); err != nil {
			return 0, err
		}
	}
}

// waitFirst waits until one of chs closes or left has passed (which the
// caller's clock tells), or a signal comes.
func waitFirst(chs []<-chan struct{}, left time.Duration, u devfs.Caller) error {
	kick, stop := make(chan struct{}), make(chan struct{})
	defer close(stop)
	hit := make(chan struct{}, len(chs)+1)
	for _, ch := range chs {
		go func() {
			select {
			case <-ch:
				hit <- struct{}{}
			case <-stop:
			}
		}()
	}
	if left < time.Hour*24*365 { // a program's "for ever"
		t := time.AfterFunc(left, func() { hit <- struct{}{} })
		defer t.Stop()
	}
	go func() {
		select {
		case <-hit:
			close(kick)
		case <-stop:
		}
	}()
	return u.Wait(kick)
}

// WaitFor waits for every one of fs, no longer than most: ETIME.
func WaitFor(fs []*Fence, most time.Duration, u devfs.Caller) error {
	end := Now() + most
	if end < most { // past the end of time
		return waitAll(fs, u)
	}
	for _, f := range fs {
		for !f.IsDone() {
			left := end - Now()
			if left <= 0 {
				return syscall.ETIME
			}
			if err := waitFirst([]<-chan struct{}{f.done}, left, u); err != nil {
				return err
			}
		}
	}
	return nil
}

func (c *Client) syncobjReset(q *SyncobjArray, u devfs.Caller) error {
	return c.eachSyncobj(q, u, func(s *Syncobj) { s.Replace(nil) })
}

func (c *Client) syncobjSignal(q *SyncobjArray, u devfs.Caller) error {
	return c.eachSyncobj(q, u, func(s *Syncobj) { s.Replace(signalled()) })
}

func (c *Client) eachSyncobj(q *SyncobjArray, u devfs.Caller, f func(*Syncobj)) error {
	if q.Pad != 0 || q.Count_handles == 0 {
		return syscall.EINVAL
	}
	objs, err := c.syncobjsAt(q.Handles, q.Count_handles, u)
	if err != nil {
		return err
	}
	for _, s := range objs {
		f(s)
	}
	return nil
}

func (c *Client) syncobjTimelineSignal(q *SyncobjTimelineArray, u devfs.Caller) error {
	if q.Flags != 0 || q.Count_handles == 0 {
		return syscall.EINVAL
	}
	objs, err := c.syncobjsAt(q.Handles, q.Count_handles, u)
	if err != nil {
		return err
	}
	points, err := pointsAt(u, q.Points, q.Count_handles)
	if err != nil {
		return err
	}
	for i, s := range objs {
		if points[i] == 0 {
			s.Replace(signalled())
		} else {
			s.AddPoint(points[i], signalled())
		}
	}
	return nil
}

func (c *Client) syncobjQuery(q *SyncobjTimelineArray, u devfs.Caller) error {
	if q.Flags&^SyncobjQueryFlagsLastSubmitted != 0 || q.Count_handles == 0 {
		return syscall.EINVAL
	}
	objs, err := c.syncobjsAt(q.Handles, q.Count_handles, u)
	if err != nil {
		return err
	}
	out := make([]uint64, len(objs))
	for i, s := range objs {
		out[i] = s.last(q.Flags != 0)
	}
	return outSlice(u, q.Points, out)
}

func (c *Client) syncobjTransfer(q *SyncobjTransfer, u devfs.Caller) error {
	if q.Pad != 0 || q.Flags&^SyncobjWaitFlagsWaitForSubmit != 0 {
		return syscall.EINVAL
	}
	src, dst := c.Syncobj(q.Src_handle), c.Syncobj(q.Dst_handle)
	if src == nil || dst == nil {
		return syscall.ENOENT
	}
	fences, ok := src.Find(q.Src_point)
	if !ok {
		if q.Flags == 0 {
			return syscall.EINVAL
		}
		forever := int64(1<<63 - 1)
		if _, err := waitSyncobjs([]*Syncobj{src}, []uint64{q.Src_point}, SyncobjWaitFlagsWaitAvailable, forever, u); err != nil {
			return err
		}
		fences, _ = src.Find(q.Src_point)
	}
	if f := joined(fences); q.Dst_point == 0 {
		dst.Replace(f)
	} else {
		dst.AddPoint(q.Dst_point, f)
	}
	return nil
}

// syncobjEventfd has an eventfd told when a point is over (or only there).
func (c *Client) syncobjEventfd(q *SyncobjEventfd, u devfs.Caller) error {
	if q.Pad != 0 || q.Flags&^SyncobjWaitFlagsWaitAvailable != 0 {
		return syscall.EINVAL
	}
	s := c.Syncobj(q.Handle)
	if s == nil {
		return syscall.ENOENT
	}
	f, release := u.File(q.Fd)
	if f == nil {
		return syscall.EBADF
	}
	e, ok := f.(interface {
		io.Writer
		IsEventfd()
	})
	if !ok {
		release()
		return syscall.EINVAL
	}
	go func() {
		defer release()
		for {
			_, ready, next := s.look(q.Point, q.Flags != 0)
			if ready {
				e.Write([]byte{1, 0, 0, 0, 0, 0, 0, 0})
				return
			}
			<-next
		}
	}()
	return nil
}
