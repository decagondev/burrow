// calls.js - the page of the M60 demo (W60-S10): a chat whose other end
// calls. "on my way" is typed and answered, then it rings: a notification,
// and F9 takes the call with the camera and the microphone there are at that
// moment. F8 shows the screen for a while. The headset is pulled out in the
// call (tests/smoke/keys/alpine-calls.keys), F2 hangs up. The title says how
// far it is; the peer's checks are part_check's.
'use strict';
const TALK_MS = 15000;
const plain = { echoCancellation: false, noiseSuppression: false, autoGainControl: false };
let ring;
const rings = new Promise((yes) => { ring = yes; });

link.message = (m) => {
  if (m.t === 'msg') line('msg', m.who, m.text);
  else if (m.ring) ring();
  else signals(m);
};
$('box').addEventListener('keydown', (e) => {
  if (e.key !== 'Enter') return;
  link.send({ t: 'say', text: $('box').value });
  $('box').value = '';
});

async function take() {
  new Notification('Burrow chat', { body: 'The host is calling: F9 takes it' });
  const pressed = key('F9');
  stage('the host is calling');
  await pressed;
  const own = await navigator.mediaDevices.getUserMedia({ video: { width: 640, height: 480 }, audio: plain });
  await show('own', own);
  const sight = await dial(own);
  stage('in the call');
  await sleep(TALK_MS);
  check('take', true, `${own.getVideoTracks()[0].label}, the peer saw ${sight.size}`);
  return own;
}

// Its pictures and sound still come after the headset is gone.
async function goOn() {
  const pressed = key('F2');
  stage('pull it out');
  await pressed;
  const before = await stat(pc, 'inbound-rtp', 'audio');
  await sleep(TALK_MS);
  const after = await stat(pc, 'inbound-rtp', 'audio');
  const n = after.packetsReceived - before.packetsReceived;
  must(pc.connectionState === 'connected' && n > TALK_MS / 20 * 0.9, `${n} packets, ${pc.connectionState}`);
  return `${n} packets of sound in ${TALK_MS / 1000} s without the headset`;
}

(async () => {
  link.open();
  stage('calls ready');
  await rings;
  const own = await take();
  await trial('screen', () => share('F8', 'screen', sender, own), 120000);
  await trial('goes-on', goOn, 120000);
  link.send({ t: 'signal', bye: true });
  pc.close();
  own.getTracks().forEach((t) => t.stop());
  stage('the call is over');
})();
