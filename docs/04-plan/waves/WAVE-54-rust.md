# W54 Rust on Burrow  (M54)  — status: done

Goal: `rustc` and `cargo` run on Burrow. The official Rust 1.100.1 for musl builds, runs and tests programs in place with Burrow's GCC as its linker, takes crates from a registry or a vendored folder, and builds ripgrep from source byte for byte as the host does with the same tools; ripgrep's own tests then pass on Burrow as on the host, or are named.

Why now (the user, 2026-12-23): chosen after W53 and the cleanup slice (BUG-0254, 0255, 0272, 0273); E42 had been the next candidate since W44.

Where we start (after W53): W44-S02 pinned the release (`scripts/runtimes.sh`) and counted its calls (`census-rust.txt`, 63 calls, all served); W30's GCC on GCCDATA links; W43 set the pattern for a toolchain (its disk, a list compared with the host's run, a source of packages on the host, a large build compared byte for byte, the project's own tests with a skips file, a demo and a bench). ripgrep and fd have been cross-built on the host since W34. No Rust compiler has run on Burrow yet.

Design:
- **The release on its own disk.** `scripts/rust.sh` (`make rust`) copies W44's unpacked release into `build/rust-root`, the ext2 `RUSTDATA` disk at `/opt/rust`. It leaves out what cargo does not use: LLVM's own tools (`llc`, `opt` and the rest, 700 MB unpacked), the compiler's analysis files and the manual pages. `rust-lld` and `rust-objcopy` stay, since `strip = true` in a project runs the second. rust-analyzer stays, for Neovim later.
- **The linker is Burrow's GCC.** rustc runs `cc`, which GCCDATA does not have, so the disk's `bin/cc` is a link to `/opt/gcc/bin/gcc`. The host runs the same static `gcc` from `build/gcc-root`: both sides then link with the same program, and a difference in the output is Burrow's.
- **Cargo's home is the user's** (`~/.cargo`), and cargo may use the network as anywhere, since only a user's own command makes it fetch. The tests pass `--offline` or name the host's registry.
- **The list** (`tests/rust/list.sh`) runs on the host and on Burrow, its `rs: ` lines compared by `tests/go/compare.py -prefix rs`.
- **Crates from the host.** `scripts/rust-crates.py` pins a small set of crates by their checksums in a checked-in `Cargo.lock` and makes a sparse registry (`config.json`, the index files, the `.crate` files) that `tests/smoke/crate-registry.py` serves; cargo reaches it by source replacement.
- **ripgrep** at W34's pin, its crates vendored, built with `--release --frozen` and `--remap-path-prefix` on both sides, the binary's sha256 the same.

Slices:

### [x] W54-S01 The toolchain and its disk
`scripts/rust.sh`, `make rust`, `RUSTDATA` mounted at `/opt/rust` with `user/rust-env/rust.env` and `/etc/profile`'s PATH, `tests/rust/list.sh` (rustc alone, a panic's exit code, a stack overflow's message), `make rust-census` counting the list's calls into `census-rust.txt`. Proof: the census test; the list on Burrow in `make rust-smoke`.

Done: `scripts/rust.sh` (`make rust`): W44's release without LLVM's tools, 832 MiB, on the ext2 `RUSTDATA` disk (`build/rust-data.img`, 1 GiB) at `/opt/rust`; `bin/cc` links to GCCDATA's gcc; `/etc/profile` adds `/opt/rust/bin`. `scripts/rust-host.sh` runs a command on the host with the same release and the same gcc. `tests/rust/list.sh`: a program with threads, a panic's exit code, a caught panic, a stack overflow (in a thread: Rust on musl cannot name the main thread's), a type error, a dynamic program. Burrow printed the host's lines on its first boot, in 4.5 s on four CPUs (the host 0.9 s). The list makes 50 calls, all served. No kernel change.

### [x] W54-S02 cargo
The list grows: `cargo new`, `run`, `build --release`, `test` with a failing test and a documentation test, `check`, `clippy`, `fmt --check`, a workspace with a path dependency, a build script that compiles C, a rebuild with nothing to do and one after a change. Proof: `make rust-smoke` on four CPUs and one, the host's lines.

Done: `tests/rust/cargo.sh` (23 more lines): `cargo new` and `run`; unit, ignored-and-failing and documentation tests; `check`, `clippy` passing and finding, `fmt --check` passing and finding; `tests/rust/ws`, a workspace whose library compiles C in its build script and whose program calls it from eight threads; a rebuild that compiles nothing, one that compiles only the changed program, one that follows a changed C file; `tree`, `clean`. The host's lines on four CPUs (27 s; the host 7 s on twelve) and on one (64 s). One call more than W44's census, `rmdir`, served already. No kernel change.

### [x] W54-S03 Crates
`scripts/rust-crates.py`, `tests/smoke/crate-registry.py`, `tests/rust/crates` (serde with its derive macro, among others) built from the registry and from `cargo vendor`'s folder; two builds at once on one `CARGO_HOME`. Proof: the smoke, and the registry's log.

Done: `make rust-crates` fetches 17 crates, each its lock's checksum, into a sparse registry that `tests/smoke/crate-registry.py` serves; `tests/rust/crates.sh`: fetched and built (serde's derive macro, serde_json, rayon), the tree, vendored and tested from the folder, two projects built at once on one empty `CARGO_HOME`, and a crate whose bytes were changed refused. The smoke checks that Burrow fetched every crate itself. Surprise: `cargo vendor` ignores the configured registry without `--respect-source-config`; the host's run had gone to crates.io unnoticed, and Burrow's failed there. No kernel change.

