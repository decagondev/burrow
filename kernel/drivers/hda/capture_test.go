package hda

import (
	"slices"
	"testing"

	"burrow/kernel/sound"
)

// micGraph is graph() with three inputs: a line in (8) and a built-in
// microphone (9) behind a selector (10), and a socket's microphone (11) no
// ADC reaches. The ADC (6) has an amplifier.
func micGraph() map[int]*fakeNode {
	nodes := graph()
	pin := func(caps, pincaps, config uint32) *fakeNode {
		return &fakeNode{params: map[uint32]uint32{paramWidgetCaps: TypePin<<20 | caps, paramPinCaps: pinCapIn | pincaps}, config: config}
	}
	nodes[1].params[paramNodes] = 2<<16 | 10
	nodes[6].params[paramWidgetCaps] |= capInAmp
	nodes[6].conns = []int{10}
	nodes[8] = pin(0, 0, deviceLine<<20)
	nodes[9] = pin(capInAmp|capAmpOverride, 1<<(pinCapVref+pinVref80), connFixed<<30|deviceMic<<20)
	nodes[9].params[paramInAmpCaps] = 0x27<<16 | 3<<8 // 0 to 30 dB in steps of 10
	nodes[10] = &fakeNode{params: map[uint32]uint32{paramWidgetCaps: TypeSelector << 20}, conns: []int{8, 9}}
	nodes[11] = pin(0, 0, deviceMic<<20)
	for _, n := range nodes {
		n.params[paramConnLen] = uint32(len(n.conns))
	}
	return nodes
}

// W60-S04: the built-in microphone through the selector, each node set.
func TestInputPath(t *testing.T) {
	f := newFakeHDA(micGraph())
	c, err := NewController(f, f.page)
	if err != nil {
		t.Fatal(err)
	}
	codec, err := ReadCodec(c, 0)
	if err != nil {
		t.Fatal(err)
	}
	p, err := codec.InputPath(nil)
	if err != nil || !slices.Equal(p.Nodes, []int{6, 10, 9}) || !slices.Equal(p.Index, []int{0, 1}) {
		t.Fatalf("%+v %v", p, err)
	}
	if s := codec.InputString(p); s != "pin 9 (built-in microphone) -> adc 6" {
		t.Errorf("%q", s)
	}
	if err := codec.SetUpInput(c, p, captureTag, 0x11); err != nil {
		t.Fatal(err)
	}
	for nid, want := range map[int][]uint32{
		6:  {verbSetPower, verbSetAmp | ampInLR | 0x1f, verbSetStream | captureTag<<4, verbSetFormat | 0x11},
		10: {verbSetPower, verbSetSelect | 1},
		9:  {verbSetPower, verbSetPinCtl | pinCtlIn | pinVref80, verbSetAmp | ampInLR | 2},
	} {
		got := slices.DeleteFunc(f.sent(nid), func(v uint32) bool { return v>>16 == 0xF })
		if !slices.Equal(got, want) {
			t.Errorf("node %d got %#x, want %#x", nid, got, want)
		}
	}
	if _, _, plain, _ := start(t); true {
		if _, err := plain.InputPath(nil); err == nil {
			t.Error("an input path on a codec without input pins")
		}
	}
}

// The pages come in order, over the ring's end, only while somebody listens.
func TestCaptureStream(t *testing.T) {
	f := newFakeHDA(micGraph())
	c, _ := NewController(f, f.page)
	codec, _ := ReadCodec(c, 0)
	p, _ := codec.InputPath(nil)
	rec, err := NewCapture(c, codec, p, f.page)
	if err != nil {
		t.Fatal(err)
	}
	var in sound.Input = rec
	if f.running(streamBase) {
		t.Fatal("records with nobody listening")
	}
	var got []byte
	if hz, err := in.Start(func(b []byte) { got = append(got, b[0]) }); hz != 48000 || err != nil {
		t.Fatal(hz, err)
	}
	var want []byte
	for page, n := 0, 0; n < 80; n += 2 { // two pages an interrupt
		for range 2 {
			rec.bufs[page%Buffers][0] = byte(page)
			want = append(want, byte(page))
			page++
		}
		f.play(streamBase, inputIndex, 2)
		if !rec.Interrupt() {
			t.Fatal("the interrupt was not claimed")
		}
		f.ack(inputIndex)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("got  %d\nwant %d", got, want)
	}
	in.Stop()
	f.play(streamBase, inputIndex, 1)
	if rec.Interrupt(); f.running(streamBase) || len(got) != len(want) {
		t.Error("recorded after Stop")
	}
	if !slices.Equal(f.stops, []uint32{captureTag}) {
		t.Errorf("stops named streams %v", f.stops)
	}
	if (*Capture)(nil).Interrupt() {
		t.Error("a controller with no microphone claimed an interrupt")
	}
}
