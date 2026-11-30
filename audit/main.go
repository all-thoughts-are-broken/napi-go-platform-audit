// Command audit is a scratch addon used to differential-test the binding
// against a hand-written C addon (ref/ref.node).
package main

import (
	"github.com/all-thoughts-are-broken/napi-go/entry"
	"github.com/all-thoughts-are-broken/napi-go/napi"
	"math"
	"time"
)

func setStr(env napi.Env, o napi.Value, k, v string) {
	s, _ := napi.CreateStringUtf8(env, v)
	napi.SetNamedProperty(env, o, k, s)
}

func setBool(env napi.Env, o napi.Value, k string, b bool) {
	v, _ := napi.GetBoolean(env, b)
	napi.SetNamedProperty(env, o, k, v)
}

func setNum(env napi.Env, o napi.Value, k string, d float64) {
	v, _ := napi.CreateDouble(env, d)
	napi.SetNamedProperty(env, o, k, v)
}

// statusOf mirrors the C probe's "%d" of napi_status.
func statusOf(env napi.Env, o napi.Value, k string, err error) {
	st, _ := napi.AsStatus(err)
	setStr(env, o, k, itoa(int(st)))
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}

// ---- method / getter / setter callbacks ----

func methodCb(env napi.Env, info napi.CallbackInfo) napi.Value {
	cb, _ := napi.GetCbInfo(env, info)
	out, _ := napi.CreateObject(env)
	setBool(env, out, "dataNonNull", cb.Data != nil)
	data := ""
	if cb.Data != nil {
		v, err := napi.GetInstanceData(env)
		_ = v
		_ = err
	}
	setStr(env, out, "data", data)
	return out
}

func getterCb(env napi.Env, info napi.CallbackInfo) napi.Value {
	v, _ := napi.CreateStringUtf8(env, "")
	return v
}

func setterCb(env napi.Env, info napi.CallbackInfo) napi.Value { return nil }

// props mirrors ref.c: method, value, accessor, all with attributes 0.
func props(env napi.Env, info napi.CallbackInfo) napi.Value {
	obj, _ := napi.CreateObject(env)
	num, _ := napi.CreateInt32(env, 42)
	err := napi.DefineProperties(env, obj, []napi.PropertyDescriptor{
		{Name: "m", Method: methodCb, Attributes: napi.Default},
		{Name: "v", Value: num, Attributes: napi.Default},
		{Name: "acc", Getter: getterCb, Setter: setterCb, Attributes: napi.Default},
	})
	out, _ := napi.CreateObject(env)
	statusOf(env, out, "status", err)

	// per-key descriptor flags, computed JS-side for the C version; here we
	// dump the same information with the JS reflection API.
	global, _ := napi.GetGlobal(env)
	object, _ := napi.GetNamedProperty(env, global, "Object")
	getOwn, _ := napi.GetNamedProperty(env, object, "getOwnPropertyDescriptor")
	for _, key := range []string{"m", "v", "acc"} {
		k, _ := napi.CreateStringUtf8(env, key)
		desc, err := napi.CallFunction(env, object, getOwn, obj, k)
		if err != nil {
			continue
		}
		flags, _ := napi.CreateObject(env)
		for _, bk := range []string{"writable", "enumerable", "configurable"} {
			pv, _ := napi.GetNamedProperty(env, desc, bk)
			if pv == nil {
				continue
			}
			b, err := napi.GetValueBool(env, pv)
			setBool(env, flags, bk, err == nil && b)
		}
		for _, fk := range []string{"get", "set"} {
			pv, err := napi.GetNamedProperty(env, desc, fk)
			ok := false
			if err == nil && pv != nil {
				if t, e := napi.Typeof(env, pv); e == nil && t == napi.TypeFunction {
					ok = true
				}
			}
			setBool(env, flags, "has"+string(fk[0]-32)+fk[1:], ok)
		}
		if pv, err := napi.GetNamedProperty(env, desc, "value"); err == nil && pv != nil {
			if t, e := napi.Typeof(env, pv); e == nil && t == napi.TypeFunction {
				if nm, err := napi.GetNamedProperty(env, pv, "name"); err == nil {
					if s, err := napi.GetValueStringUtf8(env, nm); err == nil {
						setStr(env, flags, "valueName", s)
					}
				}
				if lv, err := napi.GetNamedProperty(env, pv, "length"); err == nil {
					if n, err := napi.GetValueUint32(env, lv); err == nil {
						setNum(env, flags, "valueLength", float64(n))
					}
				}
			}
		}
		napi.SetNamedProperty(env, out, key, flags)
	}
	// keys
	keys, _ := napi.GetPropertyNames(env, obj)
	n, _ := napi.GetArrayLength(env, keys)
	joined := ""
	for i := uint32(0); i < n; i++ {
		e, _ := napi.GetElement(env, keys, i)
		s, _ := napi.GetValueStringUtf8(env, e)
		if i > 0 {
			joined += ","
		}
		joined += s
	}
	setStr(env, out, "keys", joined)
	// call the method and the getter
	m, _ := napi.GetNamedProperty(env, obj, "m")
	undef, _ := napi.GetUndefined(env)
	if res, err := napi.CallFunction(env, obj, m, undef); err == nil {
		napi.SetNamedProperty(env, out, "mCall", res)
	}
	accv, _ := napi.GetNamedProperty(env, obj, "acc")
	accStr, _ := napi.GetValueStringUtf8(env, accv)
	setStr(env, out, "accValue", accStr)
	return out
}

