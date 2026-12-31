// resample.go brings a stream's samples to the card's rate (W60-S02,
// ADR-0022): a windowed-sinc filter of filterTaps frames, with one set of
// weights for each phase of the ratio between the rates (44100 to 48000 has
// 160). At equal rates the samples pass as they are, bit for bit. Pure
// arithmetic: it never waits and never keeps time.
package sound

import (
	"math"
	"sync"
)

const (
	filterTaps = 32   // frames a filter looks at, half of them ahead
	maxPhases  = 1024 // odder ratios take the nearest of these
	passband   = 0.94 // of the lower rate's half: the filter falls off above it
	channels   = 2
)

// filter is the weights for one pair of rates.
type filter struct {
	up, down int // the card's rate over the program's, in lowest terms
	phases   int
	weights  []float32 // phases rows of filterTaps; nil: equal rates
}

var (
	filtersMu sync.Mutex
	filters   = map[[2]int]*filter{}
)

// filterFor is the filter from rate to card, made once.
func filterFor(rate, card int) *filter {
	filtersMu.Lock()
	defer filtersMu.Unlock()
	k := [2]int{rate, card}
	if f := filters[k]; f != nil {
		return f
	}
	g := gcd(rate, card)
	f := &filter{up: card / g, down: rate / g}
	if f.up != f.down {
		f.phases = min(f.up, maxPhases)
		f.weights = weights(f.phases, passband*min(1, float64(card)/float64(rate)))
	}
	filters[k] = f
	return f
}

func gcd(a, b int) int {
	for b != 0 {
		a, b = b, a%b
	}
	return a
}

// weights is a Blackman-windowed sinc cut off at cut of the program's half
// rate, one row a phase, each row adding up to 1.
func weights(phases int, cut float64) []float32 {
	w := make([]float32, phases*filterTaps)
	for p := range phases {
		row, sum := w[p*filterTaps:][:filterTaps], 0.0
		var v [filterTaps]float64
		for j := range v {
			x := float64(j-(filterTaps/2-1)) - float64(p)/float64(phases)
			u := x / (filterTaps / 2)
			if u <= -1 || u >= 1 {
				continue
			}
			win := 0.42 + 0.5*math.Cos(math.Pi*u) + 0.08*math.Cos(2*math.Pi*u)
			v[j] = win * sinc(cut*x)
			sum += v[j]
		}
		for j := range v {
			row[j] = float32(v[j] / sum)
		}
	}
	return w
}

func sinc(x float64) float64 {
	if x == 0 {
		return 1
	}
	return math.Sin(math.Pi*x) / (math.Pi * x)
}

// resampler is one stream's place in its samples: hist holds the frames the
// filter still looks back at, then the frames not yet used.
type resampler struct {
	f    *filter
	hist []int16 // interleaved
	at   int     // the phase, in 1/up frames
}

func newResampler(rate, card int) resampler {
	r := resampler{f: filterFor(rate, card)}
	r.clear()
	return r
}

// back is how many frames of hist are only looked back at.
func (r *resampler) back() int {
	if r.f.weights == nil {
		return 0
	}
	return filterTaps - 1
}

func (r *resampler) clear() {
	r.hist = make([]int16, r.back()*channels)
	r.at = 0
}

// queued is the program's frames not yet used.
func (r *resampler) queued() int { return len(r.hist)/channels - r.back() }

// needs is how many queued frames n frames for the card take.
func (r *resampler) needs(n int) int {
	return max((r.at+n*r.f.down)/r.f.up, (r.at+(n-1)*r.f.down)/r.f.up+1)
}

// add writes the stream's next frames for the card onto acc (interleaved)
// and drops the program's frames it used; frames that are missing at the
// end are silence. It returns how many of the program's frames it used.
func (r *resampler) add(acc []float32) int {
	n := len(acc) / channels
	had := r.queued()
	if short := r.needs(n) - had; short > 0 {
		r.hist = append(r.hist, make([]int16, short*channels)...)
	}
	used := n
	if r.f.weights == nil {
		for i, v := range r.hist[:len(acc)] {
			acc[i] += float32(v)
		}
	} else {
		used = r.filterInto(acc, n)
	}
	r.hist = append(r.hist[:0], r.hist[used*channels:]...)
	return min(used, had)
}

func (r *resampler) filterInto(acc []float32, n int) (used int) {
	i, at, f := 0, r.at, r.f
	for k := range n {
		row := f.weights[at*f.phases/f.up*filterTaps:][:filterTaps]
		src := r.hist[i*channels:][:filterTaps*channels]
		var left, right float32
		for j, w := range row {
			left += w * float32(src[2*j])
			right += w * float32(src[2*j+1])
		}
		acc[2*k] += left
		acc[2*k+1] += right
		at += f.down
		i += at / f.up
		at %= f.up
	}
	r.at = at
	return i
}
