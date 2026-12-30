# W58 Burrow's manual  (M58)  — status: done (2026-12-30)

Goal: `man` answers on Burrow, about Burrow. Every system call the kernel serves has a page that says what Burrow does, every program we ship has its page, and a check fails when either is missing. It takes E47 from the backlog.

Why now (the owner, 2026-12-29): agreed as the wave after ext4; first asked for on 2026-12-12. Burrow serves Linux's calls but differs in places, and it has calls, devices, files and commands of its own. Nothing on the system says so.

Where we start (read and counted 2026-12-30):
- **No `man` and no pager.** busybox's `man` and `less` are off, and no build script keeps a manual page (`scripts/gcc.sh` deletes GCC's).
- **269 system calls** in `kernel/proc`'s two tables. They share about 180 pages, as `stat`, `lstat` and `fstat` share one. Linux's man-pages 6.21 has 173 of those pages. It has none for io_uring's three calls, nor of course for Burrow's own (`0x4010` pledge, `0x4011` unveil, `0x4012` NAT).
- **`POSIX_COVERAGE.md` says what each call does**, with its deviations, in 166 rows. It has fallen behind: twelve served calls are missing (ten of the `xattr` family, `openat2`, `fchmodat2`), and the three own calls have no number there.
- **The programs' own pages** are in the sources we already download: 108 in coreutils, 163 in util-linux, 15 in GCC, 26 in binutils. git's are built with asciidoc and podman's from Markdown (506 files), so those need another way in.
- **They hardly mention Linux:** no line in bash, grep, tmux, strace or neovim, 16 in coreutils, 132 in git, 306 in util-linux (of which we ship a few programs).
- **mandoc 1.14.6** (ISC) is one C program for `man`, `apropos`, `whatis` and `makewhatis`; it needs zlib, reads both `man` and `mdoc` pages, and expects `less`.

Design:
- **Section 2 is Burrow's own text**, not Linux's pages edited. Linux's 173 pages carry nine licences and much history of Linux versions, and cutting that out of each is more work than a short page that says what Burrow does. Facts come from the kernel's code, its tests and `POSIX_COVERAGE.md`. A page that does take text from elsewhere keeps that text's notice and names it in its colophon.
- **Other people's pages keep their words.** We set the header and footer, and add "BURROW NOTES" where Burrow differs and a colophon that names the original, its version and licence, and what we changed. We do not swap "Linux" for "Burrow" inside someone's sentence: it would often be false. The lint's allowlist takes those lines, each with its reason.
- **One source for each fact.** Section 2 lives in `docs/man/man2/*.2`, in `mdoc`. Sections 4, 5, 7 and 8 are made from the guides by a script where a guide exists, and written in `docs/man` where none does.
- **The check is the point.** `make man-lint`, in `make test-unit`, compares the kernel's tables with the pages, both ways: a call without a page fails, and so does a page for a call that is gone.
- **Built on the host.** Pages and their database (`mandoc.db`) are made with the image, so nothing is indexed at boot.

### [x] W58-S01 `man` (E47.F01)
- **What:** mandoc and `less` static for musl (`scripts/man.sh`, `make man`), `man`, `apropos`, `whatis` and `makewhatis` on the ext2 and ext4 roots with `/etc/man.conf`; the database made on the host; pages in colour and bold on the console and in st, and the width taken from the terminal. First pages: `burrow(7)` and `pledge(2)`, to settle how a page looks.
- **Proof:** `make man-smoke`: `man 2 pledge` paged, searched and left with `q`; `man | cat`; `apropos`; a page that is not there; a screen check in st.

Done (2026-12-30):
- `scripts/man.sh` builds mandoc 1.14.6 and less 710; `scripts/manpages.py`, called by `mkroot.py --man`, puts them, their own pages and Burrow's (`docs/man`) on each root and has the static `makewhatis` write the database on the host. A root grows by 1.6 MB.
- **`man` pledges itself**, as on OpenBSD: mandoc's own `pledge` calls are switched on (`user/mandoc/burrow-pledge.h`). That found BUG-0297 at once: a program with only `stdio` was killed at its first `printf`.
- Headings are cyan and arguments green, on the console and in st (`MANPAGER` in `/etc/profile`). `/usr/local/share/man` is for pages a user adds; `makewhatis` indexes them on Burrow.
- `pledge(2)` includes `<burrow/pledge.h>`, which no disk has yet: the header goes to GCCDATA and the other C sysroots in S05, before M58's demo compiles the page's example.

### [x] W58-S02 The check and the skeletons (E47.F03, F05)
- **What:** `scripts/man-tables.py` reads the calls from the kernel's tables, as `audit-tables.py` does, and writes a skeleton for a call without a page: name, number, prototype, the coverage row as a comment. `make man-lint`: each call has a page and each page a call, `mandoc -T lint` is clean, "Linux" only where the allowlist says why, cross references lead somewhere. Calls still to be written stand in a list that may only shrink. `POSIX_COVERAGE.md` gets its missing rows and joins the check.
- **Proof:** the lint fails on a call taken out of the pages, a page for no call, a dead reference and a stray "Linux".

