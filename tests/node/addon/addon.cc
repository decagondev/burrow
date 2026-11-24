// addon.cc - burrow-addon (W31-S05, make node-npm-smoke): a native addon of
// Burrow's own, built on Burrow by node-gyp with Burrow's g++ and loaded by
// Node through musl's dlopen. N-API only (node_api.h), so it needs no V8
// headers: add(a, b), hello() (the compiler that built it) and cpus()
// (std::thread from libstdc++). Never touches anything outside its call.
#include <node_api.h>

#include <string>
#include <thread>

namespace {

napi_value number(napi_env env, double v) {
  napi_value out;
  napi_create_double(env, v, &out);
  return out;
}

napi_value Add(napi_env env, napi_callback_info info) {
  size_t argc = 2;
  napi_value argv[2];
  napi_get_cb_info(env, info, &argc, argv, nullptr, nullptr);
  double a = 0, b = 0;
  if (argc < 2 || napi_get_value_double(env, argv[0], &a) != napi_ok ||
      napi_get_value_double(env, argv[1], &b) != napi_ok) {
    napi_throw_type_error(env, nullptr, "add wants two numbers");
    return nullptr;
  }
  return number(env, a + b);
}

napi_value Hello(napi_env env, napi_callback_info) {
  std::string s = "burrow-addon: built by g++ " __VERSION__;
  napi_value out;
  napi_create_string_utf8(env, s.c_str(), s.size(), &out);
  return out;
}

napi_value Cpus(napi_env env, napi_callback_info) {
  return number(env, std::thread::hardware_concurrency());
}

napi_value Init(napi_env env, napi_value exports) {
  napi_property_descriptor props[] = {
      {"add", nullptr, Add, nullptr, nullptr, nullptr, napi_default, nullptr},
      {"hello", nullptr, Hello, nullptr, nullptr, nullptr, napi_default, nullptr},
      {"cpus", nullptr, Cpus, nullptr, nullptr, nullptr, napi_default, nullptr},
  };
  napi_define_properties(env, exports, sizeof props / sizeof props[0], props);
  return exports;
}

}  // namespace

NAPI_MODULE(NODE_GYP_MODULE_NAME, Init)
