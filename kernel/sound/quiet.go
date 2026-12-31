// quiet.go is the card there is when there is none (W60-S06): it takes
// sound at the pace of a real one and drops it, and hears silence, so that
// programs go on when the only headset is pulled out. It keeps time only
// while it is played to or listened to.
package sound

import (
	"sync"
	"time"
)

const (
	quietPeriod  = 10 * time.Millisecond
	quietFrames  = cardRate / 100
	quietPeriods = 32
)

// quiet is an Output and an Input.
type quiet struct {
	mu      sync.Mutex
	until   time.Time // when what it was given is over
	ticking bool
	changed chan struct{}
	stop    chan struct{} // of the listener
	stopped chan struct{}
}

func newQuiet() *quiet { return &quiet{changed: make(chan struct{})} }

func (q *quiet) SetRate(int) int { return cardRate }

func (q *quiet) Write(p []byte) (int, error) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if now := time.Now(); q.until.Before(now) {
		q.until = now
	}
	q.until = q.until.Add(time.Duration(len(p)/CardFrameBytes) * time.Second / cardRate)
	if !q.ticking {
		q.ticking = true
		time.AfterFunc(quietPeriod, q.tick)
	}
	return len(p), nil
}

func (q *quiet) tick() {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.ticking = time.Now().Before(q.until); q.ticking {
		time.AfterFunc(quietPeriod, q.tick)
	}
	q.wake()
}

func (q *quiet) wake() {
	close(q.changed)
	q.changed = make(chan struct{})
}

func (q *quiet) Delay() int {
	q.mu.Lock()
	defer q.mu.Unlock()
	return int(max(0, time.Until(q.until))*cardRate/time.Second) * CardFrameBytes
}

func (q *quiet) Space() (free, total, size int) {
	size = quietFrames * CardFrameBytes
	return quietPeriods - min(quietPeriods, (q.Delay()+size-1)/size), quietPeriods, size
}

func (q *quiet) Drain() { time.Sleep(time.Duration(q.Delay()/CardFrameBytes) * time.Second / cardRate) }

func (q *quiet) Reset() {
	q.mu.Lock()
	defer q.mu.Unlock()
	q.until = time.Time{}
	q.wake()
}

func (q *quiet) Changed() <-chan struct{} { q.mu.Lock(); defer q.mu.Unlock(); return q.changed }

// Start gives got silence until Stop.
func (q *quiet) Start(got func([]byte)) (int, error) {
	stop, stopped := make(chan struct{}), make(chan struct{})
	q.mu.Lock()
	q.stop, q.stopped = stop, stopped
	q.mu.Unlock()
	go func() {
		defer close(stopped)
		t := time.NewTicker(quietPeriod)
		defer t.Stop()
		for {
			select {
			case <-stop:
				return
			case <-t.C:
				got(make([]byte, quietFrames*CardFrameBytes))
			}
		}
	}()
	return cardRate, nil
}

func (q *quiet) Stop() {
	q.mu.Lock()
	stop, stopped := q.stop, q.stopped
	q.stop, q.stopped = nil, nil
	q.mu.Unlock()
	if stop != nil {
		close(stop)
		<-stopped
	}
}
