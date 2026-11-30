// Bug 3: deleting an AsyncWork whose environment was torn down segfaults.
// Build first:  go build -buildmode=c-shared -o audit/audit.node ./audit
import { createRequire } from 'node:module';
import { Worker } from 'node:worker_threads';
import { fileURLToPath } from 'node:url';
const require = createRequire(import.meta.url);
const path = fileURLToPath(new URL('../audit/audit.node', import.meta.url));
if (process.argv[2] === '--child') {
const a = require(path);
await new Promise((resolve, reject) => {
  const w = new Worker(
    "require(require('node:worker_threads').workerData).asyncHold(); setTimeout(()=>{}, 60);",
    { eval: true, workerData: path });
  w.on('error', reject);
  w.on('exit', resolve);
});
console.log('worker exited; deleting its async work from the main thread...');
console.log(JSON.stringify(a.asyncHoldDelete()));
}
const { spawnSync } = await import('node:child_process');
const self = fileURLToPath(import.meta.url);
const r = spawnSync(process.execPath, [self, '--child'], { encoding: 'utf8' });
console.log((r.stdout || '').trim() || '(no output - the process died before printing)');
const how = r.signal ? `signal ${r.signal}` : `exit status ${r.status}` +
  (r.status !== null && r.status > 128 ? ` (0x${(r.status >>> 0).toString(16)})` : '');
console.log('node died with:', how);
console.log('(expected: SIGSEGV / 139 on POSIX; on Windows 0xC0000028 (assertion) or 0xC0000005 -');
console.log(' either way the process dies inside napi_delete_async_work)');
