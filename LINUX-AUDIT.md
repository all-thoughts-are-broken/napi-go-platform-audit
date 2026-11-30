# napi-go Linux 审计报告

- 仓库：`github.com/all-thoughts-are-broken/napi-go` @ `8b3c49c`（PR #1 合并后的 main）
- 机器：Deepin 23 / kernel 6.6.63-amd64-desktop-hwe / x86_64（i3-3110M，4 线程，9.6 GB）
- 工具链：Go 1.26.1 linux/amd64，gcc 12.3.0
- Node.js：26.13.1（本机）+ 另外下载的 20.19.0 / 22.22.2 / 24.10.0（官方 linux-x64 tarball）
- 复现脚本：`repro/1-float16.sh` … `repro/4-scope-abort.sh`（`audit/` 是本次审计用的临时 addon，`ref/ref.c` 是对照用的手写 C addon）

---

## 结论摘要

| # | 问题 | 类型 | 版本 | 复现率 |
|---|---|---|---|---|
| 1 | `GetTypedArrayInfo` 把 `Float16Array` 的 `Data` 截成一半 | 静默返回错误数据 / 用户代码 panic | Node ≥ 24 | 100% |
| 2 | `RemoveAsyncCleanupHook` 用回收地址的陈旧句柄，静默取消**另一个活着的** hook | 静默错误（文档承诺"只是报错"） | Node 20/22/24/26 | 100% |
| 3 | 环境已销毁后再 `AsyncWork.Delete` → SIGSEGV | 进程崩溃 | Node 20/22/24/26 | 100%（5/5） |
| 4 | 句柄作用域守卫只报错、进程仍在回调返回时 SIGABRT | 进程崩溃（错误无法挽救） | Node 20/22/24/26 | 100% |
| 5 | （附注）`probe/run.mjs` 在 Node 24.10 上误报 `bugs=1` | 测试门槛抖动 | Node 24.10 | 2/2 次运行 |

先说结论：**库的主干非常扎实**。79 项功能检查、18 项压力场景在 20/22/24/26 四个 Node 版本上全绿，`-race`、`cgocheck2`、V8 `--stress-compaction` 全绿，字符串/数字/BigInt 转换和 `DefineProperties` 语义与"JS 自身 / 手写 C addon"逐项对拍无差异（见文末"已验证无问题的部分"）。下面 4 个问题都在现有测试覆盖之外。

---

## Bug 1：`Float16Array` 的 `Data` 只有实际大小的一半（静默数据错误）

**位置**

- `napi/binary_data.go:187` — `Data: byteSlice(p, uint64(length)*elementSize(...))`
- `napi/binary_data.go:194-207` — `elementSize()` 的 `switch` 没有 `napi_float16_array`，落到 `default: return 1`
- `napi/types.go` — `TypedArrayType` 常量里同样没有 `Float16Array`（`include/node/js_native_api_types.h:124` 是有 `napi_float16_array` 的）

**症状**

Node ≥ 24 自带 `Float16Array`，`napi_get_typedarray_info` 会正确返回 `napi_float16_array = 11`，但绑定按"每元素 1 字节"算长度：4 个元素、8 字节的 `Float16Array`，`TypedArrayInfo.Data` 只有 4 字节。于是任何按文档"`Data` 恰好覆盖 `Length` 个元素"写的 Go 代码，都会**只读到一半数据**，或者直接越界 panic。

用仓库自带的 `example` addon 就能看到（`typedArraySum` 遍历 `ta.Data` 累加字节）：

```
$ ./repro/1-float16.sh
Float16Array bytes      : 0,60,0,64,0,66,0,68 (byteLength 8)
typedArraySum(Float16)  : 124
sum of all its bytes    : 258
same data as Uint16Array: 258
BUG: the view covers only 4 of 8 bytes
```

真正按元素读的代码更直接：一个读 f16 的 Go 回调（`audit/sumF16`）对 `new Float16Array([1,2,3,4])` 抛 `Error: runtime error: index out of range [4] with length 4`；哪怕只有一个元素 (`[1.5]`) 也会因为需要 2 字节只拿到 1 字节而 panic。

