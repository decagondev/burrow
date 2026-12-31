// report.js - what W60's test pages share: the WebSocket to
// tests/smoke/chat-server.py, kept open and opened again when it is cut,
// and the checks a page tells it about. The window's title says how far the
// page is (stage), which the smoke's session waits for.
'use strict';
const $ = (id) => document.getElementById(id);
const TRIAL_MS = 20000;
const link = {
  ws: null, cuts: 0, waiting: [], // what is said while the connection is down
  last: () => 0, // the newest message this page has
  message: () => {}, // called with each message
  up: () => {}, // called with true and false
  open() {
    const ws = this.ws = new WebSocket('wss://' + location.host + '/ws');
    ws.onopen = () => {
      this.up(true);
      ws.send(JSON.stringify({ t: 'join', last: this.last() }));
      while (this.waiting.length) ws.send(JSON.stringify(this.waiting.shift()));
    };
    ws.onmessage = (e) => this.message(JSON.parse(e.data));
    ws.onclose = () => { this.up(false); this.cuts++; setTimeout(() => this.open(), 500); };
  },
  send(m) {
    if (this.ws && this.ws.readyState === WebSocket.OPEN) this.ws.send(JSON.stringify(m));
    else this.waiting.push(m);
  },
};

const stage = (s) => { document.title = s; if ($('state')) $('state').textContent = s; };
const sleep = (ms) => new Promise((yes) => setTimeout(yes, ms));

function line(cls, who, text) {
  const d = document.createElement('div');
  d.className = cls;
  const b = document.createElement('b');
  b.textContent = who;
  d.append(b, text);
  $('log').append(d);
  d.scrollIntoView();
}

function check(name, ok, info = '') {
  line('check', (ok ? 'ok ' : 'NOT ok ') + name + ' ', String(info));
  link.send({ t: 'check', name, ok: !!ok, info: String(info) });
}

// A check that throws, or never ends, is a check that failed.
async function trial(name, f, ms = TRIAL_MS) {
  const late = new Promise((_, no) => setTimeout(() => no(new Error('nothing after ' + ms + ' ms')), ms));
  try { check(name, true, (await Promise.race([f(), late])) ?? ''); } catch (e) { check(name, false, e); }
}
const must = (ok, why) => { if (!ok) throw new Error(why); };
