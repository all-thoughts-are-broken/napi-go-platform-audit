# napi-go platform audit

A snapshot of [`all-thoughts-are-broken/napi-go`](https://github.com/all-thoughts-are-broken/napi-go)
at `8b3c49c` (MIT, see `LICENSE` / `THIRD_PARTY_NOTICES.md`) plus four minimal
reproductions and a CI matrix that runs them on Ubuntu, Windows and macOS.

The point is to separate **what is platform-specific** from **what is
version-specific** for four defects found while auditing the binding on Linux.
The reasoning and source references are in [LINUX-AUDIT.md](LINUX-AUDIT.md).

| # | Reproduction | What it shows | Expected on any OS |
|---|---|---|---|
| 1 | `repro/1-float16.mjs` | `GetTypedArrayInfo` reports a `Float16Array`'s `Data` as half its real size | Node ≥ 24: bytes summed 124 instead of 258 |
| 2 | `repro/2-hook-alias.mjs` | a stale `RemoveAsyncCleanupHook` handle silently cancels a live hook | control fires B, stale does not, both answer `ok`; the recycled address shows up on round 1 on glibc/macOS, on rounds 2-92 with the Windows LFH |
| 3 | `repro/3-asyncwork-env.mjs` | deleting an `AsyncWork` after its environment was torn down | child dies: SIGSEGV / exit 139 on POSIX, `0xC0000028` (assertion in V8 global handles) on Windows |
| 4 | `repro/4-scope-abort.mjs` | handle scope left open, or a mismatched close the binding refuses | child dies: SIGABRT on POSIX, exit 134 on Windows |

## Run it locally

```sh
go build -buildmode=c-shared -o example/goaddon.node ./example
go build -buildmode=c-shared -o audit/audit.node ./audit     # probe addon
node repro/run-all.mjs                                      # verdict table + evidence
```

On Windows build the two `.node` files with MinGW-w64 gcc (see `BUILD.md`);
`repro/*.mjs` need no shell and resolve their paths with `fileURLToPath`.

## CI

Each reproduction ends with a machine-readable `RESULT` line and `run-all.mjs`
turns it into a verdict, so the same command reads `BUG` against the unpatched
binding and `PASS` against the patched one (`main` versus `fix/verified`).

`.github/workflows/audit.yml` runs the matrix *Ubuntu / Windows / macOS* ×
*Node 22 / 24 / 26*; the first run of it is summarised in the last section of
`LINUX-AUDIT.md` (all 9 cells: upstream suite green, all four findings reproduced). Node 22 has no `Float16Array`, so it doubles as the control
for reproduction 1. Each job appends its table and full evidence to the job
summary and uploads the logs as an artifact; a crash in a reproduction is the
result being recorded, not a failed step.

`example/test.mjs` (the upstream 79-check functional suite) runs first as the
baseline: it is green on every cell, which is what makes these four findings
"outside the existing coverage" rather than regressions.

## Layout

```
napi/ entry/ js/     the binding, unchanged from upstream
example/             upstream example addon + 79-check functional suite
stress/ probe/       upstream stress and adversarial suites
audit/               probe addon used by the reproductions above
ref/                 hand-written C addon used as the N-API oracle
repro/               the four reproductions (.mjs everywhere, .sh on POSIX)
LINUX-AUDIT.md       the audit report: root cause, line references, fixes
```