### [x] W54-S04 ripgrep built on Burrow, byte for byte
`make rust-build-smoke`: ripgrep from vendored sources, `sha256sum` the host's; the binary then searches a tree. Proof: the smoke; a difference is a bug with its own test.

Done: `tests/rust/ripgrep.sh` from the `RUSTSRC` disk (`/opt/rust-src`: ripgrep 16.0.0 and its 54 locked crates): 44 crates and jemalloc's C (configure, make, gcc), the binary's sha256 the host's, debug data included, and its searches the host's. The first run differed in the debug data alone: gcc for musl reads musl's `stddef.h` before its own where it was installed (`/opt/gcc`) and its own first where it was moved to (the host's copy), so the list names the order with `-isystem` (PIT-221). No kernel change.

### [x] W54-S05 ripgrep's own tests
`make rust-tests`: `cargo test` on both, compared test by test with `tests/rust/skips.txt`. Proof: every host pass passes on Burrow or is named.

Done: `make rust-tests` (in `make test`): `tests/rust/rg-tests.sh` builds and runs the tests of every crate in ripgrep's workspace, 1,388 of them with the documentation tests, one line a test. All passed on Burrow on the first run; `skips.txt` names none. No kernel change.

### [x] W54-S06 M54
`make rust-demo-smoke` (ripgrep cold and warm, its tests, a crate from the registry, a program with a C dependency) and `make rust-bench` with budgets against the host; RUSTDATA on the all-programs stick; ARCHITECTURE.md, PORTING.md, the wave's end.

Done: `make rust-demo-smoke` runs `rust-smoke`, `rust-build-smoke` and `rust-tests`. `make usb-all` and `usb-mine` carry RUSTDATA (the stick is 5.5 GiB), and `usb-all-smoke` boots it once more to build and run a cargo project. `make rust-bench`, Burrow against the host on four CPUs under KVM: rustc's start 44 ms against 18; hello world 1.5 s against 0.3, after a change 0.8 s against 0.2; ripgrep's release build 279 s against 81; ripgrep with nothing to do 0.30 s against 0.05 to 0.10; a search of its vendored crates 0.45 s against 0.03. `rust-budgets.py` holds each to about twice its ratio. The kernel work of the wave is BUG-0274 and BUG-0275, which took ripgrep's build from 473 s to about 285 s; BUG-0276, a request's hand-over, is most of what remains and is left open.

Exit: **M54 demo — Burrow builds ripgrep**, byte for byte the host's, and its own tests pass; crates come from a registry; the suite green on four CPUs and one.

Not in this wave: building Rust itself from source; nightly; rust-analyzer in Neovim; other targets; `rustup`.

Risks and pitfalls:
- **PIT-220: memory.** rustc maps a 300 MB driver library and runs a process per crate; the guest's size is measured on the host first and the jobs limited if needed.
- **PIT-221: bytes that differ for a harmless reason.** Paths in panic messages, the target directory's name, the linker's build. Each is ruled out on the host by building twice in two places before Burrow is asked.
- **PIT-222: a private mapping of a large library.** 300 MB of `librustc_driver` is read through `mmap` by every rustc: its start time is the page cache's.
- **PIT-223: tests that depend on the host.** ripgrep's tests start hundreds of processes and compare their output; one that relies on the host's files is named with its reason.
