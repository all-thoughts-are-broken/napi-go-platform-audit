package main

import (
	"fmt"
	"os"

	"github.com/all-thoughts-are-broken/napi-go/entry"
	"github.com/all-thoughts-are-broken/napi-go/napi"
)

// ---- async cleanup hook handle aliasing ----
//
// AddAsyncCleanupHook/RemoveAsyncCleanupHook key their liveness set on the
// engine's napi_async_cleanup_hook_handle pointer. The engine recycles those
// addresses, so a stale handle value can name a *new* hook.

var (
	aliasH1 napi.AsyncCleanupHookHandle
	aliasH2 napi.AsyncCleanupHookHandle
	hooks   = map[int]napi.AsyncCleanupHookHandle{}
	nextID  = 1
)

func logf(format string, a ...any) { fmt.Fprintf(os.Stderr, "[audit] "+format+"\n", a...) }

// addHook adds a hook that removes itself, returns its id.
func addHookImpl(env napi.Env) (int, error) {
	id := nextID
	nextID++
	h, err := napi.AddAsyncCleanupHook(env, func(h napi.AsyncCleanupHookHandle) {
		logf("hook %d fired", id)
		if err := napi.RemoveAsyncCleanupHook(h); err != nil {
			logf("hook %d could not close its handshake: %v", id, err)
		}
	})
	if err != nil {
		return 0, err
	}
	hooks[id] = h
	return id, nil
}

// hookAliasProbe: add h1, remove h1, add h2, remove h1 again (stale).
// Reports whether the stale remove hit the live h2.
func hookAliasProbe(env napi.Env, info napi.CallbackInfo) napi.Value {
	cb, _ := napi.GetCbInfo(env, info)
	rounds := 1
	if len(cb.Args) > 0 {
		if n, err := napi.GetValueInt64(env, cb.Args[0]); err == nil && n > 0 {
			rounds = int(n)
		}
	}
	aliasH1, aliasH2 = nil, nil
	reused := 0
	h1Status := "n/a"
	h2Status := "n/a"
	thirdStatus := "n/a"
	for i := 0; i < rounds; i++ {
		h, err := napi.AddAsyncCleanupHook(env, func(napi.AsyncCleanupHookHandle) {})
		if err != nil {
			logf("add failed: %v", err)
			break
		}
		h1 := h
		if err := napi.RemoveAsyncCleanupHook(h1); err != nil {
			logf("first remove failed: %v", err)
		}
		h2, err := napi.AddAsyncCleanupHook(env, func(h napi.AsyncCleanupHookHandle) {
			logf("second hook fired")
			if err := napi.RemoveAsyncCleanupHook(h); err != nil {
				logf("second hook could not close its handshake: %v", err)
			}
		})
		if err != nil {
			logf("second add failed: %v", err)
			break
		}
		if h1 == h2 {
			// The engine handed the freed address straight back: the stale
			// value now names the live hook.
			reused++
			if err := napi.RemoveAsyncCleanupHook(h1); err != nil {
				thirdStatus = "error: " + err.Error()
			} else {
				thirdStatus = "removed the LIVE hook through the stale handle"
				aliasH1, aliasH2 = h1, h2
				break
			}
		} else if err := napi.RemoveAsyncCleanupHook(h1); err != nil {
			thirdStatus = "correctly rejected: " + err.Error()
		} else {
			thirdStatus = "ACCEPTED a handle whose object was already freed"
		}
		// clean up the second hook so the loop can continue
		if err := napi.RemoveAsyncCleanupHook(h2); err != nil {
			logf("cleanup remove failed: %v", err)
		}
	}
	out, _ := napi.CreateObject(env)
	r, _ := napi.CreateStringUtf8(env, h1Status)
	napi.SetNamedProperty(env, out, "first", r)
	r2, _ := napi.CreateStringUtf8(env, h2Status)
	napi.SetNamedProperty(env, out, "second", r2)
	r3, _ := napi.CreateStringUtf8(env, thirdStatus)
	napi.SetNamedProperty(env, out, "staleRemove", r3)
	n, _ := napi.CreateInt64(env, int64(reused))
	napi.SetNamedProperty(env, out, "reused", n)
	alive, _ := napi.GetBoolean(env, aliasH2 != nil)
	napi.SetNamedProperty(env, out, "hitLiveHook", alive)
	return out
}

