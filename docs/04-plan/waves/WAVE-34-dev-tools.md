# W34 Developer tools  (M34)  — status: in progress
Goal: Burrow is a place to develop on: git clones, commits and pushes over HTTPS and ssh, Neovim edits on the console and in st, Geany edits, builds and runs C with Burrow's own GCC, and tmux, fzf, ripgrep and fd work as on Linux. Demo: burrow logs in, clones a repository from the host over HTTPS, changes it in Neovim and in Geany, builds and runs it with GCC, commits and pushes it back to the host.

Where we start (after W33): GCC 14, binutils and make on Burrow (W30), curl over mbedTLS with a CA bundle and dropbear's ssh and scp (W24), zlib and PCRE2 for musl, libuv (W31's Node), GTK 3 with Xorg and dwm (W32), terminfo entries on the PYDATA disk (W29-S05), and since W33 a page cache with ext2 writes in blocks, which git's many small object files need (R-11). The screen console still says `TERM=dumb` (E32.F04).

Design (decided 2026-11-25: git, Neovim and Geany as one wave after W33, before the server track; the rest is proposed):
- **Ports as before.** Each is pinned by sha256 in its own cache, cross-built static for musl with W30's GCC where it can be (git, Neovim) and shared over the GTK stack where it must be (Geany), on an ext2 disk of its own (`DEVDATA` at `/opt/dev`) in a login's `PATH`. A host census under strace before each first boot (`TestCensusGit`, `TestCensusNvim`, `TestCensusGeany`).
- **git without Perl, Python or Tcl** (`NO_PERL`, `NO_PYTHON`, `NO_TCLTK`), with libcurl over mbedTLS for HTTPS and dropbear's `dbclient` for ssh (`GIT_SSH`).
- **Neovim with LuaJIT**, plain Lua 5.1 if the JIT misbehaves (V8's JIT pages worked in W31, so LuaJIT's should); its runtime files on the disk, its terminfo from PYDATA's.
- **`TERM=linux` on the screen console** (E32.F04) with this wave, so Neovim draws there.

