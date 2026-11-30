// Bug 2: a stale async-cleanup-hook handle silently cancels a live hook.
// Build first:  go build -buildmode=c-shared -o audit/audit.node ./audit
import { createRequire } from 'node:module';
import { spawnSync } from 'node:child_process';
import { fileURLToPath } from 'node:url';
const require = createRequire(import.meta.url);
const self = fileURLToPath(import.meta.url);

if (process.argv[2] === '--child') {
  const a = require('../audit/audit.node');
  console.log(JSON.stringify(a.hookRepro(process.argv[3])));
  // No process.exit(): let the environment tear down so the hooks really run.
} else {
  for (const mode of ['control', 'stale']) {
    const r = spawnSync(process.execPath, [self, '--child', mode], { encoding: 'utf8' });
    console.log(mode.padEnd(8), (r.stdout.trim() + ' ' + r.stderr.trim()).trim());
  }
  console.log('control = add A, remove A, add B            -> hook B runs at exit');
  console.log('stale   = add A, remove A, add B, remove A  -> the second remove answers "ok",');
  console.log('                                              and hook B never runs');
}
