// census.js - W31-S01: what a Node program asks of the kernel, one area at a
// time, so that the census (tests/regression/census-node.sh, under strace on
// the host) and Burrow (node-smoke, S02) run the same list. Each area prints
// "node: <area> ok" or throws; the last line is "node: census done".
// Areas: fs (files, directories, links, modes, streams, fs.promises),
// child_process (spawn, exec, a pipe both ways, an exit code, a signal),
// worker_threads (a pool sharing an array), net (TCP and a Unix socket on
// loopback), http (a server and a client on loopback), crypto (hashes,
// random bytes, AES, a key pair), zlib (gzip, deflate, brotli), timers and
// signals (setTimeout, setInterval, setImmediate, SIGUSR2 to itself), os.
// It must never reach outside the machine (loopback only) or leave files
// outside the directory it is given.
// Usage: node census.js <work-dir> [area...]
'use strict';
const assert = require('node:assert');
const fs = require('node:fs');
const path = require('node:path');
const os = require('node:os');

const work = process.argv[2];
if (!work) throw new Error('usage: node census.js <work-dir> [area...]');
fs.mkdirSync(work, { recursive: true });

async function areaFs() {
  const d = fs.mkdtempSync(path.join(work, 'fs-'));
  const f = path.join(d, 'a.txt');
  fs.writeFileSync(f, 'hello burrow\n', { mode: 0o640 });
  assert.strictEqual(fs.readFileSync(f, 'utf8'), 'hello burrow\n');
  assert.strictEqual(fs.statSync(f).mode & 0o777, 0o640 & ~process.umask());
  fs.appendFileSync(f, 'more\n');
  fs.symlinkSync('a.txt', path.join(d, 'link'));
  assert.strictEqual(fs.readlinkSync(path.join(d, 'link')), 'a.txt');
  fs.linkSync(f, path.join(d, 'hard'));
  assert.strictEqual(fs.statSync(f).nlink, 2);
  fs.renameSync(path.join(d, 'hard'), path.join(d, 'moved'));
  fs.chmodSync(f, 0o600);
  fs.utimesSync(f, 1000, 2000);
  assert.strictEqual(fs.statSync(f).mtimeMs, 2000 * 1000);
  fs.mkdirSync(path.join(d, 'sub/deeper'), { recursive: true });
  assert.deepStrictEqual(fs.readdirSync(d).sort(), ['a.txt', 'link', 'moved', 'sub']);
  const big = Buffer.alloc(1 << 20, 7);
  await fs.promises.writeFile(path.join(d, 'big'), big);
  const back = await fs.promises.readFile(path.join(d, 'big'));
  assert.ok(back.equals(big));
  await new Promise((resolve, reject) => {
    fs.createReadStream(path.join(d, 'big')).pipe(fs.createWriteStream(path.join(d, 'copy')))
      .on('finish', resolve).on('error', reject);
  });
  fs.copyFileSync(path.join(d, 'copy'), path.join(d, 'copy2'));
  assert.strictEqual(fs.statSync(path.join(d, 'copy2')).size, 1 << 20);
  const fd = fs.openSync(f, 'r+');
  fs.ftruncateSync(fd, 5);
  fs.fsyncSync(fd);
  fs.closeSync(fd);
  assert.strictEqual(fs.readFileSync(f, 'utf8'), 'hello');
  fs.rmSync(d, { recursive: true });
  assert.ok(!fs.existsSync(d));
}