### [x] W34-S01 git for musl, and its census (E34.F01)
`scripts/git.sh` (`make git`): git 2.x pinned, static, with libcurl over mbedTLS, into `build/dev-root` and the ext2 `DEVDATA` disk at `/opt/dev`; `make git-census`: clone, add, commit, log, diff, branch, merge, gc on the host under strace against `tests/regression/census-git.txt`.
Done: `scripts/git.sh` (`make git`): git 2.56.1 (kernel.org's sha256), zlib 1.3.1, static-PIE for musl with the ports' cross toolchain, HTTPS through the net ports' `libcurl.a` over mbedTLS (`CURLDIR`; git's other branch clears `CURL_CFLAGS`); `NO_PERL`, `NO_PYTHON`, `NO_TCLTK`, `NO_GETTEXT`, `NO_EXPAT` (no dumb-HTTP push; smart HTTP pushes), `NO_OPENSSL` (git's own SHA-1 and SHA-256), `NO_RUST` (on by default in 2.56, required from Git 3.0), `SKIP_DASHED_BUILT_INS` with links; 28 MB into `build/dev-root`, the 128 MB ext2 `DEVDATA` disk (`build/dev-data.img`, `kernel/cmd/kernel/disks.go`) at `/opt/dev`, with curl.se's CA bundle and `user/dev/dev.env` (`GIT_SSL_CAINFO`), so HTTPS needs no NETDATA disk; `/etc/profile` puts `/opt/dev/bin` first. `tests/git/list.sh`: init, add, commit, amend, log, diff, a branch and a `--no-ff` merge, an annotated tag, describe, grep, blame, a hundred small files in ten commits packed by `gc`, `fsck`, clones over `file://` and a push, and with a URL a clone over dumb HTTP; authors and dates are fixed, so object names are the same anywhere. `make git-census` (`tests/regression/census-git.sh`, a python3 http.server on 127.0.0.1): 66 calls, one new to every census, `restart_syscall` (the host resuming a poll git's progress timer interrupted; `kernel/proc/restart.go` answers `-EINTR`, Linux's answer when nothing is to restart; `TestRestartSyscallIsEINTR`); `TestCensusGit`. A trial boot ahead of S02 (go-busybox.img, DEVDATA and the list on virtio-blk, KVM): the list ran in 8.3 s and printed the host's 32 lines exactly.

### [ ] W34-S02 git on Burrow (E34.F01)
`make git-smoke` (in `make test`): burrow clones from the host over HTTPS (net-smoke.sh's server with git's dumb or smart HTTP) and over ssh, commits, diffs and pushes to a bare repository on the host, which the host checks with its own git; `e2fsck`. A chosen part of git's own test suite (`t/`) on Burrow, compared with the host's.

### [ ] W34-S03 Neovim for musl, and its census (E34.F02)
`scripts/nvim.sh` (`make nvim`): Neovim 0.x pinned with its bundled dependencies (LuaJIT, libuv, libvterm, tree-sitter, msgpack, unibilium), static, onto the DEVDATA disk; `make nvim-census` under strace on the host (headless and in a pty).

### [ ] W34-S04 Neovim on Burrow, and TERM=linux (E34.F02, E32.F04)
`make nvim-smoke` (in `make test`): edit, save and reopen a file in st and on the screen console, a Lua command of the user's own config, `:terminal` running busybox sh; the console's logins get `TERM=linux`; screen checks.

### [ ] W34-S05 Geany (E34.F03)
`scripts/gtk-geany.sh` (`make gtk` builds it onto the GTK disk): Geany 2.x with its own Scintilla; `make geany-smoke` (in `make test`): open a C file, build and run it from Geany's build menu with Burrow's GCC, its output in Geany's message window; screen checks.

### [ ] W34-S06 tmux, fzf, ripgrep and fd (E34.F04)
tmux 3.x (C over libevent and ncurses, static for musl) on Burrow's pseudo-terminals; fzf (Go, built static like `user/go`); ripgrep and fd (Rust, cross-built static for musl on the host; no Rust on Burrow), all onto the DEVDATA disk; `make tmux-smoke` (in `make test`): tmux splits st and a console login, a detached session survives and is attached again, fzf picks a file from rg's list into Neovim. (Added 2026-11-25 with the user.)

### [ ] W34-S07 M34
The demo in one boot (`make dev-demo-smoke`, in `make test`: clone over HTTPS, change a file in Neovim and another in Geany, build and run with GCC, commit, push to the host, which checks the commit), `make run-unix` with the DEVDATA disk, the stick (`make usb-all`) with it, ARCHITECTURE.md §7.19, PORTING.md (git, Neovim, Geany), a `docs/06-guides/DEVELOPING.md`, RISKS, the DEVLOG wave entry.

Exit: **M34 demo — developing on Burrow.** git, Neovim and Geany on Burrow, a change cloned, edited, built, committed and pushed in one boot; the new smokes in `make test`, green on four CPUs and on one; DEVLOG wave entry.

Not in this wave: strace and gdb (they need `ptrace`: E35, later); cmake, ninja and pkgconf on Burrow (E35); Emacs (later, if wanted); git's Perl and Python commands (`git send-email`, `git p4`), `gitk` and `git gui`; Neovim plugins from the network; LSP servers (clangd is LLVM).

Risks and pitfalls (PIT-137..140 in BUGS_AND_MITIGATIONS.md):
- **Many small writes.** git's objects, index and lock files are R-11's slow path; W33-S03 must be done first.
- **Lock files.** git relies on `O_CREAT|O_EXCL` and `rename` being atomic, and on `fsync`.
- **LuaJIT's mappings.** It wants its code near its binary (`MAP_32BIT`-style hints below 2 GiB); Burrow's `mmap` hints may need work.
- **The console's terminal.** `TERM=linux` asks more of `gfx/vt.go` than `dumb` did (colours, the alternate screen, cursor keys).
