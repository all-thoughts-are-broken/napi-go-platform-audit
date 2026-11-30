// Bug 4: the scope guards return an error, but Node aborts the process when the
// callback returns with the scope still open.
// Build first:  go build -buildmode=c-shared -o audit/audit.node ./audit
import { createRequire } from 'node:module';
import { spawnSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';
const require = createRequire(import.meta.url);
const self = fileURLToPath(import.meta.url);

if (process.argv[2] === '--child') {
  const a = require('../audit/audit.node');
  console.log('returned:', a[process.argv[3]]());
  console.log('still alive');
} else {
for (const fn of ['leakScope', 'wrongKindClose']) {
  const r = spawnSync(process.execPath, [self, '--child', fn], { encoding: 'utf8' });
  console.log('---', fn);
  const why = r.signal ? `signal ${r.signal}` : `exit ${r.status}`;
  console.log(r.stdout.split('\n').filter(Boolean).join(' | ') || '(no output)');
  console.log('node died:', why, '| assertion seen:', /open_handle_scopes/.test(r.stderr));
}
}
