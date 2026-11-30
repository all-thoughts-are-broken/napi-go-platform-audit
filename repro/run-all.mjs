// Runs the four reproductions in child processes and prints a markdown table,
// so a CI job can append it to $GITHUB_STEP_SUMMARY. Always exits 0: the point
// is to *record* how each platform behaves, not to fail the workflow.
import { spawnSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';
import path from 'node:path';
import process from 'node:process';

const here = path.dirname(fileURLToPath(import.meta.url));

const cases = [
  {
    file: '1-float16.mjs',
    what: 'GetTypedArrayInfo truncates Float16Array to half its size',
    note: (out) => {
      if (/no Float16Array/u.test(out)) return 'skipped: this Node.js has no Float16Array';
      const got = /typedArraySum\(Float16\)\s*:\s*(\S+)/u.exec(out)?.[1];
      const want = /sum of all its bytes\s*:\s*(\S+)/u.exec(out)?.[1];
      return `typedArraySum=${got} vs expected ${want}`;
    },
  },
  {
    file: '2-hook-alias.mjs',
    what: 'a stale async-cleanup-hook handle cancels a live hook',
    note: (out) => {
      const line = (p) => out.split('\n').find((l) => l.trim().startsWith(p)) ?? '';
      const json = (l) => {
        try {
          return JSON.parse(/\{[^}]*\}/u.exec(l)?.[0] ?? '{}');
        } catch {
          return {};
        }
      };
      const ctl = line('control:');
      const stl = line('stale:');
      const c = json(ctl);
      const s = json(stl);
      if (!s.rounds) return 'the repro did not report';
      if (s.sameAddress === 'no') {
        return `no address reuse in ${s.rounds} rounds -> dormant on this runner`;
      }
      const b = (l) => (/fired=B$/u.test(l.trim()) ? 'yes' : 'no');
      return `reused at round ${s.reusedAtRound}; stale remove: ${s.staleRemoveA ?? '-'}; ` +
        `hook B fired - control: ${b(ctl)}, stale: ${b(stl)}`;
    },
  },
  {
    file: '3-asyncwork-env.mjs',
    what: 'AsyncWork.Delete after its environment died',
    note: (out) => /node died with:\s*([^\n]+)/u.exec(out)?.[1]?.trim() ?? 'no crash reported',
  },
  {
    file: '4-scope-abort.mjs',
    what: 'handle scope left open / mismatched close',
    note: (out) => {
      const hits = [...out.matchAll(/--- (\w+)[\s\S]*?node died: ([^\n|]+)/gu)].map(
        (m) => `${m[1]}: ${m[2].trim()}`);
      return hits.length ? hits.join('; ') : 'no abort reported';
    },
  },
];

const cell = (s) => String(s).replace(/\|/gu, '/');

function describe(r) {
  if (r.signal) return `signal ${r.signal}`;
  if (r.status === null) return 'no exit status';
  const hex = r.status > 128 ? ` (0x${(r.status >>> 0).toString(16)})` : '';
  return `exit ${r.status}${hex}`;
}

const rows = [];
const evidence = [];
for (const c of cases) {
  const r = spawnSync(process.execPath, [path.join(here, c.file)], {
    encoding: 'utf8',
    timeout: 180_000,
  });
  const out = `${r.stdout ?? ''}${r.stderr ?? ''}`.trim();
  rows.push(`| ${c.file} | ${describe(r)} | ${cell(c.note(out))} |`);
  evidence.push(`### ${c.file} — ${describe(r)}\n\n\`\`\`\n${out.slice(0, 4000)}\n\`\`\``);
}

console.log('## Reproduction results\n');
console.log(`Node ${process.version} · ${process.platform}-${process.arch}\n`);
console.log('| case | runner process | observation |');
console.log('|---|---|---|');
for (const row of rows) console.log(row);
console.log('');
for (const block of evidence) console.log(block + '\n');
