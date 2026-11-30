#!/bin/sh
# Bug 4: the scope guards report an error, but Node aborts the process when the
# callback returns with the scope still open (node asserts the counter).
set -e
cd "$(dirname "$0")/.."
[ -f audit/audit.node ] || go build -buildmode=c-shared -o audit/audit.node ./audit
for fn in leakScope wrongKindClose; do
  echo "--- $fn"
  node -e "
const a = require('./audit/audit.node');
try { console.log('returned:', a.$fn()); } catch (e) { console.log('threw:', e.message); }
console.log('still alive');
" || echo "process died with status $?"
done
