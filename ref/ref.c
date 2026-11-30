#include <node_api.h>
#include <stdio.h>
#include <string.h>

#define CHECK(call) do { napi_status s_ = (call); if (s_ != napi_ok) return fail(env, #call, s_); } while (0)

static napi_value fail(napi_env env, const char* what, napi_status st) {
  char buf[256];
  snprintf(buf, sizeof(buf), "%s -> status %d", what, (int)st);
  napi_throw_error(env, "REF", buf);
  return NULL;
}

static napi_value setStr(napi_env env, napi_value obj, const char* k, const char* v) {
  napi_value s; napi_create_string_utf8(env, v, NAPI_AUTO_LENGTH, &s);
  napi_set_named_property(env, obj, k, s);
  return s;
}
static napi_value setBool(napi_env env, napi_value obj, const char* k, bool b) {
  napi_value v; napi_get_boolean(env, b, &v);
  napi_set_named_property(env, obj, k, v);
  return v;
}
static napi_value setNum(napi_env env, napi_value obj, const char* k, double d) {
  napi_value v; napi_create_double(env, d, &v);
  napi_set_named_property(env, obj, k, v);
  return v;
}
static napi_value setStatus(napi_env env, napi_value obj, const char* k, napi_status st) {
  char buf[64]; snprintf(buf, sizeof(buf), "%d", (int)st);
  return setStr(env, obj, k, buf);
}

// ---- callbacks used by the descriptors ----
static napi_value method_cb(napi_env env, napi_callback_info info) {
  size_t argc = 0; void* data = NULL;
  napi_get_cb_info(env, info, &argc, NULL, NULL, &data);
  napi_value out; napi_create_object(env, &out);
  setBool(env, out, "dataNonNull", data != NULL);
  napi_value th; napi_get_cb_info(env, info, &argc, NULL, &th, NULL);
  char* d = (char*)data;
  setStr(env, out, "data", (d && d[0] != 0) ? d : "EMPTY");
  return out;
}
static napi_value getter_cb(napi_env env, napi_callback_info info) {
  size_t argc = 0; void* data = NULL;
  napi_get_cb_info(env, info, &argc, NULL, NULL, &data);
  char* d = (char*)data;
  napi_value v; napi_create_string_utf8(env, (d && d[0]) ? d : "EMPTY", NAPI_AUTO_LENGTH, &v);
  return v;
}
static napi_value setter_cb(napi_env env, napi_callback_info info) { return NULL; }

static void desc_flags(napi_env env, napi_value obj, napi_value target, const char* key) {
  // returns {writable, enumerable, configurable, hasGet, hasSet, name, len}
  napi_value global, object, getOwn, desc, k, flags;
  napi_get_global(env, &global);
  napi_get_named_property(env, global, "Object", &object);
  napi_get_named_property(env, object, "getOwnPropertyDescriptor", &getOwn);
  napi_create_string_utf8(env, key, NAPI_AUTO_LENGTH, &k);
  napi_value argv[2] = { target, k };
  napi_call_function(env, object, getOwn, 2, argv, &desc);
  napi_create_object(env, &flags);
  napi_value v;
  const char* bkeys[] = {"writable", "enumerable", "configurable"};
  for (int i = 0; i < 3; i++) {
    bool b = false;
    if (napi_get_named_property(env, desc, bkeys[i], &v) == napi_ok) napi_get_value_bool(env, v, &b);
    setBool(env, flags, bkeys[i], b);
  }
  bool hg = false, hs = false;
  if (napi_get_named_property(env, desc, "get", &v) == napi_ok) { napi_valuetype t; napi_typeof(env, v, &t); hg = t == napi_function; }
  if (napi_get_named_property(env, desc, "set", &v) == napi_ok) { napi_valuetype t; napi_typeof(env, v, &t); hs = t == napi_function; }
  setBool(env, flags, "hasGet", hg);
  setBool(env, flags, "hasSet", hs);
  // fn.name of the descriptor value, if it is a function
  if (napi_get_named_property(env, desc, "value", &v) == napi_ok) {
    napi_valuetype t; napi_typeof(env, v, &t);
    if (t == napi_function) {
      napi_value nm; char buf[128] = {0}; size_t len = 0;
      if (napi_get_named_property(env, v, "name", &nm) == napi_ok &&
          napi_get_value_string_utf8(env, nm, buf, sizeof(buf), &len) == napi_ok) {
        setStr(env, flags, "valueName", buf);
      }
      uint32_t alen = 0;
      if (napi_get_named_property(env, v, "length", &nm) == napi_ok) { napi_get_value_uint32(env, nm, &alen); }
      setNum(env, flags, "valueLength", (double)alen);
    }
  }
  napi_set_named_property(env, obj, key, flags);
}

