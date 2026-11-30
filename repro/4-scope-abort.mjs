// Finding 4: a callback that returns with a handle scope still open aborted.
// Build first:  go build -buildmode=c-shared -o audit/audit.node ./audit
import { createRequire } from 'node:module';
import { spawnSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';
const require = createRequire(import.meta.url);
const self = fileURLToPath(import.meta.url);

if (process.argv[2] === '--child') {
  const a = require('../audit/audit.node');
  console.log('returned: ' + a[process.argv[3]]());
  console.log('CHILD still alive');
} else {
  const out = {};
  for (const fn of ['leakScope', 'wrongKindClose']) {
    const r = spawnSync(process.execPath, [self, '--child', fn], { encoding: 'utf8' });
    const died = r.signal !== null || (r.status !== null && r.status !== 0);
    const why = r.signal ?? `exit ${r.status}`;
    const assertion = /open_handle_scopes/u.test(r.stderr ?? '');
    out[fn] = { died, how: why, assertion };
    console.log(`--- ${fn}`);
    console.log('  ', (r.stdout ?? '').split('\n').filter(Boolean).join(' | ') || '(no output)');
    console.log('  ', died ? `died: ${why}${assertion ? ' (scope assertion)' : ''}` : 'survived: no abort');
  }
  console.log(Object.values(out).every((v) => !v.died)
    ? 'OK: both calls came back and the process survived'
    : 'BUG: Node.js aborted because the scope count changed across the callback');
  console.log('RESULT scope ' + JSON.stringify(out));
}
