package display

// window.go - the global addresses pictures are shown at: a stretch taken
// once, with room for the pictures a program shows in turn. A picture keeps
// its place until another needs it; the two that may still be read by the
// chip never lose theirs.

import (
	"errors"
	"slices"
)

const (
	pageBytes = 4096
	// A picture starts at a multiple of 256 KiB and has this many pages of
	// addresses behind it that lead somewhere: the chip reads ahead.
	windowAlign = 64
	windowGuard = 168
	windowMost  = 4 // pictures of the console's size, each up to twice as big
)

var errNoRoom = errors.New("display: the picture is too big for the screen's addresses")

// placed is a picture with its place.
type placed struct {
	key   any // whose
	at, n uint32
	used  uint64 // when last shown
}

type window struct {
	mem    Memory
	at, n  uint32
	places []placed // in the order of their addresses
	clock  uint64
	live   [2]any // on the screen, and the one before, which may be too
}

func newWindow(mem Memory, one int) (*window, error) {
	w := &window{mem: mem, n: windowMost * 2 * pagesFor(one)}
	var err error
	w.at, err = mem.Room(w.n, windowAlign)
	return w, err
}

func pagesFor(bytes int) uint32 {
	n := uint32((bytes+pageBytes-1)/pageBytes) + windowGuard
	return (n + windowAlign - 1) &^ (windowAlign - 1)
}

// place is where key's frames are shown; they are put there if they are
// not yet. They become the ones on the screen.
func (w *window) place(key any, frames []uint64) (uint32, error) {
	w.clock++
	for i := range w.places {
		if p := &w.places[i]; p.key == key {
			p.used = w.clock
			w.seen(key)
			return p.at, nil
		}
	}
	n := pagesFor(len(frames) * pageBytes)
	for {
		if at, i, ok := w.gap(n); ok {
			w.places = slices.Insert(w.places, i, placed{key, at, n, w.clock})
			all := slices.Clone(frames)
			for len(all) < int(n) { // the guard shows the last page again
				all = append(all, frames[len(frames)-1])
			}
			w.mem.Show(at, all)
			w.seen(key)
			return at, nil
		}
		if !w.drop() {
			return 0, errNoRoom
		}
	}
}

func (w *window) seen(key any) {
	if w.live[0] != key {
		w.live = [2]any{key, w.live[0]}
	}
}

// gap is the first n pages between the places, and where in the list.
func (w *window) gap(n uint32) (at uint32, i int, ok bool) {
	at = w.at
	for i, p := range w.places {
		if p.at-at >= n*pageBytes {
			return at, i, true
		}
		at = p.at + p.n*pageBytes
	}
	return at, len(w.places), w.at+w.n*pageBytes-at >= n*pageBytes
}

// drop takes away the place longest unused.
func (w *window) drop() bool {
	oldest := -1
	for i, p := range w.places {
		if p.key != w.live[0] && p.key != w.live[1] && (oldest < 0 || p.used < w.places[oldest].used) {
			oldest = i
		}
	}
	if oldest >= 0 {
		w.places = slices.Delete(w.places, oldest, oldest+1)
	}
	return oldest >= 0
}

// forget is for a picture that is gone for good. Its addresses lead to its
// pages until others take them; nothing reads there.
func (w *window) forget(key any) {
	w.places = slices.DeleteFunc(w.places, func(p placed) bool { return p.key == key })
	for i := range w.live {
		if w.live[i] == key {
			w.live[i] = nil
		}
	}
}
