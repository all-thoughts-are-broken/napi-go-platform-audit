// Runs the four reproductions in child processes, parses their machine-readable
// RESULT line and prints a markdown table with a verdict per case, plus the
// evidence. Always exits 0: in CI the table is the result being recorded, and a
// crash inside a reproduction is one of the possible outcomes.
import { spawnSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';
import path from 'node:path';
import process from 'node:process';

const here = path.dirname(fileURLToPath(import.meta.url));

const cases = [
  {
    file: '1-float16.mjs',
    what: 'GetTypedArrayInfo must describe every Float16Array element',
    verdict: (d) => (d.skipped ? 'n/a (no Float16Array)' : d.got === d.want ? 'PASS' : 'BUG'),
  },
  {
    file: '2-hook-alias.mjs',
    what: 'a stale async-cleanup-hook handle must not cancel a live hook',
    verdict: (d) =>
      d.staleRemove && d.staleRemove !== 'ok' && d.controlFired && d.staleFired ? 'PASS' : 'BUG',
  },
  {
    file: '3-asyncwork-env.mjs',
    what: 'deleting an AsyncWork after its environment died must not kill the process',
    verdict: (d) =>
      !d.died && typeof d.delete === 'string' && d.delete.startsWith('node-api:') ? 'PASS' : 'BUG',
  },
  {
    file: '4-scope-abort.mjs',
    what: 'a callback must not be aborted for an unbalanced handle scope',
    verdict: (d) =>
      d.leakScope && d.wrongKindClose && !d.leakScope.died && !d.wrongKindClose.died ? 'PASS' : 'BUG',
  },
];

const cell = (s) => String(s).replace(/\|/gu, '/');

const rows = [];
const evidence = [];
let buggy = 0;
let skipped = 0;

for (const c of cases) {
  const r = spawnSync(process.execPath, [path.join(here, c.file)], {
    encoding: 'utf8',
    timeout: 300_000,
  });
  const out = `${r.stdout ?? ''}${r.stderr ?? ''}`.trim();
  let data = {};
  for (const line of out.split('\n')) {
    const m = /^RESULT \S+ (\{.*\})$/u.exec(line.trim());
    if (!m) continue;
    try {
      data = JSON.parse(m[1]);
    } catch {
      /* leave data empty: reported as "no result" */
    }
  }
  const verdict = Object.keys(data).length ? c.verdict(data) : 'no result';
  if (verdict === 'BUG') buggy++;
  if (verdict.startsWith('n/a')) skipped++;
  rows.push(`| ${c.file} | ${verdict} | ${cell(c.what)} |`);
  evidence.push(`### ${c.file} — ${verdict}\n\n\`\`\`\n${out.slice(0, 4000)}\n\`\`\``);
}

console.log('## Reproduction results\n');
console.log(`Node ${process.version} · ${process.platform}-${process.arch}\n`);
console.log('| case | verdict | what it checks |');
console.log('|---|---|---|');
for (const row of rows) console.log(row);
console.log('');
for (const block of evidence) console.log(block + '\n');

const applicable = cases.length - skipped;
console.log(`## verdict: ${buggy === 0 ? 'all fixed' : buggy + ' failing'} ` +
  `(${applicable} applicable case(s), ${skipped} skipped)\n`);