async function areaChild() {
  const cp = require('node:child_process');
  const r = cp.spawnSync(process.execPath, ['-e', 'process.stdout.write("child " + process.argv[1])', 'x']);
  assert.strictEqual(r.stdout.toString(), 'child x');
  assert.strictEqual(cp.spawnSync(process.execPath, ['-e', 'process.exit(3)']).status, 3);
  const out = cp.execSync('echo from sh', { encoding: 'utf8' });
  assert.strictEqual(out, 'from sh\n');
  await new Promise((resolve, reject) => {
    const c = cp.spawn(process.execPath, ['-e', 'process.stdin.pipe(process.stdout)']);
    let got = '';
    c.stdout.on('data', (b) => { got += b; });
    c.on('close', (code) => (code === 0 && got === 'round trip' ? resolve() : reject(new Error(got))));
    c.stdin.end('round trip');
  });
  await new Promise((resolve, reject) => {
    const c = cp.spawn(process.execPath, ['-e', 'setInterval(() => {}, 1000)']);
    c.on('exit', (code, sig) => (sig === 'SIGTERM' ? resolve() : reject(new Error(String(sig)))));
    setTimeout(() => c.kill('SIGTERM'), 200);
  });
}

async function areaWorkers() {
  const { Worker } = require('node:worker_threads');
  const n = Math.max(2, Math.min(4, os.availableParallelism()));
  const shared = new Int32Array(new SharedArrayBuffer(4 * n));
  const src = `const { workerData: w, parentPort } = require('node:worker_threads');
    let s = 0; for (let i = 0; i < 2e6; i++) s = (s + i * w.i) | 0;
    Atomics.store(w.a, w.i, w.i + 1); parentPort.postMessage(s);`;
  const sums = await Promise.all([...Array(n).keys()].map((i) => new Promise((resolve, reject) => {
    const w = new Worker(src, { eval: true, workerData: { a: shared, i } });
    w.on('message', resolve);
    w.on('error', reject);
  })));
  assert.strictEqual(sums.length, n);
  assert.deepStrictEqual([...shared], [...Array(n).keys()].map((i) => i + 1));
}

function echoServer(net, listenArg) {
  return new Promise((resolve) => {
    const srv = net.createServer((s) => s.pipe(s));
    srv.listen(listenArg, () => resolve(srv));
  });
}

function echoOnce(net, connectArg, text) {
  return new Promise((resolve, reject) => {
    const c = net.connect(connectArg, () => c.end(text));
    let got = '';
    c.on('data', (b) => { got += b; });
    c.on('end', () => resolve(got));
    c.on('error', reject);
  });
}

async function areaNet() {
  const net = require('node:net');
  const tcp = await echoServer(net, { port: 0, host: '127.0.0.1' });
  const port = tcp.address().port;
  const got = await Promise.all([...Array(16).keys()].map((i) => echoOnce(net, { port, host: '127.0.0.1' }, `tcp ${i}`)));
  got.forEach((g, i) => assert.strictEqual(g, `tcp ${i}`));
  tcp.close();
  const sock = path.join(work, 'census.sock');
  fs.rmSync(sock, { force: true });
  const unix = await echoServer(net, sock);
  assert.strictEqual(await echoOnce(net, sock, 'unix'), 'unix');
  unix.close();
}

async function areaHttp() {
  const http = require('node:http');
  const srv = http.createServer((req, res) => {
    res.setHeader('content-type', 'text/plain');
    res.end(`${req.method} ${req.url}`);
  });
  await new Promise((resolve) => srv.listen(0, '127.0.0.1', resolve));
  const { port } = srv.address();
  for (const p of ['/a', '/b?c=d']) {
    const body = await new Promise((resolve, reject) => {
      http.get({ host: '127.0.0.1', port, path: p }, (res) => {
        let b = '';
        res.on('data', (d) => { b += d; });
        res.on('end', () => resolve(b));
      }).on('error', reject);
    });
    assert.strictEqual(body, `GET ${p}`);
  }
  // fetch's HTTP parser (undici's llhttp) is WebAssembly, which --jitless
  // turns off ("WebAssembly is not defined"): Node's limit, not Burrow's.
  if (!process.execArgv.includes('--jitless')) {
    const f = await fetch(`http://127.0.0.1:${port}/fetch`);
    assert.strictEqual(await f.text(), 'GET /fetch');
  }
  srv.close();
}