Done (2026-12-30):
- The check is in two halves. `TestManualHasEveryCall` (`kernel/proc/manual_test.go`) holds the pages and `POSIX_COVERAGE.md` against the kernel's own tables, so no script has to parse Go; `scripts/man-lint.py` holds the form: sections, order, cross references, "Linux" only under STANDARDS or in `docs/man/linux-allowed.txt`, and `mandoc -T lint` where mandoc is built. `make man-lint` also shows it seven broken pages, all of which it refuses. Both are part of `make test-unit`.
- `scripts/man-skeleton.py <call>` starts a page. `docs/man/README.md` says how one is written.
- `POSIX_COVERAGE.md` got the rows it lacked.

### [x] W58-S03 Section 2: files (E47.F03)
- **What:** opening, reading, writing, names, directories, links, attributes, mounts, `*at` calls, pipes, `poll`, `epoll`, `inotify`, asynchronous I/O and io_uring. Each page: synopsis, what it does here, flags served, errors, how Burrow differs, since which wave.
- **How a page is checked:** flags and errors are read from the handler, not from memory. Where the code and `POSIX_COVERAGE.md` disagree, the code is run, and what is wrong is mended.

Done (2026-12-30): 57 pages. Reading the handlers found BUG-0298 (five calls ignored flags they do not know) and a stale row for `umask`.

### [x] W58-S04 Section 2: processes, memory and signals (E47.F03)
- **What:** fork to exit, threads and futexes, `mmap` and its family, signals, timers and clocks, scheduling, limits, ids and capabilities.

Done (2026-12-30): 73 pages, `ptrace` and System V's shared memory and semaphores among them. Four answers were not Linux's and are now: BUG-0299 (`semop`'s errors), BUG-0300 (`shmat` over a mapping), BUG-0301 (`setpgid` into a group that is not there), BUG-0302 (`mmap` without a kind). What is left as it is stands under BUGS in its page: the affinity mask and the nice value have no effect, `MCL_FUTURE` locks nothing, signals from `SIGRTMIN` on are not queued.

### [x] W58-S05 Section 2: sockets, containers and safety; the list is empty (E47.F03)
- **What:** sockets, System V and POSIX messages, namespaces, seccomp, Landlock, ptrace, and Burrow's own calls, whose headers go to the compilers' disks. The list of calls still to write is empty, and is removed.
- **Proof:** `make man-lint` without a list; twenty pages picked at random read against the code once more.
- **Done:** 2026-12-30. The last 19 pages, so each of the kernel's calls has one: 151 pages for all of them. The list of calls to write and its support are gone. `make man-lint` also compiles every page's example (`scripts/man-examples.py`, 8 of them), and `<burrow/pledge.h>` and `<burrow/jail.h>` are in the sysroots of gcc and tcc. The twenty pages went to a reader who had not written them: 8 were right as they stood, 12 left something out or said it wrongly, and six bugs in the kernel came with them (BUG-0303 to BUG-0308), one of them a gap in Landlock.

### [x] W58-S06 Burrow's own pieces: sections 4, 5, 7 and 8 (E47.F04)
- **What:** a script turns marked parts of `docs/06-guides` into pages: `audit(7)`, `jails(7)`, `sandboxing(7)`, `networking(7)`, `containers(7)`. Written by hand: `svc(8)`, `jail(8)`, `auditctl(8)`, `burrow-oci(8)`, the console's commands and kargs, `/etc/net.conf` and the other files under `/etc`, `/dev/fb0`, `/dev/audit`, `/dev/lattrace`.
- **The check grows:** every program of our own on the root and every device the kernel registers has a page.
- **Done:** 2026-12-30. 34 pages, 185 in all: eleven devices, five files of `/etc`, six overviews, ten programs and the console for section 8, two for section 1. The overviews are written by hand, not turned from the guides by a script: nearly every line of a guide speaks of waves, tests or Linux, and a marked part that a script could take over would have been a page of its own inside the guide. `make man-lint` instead holds pages against the source: each device, karg, console command, each setting of svc, auditshipd and `net.conf`, and each program of our own must be in one (`TOLD` in `scripts/man-lint.py`), and four pages with a gap show that it does.
- A reader with the code beside it went through all of them: 12 were right, the others left something out or repeated what a guide says and the code no longer does. BUG-0309 to BUG-0313 came with it, among them a jail that could read the machine's disks and one bad service file that kept ssh down. BUG-0314 stays open: `/etc/net.conf` on the disk is never read.

### [x] W58-S07 The programs' pages (E47.F02)
- **What:** each port's script keeps its pages, and `scripts/man-brand.py` sets the header and footer and adds the notes and the colophon: bash, GNU's tools, the util-linux programs we ship, GCC and binutils, gdb, strace, tmux, neovim, st and dwm. git's pages come from its own prebuilt archive, and podman's are turned from Markdown on the host. busybox has one page for all its applets, made from its own usage texts. The pages go on the disk of the program they belong to, and `man` looks there.
- **Proof:** every program in `/bin` and `/usr/bin` of the roots has a page or a line that says why not; `make sizes` and the images' growth written down.
- **Done:** 1,069 pages for the programs of 15 disks and the root. `scripts/man_sources.py` lists where each comes from and its licence, `scripts/man_made.py` makes the ones that have to be made, and `scripts/man-brand.py` puts Burrow's name in the header and the footer and adds a colophon with the source, and BURROW NOTES where something is different here. `make man-pages` does all disks; the root's 147 pages are made whenever a root disk is. A program that has neither a page nor a line that says why not stops `make man-pages` and the root disk (`tests/regression/man-brand.py`). `man-smoke` reads busybox's `ls`, `bash`, `logrotate` and, from the X disk, `dwm`. `startx(1)` and `wg-quick(8)` are scripts of Burrow's, so their pages are too.
- **Different from the plan:** the pages are found after the ports are built, not kept by each port's script: one list is easier to check. busybox has a page for each of its programs, so that `man ls` finds something on a root without the GNU tools. Pages under the GNU Free Documentation License (gcc, binutils, gdb) are not changed at all, since the licence asks more of a changed copy than a header is worth; `gfdl(7)` is on the same disks. The pages that exist only as DocBook (dbus, GTK's tools, `notify-send`) are left out: they would need an XSLT toolchain.
- **Growth in KiB:** dev 5,483, gcc 3,823, pod 1,512, node 791, java 758, the root 526, dotnet 421, rust 400, emu 387, net 280, x11 196, gtk 80, python 25, ports 16. The boot images are as they were (`make sizes`).