func init() { entry.Export("hookAliasProbe", hookAliasProbe) }

// hookRepro(mode, rounds) is the user-visible form of the aliasing bug.
//
//	control: add A, remove A, add B            → B runs at exit
//	stale:   ... then remove A again (the stale value)
//
// Whether that second remove hits B depends on the allocator handing the freed
// block straight back on the next add. On glibc that happens on the first try;
// other CRTs need more attempts, so the caller can ask for a search: the loop
// adds and removes a pair until the engine returns an address it already gave
// out, and only then does the stale remove.
var reproFired string

// fixtureA and fixtureB are the two hooks the reproduction treats as
// "an earlier hook" and "a later hook". They log when they run so the driver
// can tell whether the live one survived.
func fixtureA(napi.AsyncCleanupHookHandle) {
	logf("hook A fired")
	reproFired += "A "
}

func fixtureB(h napi.AsyncCleanupHookHandle) {
	logf("hook B fired")
	reproFired += "B "
	napi.RemoveAsyncCleanupHook(h)
}

// hookRepro(mode, rounds) is the user-visible form of the aliasing bug.
//
//	control: register one hook and keep it — it must run at exit.
//	stale:   remove a hook, register another, then remove the first one again.
//
// On a build whose handle is the engine's own pointer, that stale value only
// names the live hook when the allocator recycled the address, so the stale
// case searches for a recycled address first (glibc: round 1, Windows LFH:
// rounds 2-92). When the handle is a token no address is ever recycled, so the
// search finds nothing and the stale removal is made against a fresh pair —
// which is exactly the path that must answer with an error and leave the live
// hook alone.
func hookRepro(env napi.Env, info napi.CallbackInfo) napi.Value {
	cb, _ := napi.GetCbInfo(env, info)
	mode, _ := napi.GetValueStringUtf8(env, cb.Args[0])
	rounds := 1
	if len(cb.Args) > 1 {
		if n, err := napi.GetValueInt32(env, cb.Args[1]); err == nil && n > 1 {
			rounds = int(n)
		}
	}
	out, _ := napi.CreateObject(env)
	reproFired = ""
	setStr(env, out, "mode", mode)

	if mode != "stale" {
		if _, err := napi.AddAsyncCleanupHook(env, fixtureB); err != nil {
			setStr(env, out, "addB", err.Error())
		}
		return out
	}

	// Phase 1: look for an address the engine hands back.
	var stale napi.AsyncCleanupHookHandle
	aliased := 0
	for i := 1; i <= rounds; i++ {
		a, err := napi.AddAsyncCleanupHook(env, fixtureA)
		if err != nil {
			setStr(env, out, "addA", err.Error())
			return out
		}
		if err := napi.RemoveAsyncCleanupHook(a); err != nil {
			setStr(env, out, "removeA", err.Error())
			return out
		}
		b, err := napi.AddAsyncCleanupHook(env, fixtureB)
		if err != nil {
			setStr(env, out, "addB", err.Error())
			return out
		}
		if a == b {
			stale, aliased = a, i
			break
		}
		_ = napi.RemoveAsyncCleanupHook(b) // different address: try again
	}
	setNum(env, out, "searchedRounds", float64(rounds))

	if aliased > 0 {
		setNum(env, out, "aliasedAtRound", float64(aliased))
		setStr(env, out, "sameAddress", "yes")
	} else {
		// Phase 2: no recycling (or handles are tokens). Fresh pair, B kept.
		a, err := napi.AddAsyncCleanupHook(env, fixtureA)
		if err != nil {
			setStr(env, out, "addA", err.Error())
			return out
		}
		if err := napi.RemoveAsyncCleanupHook(a); err != nil {
			setStr(env, out, "removeA", err.Error())
			return out
		}
		if _, err := napi.AddAsyncCleanupHook(env, fixtureB); err != nil {
			setStr(env, out, "addB", err.Error())
			return out
		}
		stale = a
		setStr(env, out, "sameAddress", "no")
	}
	setStr(env, out, "staleRemove", errStr(napi.RemoveAsyncCleanupHook(stale)))
	return out
}

func init() { entry.Export("hookRepro", hookRepro) }