func propsFrozen(env napi.Env, info napi.CallbackInfo) napi.Value {
	obj, _ := napi.CreateObject(env)
	napi.ObjectFreeze(env, obj)
	num, _ := napi.CreateInt32(env, 1)
	e1 := napi.DefineProperties(env, obj, []napi.PropertyDescriptor{
		{Name: "m", Method: methodCb},
	})
	e2 := napi.DefineProperties(env, obj, []napi.PropertyDescriptor{
		{Name: "val", Value: num},
	})
	out, _ := napi.CreateObject(env)
	statusOf(env, out, "method", e1)
	statusOf(env, out, "value", e2)
	return out
}

func makeClass(env napi.Env, info napi.CallbackInfo) napi.Value {
	cls, err := napi.DefineClass(env, napi.ClassDescriptor{
		Name:        "AuditClass",
		Constructor: methodCb,
		Properties: []napi.PropertyDescriptor{
			{Name: "inst", Method: methodCb, Attributes: napi.DefaultMethod},
			{Name: "stat", Method: methodCb, Attributes: napi.Static | napi.DefaultMethod},
			{Name: "getter", Getter: getterCb, Attributes: napi.Default | napi.Enumerable},
		},
	})
	if err != nil {
		napi.ThrowError(env, "AUDIT", err.Error())
		return nil
	}
	return cls
}

func cbargs(env napi.Env, info napi.CallbackInfo) napi.Value {
	cb, err := napi.GetCbInfo(env, info)
	out, _ := napi.CreateObject(env)
	statusOf(env, out, "status", err)
	setNum(env, out, "argc", float64(len(cb.Args)))
	setBool(env, out, "dataNonNull", cb.Data != nil)
	global, _ := napi.GetGlobal(env)
	eq, err := napi.StrictEquals(env, cb.This, global)
	setBool(env, out, "thisIsGlobal", err == nil && eq)
	return out
}

func arrays(env napi.Env, info napi.CallbackInfo) napi.Value {
	out, _ := napi.CreateObject(env)
	_, err := napi.CreateArrayWithLength(env, 0)
	_ = err
	nobj, _ := napi.CreateObject(env)
	_, err = napi.GetArrayLength(env, nobj)
	statusOf(env, out, "lenOfObject", err)
	return out
}