static napi_value props(napi_env env, napi_callback_info info) {
  napi_value obj, out;
  CHECK(napi_create_object(env, &obj));
  static char dm[] = "M"; static char dv[] = "V"; static char da[] = "A";
  napi_property_descriptor props[] = {
    {"m", NULL, method_cb, NULL, NULL, NULL, napi_default, dm},
    {"v", NULL, NULL, NULL, NULL, NULL, napi_default, dv},
    {"acc", NULL, NULL, getter_cb, setter_cb, NULL, napi_default, da},
  };
  napi_value vnum; napi_create_int32(env, 42, &vnum);
  props[1].value = vnum;
  napi_status st = napi_define_properties(env, obj, 3, props);
  CHECK(napi_create_object(env, &out));
  setStatus(env, out, "status", st);
  desc_flags(env, out, obj, "m");
  desc_flags(env, out, obj, "v");
  desc_flags(env, out, obj, "acc");
  // keys
  napi_value keys;
  CHECK(napi_get_property_names(env, obj, &keys));
  napi_value ks; napi_create_string_utf8(env, "", 0, &ks);
  uint32_t n = 0; napi_get_array_length(env, keys, &n);
  char joined[512] = {0};
  for (uint32_t i = 0; i < n; i++) {
    napi_value e; char b[64] = {0}; size_t l = 0;
    napi_get_element(env, keys, i, &e);
    napi_get_value_string_utf8(env, e, b, sizeof(b), &l);
    if (i) strncat(joined, ",", sizeof(joined)-strlen(joined)-1);
    strncat(joined, b, sizeof(joined)-strlen(joined)-1);
  }
  setStr(env, out, "keys", joined);
  // value of m: call it, get data + name
  napi_value m, mres;
  napi_get_named_property(env, obj, "m", &m);
  napi_value undef; napi_get_undefined(env, &undef);
  napi_value argv[1] = {undef};
  CHECK(napi_call_function(env, obj, m, 1, argv, &mres));
  napi_set_named_property(env, out, "mCall", mres);
  napi_value accv; napi_get_named_property(env, obj, "acc", &accv);
  char accbuf[64] = {0}; size_t accl = 0;
  napi_get_value_string_utf8(env, accv, accbuf, sizeof(accbuf), &accl);
  setStr(env, out, "accValue", accbuf);
  return out;
}

// define_properties on a frozen object: which status?
static napi_value propsFrozen(napi_env env, napi_callback_info info) {
  napi_value obj, out;
  CHECK(napi_create_object(env, &obj));
  CHECK(napi_object_freeze(env, obj));
  napi_property_descriptor props[] = {
    {"m", NULL, method_cb, NULL, NULL, NULL, napi_default, NULL},
    {"val", NULL, NULL, NULL, NULL, NULL, napi_default, NULL},
  };
  napi_value vnum; napi_create_int32(env, 1, &vnum);
  props[1].value = vnum;
  napi_status st = napi_define_properties(env, obj, 1, props);
  napi_status st2 = napi_define_properties(env, obj, 1, props + 1);
  CHECK(napi_create_object(env, &out));
  setStatus(env, out, "method", st);
  setStatus(env, out, "value", st2);
  return out;
}