**影响版本**：Node 24.10.0、26.13.1（有 `Float16Array` 的版本）。20/22 没有该类型，不受影响。

**建议**：`elementSize` 补 `case Float16Array: return 2`，并补上 `Float16Array` 常量；更好的做法是让 `elementSize` 返回 `(size, ok)`，未知类型返回错误而不是静默按 1 字节处理 —— 这条 `default` 分支正是本次 bug 的温床。

---

## Bug 2：陈旧的 async cleanup hook 句柄会静默取消另一个活着的 hook

**位置**

- `napi/node_api.go:244` — `var asyncCleanupLive sync.Map // AsyncCleanupHookHandle -> unsafe.Pointer`
- `napi/node_api.go:287-300` — `RemoveAsyncCleanupHook`
- `napi/registry.go:339` — `napiGoAsyncCleanupHook`

**症状**

`asyncCleanupLive` 的 key 是引擎给的 `napi_async_cleanup_hook_handle` **裸指针**。引擎里 `napi_remove_async_cleanup_hook(handle)` 就是 `delete handle`（`src/node_api.cc`），而句柄析构函数会把它从环境的 cleanup 队列里摘掉。glibc 会把刚 `delete` 的这块小内存立刻还给下一次 `new`，于是：

```
add A → remove A → add B        // B 的 handle 地址 == A 的旧地址（几乎必然）
remove A（陈旧值，但 == B）      // 绑定认为"活着"，转发给引擎 → 把 B 从队列里摘掉
```

`RemoveAsyncCleanupHook` 返回 **`ok`**（不是文档承诺的错误），B 的 Go 闭包也被 `freeBox` 释放，进程退出时 **B 永远不会跑**。

```
$ ./repro/2-hook-alias.sh
control: {"removeA":"ok","sameAddress":"yes"} [audit] hook B fired
stale:   {"removeA":"ok","sameAddress":"yes","staleRemoveA":"ok"}   ← B 没有 fire
```

- 地址复用不是偶发：第一次循环就命中；Node 20.19 / 22.22 / 24.10 / 26.13 上都是 `sameAddress:"yes"`。
- 仓库自己的探针也测到了：`probe/run.mjs` 输出 `asyncHookProbe(3) 6x add/remove cycles {"reused":5,...}` —— 6 次里有 5 次地址被复用。

**为什么算 bug**

`node_api.go:284` 明确写着：「It is a no-op error — not a crash — to call this twice, or to call it for a handle this package never issued.」而实际行为是：不报错、并且**关掉了另一个毫不相干的 hook**（典型的后果是刷新/落盘/清理动作在退出时没执行）。这正是 `napi/handle_token.go` 为解决 `napi_ref`/`napi_deferred`/handle scope/async context 的"地址复用"而引入 token 的那一类失败，唯独 async cleanup hook 还留在裸指针上。

顺带一提：`napiGoAsyncCleanupHook` 里 `loadBox(cArg)`（`registry.go:349`）发生在 `asyncCleanupBoxes.LoadAndDelete`（`:356`）认领之前，另一个 goroutine 恰好在这两步之间 `RemoveAsyncCleanupHook` 会把 box 释放掉，trampoline 就会读到已释放的 C 内存（小概率，但方向是 UAF 而不是报错）。

**建议**：给 async cleanup hook 也发 token（用 Go 对象的地址做句柄，像其它 handle 族一样），`asyncCleanupLive` 改存 token；trampoline 先认领映射、再解 box。

---

## Bug 3：环境销毁后再 `AsyncWork.Delete` → 段错误

**位置**：`napi/async.go:116-133`（`Delete` 的状态机只有 `idle/queued/done/deleted`，完全不知道"环境已经没了"）

**症状**

Worker 里创建的 async work 在 Worker 结束后（工作项本身早已完成，`state == asyncDone`，按状态机"合法"）再从主线程 `Delete`，绑定把陈旧的 `napi_async_work` 直接转给引擎：

```
$ ./repro/3-asyncwork-env.sh
worker exited; deleting its async work from the main thread...
node exit status: 139  (SIGSEGV)
```

