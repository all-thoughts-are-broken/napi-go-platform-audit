// Finding 3: deleting an AsyncWork whose environment was torn down crashed.
// Build first:  go build -buildmode=c-shared -o audit/audit.node ./audit
import { createRequire } from 'node:module';
import { Worker } from 'node:worker_threads';
import { spawnSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';
const require = createRequire(import.meta.url);
const path = fileURLToPath(new URL('../audit/audit.node', import.meta.url));
const self = fileURLToPath(import.meta.url);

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
  console.log('CHILD ' + JSON.stringify(a.asyncHoldDelete()));
} else {
  const r = spawnSync(process.execPath, [self, '--child'], { encoding: 'utf8' });
  const died = r.signal !== null || (r.status !== null && r.status !== 0);
  const how = r.signal ?? (r.status > 128 ? `exit ${r.status} (0x${(r.status >>> 0).toString(16)})` : `exit ${r.status}`);
  const line = (r.stdout ?? '').split('\n').find((l) => l.startsWith('CHILD '));
  let child = {};
  try {
    child = line ? JSON.parse(line.slice(6)) : {};
  } catch {
    child = {};
  }
  console.log('child process :', died ? `died (${how})` : `survived (${how})`);
  if (line) console.log('delete result :', child.delete);
  console.log(died
    ? 'BUG: deleting the work item after its environment died killed the process'
    : 'OK: the deletion was refused with an error and the process survived');
  console.log('RESULT asyncwork ' + JSON.stringify({ died, how, delete: child.delete ?? null, delete2: child.delete2 ?? null }));
}