// define_class: instance method, static method, accessor
static napi_value make_class(napi_env env, napi_callback_info info) {
  napi_value cls;
  napi_property_descriptor props[] = {
    {"inst", NULL, method_cb, NULL, NULL, NULL, napi_default_method, (void*)"I"},
    {"stat", NULL, method_cb, NULL, NULL, NULL, napi_static | napi_default_method, (void*)"S"},
    {"getter", NULL, NULL, getter_cb, NULL, NULL, napi_default | napi_enumerable, (void*)"G"},
  };
  CHECK(napi_define_class(env, "RefClass", NAPI_AUTO_LENGTH, method_cb, (void*)"CTOR", 3, props, &cls));
  return cls;
}

static napi_value cbargs(napi_env env, napi_callback_info info) {
  size_t argc = 8;
  napi_value argv[8];
  napi_value self = NULL, out, data;
  void* d = NULL;
  napi_status st = napi_get_cb_info(env, info, &argc, argv, &self, &d);
  CHECK(napi_create_object(env, &out));
  setStatus(env, out, "status", st);
  setNum(env, out, "argc", (double)argc);
  setBool(env, out, "dataNonNull", d != NULL);
  napi_value global; napi_get_global(env, &global);
  bool isGlobal = false;
  napi_strict_equals(env, self, global, &isGlobal);
  setBool(env, out, "thisIsGlobal", isGlobal);
  (void)data;
  return out;
}

// create_array_with_length(0), get_array_length on a non-array
static napi_value arrays(napi_env env, napi_callback_info info) {
  napi_value out, arr0;
  CHECK(napi_create_object(env, &out));
  CHECK(napi_create_array_with_length(env, 0, &arr0));
  uint32_t len = 99;
  napi_status st = napi_get_array_length(env, arr0, &len);
  napi_value arrv; napi_create_array(env, &arrv);
  uint32_t len2 = 99;
  napi_get_array_length(env, arrv, &len2);
  napi_value nobj; napi_create_object(env, &nobj);
  st = napi_get_array_length(env, nobj, &len2);
  setStatus(env, out, "lenOfObject", st);
  return out;
}

static void noop_fin(napi_env env, void* d, void* h) {}

// wrap / unwrap / remove_wrap statuses
static napi_value wraps(napi_env env, napi_callback_info info) {
  napi_value obj, out;
  CHECK(napi_create_object(env, &out));
  CHECK(napi_create_object(env, &obj));
  int payload = 7;
  napi_status st = napi_wrap(env, obj, &payload, noop_fin, NULL, NULL);
  setStatus(env, out, "wrap", st);
  napi_status st2 = napi_wrap(env, obj, &payload, noop_fin, NULL, NULL);
  setStatus(env, out, "wrapTwice", st2);
  void* got = NULL;
  napi_status st3 = napi_unwrap(env, obj, &got);
  setStatus(env, out, "unwrap", st3);
  setBool(env, out, "same", got == &payload);
  void* rm = NULL;
  napi_status st4 = napi_remove_wrap(env, obj, &rm);
  setStatus(env, out, "removeWrap", st4);
  void* got2 = NULL;
  napi_status st5 = napi_unwrap(env, obj, &got2);
  setStatus(env, out, "unwrapAfterRemove", st5);
  return out;
}


// ---- async work outliving its environment (raw Node-API) ----
static napi_async_work g_work = NULL;
static void raw_execute(napi_env env, void* data) {}
static void raw_complete(napi_env env, napi_status status, void* data) {}

static napi_value createWork(napi_env env, napi_callback_info info) {
  napi_value name, out;
  CHECK(napi_create_string_utf8(env, "raw:work", NAPI_AUTO_LENGTH, &name));
  CHECK(napi_create_async_work(env, NULL, name, raw_execute, raw_complete, NULL, &g_work));
  CHECK(napi_queue_async_work(env, g_work));
  CHECK(napi_create_object(env, &out));
  setStr(env, out, "queued", "yes");
  return out;
}

