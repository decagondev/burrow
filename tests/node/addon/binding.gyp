# binding.gyp - burrow-addon (W31-S05): one C++ file against N-API, built by
# node-gyp with the g++ it finds (Burrow's, on the GCCDATA disk).
{
  "targets": [
    {
      "target_name": "burrow_addon",
      "sources": ["addon.cc"],
      "cflags_cc": ["-std=c++20"],
      "cflags_cc!": ["-fno-exceptions"]
    }
  ]
}
