#!/bin/sh
# Bug 3: deleting an AsyncWork whose environment has been torn down segfaults.
cd "$(dirname "$0")/.."
[ -f audit/audit.node ] || go build -buildmode=c-shared -o audit/audit.node ./audit
node -e '
const { Worker } = require("node:worker_threads");
const path = require.resolve("./audit/audit.node");
const a = require(path);
(async () => {
  await new Promise((res, rej) => {
    const w = new Worker("require(require(\"node:worker_threads\").workerData).asyncHold(); setTimeout(()=>{},60);",
      { eval: true, workerData: path });
    w.on("error", rej); w.on("exit", res);
  });
  console.log("worker exited; deleting its async work from the main thread...");
  console.log(JSON.stringify(a.asyncHoldDelete()));
})();
'
echo "node exit status: $?  (139 = SIGSEGV, 0 = fixed)"
