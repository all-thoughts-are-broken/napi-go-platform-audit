#!/bin/sh
# Bug 1: GetTypedArrayInfo reports a Float16Array's Data as half its real size.
# Uses the repository's own example addon: typedArraySum sums ta.Data bytes.
set -e
cd "$(dirname "$0")/.."
[ -f example/goaddon.node ] || go build -buildmode=c-shared -o example/goaddon.node ./example
node --expose-gc -e '
const addon = require("./example/goaddon.node");
const f = new Float16Array([1, 2, 3, 4]);          // 4 elements, 8 bytes
const bytes = [...new Uint8Array(f.buffer)];
const want = bytes.reduce((a, b) => a + b, 0);
const got = addon.typedArraySum(f);
console.log("Float16Array bytes      :", bytes.join(","), "(byteLength " + f.byteLength + ")");
console.log("typedArraySum(Float16)  :", got.toString());
console.log("sum of all its bytes    :", want);
console.log("same data as Uint16Array:", addon.typedArraySum(new Uint16Array([0x3C00, 0x4000, 0x4200, 0x4400])).toString());
console.log(got.toString() === String(want) ? "OK" : "BUG: the view covers only " + (bytes.length / 2) + " of " + bytes.length + " bytes");
'
