// Finding 1: GetTypedArrayInfo gave a Float16Array's Data half its real size.
// Build first:  go build -buildmode=c-shared -o example/goaddon.node ./example
import { createRequire } from 'node:module';
const require = createRequire(import.meta.url);
const addon = require('../example/goaddon.node');

if (typeof Float16Array === 'undefined') {
  console.log('this Node.js has no Float16Array (needs Node >= 24) - nothing to test');
  console.log('RESULT f16 {"skipped":true}');
  process.exit(0);
}
const f = new Float16Array([1, 2, 3, 4]);                 // 4 elements, 8 bytes
const bytes = [...new Uint8Array(f.buffer)];
const want = bytes.reduce((a, b) => a + b, 0);
const got = Number(addon.typedArraySum(f).toString());
console.log('Float16Array bytes       :', bytes.join(','), '(byteLength ' + f.byteLength + ')');
console.log('typedArraySum(Float16)   :', got);
console.log('sum of all its bytes     :', want);
console.log('same data as Uint16Array :', addon.typedArraySum(new Uint16Array([0x3C00, 0x4000, 0x4200, 0x4400])).toString());
console.log(got === want ? 'OK: the view covers all ' + bytes.length + ' bytes'
  : 'BUG: the view covers only ' + (bytes.length / 2) + ' of ' + bytes.length + ' bytes');
console.log(`RESULT f16 {"got":${got},"want":${want},"skipped":false}`);
