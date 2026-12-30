// wavecheck.mjs - the site's waves come from three places written by hand:
// the wave files, the table in docs/04-plan/waves/README.md and the home
// page's layers (STRATA). W58 was missing from the live site, and W57 still
// "in progress", because only the files had been kept up. Says every
// difference; the build stops on one. Never changes anything.
import { readFileSync, readdirSync } from 'node:fs';
import { join } from 'node:path';

const DIR = 'docs/04-plan/waves';

export function waveProblems(root, rows, strata) {
  const out = [];
  for (const f of readdirSync(join(root, DIR)).sort()) {
    const m = f.match(/^WAVE-(\d+)-.*\.md$/);
    if (!m) continue;
    const id = `W${Number(m[1])}`;
    const row = rows.find((r) => r.id === id);
    if (!row) out.push(`${id}: no row in ${DIR}/README.md`);
    if (!strata.some((s) => s.waves.includes(id))) out.push(`${id}: in no layer of the home page (STRATA, tools/site/lib/home.mjs)`);
    const head = readFileSync(join(root, DIR, f), 'utf8').split('\n')[0];
    const done = /status:\s*done/i.test(head);
    if (row && /status:/i.test(head) && done !== (row.status === 'done')) {
      out.push(`${id}: ${f} says ${done ? 'done' : 'not done'}, the table in ${DIR}/README.md "${row.status}"`);
    }
  }
  return out;
}
