// Bug 2: a stale async-cleanup-hook handle silently cancels a live hook.
//
// Whether the stale value aliases the live hook depends on the allocator
// handing the freed block straight back. glibc does it on the first try; other
// CRTs may need many attempts, so the stale case searches for the reuse
// (500 add/remove rounds) instead of assuming it happens immediately.
// Build first:  go build -buildmode=c-shared -o audit/audit.node ./audit
import { createRequire } from 'node:module';
import { spawnSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';
const require = createRequire(import.meta.url);
const self = fileURLToPath(import.meta.url);

if (process.argv[2] === '--child') {
  const mode = process.argv[3] ?? 'control';
  const rounds = Number(process.argv[4] ?? (mode === 'stale' ? 500 : 1));
  const a = require('../audit/audit.node');
  console.log(JSON.stringify(a.hookRepro(mode, rounds)));
  // No process.exit(): let the environment tear down so the hooks really run.
} else {
  for (const [mode, rounds] of [['control', 1], ['stale', 500]]) {
    const r = spawnSync(process.execPath, [self, '--child', mode, String(rounds)], { encoding: 'utf8' });
    const fired = /hook B fired/u.test(r.stderr ?? '') ? 'B' : '-';
    console.log(`${mode}:`, (r.stdout ?? '').trim(), `fired=${fired}`);
  }
  console.log('control = add A, remove A, add B             -> B runs at exit');
  console.log('stale   = ... then remove A again (stale)    -> B is cancelled, no error');
}
