// call.js - the page of make call-smoke (W60-S05): a call as Slack, Teams
// and Meet make one, WebRTC with Opus. First both ends are in this page: a
// tone goes through ICE, DTLS and SRTP and is measured as it comes out.
// Then the microphone is asked for and sent to the host's peer
// (tests/smoke/call_peer.py), whose 700 Hz plays here. The microphone comes
// as it is: the browser's echo and noise filters would take a steady tone
// for noise.
'use strict';
const CALL_MS = 20000;
const plain = { echoCancellation: false, noiseSuppression: false, autoGainControl: false };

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

async function loopback() {
  const ctx = new AudioContext();
  const osc = new OscillatorNode(ctx, { frequency: 600 });
  const to = new MediaStreamAudioDestinationNode(ctx);
  osc.connect(new GainNode(ctx, { gain: 0.3 })).connect(to);
  osc.start();
  const near = new RTCPeerConnection(), far = new RTCPeerConnection();
  near.addTrack(to.stream.getTracks()[0], to.stream);
  const track = once(far, 'track');
  await far.setRemoteDescription(await described(near, () => near.createOffer()));
  await near.setRemoteDescription(await described(far, () => far.createAnswer()));
  await Promise.all([connected(near), connected(far)]);
  const got = await pitch(ctx, (await track).streams[0], 3000);
  near.close();
  far.close();
  await ctx.close();
  must(Math.abs(got.hz - 600) < 12 && got.db > -50, `heard ${got.hz} Hz at ${got.db} dB`);
  return `${got.hz} Hz at ${got.db} dB`;
}

async function microphone() {
  const stream = await navigator.mediaDevices.getUserMedia({ audio: plain });
  const ctx = new AudioContext();
  const got = await pitch(ctx, stream, 3000);
  await ctx.close();
  mic = stream;
  must(Math.abs(got.hz - 523) < 12, `heard ${got.hz} Hz at ${got.db} dB`);
  return `${got.hz} Hz at ${got.db} dB from "${stream.getTracks()[0].label}"`;
}
let mic = null;

// What the call's own numbers say.
async function numbers(pc) {
  const all = [...(await pc.getStats()).values()];
  const inbound = all.find((s) => s.type === 'inbound-rtp' && s.kind === 'audio');
  const pair = all.find((s) => s.type === 'candidate-pair' && s.nominated);
  const remote = all.find((s) => s.type === 'remote-inbound-rtp');
  const codec = inbound && all.find((s) => s.id === inbound.codecId);
  must(inbound && pair, 'no numbers of a call');
  const held = Math.round(1000 * inbound.jitterBufferDelay / inbound.jitterBufferEmittedCount);
  const total = inbound.packetsReceived + inbound.packetsLost;
  const info = `${codec && codec.mimeType}, ${inbound.packetsReceived} packets, ${inbound.packetsLost} lost, ` +
    `${held} ms held, round trip ${remote ? Math.round(1000 * remote.roundTripTime) : '?'} ms, ` +
    `${inbound.concealedSamples} of ${inbound.totalSamplesReceived} samples made up`;
  must(inbound.packetsReceived > CALL_MS / 20 * 0.9 && inbound.packetsLost < total / 50, info);
  return info;
}

async function call() {
  const pc = new RTCPeerConnection();
  mic.getTracks().forEach((t) => pc.addTrack(t, mic));
  const answered = new Promise((yes) => { link.message = (m) => { if (m.t === 'signal' && m.sdp) yes(m.sdp); }; });
  const track = once(pc, 'track');
  link.send({ t: 'signal', sdp: (await described(pc, () => pc.createOffer())).sdp });
  await pc.setRemoteDescription({ type: 'answer', sdp: await answered });
  await connected(pc);
  $('far').srcObject = (await track).streams[0];
  await $('far').play();
  stage('in a call');
  await sleep(CALL_MS + 1000);
  const info = await numbers(pc);
  link.send({ t: 'signal', bye: true });
  pc.close();
  mic.getTracks().forEach((t) => t.stop());
  return info;
}

(async () => {
  link.open();
  await trial('loopback', loopback, 40000);
  await trial('microphone', microphone, 40000);
  await trial('call', call, CALL_MS + 40000);
  stage('call done');
})();
