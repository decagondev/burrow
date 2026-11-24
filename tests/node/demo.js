// demo.js - the M31 demo's script (W31-S06, make node-demo-smoke). Run by
// burrow, a user logged in on go-unix.img, from the app directory that npm
// filled from the host's registry (semver and burrow-addon, the addon built
// on Burrow by node-gyp), as
//     node /mnt/demo.js <http-port> <tls-port>
// It fetches the test CA from the host's http.server (10.0.2.2, "host" in
// /etc/hosts) and then big.bin from the host's TLS server with that CA,
// noting its sha256; runs a worker_threads pool with a worker per CPU over a
// CPU-bound task V8's JIT compiles (each worker its share of the tasks); uses
// the installed semver and the native addon; then serves a JSON report on
// port 8000, which the host fetches through hostfwd
// (tests/smoke/nodedemo-host.py), until the host asks for /demo-done.
// Prints "demo: <step> ..." lines and "demo: all ok"; any failure throws and
// exits 1. Never listens beyond port 8000, writes nothing.
// Docs: docs/04-plan/waves/WAVE-31-node.md (S06).
'use strict';
const crypto = require('node:crypto');
const http = require('node:http');
const https = require('node:https');
const os = require('node:os');
const path = require('node:path');
const { Worker, isMainThread, parentPort, workerData, threadId } = require('node:worker_threads');

const SERVE_PORT = 8000;
const SERVE_WAIT_MS = 300000; // the host polls from boot; TCG is slow
const TASKS = 16;
const TASK_LOOPS = 5000000;

// A CPU-bound task: the same work in every worker (nodedemo-host.py has
// the sum's closed form).
function spin(n) {
  let total = 0;
  for (let i = 0; i < TASK_LOOPS; i++) total += (i * n) % 7;
  return total;
}

if (!isMainThread) {
  const sum = workerData.tasks.reduce((s, n) => s + spin(n), 0);
  parentPort.postMessage({ sum, threadId });
  return;
}

function get(mod, url, options = {}) {
  return new Promise((resolve, reject) => {
    mod.get(url, { ...options, timeout: 60000 }, (res) => {
      if (res.statusCode !== 200) return reject(new Error(`${url}: ${res.statusCode}`));
      const parts = [];
      res.on('data', (d) => parts.push(d));
      res.on('end', () => resolve(Buffer.concat(parts)));
    }).on('error', reject);
  });
}

async function fetchBig(port, tlsport) {
  const ca = await get(http, `http://host:${port}/ca.pem`);
  const body = await get(https, `https://host:${tlsport}/big.bin`, { ca });
  console.log(`demo: https big.bin ${body.length} bytes`);
  return crypto.createHash('sha256').update(body).digest('hex');
}

function worker(tasks) {
  return new Promise((resolve, reject) => {
    const w = new Worker(__filename, { workerData: { tasks } });
    w.once('message', resolve);
    w.once('error', reject);
  });
}

async function pool() {
  const cpus = os.availableParallelism();
  const shares = Array.from({ length: cpus }, (_, k) => []);
  for (let n = 0; n < TASKS; n++) shares[n % cpus].push(n);
  const start = process.hrtime.bigint();
  const results = await Promise.all(shares.map(worker));
  const ms = Number(process.hrtime.bigint() - start) / 1e6;
  const workers = new Set(results.map((r) => r.threadId)).size;
  console.log(`demo: pool of ${workers} workers on ${cpus} CPUs, ${TASKS} tasks`);
  return { cpus, workers, sum: results.reduce((s, r) => s + r.sum, 0), ms: Math.round(ms) };
}

function packages() {
  const app = (name) => require(path.join(process.cwd(), 'node_modules', name));
  const semver = app('semver');
  const addon = app('burrow-addon');
  const out = { semver: semver.satisfies('7.6.3', '^7.0.0'), add: addon.add(2, 40), hello: addon.hello() };
  console.log(`demo: ${out.hello}`);
  return out;
}

function serve(report) {
  const body = Buffer.from(JSON.stringify(report));
  return new Promise((resolve, reject) => {
    const timer = setTimeout(() => reject(new Error('the host never asked for /demo-done')), SERVE_WAIT_MS);
    const server = http.createServer((req, res) => {
      if (req.url === '/report.json') {
        res.writeHead(200, { 'Content-Type': 'application/json', 'Content-Length': body.length });
        return res.end(body);
      }
      res.writeHead(req.url === '/demo-done' ? 200 : 404, { 'Content-Length': 0 });
      res.end();
      if (req.url === '/demo-done') {
        clearTimeout(timer);
        res.on('finish', () => server.close(resolve));
        server.closeIdleConnections();
      }
    });
    server.listen(SERVE_PORT, '0.0.0.0', () => console.log(`demo: serving the report on ${SERVE_PORT}`));
  });
}

async function main() {
  const [port, tlsport] = process.argv.slice(2).map(Number);
  const report = { user: os.userInfo().username, node: process.version };
  report.sha256 = await fetchBig(port, tlsport);
  report.pool = await pool();
  report.packages = packages();
  await serve(report);
  console.log('demo: the host fetched the report');
  console.log('demo: all ok');
}

main().catch((e) => {
  console.log(`demo: FAILED ${e.stack}`);
  process.exit(1);
});
