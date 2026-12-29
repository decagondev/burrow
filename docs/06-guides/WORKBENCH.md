# Working on Burrow

Burrow can be used as a small development machine (W13): edit files with `vi` or `kilo`, compile C with TinyCC, run Lua, and keep your work on a disk that survives a power-off. This guide is the short version; [PORTING.md](PORTING.md) is about bringing more software over.

## Start it

From the repository, in WSL or Linux:

```sh
make busybox ports      # once: downloads (pinned) and builds busybox, Lua, TinyCC
make run-dev            # boots in a QEMU window, with your home disk attached
```

`make run-dev` opens a window (`DEV_DISPLAY=sdl` picks another QEMU display, `DEV_DISPLAY=none` keeps only the serial terminal). The first run creates `burrow-home.img` in the repository root from the starter files in `workbench/`. `make` never overwrites it; delete it to start again. It is git-ignored: your files stay yours.

## A session

At the `burrow>` console:

```text
run /bin/busybox sh      a shell (busybox ash: pipes, redirects, history, tab completion)
cd /home                 your files
vi hello.c               edit: i inserts, Esc stops, :wq saves and quits, :q! quits without saving
kilo hello.c             or edit with colours: type away, Ctrl-S saves, Ctrl-F finds, Ctrl-Q quits
tcc -static -o hello hello.c
./hello 30               run what you compiled
lua hello.lua            run a Lua script (lua alone starts the REPL; Ctrl-D leaves it)
mv, cp, rm, mkdir, ls    the usual tools (busybox)
exit                     back to burrow>
poweroff                 end the session; /home is already on the disk
```

## What to know

- **Where files live.** `/home` is the FAT32 disk `burrow-home.img` (it mounts there because its label is `BURROWHOME`). `/tmp` is in memory and is gone at power-off. `/` (the programs, `/etc`) is read-only.
- **Every save is on the disk** when the editor says so: each write goes through to the disk image and is flushed. There is no `sync` to remember.
- **FAT32 rules apply in `/home`:** names are case-insensitive (`Hello.c` and `hello.c` are one file), there are no permissions or symbolic links (`chmod` succeeds and changes nothing), and a file holds at most 4 GiB.
- **Compile with `tcc -static`:** Burrow has no dynamic loader. `tcc -run` is not available (it needs a dynamic `tcc`).
- **Typing.** The screen console is a VT100 subset (enough for `vi` and the shell); the terminal you started QEMU from shows the same session on the serial line, and you can type in either.
- **Outside Burrow,** the home disk is an ordinary FAT32 image: `mtype -i burrow-home.img ::/hello.c` reads a file, `mcopy -i burrow-home.img file.c ::/` puts one in (with QEMU stopped), and `fsck.fat -n burrow-home.img` checks it.
- **An ext2 home (W19-S02).** A home disk may be ext2 instead: any volume labelled `BURROWHOME` mounts at `/home`, read-write. Make one from a directory with `mke2fs -t ext2 -L BURROWHOME -d workbench burrow-home.img 64M` (delete the FAT image first); `debugfs -R "cat /hello.c" burrow-home.img` reads a file and `e2fsck -fn burrow-home.img` checks it. ext2 keeps owners, modes and links, which W19 puts to use.

## Qt: qtpad (W15)

```sh
make qt          # once: downloads (pinned) and builds Qt for Burrow (a long build) and the Qt programs
make run-qt      # run-dev's window and home disk, plus the Qt disk at /opt/qt
```

At `burrow>`, `run /opt/qt/bin/qtpad /home/hello.c` opens the file in a Qt editor drawn straight on the framebuffer: line numbers, C and Lua colouring, DejaVu Sans Mono. **Ctrl+S** saves (to a new file, then renamed over the old one, so a crash never leaves half a file), **Ctrl+Shift+S** saves under another name, **Ctrl+F** finds and **F3** finds the next, **Ctrl+P** prints ([PRINTING.md](PRINTING.md)), **Ctrl+Q** quits (press it twice to leave unsaved changes behind). Click into the QEMU window first so it takes the mouse; Ctrl+Alt+G lets go. Back at the console, `run /bin/busybox sh`, `cd /home` and `tcc -static -o hello hello.c` builds what you saved. The Qt programs, fonts and the environment Qt needs (`qt.env`, added to every program's environment) are on `build/qt-data.img`, rebuilt by `make`; nothing of yours is kept there.

## virtio by default (W23-S07)

The run targets attach their data disks as virtio-blk (`vda`, `vdb`, ... in the log, mounted by label as before) and their network card as virtio-net: both are much faster under QEMU (`make disk-bench`, `make net-bench`). `RUN_DISK_IF=ide` and `NIC=e1000` bring back the IDE disks and the e1000. The boot disk is IDE either way: the BIOS reads it.

## Python (W29)

```sh
make busybox ports net-ports python   # once: downloads (pinned) and builds CPython 3.14 and its disk
make run-unix                         # log in (burrow/burrow) on the ext2 root, with the Python disk at /opt/python
```

After logging in, `python3` is in `PATH`: `python3` alone starts 3.14's REPL (colours, multi-line editing, history in `~/.python_history`; `TERM=linux python3` on the screen console, where the login's `TERM` is `dumb`), `python3 script.py` runs a script, and `python3 -m http.server 8000` serves the current directory. Modules are the standard library's, built in: `sqlite3`, `ssl` and `hashlib` (OpenSSL), `json`, `asyncio`, `multiprocessing` (on every CPU), `socket`; not `ctypes`, `tkinter`, `curses` or `readline`. For packages, make a venv in your home, which is ext2 (`python3 -m venv ~/env`), and give pip wheels you have: `~/env/bin/pip install --no-index --find-links DIR NAME`; pip from PyPI over the internet and packages with C code are not there yet. A root made by `make run-unix` before W29-S06 is 64 MiB, small for a venv with pip: delete `burrow-root.img` (your files in it go with it) to get a 256 MiB one. In `st` (`startx`) the REPL works the same, with `TERM=st-256color`.

## A compiler (W30)

```sh
make busybox ports gcc python python-dyn   # once: downloads (pinned) and builds the toolchain and its disk
make run-unix                              # log in (burrow/burrow); /opt/gcc/bin is in PATH
```

`gcc hello.c -o hello && ./hello`, `g++ -std=c++20`, and `make -j4` all run on Burrow; `vi` edits the source in the home. `/opt/pydyn/bin/python3 -m venv v && v/bin/pip install ./mypkg` builds a package's C code with the same `gcc`. `make gcc-demo-smoke` is the whole M30 session, unattended.
