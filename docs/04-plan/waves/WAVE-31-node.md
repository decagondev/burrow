# W31 Node.js  (M31)  — status: planned
Goal: Node.js runs on Burrow with V8's JIT: it serves the host and fetches over HTTPS, its own tests pass or each difference is named, and npm installs packages, a native addon among them, built by node-gyp with W30's compiler. Demo: burrow logs in on go-unix.img, runs a Node HTTP server the host fetches from, fetches over HTTPS with the CA bundle, runs a worker pool on every CPU, and `npm install`s a few packages from a local registry, one of them a C++ addon compiled on Burrow.

Where we start (after W30 and E32.F01): Burrow runs static and dynamic musl programs with the Linux ABI, copy-on-write `fork`, `execve`, threads with futexes, `epoll`, `eventfd`, `timerfd`, `/proc`, TCP and Unix sockets, TLS in C (mbedTLS, OpenSSL in CPython), ext2 with owners and links, CPython 3.14 static and dynamic, and GCC 14 with make on Burrow. The full suite runs in parallel (`make test-par`, E32.F01). No program on Burrow has generated machine code at run time yet: Go, CPython and GCC all run code that was compiled ahead of time.

Design (a port, and the kernel only where the port shows a gap):
- **Node 24 LTS, cross-built static for musl.** Node's source tarball (V8, libuv, OpenSSL, ICU, npm all bundled) from nodejs.org, the newest 24.x when S01 starts, pinned by sha256 in `~/.cache/burrow-node` (approved 2026-11-22). It is built on the host with W30's cross GCC 14 for `x86_64-linux-musl` and `--fully-static`; the host and the target are both x86-64, so the build's own tools (`mksnapshot`, `torque`) run on the host, as static musl programs do. Building Node on Burrow itself is not this wave's work.
- **A disk of its own.** `build/node-root` becomes the ext2 `NODEDATA` disk at `/opt/node` (`node`, `npm`, `npx`, `corepack`, the headers for addons), with `node.env`; `/etc/profile` adds `/opt/node/bin`.
- **The census first, twice.** `node` under `strace -f` on the host, once with `--jitless` and once with the JIT, running a test list of the wave's own (`tests/node/`) across the modules a port leans on: `fs`, `child_process`, `worker_threads`, `net`, `http`, `https`, `crypto`, `zlib`, timers and signals. The calls are compared with `kernel/proc` (`TestCensusNode`) before the first boot, as for Python and GCC.
- **What V8 asks of memory.** Executable pages that change protection (`mprotect` between read-write and read-execute, never both at once), large `PROT_NONE` reservations committed piece by piece, `madvise`, `MAP_NORESERVE`. Memory protection keys (`pkey_alloc`), which V8 uses when the CPU has them, are refused with Linux's answer for a kernel without them, so V8 falls back. Instruction-cache coherence after writing code is free on x86, but a page that turns executable on one CPU while another runs from it is W20's TLB shootdown in a new place.
- **What libuv asks of the kernel.** libuv tries `io_uring` on kernels newer than 5.10 (it reads `uname`) and must find `ENOSYS` and fall back to its thread pool; `epoll`, `eventfd`, `inotify` for `fs.watch` (named a gap if it is not served), `statx`, `getrandom`, `sched_getaffinity` for `os.availableParallelism()`.
- **Its own tests where they are cheap.** Node's `test/parallel` has thousands of files run by `tools/test.py`. The wave picks a list (as W29 did with CPython's 44 files), runs it on the host and on Burrow with the same build, and compares case by case, with differences named in `tests/node/skips.txt`.
- **npm from a local registry.** The few packages the wave installs are fetched once from registry.npmjs.org by exact version (approved 2026-11-22) into `~/.cache/burrow-node/npm` and served by a static registry on the host (their package documents and tarballs), so the smokes need no internet. node-gyp builds the addon with Burrow's `g++` and `make` and Node's headers from the `NODEDATA` disk.

### [x] W31-S01 Node cross-built for musl, and its census (E28.F01)
`scripts/node.sh` (`make node`): Node 24 built static for musl with W30's cross toolchain into `build/node-root`; `node-data.img` (ext2, `NODEDATA`) mounted at `/opt/node`; `make node-census`: `tests/node/census.js` on the host under strace with `--jitless` and with the JIT, against `tests/regression/census-node.txt` (`TestCensusNode`).