### [x] W58-S08 M58
- **What:** the demo; an HTML copy on the docs site if mandoc's output fits the site's build without much work; ARCHITECTURE.md §7.43, `docs/06-guides/MANUAL.md` (how to write a page), PORTING.md (a port brings its pages), the full suite, the wave's docs.
- **Done:** 2026-12-30. `make man-demo-smoke`, `docs/06-guides/MANUAL.md`, ARCHITECTURE.md §7.43. The example is cut out of the page with `sed` rather than typed in, so it is the page's own text that is compiled. The audit log names the promise the program lacked.
- **Left out:** the HTML copy on the docs site. mandoc writes HTML, but the site is built where mandoc is not, so the pages would have to be kept twice.
- **BUG-0316** came out of this wave's suites: `remote-smoke` stopped once, and again in the ninth of fourteen runs beside other jobs. A socket option and an arriving segment waited for each other, and with them every connection.
- **A second reader** went through 20 of section 2's 151 pages and all 34 of S06: 34 of those 54 needed a correction. In S08 the other 130 had theirs: 82 needed one. Where the page was right and Burrow was not, Burrow was changed: BUG-0317 to BUG-0327, among them a `futex` call with which any program could stop the machine, a read-only shared mapping that `mprotect` made writable, and mounts that let a process out of `unveil`. BUG-0328 and BUG-0329 stay open.
- **Two calls more**, `rt_sigqueueinfo` and `rt_tgsigqueueinfo` (`sigqueue(2)`): `sigqueue` of the C library had answered `ENOSYS`.

Exit: **M58 demo — ask Burrow.** `make man-demo-smoke`: in st on dwm a user looks for a word with `apropos`, reads `man 2 pledge`, types in the page's example, builds it with Burrow's gcc, and it does what the page says; then `man 8 svc` on the console. `make man-lint` finds a page for each of the kernel's calls.

Not in this wave: section 3 (the C library's functions; musl has no pages), translations, `info`, editing GNU's texts, pages for programs inside Alpine's containers.

Risks:
- **It is mostly writing.** About 180 pages in S03-S05. A dull page that is right beats a full one that guesses. If a slice runs long it is cut in two; the list that may only shrink keeps count.
- **A page can be wrong with confidence.** Hence flags and errors from the code, and examples that are compiled. Reading 269 handlers will turn up bugs: small ones are fixed as BUG-NNNN, big ones go to the backlog.
- **Licences.** gdb's pages are under GNU's Free Documentation License, others under the GPL or short permission notices of their own. Each source's terms are read in S07 before its pages ship, and a page whose terms we cannot keep is left out and listed.
- **It can stop early.** After S02 there is a `man` and a check; after S05 the calls are complete. Both are clean ends.
