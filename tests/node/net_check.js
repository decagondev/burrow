// net_check.js - Node on Burrow's network (W31-S04, make node-net-smoke):
// http and https from the host's servers (tests/smoke/net-smoke.sh: an
// http.server and a TLS server whose certificate, for "host", is its own
// test CA), TLS refusals (another name, an unknown CA), fetch (undici) over
// http and, in a child with NODE_EXTRA_CA_CERTS, over https, a net echo
// server with many clients at once over TCP and over a Unix socket, and
// names through dns.lookup (getaddrinfo: /etc/hosts) and dns.resolve4
// (c-ares: /etc/resolv.conf). Prints "nodenet: <check> ok" per check and
// exits 1 at the first that fails. Never needs the internet: the DNS
// checks only ask that a name under .invalid fails cleanly. Writes only
// /tmp/nodenet-*. Docs: docs/04-plan/waves/WAVE-31-node.md.
// Usage: node net_check.js <http-port> <tls-port> <md5 of big.bin>
'use strict';
const cp = require('node:child_process');
const crypto = require('node:crypto');
const dns = require('node:dns');
const fs = require('node:fs');
const http = require('node:http');
const https = require('node:https');
const net = require('node:net');
const tls = require('node:tls');

const CLIENTS = 64;
const MESSAGE_BYTES = 4096;
const DNS_LIMIT_MS = 30000;
const [port, tlsPort, md5] = process.argv.slice(2);
const CA = '/tmp/nodenet-ca.pem';

function check(name, cond, detail = '') {
  if (!cond) {
    console.log(`nodenet: ${name} FAILED ${detail}`);
    process.exit(1);
  }
  console.log(`nodenet: ${name} ok`);
}

// get is the body of url (http or https), or the error that stopped it.
function get(url, opts = {}) {
  const mod = url.startsWith('https:') ? https : http;
  return new Promise((resolve) => {
    const req = mod.get(url, { timeout: 30000, ...opts }, (res) => {
      const parts = [];
      res.on('data', (b) => parts.push(b));
      res.on('end', () => resolve(Buffer.concat(parts)));
    });
    req.on('error', (err) => resolve(err));
    req.on('timeout', () => req.destroy(new Error('timeout')));
  });
}

const hash = (b) => crypto.createHash('md5').update(b).digest('hex');
const hello = 'burrow fetched this from the host\n';

async function httpAndTLS() {
  const h = await get(`http://host:${port}/hello.txt`);
  check('http', String(h) === hello, String(h));
  check('http big file', hash(await get(`http://host:${port}/big.bin`)) === md5);
  check('default roots', tls.rootCertificates.length > 100, String(tls.rootCertificates.length));
  fs.writeFileSync(CA, await get(`http://host:${port}/ca.pem`));
  const ca = fs.readFileSync(CA);
  check('https', String(await get(`https://host:${tlsPort}/hello.txt`, { ca })) === hello);
  check('https big file', hash(await get(`https://host:${tlsPort}/big.bin`, { ca })) === md5);
  const other = await get(`https://10.0.2.2:${tlsPort}/hello.txt`, { ca });
  check('another name refused', other.code === 'ERR_TLS_CERT_ALTNAME_INVALID', String(other.code || 'accepted'));
  const unknown = await get(`https://host:${tlsPort}/hello.txt`);
  check('unknown ca refused', unknown instanceof Error && /CERT|SIGNATURE|ISSUER/.test(unknown.code), String(unknown.code || 'accepted'));
}

// fetch: undici over http here; over https in a child, which reads
// NODE_EXTRA_CA_CERTS at start-up as a user's environment would give it.
async function fetches() {
  const r = await fetch(`http://host:${port}/hello.txt`);
  check('fetch http', r.status === 200 && (await r.text()) === hello);
  const script = `fetch(process.argv[1]).then((r) => r.text()).then((t) => console.log('body', JSON.stringify(t)),
    (e) => console.log('refused', (e.cause && e.cause.code) || e.message))`;
  const run = (url) => cp.execFileSync(process.execPath, ['-e', script, url],
    { env: { ...process.env, NODE_EXTRA_CA_CERTS: CA }, encoding: 'utf8' }).trim();
  const good = run(`https://host:${tlsPort}/hello.txt`);
  check('fetch https with NODE_EXTRA_CA_CERTS', good === `body ${JSON.stringify(hello)}`, good);
  const bad = run(`https://10.0.2.2:${tlsPort}/hello.txt`);
  check('fetch another name refused', bad === 'refused ERR_TLS_CERT_ALTNAME_INVALID', bad);
}

// clients connects CLIENTS sockets at once, each sending its own block and
// reading it back; it is how many came back whole.
function clients(connect) {
  const one = (i) => new Promise((resolve) => {
    const msg = Buffer.alloc(MESSAGE_BYTES, i % 256);
    const parts = [];
    let got = 0;
    const s = connect();
    s.on('connect', () => s.write(msg));
    s.on('data', (b) => {
      parts.push(b);
      got += b.length;
      if (got >= msg.length) s.end();
    });
    s.on('close', () => resolve(Buffer.concat(parts).equals(msg)));
    s.on('error', () => resolve(false));
  });
  return Promise.all([...Array(CLIENTS).keys()].map(one)).then((r) => r.filter(Boolean).length);
}

function echoServer(listenArg) {
  return new Promise((resolve) => {
    const srv = net.createServer((s) => s.pipe(s));
    srv.listen(listenArg, () => resolve(srv));
  });
}

async function echoServers() {
  const tcp = await echoServer({ host: '127.0.0.1', port: 0 });
  const good = await clients(() => net.connect(tcp.address().port, '127.0.0.1'));
  check(`net tcp ${CLIENTS} clients`, good === CLIENTS, `${good} echoed`);
  const path = '/tmp/nodenet.sock';
  fs.rmSync(path, { force: true });
  const unix = await echoServer(path);
  const ugood = await clients(() => net.connect(path));
  check(`net unix ${CLIENTS} clients`, ugood === CLIENTS, `${ugood} echoed`);
  tcp.close();
  unix.close();
}

// fails says how a lookup of a name that cannot exist ended, and how fast.
async function fails(lookup) {
  const start = Date.now();
  try {
    await lookup('burrow-check.invalid');
    return { answered: true, ms: Date.now() - start };
  } catch (e) {
    return { answered: false, code: e.code, ms: Date.now() - start };
  }
}

async function names() {
  const host = await dns.promises.lookup('host', { family: 4, all: true });
  check('lookup hosts', host.map((a) => a.address).join() === '10.0.2.2', JSON.stringify(host));
  const local = await dns.promises.lookup('localhost', { family: 4 });
  check('lookup localhost', local.address === '127.0.0.1', JSON.stringify(local));
  check('resolver', dns.getServers().join() === '10.0.2.3', dns.getServers().join());
  const viaLibc = await fails((n) => dns.promises.lookup(n));
  check('lookup dns', !viaLibc.answered && viaLibc.ms < DNS_LIMIT_MS, JSON.stringify(viaLibc));
  const viaCares = await fails((n) => dns.promises.resolve4(n));
  check('resolve4 dns', !viaCares.answered && viaCares.code === 'ENOTFOUND' && viaCares.ms < DNS_LIMIT_MS,
    JSON.stringify(viaCares));
}

(async () => {
  await httpAndTLS();
  await fetches();
  await echoServers();
  await names();
  console.log('nodenet: all ok');
})();