func wraps(env napi.Env, info napi.CallbackInfo) napi.Value {
	out, _ := napi.CreateObject(env)
	obj, _ := napi.CreateObject(env)
	payload := 7
	e1 := napi.Wrap(env, obj, &payload, nil)
	statusOf(env, out, "wrap", e1)
	e2 := napi.Wrap(env, obj, &payload, nil)
	statusOf(env, out, "wrapTwice", e2)
	got, e3 := napi.Unwrap(env, obj)
	statusOf(env, out, "unwrap", e3)
	setBool(env, out, "same", got == &payload)
	_, e4 := napi.RemoveWrap(env, obj)
	statusOf(env, out, "removeWrap", e4)
	_, e5 := napi.Unwrap(env, obj)
	statusOf(env, out, "unwrapAfterRemove", e5)
	return out
}

func init() {
	entry.Export("props", props)
	entry.Export("propsFrozen", propsFrozen)
	entry.Export("makeClass", makeClass)
	entry.Export("cbargs", cbargs)
	entry.Export("arrays", arrays)
	entry.Export("wraps", wraps)
}

func main() {}

// ---- leak probes ----

func stats(env napi.Env, info napi.CallbackInfo) napi.Value {
	al, fr := napi.DebugStats()
	out, _ := napi.CreateObject(env)
	n, _ := napi.CreateDouble(env, float64(al))
	napi.SetNamedProperty(env, out, "allocated", n)
	f, _ := napi.CreateDouble(env, float64(fr))
	napi.SetNamedProperty(env, out, "freed", f)
	o, _ := napi.CreateDouble(env, float64(al-fr))
	napi.SetNamedProperty(env, out, "outstanding", o)
	return out
}

// extBufFromBytes makes a Buffer over a Go slice (never exercised by the
// repo's own suites) and returns a copy of its bytes.
func extBufFromBytes(env napi.Env, info napi.CallbackInfo) napi.Value {
	cb, _ := napi.GetCbInfo(env, info)
	src, _ := napi.GetValueStringUtf8(env, cb.Args[0])
	b := []byte(src)
	v, err := napi.CreateExternalBufferFromBytes(env, b, nil)
	if err != nil {
		napi.ThrowError(env, "AUDIT", err.Error())
		return nil
	}
	info2, err := napi.GetBufferInfo(env, v)
	if err != nil {
		napi.ThrowError(env, "AUDIT", err.Error())
		return nil
	}
	out, _ := napi.CreateStringUtf8(env, string(info2.Data))
	return out
}

// extArrayBufFromBytes is the tested sibling, for comparison.
func extArrayBufFromBytes(env napi.Env, info napi.CallbackInfo) napi.Value {
	cb, _ := napi.GetCbInfo(env, info)
	src, _ := napi.GetValueStringUtf8(env, cb.Args[0])
	b := []byte(src)
	v, err := napi.CreateExternalArrayBufferFromBytes(env, b, nil)
	if err != nil {
		napi.ThrowError(env, "AUDIT", err.Error())
		return nil
	}
	i, err := napi.GetArrayBufferInfo(env, v)
	if err != nil {
		napi.ThrowError(env, "AUDIT", err.Error())
		return nil
	}
	out, _ := napi.CreateStringUtf8(env, string(i.Data))
	return out
}

// extBufTruncated reports the byte length JS sees for a Buffer made from b.
func extBufBytes(env napi.Env, info napi.CallbackInfo) napi.Value {
	cb, _ := napi.GetCbInfo(env, info)
	src, _ := napi.GetValueStringUtf8(env, cb.Args[0])
	b := []byte(src)
	v, err := napi.CreateExternalBufferFromBytes(env, b, nil)
	if err != nil {
		napi.ThrowError(env, "AUDIT", err.Error())
		return nil
	}
	n, err := napi.GetNamedProperty(env, v, "length")
	if err != nil {
		return nil
	}
	return n
}

func init() {
	entry.Export("stats", stats)
	entry.Export("extBufFromBytes", extBufFromBytes)
	entry.Export("extArrayBufFromBytes", extArrayBufFromBytes)
	entry.Export("extBufBytes", extBufBytes)
}

// ---- length/limits probes: does a silly size come back as an error? ----

