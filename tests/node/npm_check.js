// npm_check.js - what npm installed on Burrow works (W31-S05, make
// node-npm-smoke): run from the app directory after `npm install` of
// semver, debug, chalk and burrow-addon from the host's registry. Checks each
// package and its dependencies load and work, the tree npm made holds the
// ten packages, and the native addon node-gyp built with Burrow's g++ loads
// through musl's dlopen. Prints "nodenpm: <check> ok" per check and exits 1
// at the first that fails. Reads only the app directory.
// Usage: cd <app> && node /mnt/npm_check.js
'use strict';
const fs = require('node:fs');
const path = require('node:path');

function check(name, cond, detail = '') {
  if (!cond) {
    console.log(`nodenpm: ${name} FAILED ${detail}`);
    process.exit(1);
  }
  console.log(`nodenpm: ${name} ok`);
}

const app = process.cwd();
const req = (name) => require(path.join(app, 'node_modules', name));
const want = ['ansi-styles', 'burrow-addon', 'chalk', 'color-convert', 'color-name', 'debug', 'has-flag', 'ms',
  'semver', 'supports-color'];
const have = fs.readdirSync(path.join(app, 'node_modules')).filter((n) => !n.startsWith('.')).sort();
check('tree', have.join() === want.join(), have.join());

const semver = req('semver');
check('semver', semver.satisfies('7.6.3', '^7.0.0') && !semver.satisfies('6.9.0', '^7.0.0') &&
  semver.inc('1.2.3', 'minor') === '1.3.0');
const ms = req('ms');
check('debug and ms', typeof req('debug')('burrow') === 'function' && ms('2 days') === 172800000);
const chalk = req('chalk');
const red = new chalk.Instance({ level: 1 }).red('x');
check('chalk and its dependencies', red === '\u001b[31mx\u001b[39m', JSON.stringify(red));

const addon = req('burrow-addon');
const built = fs.existsSync(path.join(app, 'node_modules/burrow-addon/build/Release/burrow_addon.node'));
check('addon built', built);
check('addon add', addon.add(2, 40) === 42, String(addon.add(2, 40)));
check('addon hello', /^burrow-addon: built by g\+\+ 14\./.test(addon.hello()), addon.hello());
check('addon threads', addon.cpus() >= 1, String(addon.cpus()));
let threw = false;
try {
  addon.add('two', 40);
} catch (e) {
  threw = e instanceof TypeError;
}
check('addon type error', threw);
console.log(`nodenpm: ${addon.hello()}`);
console.log('nodenpm: all ok');
