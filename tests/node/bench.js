// bench.js - Node's speed on Burrow beside the host's (W31-S06, make
// node-bench). Run with the same node on Burrow (go-busybox.img, the
// NODEDATA and NODETESTS disks) and on the host (build/node-root):
// start-up (node -e 0, the best of a few runs), a loop V8's JIT compiles
// (objects, calls, arithmetic), JSON's stringify and parse in MB/s, HTTP
// round trips over loopback (a keep-alive client against a server in the
// same process), and worker_threads' speed-up: the same CPU-bound tasks on
// one worker and on one per CPU (at most four). Prints one
// "nodebench: <name> <value> <unit>" line each and "nodebench: done";
// tests/smoke/node-budgets.py compares the two runs. Writes nothing.
// Docs: docs/04-plan/waves/WAVE-31-node.md (S06).
'use strict';
const { execFileSync } = require('node:child_process');
const http = require('node:http');
const os = require('node:os');
const { Worker, isMainThread, parentPort, workerData } = require('node:worker_threads');

const STARTUP_RUNS = 5;
const LOOP_ROUNDS = 3000000;
const JSON_ROUNDS = 20;
const HTTP_ROUNDS = 2000;
const POOL_TASKS = 16;
const POOL_LOOPS = 20000000;
const MAX_WORKERS = 4;

function spin(n) {
  let total = 0;
  for (let i = 0; i < POOL_LOOPS; i++) total += (i ^ n) & 7;
  return total;
}

if (!isMainThread) {
  parentPort.on('message', (tasks) => parentPort.postMessage(tasks.map(spin)));
  return;
}

const now = () => Number(process.hrtime.bigint()) / 1e6;

function bestMs(fn, runs) {
  let best = Infinity;
  for (let k = 0; k < runs; k++) {
    const t = now();
    fn();
    best = Math.min(best, now() - t);
  }
  return best;
}

function startup() {
  return bestMs(() => execFileSync(process.execPath, ['-e', '0']), STARTUP_RUNS);
}

function loop() {
  return bestMs(() => {
    let r = { value: 0, next: null };
    for (let i = 0; i < LOOP_ROUNDS; i++) {
      r = { value: r.value + (i % 3), next: r };
      if (r.next !== null && r.next.next !== null) r.next = r.next.next.next;
    }
    return r.value;
  }, 3);
}

function sample() {
  return Array.from({ length: 2000 }, (_, i) => ({ id: i, name: `burrow-${i}`, tags: ['a', 'b', String(i)],
    score: i / 7, ok: i % 2 === 0, nested: { x: i, y: [i, i * 2] } }));
}

function jsonRate() {
  const data = sample();
  const bytes = JSON.stringify(data).length;
  const ms = bestMs(() => { for (let k = 0; k < JSON_ROUNDS; k++) JSON.parse(JSON.stringify(data)); }, 3);
  return (bytes * JSON_ROUNDS * 2) / (1 << 20) / (ms / 1000);
}

async function httpRoundTrip() {
  const server = http.createServer((req, res) => res.end('ok'));
  await new Promise((resolve) => server.listen(0, '127.0.0.1', resolve));
  const agent = new http.Agent({ keepAlive: true, maxSockets: 1 });
  const once = () => new Promise((resolve, reject) => {
    http.get({ host: '127.0.0.1', port: server.address().port, agent }, (res) => {
      res.resume();
      res.on('end', resolve);
    }).on('error', reject);
  });
  for (let k = 0; k < 50; k++) await once(); // the connection and the JIT warm first
  const t = now();
  for (let k = 0; k < HTTP_ROUNDS; k++) await once();
  const ms = (now() - t) / HTTP_ROUNDS;
  agent.destroy();
  server.close();
  return ms;
}

async function poolMs(count) {
  const workers = Array.from({ length: count }, () => new Worker(__filename));
  const run = (w, tasks) => new Promise((resolve) => { w.once('message', resolve); w.postMessage(tasks); });
  await Promise.all(workers.map((w) => run(w, [0]))); // the workers start before the clock
  const shares = workers.map(() => []);
  for (let n = 0; n < POOL_TASKS; n++) shares[n % count].push(n);
  const t = now();
  await Promise.all(workers.map((w, k) => run(w, shares[k])));
  const ms = now() - t;
  await Promise.all(workers.map((w) => w.terminate()));
  return ms;
}

async function main() {
  const cpus = Math.min(MAX_WORKERS, os.availableParallelism());
  console.log(`nodebench: startup ${startup().toFixed(1)} ms`);
  console.log(`nodebench: loop ${loop().toFixed(1)} ms`);
  console.log(`nodebench: json ${jsonRate().toFixed(2)} MB/s`);
  console.log(`nodebench: http ${(await httpRoundTrip()).toFixed(3)} ms`);
  const one = await poolMs(1);
  const many = await poolMs(cpus);
  console.log(`nodebench: pool1 ${one.toFixed(1)} ms`);
  console.log(`nodebench: pool${cpus} ${many.toFixed(1)} ms`);
  console.log(`nodebench: speedup ${(one / many).toFixed(2)} x on ${cpus} CPUs`);
  console.log('nodebench: done');
}

main().catch((e) => {
  console.log(`nodebench: FAILED ${e.stack}`);
  process.exit(1);
});
