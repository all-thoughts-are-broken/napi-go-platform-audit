package main

import (
	"fmt"

	"github.com/all-thoughts-are-broken/napi-go/entry"
	"github.com/all-thoughts-are-broken/napi-go/napi"
)

// conversions: the Go wrappers vs what JavaScript itself says the answer is.

func toArray(env napi.Env, b []byte) napi.Value {
	arr, _ := napi.CreateArrayWithLength(env, len(b))
	for i, c := range b {
		v, _ := napi.CreateUint32(env, uint32(c))
		napi.SetElement(env, arr, uint32(i), v)
	}
	return arr
}

func toArray16(env napi.Env, u []uint16) napi.Value {
	arr, _ := napi.CreateArrayWithLength(env, len(u))
	for i, c := range u {
		v, _ := napi.CreateUint32(env, uint32(c))
		napi.SetElement(env, arr, uint32(i), v)
	}
	return arr
}

func fromArray(env napi.Env, v napi.Value) ([]byte, error) {
	n, err := napi.GetArrayLength(env, v)
	if err != nil {
		return nil, err
	}
	out := make([]byte, n)
	for i := uint32(0); i < n; i++ {
		e, err := napi.GetElement(env, v, i)
		if err != nil {
			return nil, err
		}
		x, err := napi.GetValueUint32(env, e)
		if err != nil {
			return nil, err
		}
		out[i] = byte(x)
	}
	return out, nil
}

func fromArray16(env napi.Env, v napi.Value) ([]uint16, error) {
	n, err := napi.GetArrayLength(env, v)
	if err != nil {
		return nil, err
	}
	out := make([]uint16, n)
	for i := uint32(0); i < n; i++ {
		e, err := napi.GetElement(env, v, i)
		if err != nil {
			return nil, err
		}
		x, err := napi.GetValueUint32(env, e)
		if err != nil {
			return nil, err
		}
		out[i] = uint16(x)
	}
	return out, nil
}

func errStr(err error) string {
	if err == nil {
		return "ok"
	}
	return err.Error()
}

// readStrings(s) -> {utf8: [bytes], latin1: [bytes], utf16: [units]}
func readStrings(env napi.Env, info napi.CallbackInfo) napi.Value {
	cb, _ := napi.GetCbInfo(env, info)
	out, _ := napi.CreateObject(env)
	u8, e1 := napi.GetValueStringUtf8(env, cb.Args[0])
	napi.SetNamedProperty(env, out, "utf8", toArray(env, []byte(u8)))
	setStr(env, out, "utf8Err", errStr(e1))
	l1, e2 := napi.GetValueStringLatin1(env, cb.Args[0])
	napi.SetNamedProperty(env, out, "latin1", toArray(env, []byte(l1)))
	setStr(env, out, "latin1Err", errStr(e2))
	u16, e3 := napi.GetValueStringUtf16(env, cb.Args[0])
	napi.SetNamedProperty(env, out, "utf16", toArray16(env, u16))
	setStr(env, out, "utf16Err", errStr(e3))
	return out
}

// makeStrings([bytes], [bytes], [units]) -> {utf8, latin1, utf16}
func makeStrings(env napi.Env, info napi.CallbackInfo) napi.Value {
	cb, _ := napi.GetCbInfo(env, info)
	out, _ := napi.CreateObject(env)
	if len(cb.Args) > 0 {
		if b, err := fromArray(env, cb.Args[0]); err == nil {
			if v, err := napi.CreateStringUtf8(env, string(b)); err == nil {
				napi.SetNamedProperty(env, out, "utf8", v)
			} else {
				setStr(env, out, "utf8Err", err.Error())
			}
		}
	}
	if len(cb.Args) > 1 {
		if b, err := fromArray(env, cb.Args[1]); err == nil {
			if v, err := napi.CreateStringLatin1(env, string(b)); err == nil {
				napi.SetNamedProperty(env, out, "latin1", v)
			} else {
				setStr(env, out, "latin1Err", err.Error())
			}
		}
	}
	if len(cb.Args) > 2 {
		if u, err := fromArray16(env, cb.Args[2]); err == nil {
			if v, err := napi.CreateStringUtf16(env, u); err == nil {
				napi.SetNamedProperty(env, out, "utf16", v)
			} else {
				setStr(env, out, "utf16Err", err.Error())
			}
		}
	}
	return out
}