gdb 回溯（Node 26.13）：

```
#0 v8::internal::GlobalHandles::NodeSpace<...>::Release(...)
#1 node::AsyncResource::~AsyncResource()
#2 uvimpl::Work::~Work()
#3 napi_delete_async_work()
```

即 `delete work` 去释放一个属于**已经销毁的 worker isolate** 的 `v8::Global`。5/5 次复现；Node 20.19 / 22.22 / 24.10 / 26.13 全部段错误。

**诚实的边界**：我另写了一个纯 C addon（`ref/ref.c` 的 `createWork`/`deleteWork`）做对照，**同样的顺序下纯 C 也段错误**，所以这是引擎层面的契约（async work 必须在其环境销毁前删除）。但：

- README:70 的承诺是「Misuse returns errors, not crashes. Reference counts, deferreds, scopes, **async work** and threadsafe functions are tracked by the binding, so double-free-style mistakes surface as error values instead of segmentation faults.」
- 同一类问题在 TSFN 上已经修过（commit `ea3880a`：拿到引擎的 finalize 通知后一律返回 `napi_closing`，绝不转发）。AsyncWork 没有对应的通知/判断，状态机于是把这条"环境已经替你清掉"的误用当合法操作转发出去。

**建议**：`AsyncWork` 里记录创建它的环境（绑定已经有 `envRecord`/`liveEnvs` 这套机制），`Delete`/`Queue`/`Cancel` 发现该环境的记录已经消失（或传入的 `env` 不是创建者）时返回错误；或者在 `NewAsyncWork` 时注册一个 env cleanup hook 把工作项标记为 dead。两种做法都能把段错误变成返回值。

---

## Bug 4：句柄作用域的守卫只能报错，进程照样在回调返回时 abort

**位置**：`napi/scope_ref.go:57/72/93`（`OpenHandleScope` / `CloseHandleScope` / `CloseEscapableHandleScope`）

**症状**

Node 在每次 addon 回调返回后会断言作用域计数没变（`js_native_api_v8.h:94`，`Assertion failed: (open_handle_scopes) == (open_handle_scopes_before)`），不满足就 `SIGABRT`。两种用法都能触发：

```
$ ./repro/4-scope-abort.sh
--- leakScope
  #  Assertion failed: (open_handle_scopes) == (open_handle_scopes_before)
process died with status 134          ← 开了作用域没关

--- wrongKindClose
  #  Assertion failed: (open_handle_scopes) == (open_handle_scopes_before)
process died with status 134          ← 绑定"按文档"拒绝了错配的关闭，作用域仍然开着
```

（`leakScope` 在 20.19 / 22.22 / 24.10 / 26.13 上都是 exit 134。）

第二个用例才是真正扎心的地方：绑定用两套 token 集合区分 plain / escapable 作用域，`CloseEscapableHandleScope` 收到 plain 的 token 时**按设计**返回 `napi_invalid_arg`（DESIGN.md 引以为傲的一条），调用方拿到错误后无论怎么处理，回调一返回进程就 abort。也就是说这条"把崩溃变成错误"的守卫**没法被善用**。

**建议**：trampoline 退出时（`recover` 之前）把该次回调里仍然开着的、由绑定记录在 `handleScopeTokens`/`escapableScopeTokens` 里的作用域关掉，并把"你有作用域没关"作为错误/告警返回；至少也要在文档里写明这条断言的存在。

---

## 附注 5：`probe/run.mjs` 在 Node 24.10.0 上误报 `bugs=1`

`probe/run.mjs` 的 "panic path steady state" 用 20k 次 1KB panic 的 RSS 斜率做门槛（`GATE = 3MB`，跳过前 4 轮）。在 Node 24.10.0 上：

```
[BUG] panic path steady state  steady +3.7/2.7/-0.5MB vs jsThrow steady +0.0/0.0/0.0MB
BUG  panic path steady state: ...   bugs=1
```

