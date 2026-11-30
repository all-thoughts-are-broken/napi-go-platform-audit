// Finding 2: a stale async-cleanup-hook handle used to cancel a live hook.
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
  const run = (mode, rounds) => {
    const r = spawnSync(process.execPath, [self, '--child', mode, String(rounds)], { encoding: 'utf8' });
    let info = {};
    try {
      info = JSON.parse((r.stdout ?? '').trim() || '{}');
    } catch {
      info = { parseError: (r.stdout ?? '').trim() };
    }
    return { info, fired: /hook B fired/u.test(r.stderr ?? '') };
  };
  const control = run('control', 1);
  const stale = run('stale', 500);
  console.log('control:', JSON.stringify(control.info), 'fired=B:', control.fired);
  console.log('stale  :', JSON.stringify(stale.info), 'fired=B:', stale.fired);
  console.log('control = one hook registered and kept  -> it runs at exit');
  console.log('stale   = remove A, add B, remove A again; A is stale there');
  console.log(stale.info.staleRemove === 'ok'
    ? 'BUG: the stale removal answered ok and cancelled the live hook'
    : 'OK: the stale removal was refused and the live hook still ran');
  console.log('RESULT hook ' + JSON.stringify({
    controlFired: control.fired,
    staleFired: stale.fired,
    staleRemove: stale.info.staleRemove ?? null,
    sameAddress: stale.info.sameAddress ?? null,
    aliasedAtRound: stale.info.aliasedAtRound ?? 0,
  }));
}