### [x] W31-S02 Node on Burrow, first without the JIT and then with it (E28.F01, F02)
`make node-smoke` (in `make test`): `node -e`, `--jitless` first, then the JIT; a script, the REPL typed into, `child_process` and `worker_threads`; whatever V8 and libuv ask of `mmap`, `mprotect`, `madvise` and the scheduler served or refused as Linux does.

### [x] W31-S03 Node's own tests on Burrow (E28.F03)
`tests/node/test-list.txt` of `test/parallel` files, `make node-host-tests` and `make node-tests` (not in `make test`: long), compared case by case by `tests/node/compare.py` against `tests/node/skips.txt`; `node-smoke` runs a handful of them. Every bug found gets its BUG-NNNN.
Done: 2059 files that pass on the host; 2052 pass on Burrow and 7 are named in `skips.txt` (BUG-0093, open, and six differences of the test boot or busybox). The run went from 2 h 43 min to 35 min under KVM with BUG-0085. Found and fixed: BUG-0085..BUG-0092, inotify (`kernel/proc/inotify.go`, `inotifywatch.go`), a UDP socket's multicast options (`inetmcast.go`); `node-smoke` runs `tests/node/smoke-list.txt`.

### [x] W31-S04 Node on the network (E28.F04)
`make node-net-smoke` (in `make test`): an `http` server the host fetches from through hostfwd, `https` with the test CA, `fetch` with the CA bundle (`NODE_EXTRA_CA_CERTS`) and a wrong name refused, `net` and Unix-socket echo servers with many clients, `dns.lookup` through `/etc/hosts` and the resolver.
Done: `tests/smoke/node-net.sh` (Python's `python-net.sh` with Node's names) boots go-busybox-dhcp.img with NODEDATA and NODETESTS; `tests/node/net_check.js` passes its 17 checks (`dns.resolve4` through c-ares too), and the host fetches from `tests/node/serve.js` through hostfwd (`fetch.py sha` takes the closing path). 40 s under KVM, 101 s under TCG on one CPU. Nothing in the kernel needed changing: S03's fixes had covered what Node's network asks.

### [ ] W31-S05 npm and a native addon (E28.F05)
The local registry (`tests/smoke/npm-registry.py` over the pinned packages), `make node-npm-smoke` (in `make test`): `npm install` of a few packages with dependencies into a home, `npx` running one, and node-gyp building a C++ addon of the wave's own (`tests/node/addon`) with Burrow's `g++`, then loading it.

### [ ] W31-S06 M31
The demo in one boot (`make node-demo-smoke`, in `make test`), `make node-bench` (start-up, a JIT-heavy loop, JSON, an HTTP round trip, beside the host's), ARCHITECTURE.md §7.16, PORTING.md (Node), POSIX_COVERAGE.md for the calls added, RISKS.md, the DEVLOG wave entry.

Exit: **M31 demo — Node.js and npm.** Node with its JIT serves the host and fetches over HTTPS on Burrow, runs a worker pool on every CPU, passes its listed tests or names each difference, and npm installs packages from a local registry, a native addon built on Burrow among them; the new smokes in `make test`, green on four CPUs and on one; `make node-bench` printed; DEVLOG wave entry.

Not in this wave: building Node on Burrow, Deno and Bun, the inspector and `--inspect` over a socket to the host's Chrome, `fs.watch` beyond what inotify the wave serves, WebAssembly beyond what Node's tests touch, Electron.

Risks and pitfalls (PIT-NN entries go into BUGS_AND_MITIGATIONS.md when the wave starts):
- **Code made at run time.** The first program to write machine code and run it: a missing TLB shootdown on a protection change, or an `mprotect` that leaves a page writable and executable, shows up as a crash in generated code far from its cause.
- **Huge reservations.** V8 reserves gigabytes of address space it never touches; a kernel that backs reservations eagerly, or counts them as memory in use, kills Node at start-up.
- **libuv's thread pool and signals.** Four pool threads by default, `SIGCHLD` for `child_process`, `SIGPIPE` ignored, `SIGUSR1` reserved for the inspector: signal masks per thread and delivery to the right thread (W12, BUG-0069) tried again.
- **Cross-building Node.** `--fully-static` with musl and V8's snapshot made on the host: a build that passes on the host can still pick up a glibc assumption that only Burrow notices.
- **Long tests.** Node's test files spawn many child processes and time out under TCG; the list is chosen under KVM, timeouts scaled, the long runs out of `make test`.