但我把它拆成 10 轮单独跑，增量是 `11.05, 4.09, 1.43, 1.71, 3.93, 2.51, -0.16, 0.54, -0.43, 0.44`（MB）——先爬坡后回落，是分配器/堆高水位，不是线性泄漏（线性泄漏每轮应约 19MB）。被抽样的第 5–7 轮恰好是尖峰。Node 20/22/26 只是运气好没抽到。CI 的 deep job 固定 Node 22 所以一直是绿的；换到 24 就会红。

**建议**：门槛改成"最后 3 轮的最大值"之外再看趋势（例如要求 `sum(steady) > 0` 且每轮都超阈值），或把轮数从 7 提到 12。

---

## 这些问题在 Windows / macOS 上会发生吗

结论：**四条都与平台无关，根因不在 Linux 专属的那套机制里**（ELF 符号解析、`-z nodelete`、`pin_other.go`、Go 的信号处理与 V8 trap handler 链路我都专门查过，都是干净的）。它们只是"这轮在 Linux 上被逼出来了"，代码本身是同一份 Go + 同一份 node C++ 源码。

| # | 根因所在层 | Windows / macOS | 依据 |
|---|---|---|---|
| 1 | 纯 Go：`elementSize()` 的常量表 + 引擎的 `napi_get_typedarray_info`（`js_native_api_v8.cc:3379` 的 `IsFloat16Array()` 分支，无任何 `#ifdef`） | **会**。只取决于 Node 版本（有 `Float16Array` 的 ≥ 24），与 OS 无关 | 实测 Linux 24.10 / 26.13；映射代码无平台分支 |
| 2 | 纯 Go：`asyncCleanupLive` 用**引擎裸指针**做 key；引擎侧 `napi_remove_async_cleanup_hook` = `delete handle`（同一份 `node_api.cc`）；地址复用是分配器行为 | **会，已在 Windows 实测复现**：Windows LFH 对释放块做了随机化，所以不是第 1 轮就中——两次 CI 运行分别在第 2/4/92 轮和第 11/42/61 轮拿到复用；Linux/macOS（glibc / macOS malloc）第 1 轮就中。一旦复用，后果完全相同（`RemoveAsyncCleanupHook` 返回 `ok`，活着的 hook 再也不会跑） | 见下面的三平台实测表 |
| 3 | 引擎：`delete work` → `~AsyncResource` 去释放**已销毁 isolate** 的 `v8::Global`（V8 的 GlobalHandles 表平台无关）。纯 C addon 在 Linux 上同样崩，说明这是引擎契约 | **会，已实测**。Windows 上不是 `0xC0000005` 而是 **`0xC0000028`（STATUS_ASSERTION_FAILURE）**：V8 的 global handle 表在已销毁的 isolate 上直接断言（DESIGN.md 把这个码归给「进入已删除的 CRITICAL_SECTION」，这里是同一类断言失败），随后进程死；POSIX 上是 SIGSEGV | gdb 回溯在引擎内部；`ref/ref.c` 对照；三平台 CI |
| 4 | 引擎共享源码 `js_native_api_v8.h:94` 的 `CHECK_EQ(open_handle_scopes, ...)`；`CHECK` 在 release 里也编译（`util.h:181`，`ERROR_AND_ABORT`） | **会**。只是死法不同：非 Windows 走 `abort()`（SIGABRT / 134）；Windows 走 `_exit(node::ExitCode::kAbort)`，即 `_exit(134)`（`util.h:136`，注释原文 "Windows 8+ does not like abort() in Release mode"，`node_exit_code.h` 里 `V(Abort, 134)` 就是为了在 Windows 上归一化成 128+SIGABRT） | 源码引用 |
| 附注 5 | `probe/run.mjs` 的 RSS 采样门槛 | 与平台无关（Windows 的 RSS 口径不同，可能更容易或更难触发），仍是误报 | — |

也就是说，**唯一的平台差异是「怎么死」和「多久撞上」**：

- Bug 1：三平台完全一样，只取决于 Node 版本
- Bug 2：后果一样，但 Windows 的 LFH 会让它**晚很多**才发生（同一 commit 两次运行分别在第 2/4/92 轮和第 11/42/61 轮），Linux/macOS 第一次就中
- Bug 3：POSIX 上 SIGSEGV；Windows 上 `0xC0000028`（assertion）——都是进程直接死，没有错误返回的机会
- Bug 4：POSIX 上 `abort()` → SIGABRT；Windows 上 `_exit(ExitCode::Abort)` → 退出码同为 134
- Go panic → JS 异常（两边一样）

