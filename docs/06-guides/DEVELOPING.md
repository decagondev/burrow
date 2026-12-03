# Developing on Burrow

Since W34, Burrow is somewhere to write and build code: git clones, commits
and pushes over HTTPS and ssh, Neovim edits on the screen console and in st,
Geany edits, builds and runs C with Burrow's own GCC, and tmux, fzf, ripgrep,
fd and less work as on Linux. This guide is how to use them; how they are
built is in [PORTING.md](PORTING.md), how they fit into the system in
[ARCHITECTURE.md §7.19](../02-architecture/ARCHITECTURE.md), and the wave
that brought them in [WAVE-34](../04-plan/waves/WAVE-34-dev-tools.md).

## What you need

Build the disks once (each skips what it already has):

```sh
make busybox ports net-ports gcc      # the base, TLS, the toolchain
make x11 xorg gtk                     # the desktop and Geany (scripts/gtk-geany.sh)
make git nvim tmux fzf rust-tools     # DEVDATA: git first, it empties bin/
make strace                           # strace 7.3 onto DEVDATA (W35-S04)
make util-linux                       # lsblk, blkid and findmnt from util-linux 2.41.6 onto DEVDATA (W42-S06)
make gdb                              # gdb 16.3 and gdbserver onto DEVDATA (W35-S05; after make tmux gcc)
make run-unix                         # boot to a login, every built disk attached
```

`make rust-tools` needs rustup's stable Rust in WSL with the musl target
(`rustup target add x86_64-unknown-linux-musl`); the other ports need only
the host tools the repository already uses. Log in as `burrow` (password
`burrow`) or `root` (`root`).

| Disk | Mounted at | What is on it |
|---|---|---|
| `DEVDATA` | `/opt/dev` | git 2.56, Neovim 0.12, tmux 3.5a, fzf 0.67, ripgrep 16, fd 10.5, less 668, strace 7.3, gdb 16.3 and gdbserver, lsblk, blkid and findmnt (util-linux 2.41.6), terminfo entries, curl.se's CA bundle |
| `GCCDATA` | `/opt/gcc` | GCC 14 (C and C++), binutils, make |
| `GTKDATA` | `/opt/gtk` | Geany 2.1, gedit, GTK 3 |
| `NETDATA` | `/opt/net` | dropbear's `dbclient` and `scp`, curl |
| `X11DATA` | `/opt/x11` | Xorg, dwm, st, dmenu (`startx`) |

`/etc/profile` puts `/opt/dev/bin` first in `PATH` and reads each disk's
`.env` file; `dev.env` sets `GIT_SSL_CAINFO` to the disk's own bundle, so
HTTPS needs nothing else.

## A day's work

```sh
git clone https://example.org/project.git && cd project
nvim src/main.c                 # on the console: TERM=linux
make && ./main
git commit -am "fix the thing" && git push
```

- **The terminal.** The screen console's login has `TERM=linux`; st has
  `st-256color`. Both are in `/opt/dev/share/terminfo`, with `screen`,
  `tmux`, `xterm` and their 256-colour forms. Neovim, tmux, fzf and less
  draw on either.
- **Neovim** reads `~/.config/nvim/init.lua` (Lua, LuaJIT); its runtime and
  seven tree-sitter parsers are on DEVDATA. `:terminal` runs busybox sh.
  There are no plugins from the network.
- **Geany** (`startx`, then `geany file.c`, or from dmenu): F9 builds the
  current file (`gcc -Wall -o "%e" "%f"`), Shift+F9 runs `make` in its
  directory, both in the Compiler tab. Execute (F5) wants a terminal
  program (Edit, Preferences, Tools: `st -e`); Geany was built without VTE.
- **tmux**: `tmux new -s work`, `C-b %` and `C-b "` split, `C-b d`
  detaches; `tmux attach -t work` from another login, from st, or after the
  console's program ends. Its server lives until `tmux kill-server`.
- **Finding things**: `rg pattern`, `rg --files`, `fd name`, `fd -e c -x
  wc -l`. Give rg a path when its input is not a terminal (in `$(...)` it
  reads standard input otherwise). `nvim $(rg --files | fzf)` opens a pick.
- **git over ssh**: git runs `ssh`, which Burrow does not have; point
  `GIT_SSH` at a small script that runs `dbclient` with your key, as
  `tests/git/ssh-wrap.sh` does (`dbclient -i ~/.ssh/id -l user -p port
  "$@"`; make the key with `dropbearkey -t ed25519 -f ~/.ssh/id` and give
  the server the public half from `dropbearkey -y -f ~/.ssh/id`).
  `git log` and `git diff` page through less.
- **Debugging** (W35): build with `gcc -g -O0`, then `gdb ./prog` (`gdb -tui`
  for the source window, in st or on the console), `gdb -p <pid>` to attach;
  breakpoints, stepping, watchpoints (in the hardware: four at a time),
  threads and the AVX registers all work. `strace -f prog` lists a
  program's system calls. From the host: `gdbserver :1234 prog` on Burrow,
  a `hostfwd` for 1234, and the host's own gdb with `target remote`.

## Where things live

Your home on the ext2 root (`/home/burrow`) persists across boots;
`/tmp` is memory. Builds on ext2 are slower than the host's (RISKS R-11):
an unpack's many small files above all. Big programs start in about 1.2
times the host's time once their pages are cached (W33), about three times
on their first start after a boot.

## What is not here yet

cmake, ninja and pkgconf on
Burrow, Rust and Go on Burrow (they cross-build on the host), Emacs, git's
Perl and Python commands (`send-email`, `p4`), `gitk` and `git gui`, LSP
servers.

## The demo

`make dev-demo-smoke` (in `make test`) is all of it in one boot: burrow
clones `tests/devdemo` from the host over HTTPS, adds a line to the README
in Neovim and to `msg.h` in Geany, builds and runs it with Geany's Make and
with make on the console, commits, and pushes over ssh; the host's git
checks the push and its gcc runs it (`tests/smoke/dev-demo.sh`).
