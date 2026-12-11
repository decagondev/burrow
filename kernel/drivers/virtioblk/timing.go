// timing.go - where a request's time goes (W47-S03): each finished
// request adds its steps (submit: from taking a slot to the notify
// returning; device: from the notify to the used ring seen; wake: from
// then to the waiting goroutine running) to a disk's sums, and a polling
// mode finds the used ring without the interrupt, so make disk-bench can
// tell QEMU's part from Burrow's. Never changes what a request does;
// polling is for the bench only. Docs: WAVE-47-ext2-speed.md (S03).
package virtioblk

import (
	"sync"
	"sync/atomic"
	"time"
)

var epoch = time.Now()

// now is a monotonic stamp in nanoseconds (the vDSO's clock, no system call).
func now() int64 { return int64(time.Since(epoch)) }

// Steps is the sum of finished requests' steps since the last ResetSteps.
type Steps struct {
	Count                uint64
	Submit, Device, Wake time.Duration
}

type stepSums struct{ count, submit, device, wake atomic.Int64 }

func (s *stepSums) add(start, kicked, answered, woke int64) {
	s.count.Add(1)
	s.submit.Add(kicked - start)
	s.device.Add(answered - kicked)
	s.wake.Add(woke - answered)
}

// Steps returns the sums since the last ResetSteps.
func (d *Disk) Steps() Steps {
	s := &d.steps
	return Steps{uint64(s.count.Load()), time.Duration(s.submit.Load()),
		time.Duration(s.device.Load()), time.Duration(s.wake.Load())}
}

// ResetSteps starts the sums again.
func (d *Disk) ResetSteps() {
	s := &d.steps
	s.count.Store(0)
	s.submit.Store(0)
	s.device.Store(0)
	s.wake.Store(0)
}

// SetPolling makes each request look for its answer in the used ring
// itself instead of waiting for the interrupt (the interrupt still comes
// and finds nothing new).
func (d *Disk) SetPolling(on bool) { d.polling.Store(on) }

var byName sync.Map // name -> *Disk

// ByName returns the disk start registered as name (vda, ...).
func ByName(name string) (*Disk, bool) {
	d, ok := byName.Load(name)
	if !ok {
		return nil, false
	}
	return d.(*Disk), true
}
