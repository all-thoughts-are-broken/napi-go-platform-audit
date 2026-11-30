package main

// Concurrency probes: what the Go runtime does to the host process when many
// goroutines are alive and many threads call into Go.

import (
	"os"
	"runtime"
	"sync"
	"sync/atomic"
	"time"

	"github.com/all-thoughts-are-broken/napi-go/entry"
	"github.com/all-thoughts-are-broken/napi-go/napi"
)

func argInt(env napi.Env, v napi.Value, def int) int {
	if v == nil {
		return def
	}
	if n, err := napi.GetValueInt64(env, v); err == nil {
		return int(n)
	}
	return def
}

func setInt(env napi.Env, o napi.Value, k string, n int64) {
	v, _ := napi.CreateDouble(env, float64(n))
	napi.SetNamedProperty(env, o, k, v)
}

// countThreads is the number of tasks the kernel knows for this process
// (/proc/self/task, Linux only; -1 elsewhere).
func countThreads() int {
	entries, err := os.ReadDir("/proc/self/task")
	if err != nil {
		return -1
	}
	return len(entries)
}

// threadStats reports goroutines, OS threads, the cgo call counter and GOMAXPROCS.
func threadStats(env napi.Env, info napi.CallbackInfo) napi.Value {
	out, _ := napi.CreateObject(env)
	setInt(env, out, "goroutines", int64(runtime.NumGoroutine()))
	setInt(env, out, "threads", int64(countThreads()))
	setInt(env, out, "cgoCalls", runtime.NumCgoCall())
	setInt(env, out, "gomaxprocs", int64(runtime.GOMAXPROCS(0)))
	return out
}

// goStorm starts n goroutines, each holding one thread count of a threadsafe
// function and calling it `calls` times. It returns immediately; the JS side
// polls stormReport until running is false.
var storm struct {
	mu       sync.Mutex
	running  bool
	calls    atomic.Int64
	rejected atomic.Int64
	errs     atomic.Int64
}

func goStorm(env napi.Env, info napi.CallbackInfo) napi.Value {
	cb, _ := napi.GetCbInfo(env, info)
	n := argInt(env, cb.Args[0], 100)
	calls := argInt(env, cb.Args[1], 10)
	jsFn := cb.Args[2]

	tsfn, err := napi.NewThreadsafeFunction(env, jsFn, 0, n)
	if err != nil {
		napi.ThrowError(env, "AUDIT", err.Error())
		return nil
	}
	storm.mu.Lock()
	storm.running = true
	storm.calls.Store(0)
	storm.rejected.Store(0)
	storm.errs.Store(0)
	storm.mu.Unlock()

	go func() {
		var wg sync.WaitGroup
		wg.Add(n)
		for i := 0; i < n; i++ {
			go func() {
				defer wg.Done()
				for c := 0; c < calls; c++ {
					if err := tsfn.Call(func(napi.Env, napi.Value) {
						storm.calls.Add(1)
					}, napi.NonBlocking); err != nil {
						storm.rejected.Add(1)
					}
				}
				if err := tsfn.Release(napi.Release); err != nil {
					storm.errs.Add(1)
				}
			}()
		}
		wg.Wait()
		storm.mu.Lock()
		storm.running = false
		storm.mu.Unlock()
	}()
	return nil
}

func stormReport(env napi.Env, info napi.CallbackInfo) napi.Value {
	out, _ := napi.CreateObject(env)
	storm.mu.Lock()
	running := storm.running
	storm.mu.Unlock()
	setInt(env, out, "running", map[bool]int64{true: 1, false: 0}[running])
	setInt(env, out, "calls", storm.calls.Load())
	setInt(env, out, "rejected", storm.rejected.Load())
	setInt(env, out, "releaseErrors", storm.errs.Load())
	return out
}

// asyncFlood queues n async work items at once and resolves a promise when
// every complete callback has run, so many libuv pool threads enter Go.
func asyncFlood(env napi.Env, info napi.CallbackInfo) napi.Value {
	cb, _ := napi.GetCbInfo(env, info)
	n := argInt(env, cb.Args[0], 100)
	ms := argInt(env, cb.Args[1], 1)

	promise, deferred, err := napi.CreatePromise(env)
	if err != nil {
		napi.ThrowError(env, "AUDIT", err.Error())
		return nil
	}
	var done atomic.Int64
	for i := 0; i < n; i++ {
		var w *napi.AsyncWork
		var err error
		w, err = napi.NewAsyncWork(env, "flood",
			func(napi.Env) { time.Sleep(time.Duration(ms) * time.Millisecond) },
			func(e napi.Env, _ error) {
				_ = w.Delete(e)
				if done.Add(1) == int64(n) {
					r, _ := napi.CreateObject(e)
					napi.ResolveDeferred(e, deferred, r)
				}
			})
		if err != nil {
			napi.ThrowError(env, "AUDIT", err.Error())
			return nil
		}
		if err := w.Queue(env); err != nil {
			napi.ThrowError(env, "AUDIT", err.Error())
			return nil
		}
	}
	return promise
}

func init() {
	entry.Export("threadStats", threadStats)
	entry.Export("goStorm", goStorm)
	entry.Export("stormReport", stormReport)
	entry.Export("asyncFlood", asyncFlood)
}

// goSpin starts n goroutines that busy-loop in pure Go for ms milliseconds.
// They never touch JS: the point is to see whether CPU-bound Go work can starve
// the thread that is calling into the addon, or deadlock with it.
var spin = struct {
	running atomic.Int64
}{}

func goSpin(env napi.Env, info napi.CallbackInfo) napi.Value {
	cb, _ := napi.GetCbInfo(env, info)
	n := argInt(env, cb.Args[0], 100)
	ms := argInt(env, cb.Args[1], 1000)
	spin.running.Add(int64(n))
	for i := 0; i < n; i++ {
		go func() {
			deadline := time.Now().Add(time.Duration(ms) * time.Millisecond)
			x := 0
			for time.Now().Before(deadline) {
				x++
			}
			_ = x
			spin.running.Add(-1)
		}()
	}
	return nil
}

func spinReport(env napi.Env, info napi.CallbackInfo) napi.Value {
	out, _ := napi.CreateObject(env)
	setInt(env, out, "spinning", spin.running.Load())
	return out
}

func init() {
	entry.Export("goSpin", goSpin)
	entry.Export("spinReport", spinReport)
}

// goSpinYield is goSpin with runtime.Gosched() every few thousand iterations:
// the shape a well-behaved CPU-bound goroutine would have.
var spinYield = struct {
	running atomic.Int64
}{}

func goSpinYield(env napi.Env, info napi.CallbackInfo) napi.Value {
	cb, _ := napi.GetCbInfo(env, info)
	n := argInt(env, cb.Args[0], 100)
	ms := argInt(env, cb.Args[1], 1000)
	spinYield.running.Add(int64(n))
	for i := 0; i < n; i++ {
		go func() {
			deadline := time.Now().Add(time.Duration(ms) * time.Millisecond)
			x := 0
			for time.Now().Before(deadline) {
				for j := 0; j < 5000; j++ {
					x++
				}
				runtime.Gosched()
			}
			_ = x
			spinYield.running.Add(-1)
		}()
	}
	return nil
}

func init() { entry.Export("goSpinYield", goSpinYield) }
