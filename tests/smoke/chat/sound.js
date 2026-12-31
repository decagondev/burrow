// sound.js - the page of make browser-sound-smoke (W60-S03): what Firefox
// plays on Burrow, for tests/smoke/checkwav.py to hear in QEMU's recording.
// An <audio> element plays the host's tone.wav (440 Hz, then 880 Hz);
// WebAudio plays 550 Hz while the session's own program plays 330 Hz under
// it; a clip made here (a green canvas and 700 Hz, coded by MediaRecorder
// as VP8 and Opus, what calls use) plays in the <video>.
'use strict';
const ended = (el) => new Promise((yes, no) => { el.onended = yes; el.onerror = () => no(el.error.message); });

async function audioElement() {
  const a = new Audio('/tone.wav');
  const end = ended(a);
  const t = performance.now();
  await a.play();
  await end;
  const ms = Math.round(performance.now() - t);
  must(ms > 1400 && ms < 4000, 'a tone of 1500 ms took ' + ms);
  return ms + ' ms';
}

async function webAudio() {
  const ctx = new AudioContext();
  const osc = new OscillatorNode(ctx, { frequency: 550 });
  osc.connect(new GainNode(ctx, { gain: 0.35 })).connect(ctx.destination);
  osc.start();
  stage('sound over another');
  while (ctx.currentTime < 0.1) await sleep(20); // its start may take half a second on one CPU
  const from = performance.now(), had = ctx.currentTime;
  await sleep(5000);
  const ran = (ctx.currentTime - had) * 1000 / (performance.now() - from);
  osc.stop();
  const info = `${ctx.sampleRate} Hz, latency ${Math.round((ctx.baseLatency + ctx.outputLatency) * 1000)} ms, clock at ${ran.toFixed(2)}`;
  must(ran > 0.9 && ran < 1.1, info);
  await ctx.close();
  return info;
}

// A clip of two seconds: green, with 700 Hz.
async function makeClip() {
  const c = document.createElement('canvas');
  c.width = 320;
  c.height = 240;
  const g = c.getContext('2d');
  const draw = setInterval(() => { g.fillStyle = '#20c040'; g.fillRect(0, 0, 320, 240); }, 40);
  const ctx = new AudioContext();
  const osc = new OscillatorNode(ctx, { frequency: 700 });
  const to = new MediaStreamAudioDestinationNode(ctx);
  osc.connect(new GainNode(ctx, { gain: 0.35 })).connect(to);
  osc.start();
  const rec = new MediaRecorder(new MediaStream([...c.captureStream(25).getTracks(), ...to.stream.getTracks()]),
    { mimeType: 'video/webm; codecs="vp8, opus"' });
  const parts = [];
  rec.ondataavailable = (e) => parts.push(e.data);
  const done = new Promise((yes) => { rec.onstop = yes; });
  rec.start();
  await sleep(2500);
  rec.stop();
  await done;
  clearInterval(draw);
  await ctx.close();
  return new Blob(parts, { type: 'video/webm' });
}

async function clip() {
  const blob = await makeClip();
  const v = $('video');
  v.src = URL.createObjectURL(blob);
  const end = ended(v);
  await v.play();
  await sleep(1000);
  const c = document.createElement('canvas');
  const g = c.getContext('2d');
  g.drawImage(v, 0, 0, 16, 16);
  const [r, gr, b] = g.getImageData(8, 8, 1, 1).data;
  must(gr > 150 && r < 80 && b < 110, `the picture is ${r},${gr},${b}`);
  await end;
  return `${blob.size} bytes, picture ${r},${gr},${b}`;
}

(async () => {
  link.open();
  await trial('audio', audioElement);
  await sleep(500);
  await trial('webaudio', webAudio);
  await sleep(500);
  await trial('clip', clip, 40000);
  stage('sound done');
})();