static napi_value deleteWork(napi_env env, napi_callback_info info) {
  napi_value out;
  CHECK(napi_create_object(env, &out));
  if (g_work == NULL) { setStr(env, out, "err", "no work"); return out; }
  napi_status st = napi_delete_async_work(env, g_work);
  g_work = NULL;
  setStatus(env, out, "delete", st);
  return out;
}

static void export_fn(napi_env env, napi_value exports, const char* name, napi_callback cb);

// define_properties with an accessor / duplicate / bad target: statuses
static napi_value propsAccessorFrozen(napi_env env, napi_callback_info info) {
  napi_value obj, out;
  CHECK(napi_create_object(env, &obj));
  CHECK(napi_object_freeze(env, obj));
  napi_property_descriptor props[] = {
    {"acc", NULL, NULL, getter_cb, setter_cb, NULL, napi_default, (void*)"A"},
  };
  napi_status st = napi_define_properties(env, obj, 1, props);
  napi_value exc = NULL;
  bool pending = false;
  napi_is_exception_pending(env, &pending);
  if (pending) napi_get_and_clear_last_exception(env, &exc);
  CHECK(napi_create_object(env, &out));
  setStatus(env, out, "status", st);
  setBool(env, out, "pending", pending);
  return out;
}

static napi_value propsDup(napi_env env, napi_callback_info info) {
  napi_value obj, out; napi_value v1, v2;
  CHECK(napi_create_object(env, &obj));
  napi_create_int32(env, 1, &v1); napi_create_int32(env, 2, &v2);
  napi_property_descriptor props[] = {
    {"a", NULL, NULL, NULL, NULL, NULL, napi_default, NULL},
    {"a", NULL, NULL, NULL, NULL, NULL, napi_default, NULL},
  };
  props[0].value = v1; props[1].value = v2;
  napi_status st = napi_define_properties(env, obj, 2, props);
  CHECK(napi_create_object(env, &out));
  setStatus(env, out, "status", st);
  return out;
}

static napi_value propsUndefined(napi_env env, napi_callback_info info) {
  napi_value undef, out; napi_value v1;
  napi_get_undefined(env, &undef);
  napi_create_int32(env, 1, &v1);
  napi_property_descriptor props[] = {{"a", NULL, NULL, NULL, NULL, NULL, napi_default, NULL}};
  props[0].value = v1;
  napi_status st = napi_define_properties(env, undef, 1, props);
  bool pending = false; napi_is_exception_pending(env, &pending);
  if (pending) { napi_value e; napi_get_and_clear_last_exception(env, &e); }
  CHECK(napi_create_object(env, &out));
  setStatus(env, out, "status", st);
  setBool(env, out, "pending", pending);
  return out;
}

static void export_fn(napi_env env, napi_value exports, const char* name, napi_callback cb);

static void export_fn(napi_env env, napi_value exports, const char* name, napi_callback cb) {
  napi_value fn;
  napi_create_function(env, name, NAPI_AUTO_LENGTH, cb, NULL, &fn);
  napi_set_named_property(env, exports, name, fn);
}

NAPI_MODULE_INIT() {
  export_fn(env, exports, "props", props);
  export_fn(env, exports, "propsFrozen", propsFrozen);
  export_fn(env, exports, "makeClass", make_class);
  export_fn(env, exports, "cbargs", cbargs);
  export_fn(env, exports, "arrays", arrays);
  export_fn(env, exports, "wraps", wraps);
  export_fn(env, exports, "propsAccessorFrozen", propsAccessorFrozen);
  export_fn(env, exports, "propsDup", propsDup);
  export_fn(env, exports, "propsUndefined", propsUndefined);
  export_fn(env, exports, "createWork", createWork);
  export_fn(env, exports, "deleteWork", deleteWork);
  return exports;
}
