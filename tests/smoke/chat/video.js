// video.js - the page of make video-call-smoke (W60-S08): a video call as
// Slack, Teams and Meet make one. The camera is opened and its picture
// looked at here; it goes to the host's peer (tests/smoke/call_peer.py)
// with the microphone, while the peer's own moving picture plays here; then
// S gives the peer the screen in the camera's place, and W one window, each
// chosen in Firefox's own dialog (tests/smoke/keys/alpine-video.keys). The
// peer says what it sees ({"t":"signal","sees":...}).
'use strict';
const CALL_MS = 25000, DIALOG_MS = 120000;
const SIZE = { width: 640, height: 480 };
// webcam.py's bars: white, yellow, cyan, green, magenta, red, blue, black
const BARS = [[1, 1, 1], [1, 1, 0], [0, 1, 1], [0, 1, 0], [1, 0, 1], [1, 0, 0], [0, 0, 1], [0, 0, 0]];
let own = null;

// The pictures a second a video element shows.
async function rate(video, ms) {
  let n = 0, on = true;
  const count = () => { n++; if (on) video.requestVideoFrameCallback(count); };
  video.requestVideoFrameCallback(count);
  await sleep(ms);
  on = false;
  return Math.round(10000 * n / ms) / 10;
}

// The colours of eight places across a video element's picture.
function colours(video) {
  const c = new OffscreenCanvas(video.videoWidth, video.videoHeight).getContext('2d');
  c.drawImage(video, 0, 0);
  return BARS.map((_, i) => [...c.getImageData((i + 0.5) * video.videoWidth / 8, video.videoHeight / 4, 1, 1).data].slice(0, 3));
}

async function camera() {
  const audio = { echoCancellation: false, noiseSuppression: false, autoGainControl: false };
  own = await navigator.mediaDevices.getUserMedia({ video: SIZE, audio });
  await show('own', own);
  const ctx = new AudioContext(), mic = await pitch(ctx, own, 2000);
  await ctx.close();
  const fps = await rate($('own'), 5000);
  const seen = colours($('own'));
  const info = `${$('own').videoWidth}x${$('own').videoHeight}, ${fps} a second from "${own.getVideoTracks()[0].label}", ` +
    `${mic.hz} Hz at ${mic.db} dB from "${own.getAudioTracks()[0].label}"`;
  must(seen.every((rgb, i) => rgb.every((v, k) => (v > 128) === !!BARS[i][k])), `${info}: not the bars: ${seen.join(' ')}`);
  must($('own').videoWidth === SIZE.width && fps >= 5, info);
  return info;
}

async function call() {
  link.message = signals;
  const sight = await dial(own);
  stage('in a video call');
  const out0 = await stat(pc, 'outbound-rtp', 'video'), in0 = await stat(pc, 'inbound-rtp', 'video');
  await sleep(CALL_MS);
  const out = await stat(pc, 'outbound-rtp', 'video'), inn = await stat(pc, 'inbound-rtp', 'video');
  const sent = (out.framesEncoded - out0.framesEncoded) * 1000 / CALL_MS, got = (inn.framesDecoded - in0.framesDecoded) * 1000 / CALL_MS;
  const info = `sent ${out.frameWidth}x${out.frameHeight} at ${sent.toFixed(1)} a second, ` +
    `got ${$('far').videoWidth}x${$('far').videoHeight} at ${got.toFixed(1)}, ${inn.packetsLost} lost; the peer saw ${sight.size}`;
  must(sent >= 5 && got >= 5, info);
  return info;
}

(async () => {
  link.open();
  await trial('camera', camera, 60000);
  await trial('video-call', call, CALL_MS + 60000);
  await trial('screen', () => share('s', 'screen', sender, own), DIALOG_MS);
  await trial('window', () => share('w', 'window', sender, own), DIALOG_MS);
  link.send({ t: 'signal', bye: true });
  if (pc) pc.close();
  if (own) own.getTracks().forEach((t) => t.stop());
  stage('video done');
})();
