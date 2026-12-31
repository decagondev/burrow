// chat.js - the chat page of make chat-smoke (W60-S01). It asks of the
// browser what Slack's page does and tells the server what it found
// (tests/smoke/chat-server.py prints each check). The window's title says
// how far it is, which the smoke's session waits for: "chat ready" when the
// checks that need nobody are done, "chat answered", "chat back" after the
// server cut the connection and the page returned by itself, "chat file
// sent". F8 opens the file dialog.
'use strict';
let last = 0, db;

// Kept messages (IndexedDB).
const asked = (r) => new Promise((yes, no) => { r.onsuccess = () => yes(r.result); r.onerror = () => no(r.error); });
async function openKept() {
  const r = indexedDB.open('chat', 1);
  r.onupgradeneeded = () => r.result.createObjectStore('messages', { keyPath: 'n' });
  db = await asked(r);
  const old = await asked(db.transaction('messages').objectStore('messages').getAll());
  for (const m of old) { line('msg', m.who, m.text); last = Math.max(last, m.n); }
  return old.length;
}
const keep = (m) => asked(db.transaction('messages', 'readwrite').objectStore('messages').put(m));

link.last = () => last;
link.up = (on) => { $('up').className = on ? 'on' : ''; };
link.message = async (m) => {
  if (m.t !== 'msg') return;
  last = m.n;
  line('msg', m.who, m.text);
  await keep(m);
  if (m.who !== 'host') return;
  if (link.cuts === 0) stage('chat answered');
  else { check('back', true, 'after ' + link.cuts + ' cut'); stage('chat back'); }
};

// Emoji: a glyph from a colour font has pixels that are not grey.
function emoji() {
  const c = document.createElement('canvas');
  c.width = c.height = 64;
  const g = c.getContext('2d', { willReadFrequently: true });
  g.font = '48px sans-serif';
  g.fillText('\u{1F600}', 4, 50);
  const p = g.getImageData(0, 0, 64, 64).data;
  let coloured = 0;
  for (let i = 0; i < p.length; i += 4) if (p[i + 3] > 128 && Math.abs(p[i] - p[i + 2]) > 40) coloured++;
  must(coloured > 200, 'only ' + coloured + ' coloured pixels');
  return coloured + ' coloured pixels';
}

// WebAssembly compiled in a worker, as the calls' codecs and filters are.
async function wasm() {
  const add = [0, 97, 115, 109, 1, 0, 0, 0, 1, 7, 1, 96, 2, 127, 127, 1, 127, 3, 2, 1, 0, 7, 7, 1, 3, 97, 100, 100, 0, 0, 10, 9, 1, 7, 0, 32, 0, 32, 1, 106, 11];
  const src = `onmessage = async (e) => { const w = await WebAssembly.instantiate(new Uint8Array(e.data));
    let s = 0; for (let i = 0; i < 1000000; i++) s = w.instance.exports.add(s, i); postMessage(s); }`;
  const w = new Worker(URL.createObjectURL(new Blob([src], { type: 'text/javascript' })));
  const got = await new Promise((yes, no) => { w.onmessage = (e) => yes(e.data); w.onerror = no; w.postMessage(add); });
  must(got === (499999500000 | 0), 'the sum is ' + got);
  return 'a million calls';
}

async function worker() {
  await navigator.serviceWorker.register('/sw.js');
  await navigator.serviceWorker.ready;
  if (!navigator.serviceWorker.controller) {
    await new Promise((yes) => navigator.serviceWorker.addEventListener('controllerchange', yes, { once: true }));
  }
  const t = await (await fetch('/from-the-worker')).text();
  must(t === 'the worker', 'the answer was ' + t);
}

function notification() {
  must(Notification.permission === 'granted', 'permission ' + Notification.permission);
  return new Promise((yes, no) => {
    const n = new Notification('Burrow chat', { body: 'A message for you', tag: 'chat' });
    n.onshow = () => yes('shown');
    n.onerror = () => no(new Error('not shown'));
  });
}

const hex = (b) => [...new Uint8Array(b)].map((x) => x.toString(16).padStart(2, '0')).join('');
async function sendFile(f) {
  const data = await f.arrayBuffer();
  const mine = hex(await crypto.subtle.digest('SHA-256', data));
  const r = await (await fetch('/upload', { method: 'POST', body: data })).json();
  must(r.sha256 === mine, 'the server has another file');
  const back = await (await fetch(r.url)).arrayBuffer();
  must(hex(await crypto.subtle.digest('SHA-256', back)) === mine, 'another file came back');
  return f.name + ' ' + f.size;
}

$('box').addEventListener('keydown', (e) => {
  if (e.key !== 'Enter' || !$('box').value) return;
  link.send({ t: 'say', text: $('box').value });
  $('box').value = '';
});
$('box').addEventListener('paste', (e) => check('paste', e.clipboardData.getData('text') !== '', e.clipboardData.getData('text')));
addEventListener('keydown', (e) => { if (e.key === 'F8') { e.preventDefault(); $('file').click(); } });
$('file').addEventListener('change', async () => {
  await trial('file', () => sendFile($('file').files[0]));
  $('box').focus();
  stage('chat file sent');
});

(async () => {
  let had = -1;
  await trial('kept', async () => { had = await openKept(); return had + ' messages'; });
  link.open();
  check('secure', isSecureContext);
  await trial('emoji', async () => emoji());
  await trial('wasm', wasm);
  await trial('worker', worker);
  await trial('notification', notification);
  stage(had > 0 ? 'chat again' : 'chat ready');
})();
