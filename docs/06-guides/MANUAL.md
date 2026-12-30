# The manual

`man` answers on Burrow, about Burrow (W58). This guide is for whoever reads the manual on the machine, and for whoever adds something that needs a page. The wave is [WAVE-58-manual.md](../04-plan/waves/WAVE-58-manual.md).

## 1. Read it

```sh
man burrow              # where to start
man ls                  # a program
man 2 pledge            # a system call: section 2
apropos 'give up'       # pages whose name or one-line description has these words
whatis svc.conf         # the one line
man -k Nm=jail          # by what a page is about; apropos(1) has the rest
```

`man` opens `less`: space and `b` move, `/word` looks for a word, `n` finds the next, `q` leaves.

| Section | What is in it | Whose words |
|---|---|---|
| 1 | programs | their authors', and ours for our own |
| 2 | system calls: every one the kernel serves | Burrow's |
| 4 | devices in `/dev` | Burrow's |
| 5 | files and their settings | both |
| 7 | overviews: kargs, containers, sandboxing, networking | Burrow's |
| 8 | what root runs: `svc`, `jail`, `printing`, the console's commands | Burrow's, mostly |

A program's page is on the disk the program is on: `man git` needs the developer disk in `/opt/dev`, as `git` does. If two disks have a page of one name, the one whose program `PATH` finds first is shown; `man -a ls` shows them all. `/etc/man.conf` lists the folders (`man man.conf`).

Section 3, the C library's functions, does not exist: musl has no pages. A root disk made before W58 has no manual; delete `burrow-root.img` to make a new one.

**A page of your own:**

```sh
mkdir -p /usr/local/share/man/man7
cp warren.7 /usr/local/share/man/man7
makewhatis /usr/local/share/man         # as root; now apropos finds it
```

## 2. What a page of Burrow's says

`docs/man/man2/pledge.2` is a good one to read first, and [docs/man/README.md](../man/README.md) has the rules: what the code does and not what memory says, short, one example that compiles, "Linux" only under STANDARDS.

```sh
python3 scripts/man-skeleton.py getrandom    # a page to fill in, from the kernel's tables
make man-lint                                # its form, its references, its example compiled
build/man/bin/mandoc docs/man/man2/getrandom.2 | less
```

Have somebody else read it with the code beside it. In W58 every page had a second reader. Of 184 pages 116 needed a correction, and 25 bugs in Burrow came out of it, some of them security holes. Give the reader about ten pages at a time, and ask for what the code does that the page does not say, and the other way round.

## 3. What has to have a page

| Added | What fails without a page |
|---|---|
| a system call | `TestManualHasEveryCall` (`kernel/proc`) |
| a device, a karg, a console command, a setting, a program of our own | `make man-lint` (`TOLD` and `OWN` in `scripts/man-lint.py`) |
| a program on a disk | `make man-pages` |
| a program on the root | the root disk itself |

## 4. Other people's pages

`make man-pages` runs `scripts/man-brand.py` after the ports are built. `scripts/man_sources.py` says where each program's page is and under which licence; `scripts/man_made.py` makes those that are not there ready-made (busybox's from each program's `--help`, podman's from Markdown). A page keeps its authors' words. We set the header and the footer, add BURROW NOTES where Burrow differs, and end with a COLOPHON that names the source and the licence. Pages under the GNU Free Documentation License (gcc, binutils, gdb) are left exactly as they are, with `gfdl(7)` beside them.

A new port brings its pages the same way: [PORTING.md](PORTING.md), step 6.

## 5. How it is made

`make man` builds mandoc 1.14.6, which is `man`, `apropos`, `whatis` and `makewhatis` in one, and `less`, both static for musl. mandoc gives up what it does not need with `pledge`, Burrow's own (`user/mandoc/burrow-pledge.h`). The pages and `mandoc.db`, the database `apropos` reads, are made on the host, so nothing is indexed at boot.
