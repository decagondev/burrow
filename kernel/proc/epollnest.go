package proc

// epollnest.go - BUG-0158: an epoll file in another epoll, or in poll(2), as
// Linux allows: it is readable while one of its armed items is ready. The
// JDK's virtual threads park on sub-pollers whose epoll files are registered
// in a master epoll, so a refused epoll_ctl (EPERM) failed every blocking
// call a virtual thread made through them. Poll looks without the side
// effects of a wait (no EPOLLONESHOT disarming, no edge-triggered marks);
// its change channel merges the items' own, through one watcher goroutine
// per epoll at most, reused while nothing has changed and ended when the
// epoll closes. epoll_ctl refuses an epoll in itself (EINVAL) and a loop or
// a nesting deeper than Linux's 5 levels (ELOOP). Must never hold ep.mu
// while polling an item: an item may be another epoll.
// Docs: docs/living/BUGS_AND_MITIGATIONS.md (BUG-0158).

import (
	"reflect"
	"sync"
	"syscall"
)

const epollMaxNests = 5 // Linux's EP_MAX_NESTS + 1 levels

// epollWatch is an epoll's merged change channel and the watcher closing it.
type epollWatch struct {
	once sync.Once
	done chan struct{} // closed when the epoll closes
	ch   chan struct{} // closed when an item or the item set changes; nil before the first Poll
}

func (ep *epoll) Poll() (int16, <-chan struct{}) {
	ep.mu.Lock()
	items := make([]epollItem, 0, len(ep.items))
	for _, it := range ep.items {
		if !it.disarmed {
			items = append(items, *it)
		}
	}
	changed := ep.changed
	ep.mu.Unlock()
	var rev int16
	chans := []<-chan struct{}{changed}
	for _, it := range items {
		r, ch := device(it.file).(Poller).Poll()
		chans = append(chans, ch)
		if uint32(uint16(r))&(it.events|epollErr|epollHup) != 0 {
			rev = pollIn
		}
	}
	return rev, ep.merged(chans)
}

// merged is a channel closed when any of chans closes: the running watcher's
// if it has not fired yet, else a new watcher's.
func (ep *epoll) merged(chans []<-chan struct{}) <-chan struct{} {
	ep.mu.Lock()
	defer ep.mu.Unlock()
	w := &ep.watch
	w.once.Do(func() { w.done = make(chan struct{}) })
	if w.ch != nil && !closed(w.ch) {
		return w.ch
	}
	out := make(chan struct{})
	w.ch = out
	cases := make([]reflect.SelectCase, 0, len(chans)+1)
	cases = append(cases, reflect.SelectCase{Dir: reflect.SelectRecv, Chan: reflect.ValueOf(w.done)})
	for _, c := range chans {
		if c != nil {
			cases = append(cases, reflect.SelectCase{Dir: reflect.SelectRecv, Chan: reflect.ValueOf(c)})
		}
	}
	go func() {
		reflect.Select(cases)
		close(out)
	}()
	return out
}

// Close ends the watcher, if any (the epoll's last reference went).
func (ep *epoll) Close() error {
	ep.mu.Lock()
	defer ep.mu.Unlock()
	ep.watch.once.Do(func() { ep.watch.done = make(chan struct{}) })
	select {
	case <-ep.watch.done:
	default:
		close(ep.watch.done)
	}
	return nil
}

// nestCheck is the errno for adding f to ep: 0, or EINVAL for ep itself, or
// ELOOP when ep is reachable from f or the nesting is too deep.
func (ep *epoll) nestCheck(f *file) int64 {
	inner, isEp := f.f.(*epoll)
	if !isEp {
		return 0
	}
	if inner == ep {
		return -int64(syscall.EINVAL)
	}
	if inner.reaches(ep, 1) {
		return -int64(syscall.ELOOP)
	}
	return 0
}

// reaches says whether target is among ep's items at any depth, or the
// depth passes Linux's limit.
func (ep *epoll) reaches(target *epoll, depth int) bool {
	if depth >= epollMaxNests {
		return true
	}
	ep.mu.Lock()
	var inner []*epoll
	for _, it := range ep.items {
		if e, isEp := it.file.f.(*epoll); isEp {
			inner = append(inner, e)
		}
	}
	ep.mu.Unlock()
	for _, e := range inner {
		if e == target || e.reaches(target, depth+1) {
			return true
		}
	}
	return false
}
