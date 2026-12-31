package ac97

import (
	"bytes"
	"testing"

	"burrow/kernel/sound"
)

// fakeIn is the PCM-in box's registers.
type fakeIn struct {
	civ, lvi, cr uint8
	sr           uint16
	bdbar        uint32
	running      bool
}

func (in *fakeIn) control(v uint8) {
	if v&crRR != 0 {
		*in = fakeIn{sr: srDCH}
		return
	}
	in.cr = v
	in.running = v&crRun != 0
	if in.running {
		in.sr &^= srDCH
	}
}

// record fills the PCM-in buffer at CIV with b, as the bus master does:
// after the last valid one the channel halts. It returns false when it is
// not running.
func (f *fake) record(b byte) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	in := &f.in
	if !in.running {
		return false
	}
	d := f.pages[uint64(in.bdbar)][int(in.civ)*descBytes:]
	buf := f.pages[uint64(le.Uint32(d))]
	copy(buf, bytes.Repeat([]byte{b}, 2*int(le.Uint16(d[4:]))))
	in.sr |= srBCIS
	if in.civ == in.lvi {
		in.sr |= srLVBCI | srDCH
		in.running = false
	} else {
		in.civ = (in.civ + 1) & (Buffers - 1)
	}
	return true
}

// W60-S04: three times round the ring in order; a driver too late by a
// whole ring gets that ring and the channel starts again; Stop is the end.
func TestCaptureRunsOn(t *testing.T) {
	f, c := setup(t)
	rec, err := NewCapture(c.p, f.page)
	if err != nil {
		t.Fatal(err)
	}
	var in sound.Input = rec
	if f.record(1) {
		t.Fatal("records with nobody listening")
	}
	var got []byte
	hz, err := in.Start(func(b []byte) {
		if len(b) != BufferBytes {
			t.Fatalf("a buffer of %d bytes", len(b))
		}
		got = append(got, b[len(b)-1])
	})
	if hz != 48000 || err != nil {
		t.Fatal(hz, err)
	}
	if rec.Interrupt() {
		t.Error("claimed an interrupt before any buffer was full")
	}
	var want []byte
	for i := range byte(3 * Buffers) {
		f.record(i)
		want = append(want, i)
		if !rec.Interrupt() {
			t.Fatal("the interrupt was not claimed")
		}
	}
	for i := byte(0); f.record(200 + i); i++ {
		want = append(want, 200+i)
	}
	rec.Interrupt()
	if !bytes.Equal(got, want) {
		t.Fatalf("got  %d\nwant %d", got, want)
	}
	if !f.record(7) {
		t.Fatal("did not start again after it halted")
	}
	in.Stop()
	if rec.Interrupt(); f.record(8) || len(got) != len(want) {
		t.Error("recorded after Stop")
	}
	if c.Interrupt() {
		t.Error("the playing side claimed the recording side's interrupt")
	}
}