func probeArrayLen(env napi.Env, info napi.CallbackInfo) napi.Value {
	cb, _ := napi.GetCbInfo(env, info)
	n, _ := napi.GetValueInt64(env, cb.Args[0])
	out, _ := napi.CreateObject(env)
	v, err := napi.CreateArrayWithLength(env, int(n))
	if err != nil {
		setStr(env, out, "err", err.Error())
	} else {
		l, lerr := napi.GetArrayLength(env, v)
		setNum(env, out, "length", float64(l))
		setStr(env, out, "lenErr", errStr(lerr))
	}
	return out
}

func probeArrayBufferLen(env napi.Env, info napi.CallbackInfo) napi.Value {
	cb, _ := napi.GetCbInfo(env, info)
	n, _ := napi.GetValueInt64(env, cb.Args[0])
	out, _ := napi.CreateObject(env)
	_, data, err := napi.CreateArrayBuffer(env, uint64(n))
	if err != nil {
		setStr(env, out, "err", err.Error())
	} else {
		setNum(env, out, "len", float64(len(data)))
	}
	return out
}

func probeBufferLen(env napi.Env, info napi.CallbackInfo) napi.Value {
	cb, _ := napi.GetCbInfo(env, info)
	n, _ := napi.GetValueInt64(env, cb.Args[0])
	out, _ := napi.CreateObject(env)
	_, data, err := napi.CreateBuffer(env, uint64(n))
	if err != nil {
		setStr(env, out, "err", err.Error())
	} else {
		setNum(env, out, "len", float64(len(data)))
	}
	return out
}

// bigintCreate with a huge word count / odd sign
func probeBigIntMake(env napi.Env, info napi.CallbackInfo) napi.Value {
	cb, _ := napi.GetCbInfo(env, info)
	sign, _ := napi.GetValueInt64(env, cb.Args[0])
	count, _ := napi.GetValueInt64(env, cb.Args[1])
	out, _ := napi.CreateObject(env)
	words := make([]uint64, count)
	for i := range words {
		words[i] = uint64(i) + 1
	}
	v, err := napi.CreateBigIntWords(env, int(sign), words)
	if err != nil {
		setStr(env, out, "err", err.Error())
	} else {
		if t, e := napi.Typeof(env, v); e == nil {
			setNum(env, out, "typeof", float64(t))
		}
	}
	return out
}

func init() {
	entry.Export("probeArrayLen", probeArrayLen)
	entry.Export("probeArrayBufferLen", probeArrayBufferLen)
	entry.Export("probeBufferLen", probeBufferLen)
	entry.Export("probeBigIntMake", probeBigIntMake)
}

// taProbe reports what GetTypedArrayInfo says about a typed array.
func taProbe(env napi.Env, info napi.CallbackInfo) napi.Value {
	cb, _ := napi.GetCbInfo(env, info)
	out, _ := napi.CreateObject(env)
	ti, err := napi.GetTypedArrayInfo(env, cb.Args[0])
	if err != nil {
		setStr(env, out, "err", err.Error())
		return out
	}
	setNum(env, out, "type", float64(ti.Type))
	setNum(env, out, "length", float64(ti.Length))
	setNum(env, out, "dataLen", float64(len(ti.Data)))
	setNum(env, out, "byteOffset", float64(ti.ByteOffset))
	if len(ti.Data) > 0 {
		setNum(env, out, "first", float64(ti.Data[0]))
		setNum(env, out, "last", float64(ti.Data[len(ti.Data)-1]))
	}
	return out
}

func init() { entry.Export("taProbe", taProbe) }

// ---- async work outliving its environment ----

var heldWork *napi.AsyncWork

func asyncHold(env napi.Env, info napi.CallbackInfo) napi.Value {
	w, err := napi.NewAsyncWork(env, "hold",
		func(napi.Env) {},
		func(e napi.Env, err error) {})
	if err != nil {
		napi.ThrowError(env, "AUDIT", err.Error())
		return nil
	}
	if err := w.Queue(env); err != nil {
		napi.ThrowError(env, "AUDIT", err.Error())
		return nil
	}
	heldWork = w
	return nil
}