// readNumbers(v) -> per-function status + value
func readNumbers(env napi.Env, info napi.CallbackInfo) napi.Value {
	cb, _ := napi.GetCbInfo(env, info)
	out, _ := napi.CreateObject(env)
	v := cb.Args[0]
	if i32, err := napi.GetValueInt32(env, v); err == nil {
		setNum(env, out, "i32", float64(i32))
	} else {
		setStr(env, out, "i32Err", err.Error())
	}
	if u32, err := napi.GetValueUint32(env, v); err == nil {
		setNum(env, out, "u32", float64(u32))
	} else {
		setStr(env, out, "u32Err", err.Error())
	}
	if i64, err := napi.GetValueInt64(env, v); err == nil {
		setNum(env, out, "i64", float64(i64))
		setStr(env, out, "i64exact", fmt.Sprintf("%d", i64))
	} else {
		setStr(env, out, "i64Err", err.Error())
	}
	if d, err := napi.GetValueDouble(env, v); err == nil {
		setNum(env, out, "f64", d)
	} else {
		setStr(env, out, "f64Err", err.Error())
	}
	if b, err := napi.GetValueBool(env, v); err == nil {
		setBool(env, out, "bool", b)
	} else {
		setStr(env, out, "boolErr", err.Error())
	}
	if t, err := napi.Typeof(env, v); err == nil {
		setNum(env, out, "typeof", float64(t))
	}
	return out
}

// bigintRead(v)
func bigintRead(env napi.Env, info napi.CallbackInfo) napi.Value {
	cb, _ := napi.GetCbInfo(env, info)
	out, _ := napi.CreateObject(env)
	v := cb.Args[0]
	if r, lossless, err := napi.GetValueBigIntInt64(env, v); err == nil {
		setStr(env, out, "i64", fmt.Sprintf("%d", r))
		setBool(env, out, "i64lossless", lossless)
	} else {
		setStr(env, out, "i64Err", err.Error())
	}
	if r, lossless, err := napi.GetValueBigIntUint64(env, v); err == nil {
		setStr(env, out, "u64", fmt.Sprintf("%d", r))
		setBool(env, out, "u64lossless", lossless)
	} else {
		setStr(env, out, "u64Err", err.Error())
	}
	if sign, words, err := napi.GetValueBigIntWords(env, v); err == nil {
		arr, _ := napi.CreateArrayWithLength(env, len(words))
		for i, w := range words {
			x, _ := napi.CreateStringUtf8(env, fmt.Sprintf("%d", w))
			napi.SetElement(env, arr, uint32(i), x)
		}
		napi.SetNamedProperty(env, out, "words", arr)
		setNum(env, out, "sign", float64(sign))
	} else {
		setStr(env, out, "wordsErr", err.Error())
	}
	return out
}

// bigintMake(sign, [words as strings]) -> BigInt
func bigintMake(env napi.Env, info napi.CallbackInfo) napi.Value {
	cb, _ := napi.GetCbInfo(env, info)
	sign, _ := napi.GetValueInt32(env, cb.Args[0])
	n, _ := napi.GetArrayLength(env, cb.Args[1])
	words := make([]uint64, n)
	for i := uint32(0); i < n; i++ {
		e, _ := napi.GetElement(env, cb.Args[1], i)
		s, _ := napi.GetValueStringUtf8(env, e)
		var w uint64
		fmt.Sscanf(s, "%d", &w)
		words[i] = w
	}
	v, err := napi.CreateBigIntWords(env, int(sign), words)
	if err != nil {
		napi.ThrowError(env, "AUDIT", err.Error())
		return nil
	}
	return v
}

// allNames(obj, mode, filter, conv)
func allNames(env napi.Env, info napi.CallbackInfo) napi.Value {
	cb, _ := napi.GetCbInfo(env, info)
	mode, _ := napi.GetValueUint32(env, cb.Args[1])
	filter, _ := napi.GetValueUint32(env, cb.Args[2])
	conv, _ := napi.GetValueUint32(env, cb.Args[3])
	arr, err := napi.GetAllPropertyNames(env, cb.Args[0], napi.KeyCollectionMode(mode), napi.KeyFilter(filter), napi.KeyConversion(conv))
	if err != nil {
		napi.ThrowError(env, "AUDIT", err.Error())
		return nil
	}
	n, _ := napi.GetArrayLength(env, arr)
	out, _ := napi.CreateArrayWithLength(env, int(n))
	for i := uint32(0); i < n; i++ {
		e, _ := napi.GetElement(env, arr, i)
		s, err := napi.GetValueStringUtf8(env, e)
		if err != nil {
			s = "<" + err.Error() + ">"
		}
		v, _ := napi.CreateStringUtf8(env, s)
		napi.SetElement(env, out, i, v)
	}
	return out
}

func init() {
	entry.Export("readStrings", readStrings)
	entry.Export("makeStrings", makeStrings)
	entry.Export("readNumbers", readNumbers)
	entry.Export("bigintRead", bigintRead)
	entry.Export("bigintMake", bigintMake)
	entry.Export("allNames", allNames)
}
