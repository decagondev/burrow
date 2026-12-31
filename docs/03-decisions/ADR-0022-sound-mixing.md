# ADR-0022: The kernel mixes the programs' sound

- **Status:** Accepted
- **Date:** 2026-12-31
- **Wave:** W60

## Context
Since W22 `/dev/dsp` has had one opener at a time, and what it writes goes to the card at the program's own rate. A call beside music, or a page beside a player, needs several programs heard at once. The cards' rings hold up to 0.68 s, and a program that fills them is heard that much later: too late to talk to somebody.

## Options
1. **A sound server** (PulseAudio, PipeWire). What Linux desktops do. It needs a daemon in every session, a protocol library in every program, and real-time scheduling to be quick; Burrow's own programs speak OSS and would each need a change.
2. **ALSA's kernel interface, with `dmix`** mixing in shared memory between the programs. ALSA's PCM ioctls and their mapped status pages are a large interface, and `dmix` mixes only programs that use alsa-lib.
3. **Mixing in the kernel**, as FreeBSD's virtual channels do. OSS programs, and ALSA's through its `oss` plugin, need no change. The arithmetic runs in the kernel, on every sound played.

## Decision
Option 3 (`kernel/sound`).

- **Each open of `/dev/dsp` is a stream**: its own rate, format and buffer. The card runs at one rate, 48 kHz where it can.
- **A mixer goroutine for each card** hands it periods of 10 ms: every stream's next period brought to the card's rate by a windowed-sinc filter with one set of weights for each phase of the ratio, added, levelled by `/dev/mixer`, and kept below full scale by a limiter that turns the whole mix down at once and lets go slowly.
- **One program at the card's rate comes out bit for bit** as it wrote it.
- **The card's queue is short and learns.** It starts at 40 ms and doubles, up to 160 ms, when the card ran dry while programs had something to say. It is short again once nobody has the device open.
- **What a program's buffer holds is its own affair.** `SNDCTL_DSP_SETFRAGMENT` now counts, but never below 100 ms: under a busy CPU a shorter one breaks up.
- A program that stops for less than 0.3 s gets silence, not a stopped card.
- **A program that is late gets a cushion.** While the card has more than its last period to play, the mixer waits for a program that has not written yet, so its lateness costs nobody anything. When it did have a gap, it plays on once it is 20 ms ahead, and twice that the next time, up to 160 ms: one gap, where it would otherwise have one for every period it is late (seen in 86Box on one CPU: 40 gaps in two seconds).

## Consequences
- `open` never answers `EBUSY` for sound any more. Programs that tested for it find a second voice.
- The levels in `/dev/mixer` are heard. Until now they were only kept.
- The kernel does floating-point work for each period with sound in it, and none without.
- A sound is heard up to the program's own buffer plus the card's queue later. `SNDCTL_DSP_GETODELAY` says how much, both together.
- A recording side, a USB headset and changing cards while playing (W60-S04, S06) attach to the same mixer.

## Later
- **W60-S06: which card.** A *desk* (`kernel/sound/desk.go`) stands between `/dev/dsp` and the cards. The mixer and the microphone keep their streams and listeners and are given another card: the one plugged in last plays, a headset's microphone comes before a webcam's, and the built-in card is what they go back to. A daemon that asks the user would be Linux's way; here plugging something in is the answer. With no built-in card a silent one keeps programs going when the headset is pulled out.
