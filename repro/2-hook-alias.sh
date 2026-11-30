#!/bin/sh
# Bug 2: RemoveAsyncCleanupHook on a stale handle silently cancels a *live* hook,
# because the liveness set is keyed on the engine pointer, which is recycled.
cd "$(dirname "$0")/.."
[ -f audit/audit.node ] || go build -buildmode=c-shared -o audit/audit.node ./audit
for mode in control stale; do
  out=$(node -e "
const a = require('./audit/audit.node');
console.log(JSON.stringify(a.hookRepro('$mode')));
" 2>&1 | tr '\n' ' ')
  printf '%-8s %s\n' "$mode:" "$out"
done
cat <<'TXT'
control = add A, remove A, add B            -> hook B runs at exit
stale   = add A, remove A, add B, remove A  -> the second remove answers "ok"
                                              and hook B never runs (silently cancelled)
TXT
