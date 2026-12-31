// rtc.js - what W60's pages with a call share (call.js, video.js): waiting
// for an event and for a connection, an offer or an answer that is whole
// before it is sent, what the host's peer says it sees, and a screen shown
// in the camera's place.
'use strict';
const once = (el, event) => new Promise((yes) => { el.addEventListener(event, yes, { once: true }); });

async function connected(pc) {
  while (pc.connectionState !== 'connected') {
    must(pc.connectionState !== 'failed', 'the connection failed');
    await once(pc, 'connectionstatechange');
  }
}

// An offer or an answer with every address in it.
async function described(pc, make) {
  await pc.setLocalDescription(await make());
  while (pc.iceGatheringState !== 'complete') await once(pc, 'icegatheringstatechange');
  return pc.localDescription;
}

// The peer's sights and its answer, each kept until somebody asks.
const said = {}, asked = {};
function signals(m) {
  if (m.t !== 'signal') return;
  const key = m.sees || 'answer';
  if (asked[key]) asked[key](m);
  else said[key] = m;
}
const hears = (key) => new Promise((yes) => { if (said[key]) yes(said[key]); else asked[key] = yes; });

// A stream in a video element.
async function show(id, stream) {
  $(id).srcObject = stream;
  await $(id).play();
}

// The strongest frequency of a stream, over ms.
async function pitch(ctx, stream, ms) {
  const a = new AnalyserNode(ctx, { fftSize: 8192 });
  new MediaStreamAudioSourceNode(ctx, { mediaStream: stream }).connect(a);
  await sleep(ms);
  const bins = new Float32Array(a.frequencyBinCount);
  a.getFloatFrequencyData(bins);
  const top = bins.reduce((best, v, i) => (v > bins[best] ? i : best), 0);
  return { hz: Math.round(top * ctx.sampleRate / a.fftSize), db: Math.round(bins[top]) };
}

// A video call to the host's peer: own goes to it, what it sends plays in
// #far. Done when the peer sees the camera.
let pc = null, sender = null;
async function dial(own) {
  pc = new RTCPeerConnection();
  own.getTracks().forEach((t) => { const s = pc.addTrack(t, own); if (t.kind === 'video') sender = s; });
  const far = new MediaStream();
  pc.ontrack = (e) => far.addTrack(e.track);
  link.send({ t: 'signal', sdp: (await described(pc, () => pc.createOffer())).sdp });
  await pc.setRemoteDescription({ type: 'answer', sdp: (await hears('answer')).sdp });
  await connected(pc);
  await show('far', far);
  return hears('camera');
}

// One of a connection's own numbers.
async function stat(pc, type, kind) {
  return [...(await pc.getStats()).values()].find((s) => s.type === type && s.kind === kind);
}

const key = (k) => new Promise((yes) => {
  const f = (e) => { if (e.key === k) { removeEventListener('keydown', f); yes(); } };
  addEventListener('keydown', f);
});

// What is chosen in the dialog goes in the camera's place.
const SHARE_MS = 10000;
async function share(k, what, sender, own) {
  const pressed = key(k);
  stage(`press ${k}`);
  await pressed;
  const shown = await navigator.mediaDevices.getDisplayMedia({ video: true });
  stage(`showing the ${what}`);
  const track = shown.getVideoTracks()[0];
  await sender.replaceTrack(track);
  await show('own', shown);
  const sight = await hears(what);
  await sleep(SHARE_MS);
  await sender.replaceTrack(own.getVideoTracks()[0]);
  track.stop();
  await show('own', own);
  return `the peer saw ${sight.size} of "${track.label}"`;
}