**在 Windows 上自行确认**（`repro/` 里同时给了不依赖 shell 的 `.mjs`，路径用 `fileURLToPath`，可以直接在 `cmd`/PowerShell` 里跑）：

```bat
go build -buildmode=c-shared -o example\goaddon.node .\example
go build -buildmode=c-shared -o audit\audit.node .\audit
node repro\1-float16.mjs        :: 期望 124 vs 258
node repro\2-hook-alias.mjs     :: 期望 control 有 "hook B fired"，stale 没有
node repro\3-asyncwork-env.mjs  :: 期望 node died with: exit status 3221225477 (0xc0000005)
node repro\4-scope-abort.mjs    :: 期望 node died: exit 134，assertion seen: true
```

四个 `.mjs` 我都在 Linux 上跑过，结果与 `.sh` 版本完全一致，所以 Windows 上只应出现"退出码/信号"的差异，判定条件不变。

---

## 三平台 × 三 Node 版本实测（GitHub Actions）

仓库：<https://github.com/all-thoughts-are-broken/napi-go-platform-audit>（公开）
workflow：`.github/workflows/audit.yml`，9 格矩阵，push 自动触发。复现在**子进程**里跑，崩溃被当作"结果"记录，不会让 job 变红。

每格先跑上游 79 项功能套件 —— **9 格全部 `ALL 79 CHECKS PASSED`**，这就是"现有覆盖抓不到这 4 条"的对照。随后四个复现的结果：

| 平台 | Node | ① Float16Array | ② 陈旧 hook 句柄 | ③ AsyncWork 跨环境 | ④ 作用域残留 |
|---|---|---|---|---|---|
| ubuntu | 22 | 跳过（无 Float16Array） | 第 **1** 轮复用 → B 被取消 | SIGSEGV | SIGABRT ×2 |
| ubuntu | 24 | **124 vs 258** | 第 1 轮 | SIGSEGV | SIGABRT ×2 |
| ubuntu | 26 | **124 vs 258** | 第 1 轮 | SIGSEGV | SIGABRT ×2 |
| macos | 22 | 跳过 | 第 1 轮 | SIGSEGV | SIGABRT ×2 |
| macos | 24 | **124 vs 258** | 第 1 轮 | SIGSEGV | SIGABRT ×2 |
| macos | 26 | **124 vs 258** | 第 1 轮 | SIGSEGV | SIGABRT ×2 |
| windows | 22 | 跳过 | 第 **92** 轮（上一轮 61） | **0xC0000028** | exit 134 ×2 |
| windows | 24 | **124 vs 258** | 第 **2** 轮（上一轮 11） | **0xC0000028** | exit 134 ×2 |
| windows | 26 | **124 vs 258** | 第 **4** 轮（上一轮 42） | **0xC0000028** | exit 134 ×2 |

两组轮数（2/4/92 与 11/42/61）来自同一 commit 的两次运行，差别只在 runner 的内存时序 —— 所以 Windows 上"单轮复现不出来"是 LFH 的随机化，不是机制不成立。每一格的 control 都确认了"正常注册的 hook 会在退出时跑"，stale 那格则确认它不跑。

机器可读的原始证据在每格的 job summary 和 artifact（`repro-out.md`），例如 Windows · Node 26 那格：

```
| 2-hook-alias.mjs   | exit 0 | reused at round 4; stale remove: ok; hook B fired - control: yes, stale: no |
| 3-asyncwork-env.mjs| exit 0 | exit status 3221225512 (0xc0000028)                                        |
| 4-scope-abort.mjs  | exit 0 | leakScope: exit 134; wrongKindClose: exit 134                              |
```

复现脚本按实测结果修正过两次，都是脚本自身的问题、不影响结论：② 原先只试一轮，Windows 上不复用就"看不见"，现在循环寻找被回收的地址并报告轮数；同一处 control 原先把 hook 也删掉了，导致 Windows 上误报 `control: no`，现在 control 只注册不删除。

---

## 修复与验证

四条都已修好，改动在两个 PR 里（**都没有动 `main`**，等你看过再合）：

- **napi-go#2** — <https://github.com/all-thoughts-are-broken/napi-go/pull/2>：`napi/` 下四个补丁 + CHANGELOG + 一个 `elementSize` 的单元测试
- **napi-go-platform-audit#1** — <https://github.com/all-thoughts-are-broken/napi-go-platform-audit/pull/1>：同一份修复 + 改造后的复现（输出 `RESULT` 行和 verdict）

| # | 改法 |
|---|---|
| ① | `elementSize` 补 `Float16Array → 2`，并改成 `(size, ok)`；未知类型返回错误而不是猜 1 字节（那个猜测正是截断的来源） |
| ② | async cleanup hook 的 caller handle 改成 token（`newTokenSet`，与 `refTokens` 同一套）；token 随 box 传给用户闭包，所以「已删除」是判定出来的，不再交给分配器 |
| ③ | `AsyncWork` 记录创建它的环境和该环境的 `envRecord`；`Delete`/`Queue`/`Cancel` 在环境已关闭时返回 `napi_invalid_arg` |
| ④ | 各回调 trampoline 记录进入时的作用域深度，退出时把本次回调残留的作用域按 LIFO 关掉并在 stderr 说明；Node 的 `CHECK_EQ` 因此不会再触发 |

**验证结果**

- 本机（Node 20.19 / 22.22 / 24.10 / 26.13）：`gofmt -l` 空、`go vet` 干净、`go test -race -count=3` 通过、79/79 功能、18/18 压力、两个探针套件 `bugs=0`、`GOEXPERIMENT=cgocheck2` 构建也过 79/79
- napi-go#2 的 CI：**14/14 全绿**（lint + ubuntu/macos/windows × Node 18/20/22/24 功能套件 + ubuntu Node 22 的 stress/probe）
- 审计仓库 PR 的 9 格矩阵：**9/9 全绿，每格 `## verdict: all fixed`**；同一批复现在 `main`（未修）上仍是 **4/4 BUG**

