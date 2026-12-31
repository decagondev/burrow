package sound

import "testing"

// BUG-0337: PulseAudio's module-oss, with its sink already playing, starts
// its source by polling for input. Linux starts the recording then; Burrow
// waited for a read, and Firefox heard silence.
func TestBUG0337PollForInputStartsRecording(t *testing.T) {
	in := &fakeMic{rate: 48000}
	h := recorder(t, in, NewMic(in), AFMT_S16_LE, 2, 48000)
	_, wait := h.Poll()
	if in.on() {
		t.Fatal("looking alone started the recording")
	}
	h.WaitInput(1)
	h.WaitInput(-1)
	if !in.on() {
		t.Fatal("a poll for input did not start the recording")
	}
	in.hear([]int16{1, 2})
	select {
	case <-wait:
	default:
		t.Error("the poller was not woken")
	}
	ioctlInt(t, h, SNDCTL_DSP_SETTRIGGER, enableOutput)
	h.WaitInput(1)
	if in.on() {
		t.Error("a poll turned on what the trigger has off")
	}
}

// BUG-0339: a program that goes by GETIPTR and was a whole buffer behind saw
// nothing waiting while poll said there was, and went round without rest.
func TestBUG0339ReaderAWholeBufferBehind(t *testing.T) {
	in := &fakeMic{rate: 48000}
	h := recorder(t, in, NewMic(in), AFMT_S16_LE, 2, 48000)
	ioctlInt(t, h, SNDCTL_DSP_SETFRAGMENT, 4<<16|10) // 4 of 256 frames
	const ring = 1024
	ioctlInt(t, h, SNDCTL_DSP_SETTRIGGER, enableInput)
	in.hear(sine(440, 48000, ring, 0))
	if got := h.lapped() % ring; got != 0 {
		t.Errorf("the pointer is at %d, want 0", got)
	}
	if rev, _ := h.Poll(); rev&pollIn != 0 {
		t.Error("the pointer shows nothing to read, and poll says there is")
	}
	in.hear(sine(440, 48000, 100, 0))
	if got, waiting := h.lapped()%ring, 0; got != 100 {
		t.Errorf("the pointer is at %d, want 100", got)
	} else if waiting, _ = h.inputs(); waiting != 100 {
		t.Errorf("%d frames wait, want 100", waiting)
	}
}
