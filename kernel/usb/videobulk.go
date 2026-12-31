// videobulk.go reads a webcam's pictures from a bulk endpoint (W60-S07):
// a payload is one packet to pictures, as long as the camera and the host
// agreed or ended by a short transfer. One goroutine a pipe reads for as
// long as the device is there, and takes nothing more while no program
// streams, which stops the camera. Docs: videoframe.go.
package usb

import (
	"sync"
)

type bulkStream struct {
	pipe Pipe

	mu     sync.Mutex
	run    *sync.Cond
	most   int // bytes in a payload
	packet func([]byte)
	part   []byte // of the payload being read
	stale  int    // transfers queued before the last stop, which hold old pictures
	lost   bool   // in the middle of a payload: wait for its end
	used   bool
	over   bool // the device is gone
}

func newBulkStream(p Pipe) (*bulkStream, error) {
	if w, ok := p.(Patient); ok {
		w.WaitForever()
	}
	if a, ok := p.(ReadAhead); ok {
		if err := a.ReadAhead(bulkAhead, bulkPart); err != nil {
			return nil, err
		}
	}
	b := &bulkStream{pipe: p}
	b.run = sync.NewCond(&b.mu)
	go b.read()
	return b, nil
}

func (b *bulkStream) start(most int, packet func([]byte)) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.used {
		b.stale, b.lost = bulkAhead, true
	}
	b.used = true
	b.most, b.packet, b.part = most, packet, nil
	b.run.Signal()
}

// stop returns when packet will not be called any more.
func (b *bulkStream) stop() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.packet = nil
}

// end lets the goroutine go.
func (b *bulkStream) end() {
	b.mu.Lock()
	defer b.mu.Unlock()
	b.over, b.packet = true, nil
	b.run.Signal()
}

func (b *bulkStream) read() {
	buf := make([]byte, bulkPart)
	stalls := 0
	for {
		b.mu.Lock()
		for b.packet == nil && !b.over {
			b.run.Wait()
		}
		over := b.over
		b.mu.Unlock()
		if over {
			return
		}
		n, err := b.pipe.Transfer(buf)
		if err != nil {
			if stalls++; stalls > 3 {
				return // the device is gone, or of no use
			}
			n = 0
		} else {
			stalls = 0
		}
		b.got(buf[:n], err != nil)
	}
}

// got adds a transfer to the payload and hands it on when it is whole.
func (b *bulkStream) got(p []byte, lost bool) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.packet == nil {
		return
	}
	if b.stale > 0 || b.lost && !lost {
		b.stale = max(b.stale-1, 0)
		b.lost = b.stale > 0 || len(p) == bulkPart
		return
	}
	if lost {
		b.part = b.part[:0]
		b.packet(nil)
		return
	}
	b.part = append(b.part, p...)
	if len(p) < bulkPart || b.most > 0 && len(b.part) >= b.most {
		b.packet(b.part)
		b.part = b.part[:0]
	}
}