Windows · Node 26 那格的原始证据（修复后）：

```
| 1-float16.mjs       | PASS |    | 3-asyncwork-env.mjs | PASS |
| 2-hook-alias.mjs    | PASS |    | 4-scope-abort.mjs   | PASS |

RESULT hook {"controlFired":true,"staleFired":true,
             "staleRemove":"node-api: napi_invalid_arg: async cleanup hook handle is not live ...",
             "sameAddress":"no","aliasedAtRound":0}
RESULT asyncwork {"died":false,"how":"exit 0",
                  "delete":"node-api: napi_invalid_arg: async work (delete) outlived its environment ..."}
RESULT scope {"leakScope":{"died":false,"how":"exit 0","assertion":false}, ...}
```

两点需要你拍板的取舍：

- **③ 在环境正在关闭时拒绝了 `Delete`**，所以那个 box 会留在 Go 堆里直到进程结束。环境本身正在消亡，我选择泄漏而不是冒险转发；如果你更希望在关闭阶段仍然尝试删除，需要另找一个「环境已彻底销毁」的信号（现在用的是 `envShuttingDown` 就把记录摘掉的时机，比 isolate 真正析构更早，是偏保守的选择）。
- **④ 是唯一的行为变化**：以前「忘关作用域」会让进程 abort，现在由绑定代关并在 stderr 打一行。作用域里的值在回调返回后本来就是死的，所以不会让原本能跑的代码失效。

---

## Go 并发 / 多线程实测

这一节回答一个和前面四条不同的问题：**把 Go 塞进 Node 之后，Go 的多线程/调度会不会出问题。**
探针在 `audit/threads.go`（`threadStats`、`goStorm`、`asyncFlood`、`goSpin`、`goSpinYield`），
数据全部在本机（Deepin 23，4 线程 CPU，Node 26.13，Go 1.26）测得。

**结论先说：没有 goroutine / 线程泄漏，没有死锁，没有丢消息；唯一真实的问题是 CPU 密集 goroutine 造成的长尾延迟。**