func asyncHoldDelete(env napi.Env, info napi.CallbackInfo) napi.Value {
	out, _ := napi.CreateObject(env)
	if heldWork == nil {
		setStr(env, out, "err", "no work held")
		return out
	}
	setStr(env, out, "delete", errStr(heldWork.Delete(env)))
	setStr(env, out, "delete2", errStr(heldWork.Delete(env)))
	return out
}

func init() {
	entry.Export("asyncHold", asyncHold)
	entry.Export("asyncHoldDelete", asyncHoldDelete)
}

// ---- define_properties failure statuses (compare with ref/ref.node) ----

func propsAccessorFrozen(env napi.Env, info napi.CallbackInfo) napi.Value {
	obj, _ := napi.CreateObject(env)
	napi.ObjectFreeze(env, obj)
	err := napi.DefineProperties(env, obj, []napi.PropertyDescriptor{
		{Name: "acc", Getter: getterCb, Setter: setterCb},
	})
	pending, _ := napi.IsExceptionPending(env)
	if pending {
		napi.GetAndClearLastException(env)
	}
	out, _ := napi.CreateObject(env)
	statusOf(env, out, "status", err)
	setBool(env, out, "pending", pending)
	return out
}

func propsDup(env napi.Env, info napi.CallbackInfo) napi.Value {
	obj, _ := napi.CreateObject(env)
	v1, _ := napi.CreateInt32(env, 1)
	v2, _ := napi.CreateInt32(env, 2)
	err := napi.DefineProperties(env, obj, []napi.PropertyDescriptor{
		{Name: "a", Value: v1},
		{Name: "a", Value: v2},
	})
	out, _ := napi.CreateObject(env)
	statusOf(env, out, "status", err)
	return out
}

func propsUndefined(env napi.Env, info napi.CallbackInfo) napi.Value {
	undef, _ := napi.GetUndefined(env)
	v1, _ := napi.CreateInt32(env, 1)
	err := napi.DefineProperties(env, undef, []napi.PropertyDescriptor{
		{Name: "a", Value: v1},
	})
	pending, _ := napi.IsExceptionPending(env)
	if pending {
		napi.GetAndClearLastException(env)
	}
	out, _ := napi.CreateObject(env)
	statusOf(env, out, "status", err)
	setBool(env, out, "pending", pending)
	return out
}

func init() {
	entry.Export("propsAccessorFrozen", propsAccessorFrozen)
	entry.Export("propsDup", propsDup)
	entry.Export("propsUndefined", propsUndefined)
}

// mkTypedArray(ab, type, length, byteOffset)
func mkTypedArray(env napi.Env, info napi.CallbackInfo) napi.Value {
	cb, _ := napi.GetCbInfo(env, info)
	typ, _ := napi.GetValueUint32(env, cb.Args[1])
	length, _ := napi.GetValueUint32(env, cb.Args[2])
	off, _ := napi.GetValueUint32(env, cb.Args[3])
	v, err := napi.CreateTypedArray(env, napi.TypedArrayType(typ), uint64(length), cb.Args[0], uint64(off))
	if err != nil {
		napi.ThrowError(env, "AUDIT", err.Error())
		return nil
	}
	return v
}

func init() { entry.Export("mkTypedArray", mkTypedArray) }

// ---- Float16Array read helper: what a real addon would write ----

func sumF16(env napi.Env, info napi.CallbackInfo) napi.Value {
	cb, _ := napi.GetCbInfo(env, info)
	ti, err := napi.GetTypedArrayInfo(env, cb.Args[0])
	if err != nil {
		napi.ThrowError(env, "AUDIT", err.Error())
		return nil
	}
	if ti.Type != napi.TypedArrayType(11) { // no Go constant for napi_float16_array
		napi.ThrowTypeError(env, "", "expected a Float16Array")
		return nil
	}
	// The documented contract: Data covers exactly Length elements.
	// Length*2 bytes are needed here; the binding hands back Length bytes.
	sum := 0.0
	for i := uint64(0); i < ti.Length; i++ {
		bits := uint16(ti.Data[i*2]) | uint16(ti.Data[i*2+1])<<8
		sum += float16ToFloat64(bits)
	}
	out, _ := napi.CreateDouble(env, sum)
	return out
}