async function areaCrypto() {
  const crypto = require('node:crypto');
  assert.strictEqual(crypto.createHash('sha256').update('burrow').digest('hex').length, 64);
  assert.strictEqual(crypto.randomBytes(32).length, 32);
  const key = crypto.randomBytes(32);
  const iv = crypto.randomBytes(12);
  const c = crypto.createCipheriv('aes-256-gcm', key, iv);
  const enc = Buffer.concat([c.update('secret'), c.final()]);
  const d = crypto.createDecipheriv('aes-256-gcm', key, iv);
  d.setAuthTag(c.getAuthTag());
  assert.strictEqual(Buffer.concat([d.update(enc), d.final()]).toString(), 'secret');
  const { publicKey, privateKey } = crypto.generateKeyPairSync('ed25519');
  const sig = crypto.sign(null, Buffer.from('m'), privateKey);
  assert.ok(crypto.verify(null, Buffer.from('m'), publicKey, sig));
  const h = await crypto.subtle.digest('SHA-256', new TextEncoder().encode('x'));
  assert.strictEqual(h.byteLength, 32);
  assert.strictEqual(crypto.scryptSync('pw', 'salt', 16).length, 16);
}

async function areaZlib() {
  const zlib = require('node:zlib');
  const data = Buffer.from('burrow '.repeat(10000));
  assert.ok(zlib.gunzipSync(zlib.gzipSync(data)).equals(data));
  assert.ok(zlib.inflateSync(zlib.deflateSync(data)).equals(data));
  assert.ok(zlib.brotliDecompressSync(zlib.brotliCompressSync(data)).equals(data));
  const z = await new Promise((resolve, reject) => zlib.gzip(data, (e, r) => (e ? reject(e) : resolve(r))));
  assert.ok(zlib.gunzipSync(z).equals(data));
}

async function areaTimers() {
  const t0 = process.hrtime.bigint();
  await new Promise((r) => setTimeout(r, 50));
  assert.ok(process.hrtime.bigint() - t0 >= 45_000_000n);
  let ticks = 0;
  await new Promise((resolve) => {
    const iv = setInterval(() => { if (++ticks === 3) { clearInterval(iv); resolve(); } }, 10);
  });
  await new Promise((r) => setImmediate(r));
  // A signal listener does not keep the event loop alive (its handle is
  // unref'd), so a timer holds it open until the signal comes; 5 s is a
  // signal that never arrived.
  await new Promise((resolve, reject) => {
    const guard = setTimeout(() => reject(new Error('SIGUSR2 never arrived')), 5000);
    process.once('SIGUSR2', () => { clearTimeout(guard); resolve(); });
    process.kill(process.pid, 'SIGUSR2');
  });
  await require('node:timers/promises').setTimeout(5);
}

async function areaOs() {
  assert.ok(os.availableParallelism() >= 1);
  assert.ok(os.cpus().length >= 1);
  assert.ok(os.totalmem() > 0 && os.freemem() > 0);
  assert.ok(os.uptime() > 0);
  assert.ok(os.hostname().length > 0);
  assert.strictEqual(os.platform(), 'linux');
  assert.ok(os.userInfo().username.length > 0);
  assert.ok(os.loadavg().length === 3);
  assert.ok(Object.keys(os.networkInterfaces()).length >= 1);
}

const AREAS = {
  fs: areaFs, child_process: areaChild, worker_threads: areaWorkers, net: areaNet,
  http: areaHttp, crypto: areaCrypto, zlib: areaZlib, timers: areaTimers, os: areaOs,
};

(async () => {
  const want = process.argv.slice(3);
  for (const [name, fn] of Object.entries(AREAS)) {
    if (want.length && !want.includes(name)) continue;
    await fn();
    console.log(`node: ${name} ok`);
  }
  console.log('node: census done');
})().catch((e) => {
  console.log(`node: FAIL ${e.stack}`);
  process.exit(1);
});