### 1. goroutine 与线程计数

`threadStats` 报 `runtime.NumGoroutine()`、`/proc/self/task` 的线程数、`runtime.NumCgoCall()`。

| 场景 | goroutines | 线程 |
|---|---|---|
| 启动后 | 1 | 13 |
| 3 轮 ×（200 goroutine 的 TSFN storm + 400 并发 async work + 8 个 worker 各 50 goroutine） | 1 → 5，之后每轮恒定 | 13 → 21，之后恒定 |
| 同上，`GOMAXPROCS=1` | 1 → 5，恒定 | 12 → 16，恒定 |
| 32 个 worker 同时（每个 storm + async work） | 19 → 24 | 1 → 5 |

也就是说：并发一上来 goroutine 和线程各涨一波（Go 的 M、libuv 池线程），**然后平掉，不随轮数增长**；worker 反复创建/终止也没有留下线程。

### 2. 死锁探测：`GOMAXPROCS=1`

单 P 是最容易暴露锁序/忙等问题的地方，整套跑下来全过：

- `GOMAXPROCS=1 node --expose-gc example/test.mjs` → **79/79**
- `GOMAXPROCS=1 node --expose-gc stress/run_all.mjs` → **18/18**
- `GOMAXPROCS=1 node --expose-gc probe/run.mjs` → **bugs=0**

### 3. 唤醒与不丢消息

- 队列容量 1、50 个 goroutine 阻塞在 `Call(Blocking)`，然后 `Release(Abort)`：**50/50 全部**返回 `napi_closing`，0 个卡死。引擎自己只会唤醒一个（`DESIGN.md` 的 `Signal` vs `Broadcast`），其余靠绑定在 Go 里等。
- 200 个 goroutine × 50 次 `NonBlocking` 调用：`GOMAXPROCS=1` 下 **10000/10000 全部 dispatch**，`rejected=0`。

### 4. 长尾延迟（唯一的问题）

测量方式：JS 线程在一个 1.2s 窗口里连续调用一个极小的 addon 函数（`spinReport`，返回一个对象），用 `process.hrtime.bigint()` 记录每一次的往返耗时，取 p50/p99/max；后台同时跑不同数量的 CPU 密集 goroutine。

| 后台负载 | p50 | p99 | max |
|---|---|---|---|
| 无 | 3.7–6.2 µs | 9–16 µs | 0.3–2.5 ms |
| 另一个线程跑 **JavaScript** 忙循环（对照） | 6.4 µs | 12 µs | **4.6 ms** |
| 4 个 Go 紧循环 goroutine（= CPU 核数） | 6.2 µs | 9.6 µs | 14–24 ms |
| 40 个 | 6.3 µs | 12–14 µs | **196–248 ms** |
| 200 个，`GOMAXPROCS=4` | 6.2 µs | 15 µs | **317 ms** |
| 200 个，`GOMAXPROCS=1` | 4.1 µs | 10 µs | **4.17 s** |
| 40 个，但每 5000 次迭代 `runtime.Gosched()` | 6.2 µs | 28 µs | **10.9 ms** |

机理：cgo 回调进入 Go 要先拿到一个 P。CPU 密集 goroutine 把 P 全占住时，回调的 goroutine 只能排到 run queue 后面，等待时间约 **（可运行 goroutine 数 / GOMAXPROCS）× 抢占粒度（~10ms）**。对照实验说明这不是「CPU 被占满」的普遍现象——同样占满一个核的 JS 忙循环只造成 4.6ms 尾巴——而是 Go 调度器把回调路径和用户 goroutine 放进同一个队列的结果。

这**不是绑定的缺陷**：p50 完全不变、返回值正确、没有消息丢失。但它是一个操作层面的坑：**在 goroutine 里做重计算，会让每次 JS→Go 调用出现几百毫秒的偶发延迟；`GOMAXPROCS=1` 时能到秒级。**

可操作的三条缓解，都实测过：