// float16ToFloat64 converts an IEEE half to a double (no Go Float16 type).
func float16ToFloat64(h uint16) float64 {
	sign := 1.0
	if h&0x8000 != 0 {
		sign = -1
	}
	exp := int((h >> 10) & 0x1f)
	frac := uint64(h & 0x3ff)
	switch exp {
	case 0:
		return sign * float64(frac) / 1024 * pow2(-14)
	case 0x1f:
		if frac == 0 {
			return sign * inf()
		}
		return nan()
	}
	return sign * (1 + float64(frac)/1024) * pow2(exp-15)
}

func pow2(n int) float64 {
	r := 1.0
	if n >= 0 {
		for i := 0; i < n; i++ {
			r *= 2
		}
	} else {
		for i := 0; i < -n; i++ {
			r /= 2
		}
	}
	return r
}

func inf() float64 { return math.Inf(1) }
func nan() float64 { return math.NaN() }

func init() { entry.Export("sumF16", sumF16) }

// ---- unbalanced handle scopes ----

func leakScope(env napi.Env, info napi.CallbackInfo) napi.Value {
	if _, err := napi.OpenHandleScope(env); err != nil { // never closed
		napi.ThrowError(env, "AUDIT", err.Error())
		return nil
	}
	v, _ := napi.CreateStringUtf8(env, "leaked scope")
	return v
}

func wrongKindClose(env napi.Env, info napi.CallbackInfo) napi.Value {
	sc, err := napi.OpenHandleScope(env)
	if err != nil {
		napi.ThrowError(env, "AUDIT", err.Error())
		return nil
	}
	// user believes this closes the plain scope; the binding refuses it
	cerr := napi.CloseEscapableHandleScope(env, napi.EscapableHandleScope(sc))
	out, _ := napi.CreateStringUtf8(env, "closed?")
	if cerr != nil {
		_ = cerr
	}
	return out
}

func init() {
	entry.Export("leakScope", leakScope)
	entry.Export("wrongKindClose", wrongKindClose)
}

// ---- threadsafe function with an initial thread count of 0 ----

func tsfnZero(env napi.Env, info napi.CallbackInfo) napi.Value {
	cb, _ := napi.GetCbInfo(env, info)
	out, _ := napi.CreateObject(env)
	tsfn, err := napi.NewThreadsafeFunction(env, cb.Args[0], 0, 0) // 0 threads
	if err != nil {
		setStr(env, out, "create", err.Error())
		return out
	}
	setStr(env, out, "create", "ok")
	setStr(env, out, "acquire", errStr(tsfn.Acquire()))
	setStr(env, out, "call", errStr(tsfn.Call(func(napi.Env, napi.Value) {}, napi.NonBlocking)))
	setStr(env, out, "release", errStr(tsfn.Release(napi.Release)))
	return out
}

func init() { entry.Export("tsfnZero", tsfnZero) }

// asyncSlow creates a work item that keeps running for a while.
func asyncSlow(env napi.Env, info napi.CallbackInfo) napi.Value {
	cb, _ := napi.GetCbInfo(env, info)
	ms, _ := napi.GetValueInt32(env, cb.Args[0])
	w, err := napi.NewAsyncWork(env, "slow",
		func(napi.Env) { time.Sleep(time.Duration(ms) * time.Millisecond) },
		func(napi.Env, error) {})
	if err != nil {
		napi.ThrowError(env, "AUDIT", err.Error())
		return nil
	}
	if err := w.Queue(env); err != nil {
		napi.ThrowError(env, "AUDIT", err.Error())
		return nil
	}
	heldWork = w
	return nil
}

func asyncHoldCancel(env napi.Env, info napi.CallbackInfo) napi.Value {
	out, _ := napi.CreateObject(env)
	if heldWork == nil {
		setStr(env, out, "err", "no work held")
		return out
	}
	setStr(env, out, "cancel", errStr(heldWork.Cancel(env)))
	return out
}

func init() {
	entry.Export("asyncSlow", asyncSlow)
	entry.Export("asyncHoldCancel", asyncHoldCancel)
}
