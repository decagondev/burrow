// run.js - W31-S03: runs Node's own test files (test/parallel) the way its
// tools/test.py does, without Python: each file in a node of its own with
// the flags its "// Flags:" line names, from a test tree that has common/
// and fixtures/ beside parallel/, several at once, each with a timeout.
// One line per file: "node-test: PASS|FAIL|SKIP|TIMEOUT <file> <ms>"; a
// failure's last lines of output follow, indented. The same runner and list
// run on the host (make node-host-tests) and on Burrow (make node-tests),
// and tests/node/compare.py compares the two. With NODE_TESTS_PROGRESS set
// to a path (/dev/tty on Burrow) it also writes one short line per file
// there as it finishes: "nt: <n>/<total> <result> <file> <ms>", the result in
// lower case, so a boot's serial log shows how far a run got (smoke.sh fails
// on an upper-case FAIL) and keeps the results of a run that never ends.
// Writes only there and under the temporary directory it is given
// (NODE_TEST_DIR for test/common/tmpdir).
// Usage: node run.js <test-root> <list> <tmp-dir> [jobs] [timeout-s]
'use strict';
const cp = require('node:child_process');
const fs = require('node:fs');
const path = require('node:path');
const os = require('node:os');

const [root, listFile, tmp, jobsArg, timeoutArg] = process.argv.slice(2);
if (!root || !listFile || !tmp) throw new Error('usage: node run.js <test-root> <list> <tmp-dir> [jobs] [timeout-s]');
const jobs = Number(jobsArg) || os.availableParallelism();
const timeoutMs = (Number(timeoutArg) || 120) * 1000;
const files = fs.readFileSync(listFile, 'utf8').split('\n')
  .map((l) => l.replace(/#.*/, '').trim()).filter(Boolean);
fs.mkdirSync(tmp, { recursive: true });
const progress = process.env.NODE_TESTS_PROGRESS ? fs.openSync(process.env.NODE_TESTS_PROGRESS, 'a') : -1;
let finished = 0;

// The flags a test asks for: every "// Flags:" line near the top.
function flagsOf(file) {
  const src = fs.readFileSync(file, 'utf8').slice(0, 4096);
  const out = [];
  for (const m of src.matchAll(/^\/\/ Flags:(.*)$/mg)) out.push(...m[1].trim().split(/\s+/).filter(Boolean));
  return out;
}

function runOne(name, slot) {
  return new Promise((resolve) => {
    const file = path.join(root, name);
    const dir = path.join(tmp, `t${slot}`);
    fs.rmSync(dir, { recursive: true, force: true });
    fs.mkdirSync(dir, { recursive: true });
    const env = { ...process.env, NODE_TEST_DIR: dir, TEST_SERIAL_ID: '', TEST_THREAD_ID: String(slot) };
    const start = Date.now();
    const child = cp.spawn(process.execPath, [...flagsOf(file), file], { cwd: root, env, stdio: ['ignore', 'pipe', 'pipe'] });
    let out = '';
    const keep = (b) => { out = (out + b).slice(-4000); };
    child.stdout.on('data', keep);
    child.stderr.on('data', keep);
    let timedOut = false;
    const timer = setTimeout(() => { timedOut = true; child.kill('SIGKILL'); }, timeoutMs);
    child.on('close', (code, sig) => {
      clearTimeout(timer);
      const ms = Date.now() - start;
      let result = 'PASS';
      if (timedOut) result = 'TIMEOUT';
      else if (code !== 0) result = 'FAIL';
      else if (/^1\.\.0 # Skipped:/m.test(out)) result = 'SKIP';
      const tail = result === 'FAIL' || result === 'TIMEOUT'
        ? `\n${out.split('\n').slice(-12).map((l) => `    ${l}`).join('\n')}${sig ? `\n    (signal ${sig})` : ''}` : '';
      console.log(`node-test: ${result} ${name} ${ms}${tail}`);
      finished++;
      if (progress >= 0) fs.writeSync(progress, `nt: ${finished}/${files.length} ${result.toLowerCase()} ${name} ${ms}\n`);
      fs.rmSync(dir, { recursive: true, force: true });
      resolve(result);
    });
  });
}

(async () => {
  const counts = {};
  let next = 0;
  const started = Date.now();
  await Promise.all([...Array(Math.min(jobs, files.length)).keys()].map(async (slot) => {
    while (next < files.length) {
      const r = await runOne(files[next++], slot);
      counts[r] = (counts[r] || 0) + 1;
    }
  }));
  const summary = ['PASS', 'FAIL', 'SKIP', 'TIMEOUT'].map((k) => `${k.toLowerCase()} ${counts[k] || 0}`).join(', ');
  console.log(`node-tests: done, ${files.length} files: ${summary} in ${Math.round((Date.now() - started) / 1000)} s`);
})();