1. CPU 密集循环里定期 `runtime.Gosched()`：196ms → **10.9ms**
2. 给 `GOMAXPROCS` 留余量：4 → 8 把 40 goroutine 的尾巴从 248ms 压到 149ms
3. 重计算挪出这个进程（子进程 / worker 的独立 runtime），别和回调路径抢 P

### 5. 新增的并发回归测试

`napi/handle_token_test.go` 里加了两个（`-race -count=5` 通过），本地已改好、还没提交：

- `TestScopeStackIsRaceFree`：8 个 goroutine 并发 push/pop，另一个 goroutine 扮演回调边界持续 `takeScopeAbove`，最后断言作用域栈回到 0
- `TestAsyncWorkRefusesADeadEnvironment`：把环境记录塞进 `liveEnvs` 再摘掉，断言 `usableIn` 由 nil 变成 `napi_invalid_arg`

---

## 已验证无问题的部分（避免重复劳动）

在同一台 Linux 机器、四个 Node 版本上跑过：

- `go build -buildmode=c-shared` + `node --expose-gc example/test.mjs` → **79/79**（20.19.0 / 22.22.2 / 24.10.0 / 26.13.1）
- `node --expose-gc stress/run_all.mjs` → **18/18**（同上四个版本）
- `node --expose-gc probe/run.mjs` → `bugs=0`（20/22/26；24 见附注 5）
- `node --expose-gc probe/edge.mjs` → `bugs=0`，9 条都是引擎本身的既定行为
- `go test -race -count=20 ./napi/...`、`gofmt -l .`、`go vet ./...` → 全干净
- 用 `GOEXPERIMENT=cgocheck2` 重建整个 addon 再跑 79 项 → 全过（没有非法的 cgo 指针传递）
- V8 `--stress-compaction` 下跑 79 项 → 全过（GC 时机相关的 UAF 没被触发）
- 转换函数**对拍**：UTF-8 / Latin-1 / UTF-16 读写（含孤立代理项、内嵌 NUL、非 BMP、5KB 长串）、`GetValueInt32/Uint32/Int64/Double/Bool`、BigInt 的 int64/uint64/words/sign，与 `Buffer.from(...)`、`charCodeAt`、`BigInt.asIntN` 逐项比对，0 处不一致
- `DefineProperties` / `DefineClass` **对拍**（手写 C addon `ref/ref.c`）：method/value/accessor 的属性位、`Object.keys` 顺序、`fn.name`、冻结对象上的失败状态码、重复键名、`undefined` 目标、`wrap`/`unwrap`/`remove_wrap` 的状态码 → 全部一致
- 同一进程里 4 份 addon 拷贝（4 个 Go runtime）交错调用 + 4 个 Worker 各加载不同拷贝 + terminate 后再用主线程的拷贝 → 无崩溃
- Worker 反复创建/终止 60 轮（TSFN + async work + refs + class）→ 无崩溃，Go 堆稳定（~237 KB，无线增长）
- 加载 addon 后 V8 的 wasm 越界陷阱处理器仍正常工作（SIGSEGV 链没被 Go runtime 破坏）
- `NODELETE` 确实由 Go 链接器写进 ELF（`readelf -d` 的 `FLAGS_1: NODELETE`），所以 `pin_other.go` 的"ELF 不用管"成立；worker-only 加载也验证过
- addon 里 144 个未定义符号与 `node` 导出的 `napi_*` 完全对得上（没有 Linux 上"未解析符号"的隐患）

## 复现方法

```sh
cd /root/xxx/napi-audit
./repro/1-float16.sh        # Bug 1
./repro/2-hook-alias.sh     # Bug 2
./repro/3-asyncwork-env.sh  # Bug 3（会打印 exit status: 139）
./repro/4-scope-abort.sh    # Bug 4（两个用例各 abort 一次）
```

`audit/`（探测用 addon）和 `ref/`（手写 C 对照 addon）都随仓库留在同一目录，`go build -buildmode=c-shared -o audit/audit.node ./audit` 可重建；`ref/ref.node` 用
`gcc -shared -fPIC -DNAPI_VERSION=8 -I include/node -o ref/ref.node ref/ref.c -Wl,--unresolved-symbols=ignore-all` 构建。
