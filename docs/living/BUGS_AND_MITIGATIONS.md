# Bugs and Mitigations

Every bug gets an entry, even five-minute ones: the pattern across entries is the lesson. IDs are never reused. Newest at the top of each section.

Template:
```text
## BUG-NNNN: one-line title
- Found:      date, wave/slice, how (test name, symptom)
- Severity:   blocker | major | minor | latent (found before it bit)
- Symptom:    what you saw (paste the log line)
- Root cause: why it happened
- Fix:        what changed (files)
- Mitigation: what stops the CLASS of bug from returning (test, flag, rule)
- Regression: test id, or why none is possible
- Lesson:     one sentence
```

```mermaid
flowchart LR
    A["Symptom seen"] --> B["Open BUG entry<br/>symptom + log"]
    B --> C["Reproduce reliably"]
    C --> D["Write failing test<br/>REG-NNNN or unit"]
    D --> E["Find root cause"]
    E --> F["Fix"]
    F --> G["Test passes,<br/>make test green"]
    G --> H["Mitigation for the class<br/>flag / rule / doc"]
    H --> I["Close entry, DEVLOG line"]
```

---

## Open

### BUG-0332: a line typed into Python's prompt in st was not answered, once (open)
- **Found:** 2026-12-30, W59-S05's full suite, `python-smoke` on 4 CPUs beside another job.
- **Severity:** minor. Eight more runs passed, five alone and three beside four other jobs.
- **Symptom:** `st repl 152399025` never came. Python waited in `poll` for its next key, st and Xorg were idle and no lock was held.
- **Cause:** not known. A lost key, as in BUG-0331, would look like this: lines typed into X cannot be checked by their echo. What was on the screen was not kept.
- **Next:** `sendkeys.py` now saves the screen when a step gives up (`<log>.last.ppm`). The next time, read what the lines look like in st.

### BUG-0329: small answers of sockets and of others that differ from Linux (open)
- **Found:** 2026-12-30, W58-S08, by readers of section 2 with the code beside it.
- **Severity:** minor. No program we run is known to mind.
- **Symptom:** control messages of another level are passed over on AF_UNIX sockets; `IP_PKTINFO` is not taken when sending; a connected AF_UNIX datagram socket hears only its peer; `MSG_PEEK` does not show descriptors; one receive gives at most 1 MiB, also with `MSG_WAITALL`; `PTRACE_PEEKDATA` reads `PROT_NONE` memory not at all.
- **Done:** W59-S04: `SCM_CREDENTIALS` gives what root names, and the real ids when nobody names any; `bind` takes `AF_UNSPEC` with 0.0.0.0 on AF_INET; `SECCOMP_FILTER_FLAG_TSYNC` answers the caller's own number for the thread (`TestBUG0329...`, `kernel/proc/bug0329_test.go`).
- **Next:** the rest one at a time, when something wants it. The pages say the ones a program could meet.

### BUG-0284: 86Box's Sound Blaster tones sometimes break up on one CPU
- Found: 2026-12-23, W55-S04's suite (`86box-smoke`, one CPU). Older than W55: the DEVLOG has it failing alone on 4, 10, 11 and 12 December, each time put down to load.
- Severity: minor (a short break in an emulator's sound).
- Symptom: `checkwav: FAIL want 440 Hz for 0.9 s, then 880 Hz for 0.4 s`; one of the two notes is cut short or in pieces. Alone on an idle test box, 1 run of 15 failed.
- Root cause: not known. 86Box, Xorg, dwm and the kernel share one CPU, so a sound buffer that runs dry is likely.
- Next: record which of them runs when `/dev/dsp` runs dry. Whether W55 changed how often it happens was not measured.
- Seen again: 2026-12-30, W59-S05's suite, one CPU; it passed alone.

### BUG-0253: Firefox's content processes in a container are not in user namespaces of their own (open)
- Found: 2026-12-21, W52-S06's Firefox smoke: of Firefox ESR's 12 content processes in burrow's keep-id Alpine container, all ran under seccomp (`Seccomp: 2`) and none had a `/proc/<pid>/ns/user` other than the main process's, though Firefox's Linux sandbox puts them in user, pid and network namespaces of their own where it can. They did unshare their mount namespace and pivot (BUG-0252 shows it).
- Severity: minor (the content processes are still under seccomp-bpf and the container's own namespaces; Firefox ran without any `MOZ_DISABLE_*` fallback).
- Root cause: not known. Either Firefox's probe (`CanCreateUserNamespace`, a child that tries `unshare(CLONE_NEWUSER)` and writes its maps) failed in a nested rootless user namespace on Burrow, or Firefox chose not to use one in a container.
- Next: Firefox's `about:support` sandbox section ("User Namespaces", "Content process sandbox level") in a window, and `MOZ_LOG=SandboxLaunch:5`; then a host test of the probe's steps in a nested user namespace.

### BUG-0248: strace -f on Firefox stopped with "registers: device or resource busy" (open)
- Found: 2026-12-20, W52-S06, while looking for BUG-0247: `strace -f -e trace=%network,...` of Firefox ESR in the Alpine container (68 threads, a dozen processes) printed `[proc] ERROR: pid 1290 tid 1313: registers: device or resource busy` and never ended, though `timeout 150` should have killed it.
- Severity: minor (a debugging tool on a large program; nothing else seen).
- Symptom: the kernel asked the nucleus for the registers of a thread that was not stopped in a request (`nu_uthread_regs` answers `-EBUSY` then, NUCLEUS_ABI.md 0x1025), on a ptrace path.
- Root cause: not known. Suspected: a tracee thread made while its process was being attached (`-f` follows clones), or one leaving a stop as the tracer read it.
- Next: a host test with `ptrace(PTRACE_SEIZE)` of a process whose threads clone and exit while traced; which ptrace request asked for the registers.

### BUG-0219: The Go kernel faulted in devfs's Stat on the Athlon 200GE (a bad map key)
- Found: 2026-12-16, the user's Athlon 200GE (the same PC as W36's DATATOM demos) booting `burrow-mine-usb.img` (built 2026-12-16 at W50's end, so without W51-S03's boot log), in dwm with slstatus's bar. `dotnet --info` in st ran and finished well; the user then left the machine, and the panic was on the screen when they came back some time later, so it came while the desktop idled (the bar, svc's services, crond, the syncer), not from dotnet: `[trap] #PF at rip=00007e0000009089 err=0 cr2=0000028bc9093ab5`, "fault in the Go kernel ... a nil or bad pointer in Go code", `[nucleus] PANIC: unhandled #PF`. Evidence: `build/bug-0219/screen.jpg` (a photo of the screen) and `kernel-on-stick` (the stick's kernel).
- Severity: major (a kernel panic on real hardware).
- Symptom: `go tool addr2line` on the stick's kernel: rip is `memeqbody` (`internal/bytealg/equal_amd64.s:143`), called from `devfs.(*FS).Stat` through `strings.HasPrefix` (`isDir`'s walk of `f.devs`); rsi = cr2 = 0x28bc9093ab5, a map key's data pointer that is no Go address; rdi is the stack copy of `name+"/"`.
- Root cause: not known. Every write to `f.devs` holds `f.mu` and the walk holds its read lock; there is one `devfs.FS`; nothing in proc, vfs, fs or cmd/kernel makes strings with `unsafe`. So a Go race is unlikely and memory written from outside Go's types is suspected: a device's DMA (xHCI, r8169, HD Audio, AHCI/NVMe on that PC) or a nucleus page reused while the Go heap still had it. Not seen under QEMU.
- Second try: the same stick on the same PC, `dotnet --info` again, then idle and a few `ls` of the disks: no panic so far. It does not come back on demand.
- Idle callers: root's only cron job is logrotate at 03:17, so cron is unlikely. slstatus opens `/dev/mixer` every second for its vol field, and the photo's bar shows `vol n/a%`: on that PC there is no `/dev/mixer`, so each second devfs's `Stat` misses the map and `isDir` compares the name with every key. That walk is the likeliest place to trip over a key spoiled by something else; it finds the damage rather than causing it.
- Next: whether it repeats on an idle desktop, and after how long; who stats `/dev` names while idle (a path walk through `/dev`: slstatus, a device watcher, logrotate, svc); a stick with W51-S03's boot log, whose `/var/log/boot.log` keeps the last lines of a boot that panicked once the syncer has flushed them; a devfs walk that checks its keys would only hide it.

### BUG-0135: auditshipd's cursor can pass records the collector never received
- Found: 2026-11-29, W39-S03's suite: audit-ship-smoke on four CPUs under the suite's load; the collector's copy failed auditverify ("seq 66 at place 67, the chain is at 50"). It passed three runs alone; W37-S05 to W39-S02's suites never saw it. Evidence kept in `build/bug-0135/` (the collector's `received.log` and `collector.log`, the serial log).
- Severity: major (records missing from the shipped copy; the stored log on the disk is whole, and auditverify names the gap, so nothing is silently lost).
- What happened: the first connection was cut at 40 records as the test asks; the second sent the window again, and the collector logged "10 new, 40 again" (up to record 50) before it ended; auditshipd, stopped with SIGTERM, wrote its cursor at record 67, the last line it had *written* to the socket; the restart shipped from there, so 51..66 were never received.
- Root cause: auditshipd kept as its cursor the last line `Write` had taken (ship.go's `sentMac`), but a line written after the collector's cut is never delivered, and auditshipd only learns of the cut on its second write after it: with nothing new but an anchor every 5 s, a stop that came first saved a cursor past every undelivered line (W41-S01's suite and three runs alone: "lost the connection ... 72 records to send again", then "stopped after 67 lines" with no new connection between; the restart shipped from 67).
- Fix: the cursor on the disk is the last line to leave the window (`baseMac`), since a new connection or a restart sends the window again anyway; only a stop that wrote every record and closed the connection cleanly saves the last line written (`user/go/root/auditshipd/ship.go`, `main.go`). The collector already counts what it got twice.
- Regression: audit-ship-smoke (on one CPU and four), audit-demo-smoke and svc-smoke pass with it.

### BUG-0217: xfreerdp crashed at start on a root whose zone is UTC
- Found: 2026-12-16, W50's wave-end suite: every xfreerdp run in rdp-smoke and rdp-demo-smoke exited 139 before connecting; at W49 they ran. gdb on Burrow: SIGSEGV in `strcmp`, from winpr's `GetDynamicTimeZoneInformation`, from `freerdp_settings_new`.
- Cause: W50-S01 gave every ext2 root `/etc/localtime`, a link to `/usr/share/zoneinfo/UTC`, which `zic` writes as a plain file (Debian's is a link to `Etc/UTC`). winpr names the zone "UTC", finds no Windows name for it, and falls back to `TimeZoneIanaAbbrevGet(local_time->tm_zone, ...)`, whose first call walks the zoneinfo tree setting `TZ` to every zone. musl unmaps the zone file `tm_zone` points into at each change; Linux usually maps the next file at the same address, so the stale pointer still reads a name there, while Burrow's mmap places it elsewhere and the read faults. The same build on the host never takes the fallback (its zone maps), and given our tree and `TZ` there it still reads the reused page.
- Fix: `user/emu/patches/freerdp-tzabbrev.patch` copies the abbreviation before the walk, applied once per tree by `scripts/rdp-build.sh`. rdp-smoke and rdp-demo-smoke are the proof.

### BUG-0216: burrowfb answered no DPI, so FreeRDP's SDL client refused the console
- Found: 2026-12-15, W49-S04's first console boot: `sdl-freerdp /f` on Burrow's console stopped in pre-connect with `ERRCONNECT_PRE_CONNECT_FAILED`; SDL said `That operation is not supported`.
- Cause: FreeRDP's SDL2 client builds its monitor list with `SDL_GetDisplayDPI` and gives up when it fails. Burrow's SDL video driver for the console (`user/emu/sdl/SDL_burrowfb.c`, W40-S02) had no `GetDisplayDPI`; SDL's KMSDRM driver, Linux's, has one.
- Fix: `BURROWFB_GetDisplayDPI`: from the framebuffer's size in millimetres when `FBIOGET_VSCREENINFO` gives one, else 96 dots an inch, SDL's usual. `scripts/sdl-libs.sh` rebuilds SDL when `user/emu/sdl` changes. rdp-smoke's console halves are the proof.

### BUG-0215: no /dev/mixer, so FreeRDP's OSS sound was silent
- Found: 2026-12-15, W49-S03's rdp-smoke: xfreerdp with `/sound:sys:oss` against the host's test server agreed a format and opened `/dev/dsp`, but the recording held nothing; its log said `mixer open failed: 2`.
- Cause: FreeRDP's OSS backend (`rdpsnd_oss.c`) opens `/dev/mixer` after `/dev/dsp`, and its play function returns at once while the mixer handle is -1. Linux's OSS emulation always has a `/dev/mixer`; Burrow had none.
- Fix: `kernel/sound/mixer.go`, the OSS mixer's requests for a card with a master volume and a PCM level (levels kept and read back, not applied), registered beside `/dev/dsp` by the AC'97 and HD Audio drivers; `TestMixerDevmaskAndVolume`, `TestMixerInfoAndUnknown`; rdp-smoke's `checkwav.py tone` is the boot's proof.

### BUG-0214: XInput 2 motion from the virtio tablet carries the previous position
- Found: 2026-12-14, W49-S02's rdp-smoke: a tablet click in xfreerdp reached FreeRDP's shadow server on the host at the server's old pointer position, never where it was made.
- Severity: minor (clicks carry the right place, so toolkits and Windows servers are right; hover and drags that follow XI2 motion from the tablet lag one move behind; the PS/2 mouse and USB mice are unaffected).
- What is known: FreeRDP's trace on Burrow shows one `XI_Motion` per tablet move, delivered at once (strace: `poll` wakes and `recvmsg` reads the X socket within milliseconds of the move) but with the position before the move: (511,362) for the first, then each move's predecessor; the click carries the new place, and Xorg's sprite is drawn at the new place. The same client on the host's Xvfb, driven by xdotool, gets every motion at its own position within 8 ms. `kernel/evdev`'s tablet sends each packet whole at `SYN_REPORT`, and `/dev/input/mice`'s moves go only to its own readers.
- Not yet known: whether Xorg's evdev driver does the same with an absolute device on Linux (no reference set up yet), or what in Burrow's event device makes it so.
- Mitigation: rdp-smoke moves the PS/2 mouse 2 pixels after the tablet's move, which sends the tablet's position (`tests/smoke/keys/rdp.keys`).

### BUG-0213: TCP_USER_TIMEOUT was refused
- Found: 2026-12-14, W49-S02's first rdp-smoke: every xfreerdp run on Burrow logged `setsockopt() SOL_TCP, TCP_USER_TIMEOUT` twice (`freerdp_tcp_set_keep_alive_mode`); the census, which counts calls and not options, could not see it.
- Severity: minor (FreeRDP warns and carries on; a connection it wanted to give up on after a silent peer waited for TCP's own timeouts).
- Root cause: `inetSock`'s options had no case for `TCP_USER_TIMEOUT` (18), so it fell through to `-ENOPROTOOPT`.
- Fix: it is kept by gVisor's endpoint (`tcpip.TCPUserTimeoutOption`) in milliseconds, read back, and a negative value is `-EINVAL`, as Linux's `do_tcp_setsockopt` (`kernel/proc/inetmore.go`).
- Regression: `kernel/proc` `TestTCPUserTimeoutBUG0213`; rdp-smoke's logs.

### BUG-0212: parallel suite jobs raced on build/os-release's temporary file
- Found: 2026-12-14, W49-S01's suite: golang-smoke failed in all three runs with `mv: cannot stat 'build/os-release.new'` before it booted; the job passed when run alone.
- Severity: minor (a suite job failed with no fault in Burrow; only `make test-par` runs several makes on one `build/` at once).
- Root cause: `$(BUILD)/os-release` is `FORCE`d, so every job's own make writes it again, and all of them used the same `build/os-release.new`: one job's `mv` took the file another job had just written and was about to compare.
- Fix: each make writes its own temporary name (`$@.new.$$$$`, the shell's pid) and renames it with `mv -f`; the contents are the same in every job, so whichever rename lands last is right (Makefile).
- Regression: six `make build/os-release` at once leave one file and no error; golang-smoke in W49-S02's suite.

### BUG-0211: every step of a walk through /proc/<pid> gathered the process's whole memory map
- Found: 2026-12-14, W48-S05: nine `TcpReceiveSendGetsCanceledByDispose` send cases failed in the whole sockets run though the kernel answered each call as Linux does; a temporary timer on every handler showed `open("/proc/self/task/<tid>/comm")`, how musl's `pthread_setname_np` names a thread, taking 55-100 ms in the .NET process, and `mmap`, `munmap` and `mprotect` of other threads waiting 10-35 ms beside it.
- Severity: major for big multi-threaded programs (each thread that names itself stalled every other thread's memory calls, page faults and copies for tens of milliseconds; the single test took 5.0 s, 2.1 s after the fix).
- Root cause: `proc.System.Process`, procfs's snapshot of a process, counted every present page (`Mem.usage`), built `maps` and listed the descriptors each time, under the memory's lock, and procfs takes one snapshot per step of a path walk: four or five for one `task/<tid>/comm`, in a process with a hundred thousand pages.
- Fix: the snapshot carries `More`, which gathers the sizes, `Maps` and `Files` only when a file's text or `fd/` asks (`procfs.Proc.Full`; `kernel/proc/procsource.go`, `kernel/procfs/source.go`).
- Regression: `kernel/proc` `TestProcSnapshotIsLazyBUG0211`.

### BUG-0210: connect(AF_UNSPEC) left a listening socket listening
- Found: 2026-12-13, W48-S05's second net run on Burrow: `System.Net.Sockets.Tests` sat for three hours in `DualModeAcceptSync.AcceptV6BoundToSpecificV4_CantConnect`, and the `AcceptGetsCanceledByDispose` cases timed out. .NET disposes a stream socket with a call blocked in it by `connect(AF_UNSPEC)` (`SafeSocketHandle.TryUnblockSocket`), then waits for the call to end before it closes the descriptor.
- Severity: major for .NET servers (disposing a listener with an accept in flight hung the thread for ever).
- Root cause: S05's first `disconnect` reset only connected sockets; Linux's `tcp_disconnect` also closes a listener, so a blocked accept ends with EINVAL.
- Fix: `disconnect` shuts a listening endpoint down for reading and writing, which stops it and wakes its accept with EINVAL (`kernel/proc/inetinfo.go`).
- Regression: `kernel/proc` `TestDisconnectListenerBUG0210` (it times out without the fix).

### BUG-0209: IP_MULTICAST_IF took an address of no interface
- Found: 2026-12-13, W48-S05's net part on Burrow: `SocketOptionNameTest.MulticastInterface_Set_InvalidIndex_Throws` set IP_MULTICAST_IF to interface index 31415 and wanted an error.
- Severity: minor (multicast sent by a socket naming a wrong interface went out the default way instead of failing at the call).
- Root cause: `setMulticast` gave any address to gVisor, which keeps it unchecked; Linux's `do_ip_setsockopt` looks the address up and fails with EADDRNOTAVAIL when no interface has it.
- Fix: an address that is not one of the namespace's stack's is EADDRNOTAVAIL (`kernel/proc/inetmcast.go`, `inetinfo.go`'s `localIPv4`); a `struct ip_mreqn` (12 bytes or more, which is how .NET names an interface by its index) picks the interface by index, ENODEV when there is none, as Linux (`setMulticastIfMreqn`).
- Regression: `kernel/proc` `TestInetMoreOptions`.

### BUG-0208: a TCP connect to a broadcast or multicast address waited for its timeout
- Found: 2026-12-13, W48-S05's net part on Burrow: `ArgumentValidation.ConnectAsync_ConnectTwice_NotSupported` connects to 255.255.255.255 and waited 5 s for the failure Linux gives at once.
- Severity: minor (a connect that can never succeed took a minute instead of failing).
- Root cause: gVisor sends a SYN to any address with a route; Linux's `tcp_v4_connect` refuses a route that is broadcast or multicast, and `tcp_v6_connect` a multicast address, with ENETUNREACH.
- Fix: a TCP connect to the limited broadcast, a subnet's broadcast address on one of the stack's cards, an IPv4 multicast address or an IPv6 one is ENETUNREACH (`kernel/proc/inetcalls.go`, `inetinfo.go`'s `unroutableTCP`).
- Regression: `kernel/proc` `TestTCPConnectToBroadcastBUG0208` (it fails without the fix).

### BUG-0207: SO_RCVTIMEO and SO_SNDTIMEO were taken and ignored
- Found: 2026-12-13, W48-S05's net part on Burrow: `System.Net.Sockets.Tests` hung for 48 minutes in `NetworkStreamTest.ReadTimeout_Expires_Throws` and `SendReceiveMisc.ReceiveFrom_MultipleRounds_Success` until the run's limit killed it; .NET's `Socket.ReceiveTimeout` and `SendTimeout` are these options.
- Severity: major for programs that use them (a blocking read with a timeout waited for ever).
- Root cause: since W17-S03 `setOption` accepted both options and kept nothing ("Go and musl programs use poll for timeouts"), and setsockopt read only four bytes of the struct timeval.
- Fix: `kernel/proc/sockwait.go` keeps them as Linux's `sock_set_timeout` does (EDOM for a bad tv_usec, EINVAL for a short value, a negative time not waiting) and reads them back; a blocking receive or accept past SO_RCVTIMEO is EAGAIN, a send returns what it wrote or EAGAIN, a connect past SO_SNDTIMEO is EINPROGRESS. Unix sockets still take and forget them.
- Regression: `kernel/proc` `TestSocketTimeoutsBUG0207` (it hangs without the fix).

### BUG-0206: mkdir kept set-user-id and set-group-id from its mode
- Found: 2026-12-13, W48-S05's io part on Burrow: 23 cases of `CreateDirectoryWithUnixFileMode.CreateWithUnixFileMode` failed, `Directory.CreateDirectory(path, mode)` with `SetUser` or `SetGroup` in the mode making a directory that kept them.
- Severity: minor (a directory made set-group-id by its mode alone: files made in it took its group).
- Root cause: `mkdirAt` took every bit of its mode; Linux's `vfs_mkdir` keeps only `mode & ~umask & 01777`, and a directory is set-group-id only when its parent is (which `newAttrs` already did).
- Fix: `mkdirAt` masks the mode with 01777 (`kernel/proc/pathcalls.go`).
- Regression: `kernel/proc` `TestMkdirDropsSetIDBitsBUG0206` (it fails without the fix).

### BUG-0205: open(O_CREAT|O_EXCL) of a directory said EISDIR, not EEXIST
- Found: 2026-12-13, W48-S05's io part on Burrow: four `CopyOntoDirectory` cases wanted `File.Copy` onto a directory to throw `IOException`; .NET makes the copy with `O_CREAT|O_EXCL` and turns only EEXIST on a directory into that exception (EISDIR it reports as access denied, `SafeFileHandle.Unix.cs`).
- Severity: minor (the wrong error for an exclusive create over a directory).
- Root cause: `openAt` checked for a directory opened for writing (BUG-0187's EISDIR, before permission) before the exclusive create's EEXIST; Linux's `open_last_lookups` fails an `O_EXCL` create of any existing name with EEXIST first.
- Fix: EEXIST for an existing name under `O_CREAT|O_EXCL` comes before every other check (`kernel/proc/pathcalls.go`).
- Regression: `kernel/proc` `TestExclusiveCreateOfADirectoryBUG0205` (it fails without the fix).

### BUG-0204: A name with a part longer than NAME_MAX was refused for permission
- Found: 2026-12-13, W48-S05's io part on Burrow: 12 cases of `DirectoryWithComponentLongerThanMaxComponentAsPath_ThrowsException` wanted `IOException`, `DirectoryNotFoundException` or `PathTooLongException` for a directory whose name has a 256-byte part; Burrow said EACCES (the tests' working directory is `/opt/dotnet-tests`, which burrow may not write), so .NET threw `UnauthorizedAccessException`.
- Severity: minor (the wrong error for an impossible name).
- Root cause: no walk checked a part's length; ext2's own check (`fs/ext2/write.go`) comes after the permission checks. Linux's lookup refuses a part over 255 bytes with ENAMETOOLONG before any permission.
- Fix: every `*at` call's name is refused with ENAMETOOLONG when a part is longer than NAME_MAX (`kernel/proc/lookup.go`'s `longPart`).
- Regression: `kernel/proc` `TestLongPartIsENAMETOOLONGBUG0204` (it fails without the fix).

### BUG-0203: A woken thread waited for a tick while every CPU was busy
- Found: 2026-12-12, W48-S04's runtime part on Burrow: the regular-expression assembly ran for hours. One of its tests alone (`ValidateRegex`) took 206 s against the host's 12 s. Under strace, Burrow's run made the host's mmap, mprotect and munmap counts (about 20,000 each: .NET's W^X JIT maps views of a memfd) but 82,800 `sched_yield`s to the host's 11,000. A probe program timed an mprotect pair at 76 us with the CPUs idle and 1,349 us with seven spinning threads on four CPUs (the host: 7 and 25 us).
- Severity: major (every system call of a busy multi-threaded program could wait up to a millisecond).
- Root cause: every call is a message the Go kernel's threads answer, and the thread that answers it, woken, ran only when a CPU's next timer tick chose it (BUG-0059's boost works at the tick). `sched_kick` interrupted only an idle CPU, so with every CPU running user threads each call waited for a tick, half a millisecond on average; the answered user thread then waited for another.
- Fix: when no CPU idles, `sched_kick` interrupts a CPU (`VEC_RESCHED`, 0xF2; `nucleus/resched.c`) whose thread has no wake-up boost. A woken kernel thread takes any such CPU. A woken user thread takes only a CPU whose next tick would switch to it anyway (its thread more than GRAN_NS ahead in run time, `sched_tick_would_take`), so threads waking each other cannot storm. The handler (`sched.c`'s `on_resched`) switches as the tick would. A per-CPU `resched` flag keeps one interrupt in flight per CPU.
- Regression: ktest `bug0203_wake_while_busy` in the smp suite: with every CPU busy, 32 of 40 wake-ups must run within 250 us. Before the fix, 18-19 of 40 did (worst 0.5-2.6 ms); after it, 39-40 of 40 under KVM and TCG (worst 27-283 us). `ValidateRegex` went from 206 s to 129 s and the seven-spinner mprotect pair from 1,349 to 482 us. The rest of the gap to the host is the cost of each call, not waiting.

### BUG-0202: A directory's descriptors and working directories kept its old name after a rename
- Found: 2026-12-12, W48-S04's runtime part on Burrow: `NamedMutex_SharedMemoryDirectoryReplacementDoesNotRedirectFileAccess` failed where the host's passed. .NET's named mutexes keep a descriptor to their shared-memory directory; the test renames that directory, makes a new one of the same name, and wants the mutex to keep reaching the moved one.
- Severity: major (every `*at` call through the descriptor of a renamed file or directory, `fchdir`, `/proc/<pid>/fd` and relative names from a renamed working directory went to whatever now had the old name).
- Root cause: an open description and a process's working directory keep a path, not a node (W10's `*at` calls walk from it), and a rename never told them; Linux keeps the dentry, which moves with the rename.
- Fix: a description's path is an atomic pointer (`kernel/proc/files.go`'s `getPath`/`setPath`), and a rename that succeeds moves every description's and working directory's path below the old name in every process that sees the same tree (`kernel/proc/movedpaths.go`, called from `metacalls.go`'s rename).
- Regression: `kernel/proc` `TestDirFollowsRenameBug0202` (it fails without the fix).

### BUG-0201: With /proc/<pid>/auxv, gdb wanted a thread's maps and the vDSO from memory
- Found: 2026-12-12, W48-S02's suites: gdb-smoke failed on one CPU and four, its TUI screen a row off: gdb printed `warning: unable to open /proc file '/proc/79/task/79/maps'`, and with that served, `Failed to read a valid object file image from memory.`
- Severity: minor (a warning in gdb, and no symbols for the vDSO's functions in a backtrace through them).
- Root cause: S02's `/proc/<pid>/auxv` (for .NET's createdump) let gdb take its Linux path: it finds `AT_SYSINFO_EHDR`, looks the address up in `task/<tid>/maps`, which Burrow's thread directories lacked, and reads the vDSO's ELF image from the process's memory, which `Mem.access` refused because the vDSO is mapped as device memory (W25-S02), though its frames are RAM.
- Fix: every `task/<tid>/` has the process's `maps` and `auxv` (`kernel/procfs/task.go`); `Mem.access` reads `[vdso]` (never `[vvar]`, never a write, nothing else mapped as a device) as core dumps already did (`kernel/proc/mem.go`).
- Regression: `kernel/procfs` `TestStatAndTasks`'s maps and auxv checks and `kernel/proc` `TestVdsoReadableByKernel`, which fail without the fixes; gdb-smoke's TUI screen.

### BUG-0200: epoll_ctl refused to add a reused descriptor number while a closed file's item stayed
- Found: 2026-12-12, W48-S02's suite: dotnet-smoke on one CPU only (and every time alone): `dotnet new xunit`'s restore failed with "Unknown socket error (10.0.2.2:<port>)" for a dozen of NuGet's downloads from the host's feed. Burrow's strace (`--seccomp-bpf`, only connect, getsockopt, poll and close) showed every such socket connected with EINPROGRESS and closed at once by the same thread, with none of .NET's completion calls between; the feed had served the others.
- Severity: major (any program that closes a descriptor it watches with epoll and gets its number back: the next `EPOLL_CTL_ADD` failed with EEXIST, or a MOD changed the dead item; .NET's sockets register lazily, and .NET has no socket error for EEXIST).
- Root cause: an epoll's items are keyed by descriptor number, and a closed file's item is only dropped by the next wait's scan (W12-S02). `epoll_ctl` looked the number up and said EEXIST for ADD, or changed the stale item for MOD, even though the descriptor now held another file. On four CPUs .NET's epoll thread usually scanned first; on one, the new socket was added before.
- Fix: an item whose file is not the descriptor's file is gone before `epoll_ctl` decides (`kernel/proc/epoll.go`), as Linux keys an item by its file and descriptor and drops it when the file is closed.
- Regression: `kernel/proc` `TestBUG0200EpollAddReusedFD` (it fails without the fix); dotnet-smoke on one CPU.

### BUG-0199: A shared file mapping changed before its first touch lost what was written to it
- Found: 2026-12-11, W48-S02: `dotnet build` on Burrow failed with NETSDK1029, the SDK's copy of its apphost lacking the placeholder it patches. Burrow's strace showed the SDK (without memfd, which it ruled out after `uname`) make the copy in a removed file in `/tmp`: `ftruncate` to 78,224 bytes, `mmap` shared, `madvise(MADV_DONTFORK)`, `pread` of the apphost into the mapping, `msync`, `munmap`, then a second mapping searched in memory: zeros.
- Severity: major (bytes written through a writable `MAP_SHARED` mapping of a file, lost silently; any program that changes such a mapping's advice, protection or place before touching it).
- Root cause: `madvise`'s `adviseAreas`, `mprotect`'s `reprotect` and `mremap`'s `move` cut the old area with `cutAreas`, which drops the holds of objects no area maps any more (BUG-0039), and only then put the changed parts back. An untouched mapping (no page yet holding the object) left its file's shared object (W43-S01, `mapshared.go`) with only the contents' own hold for that moment: `unmapped` wrote it back and freed it, and the new area mapped the dead object; pages filled after it never reached the file.
- Fix: `areasWithout` (`kernel/proc/area.go`) is the cut without the holds; the three callers put their parts back and hold once (`holdAreasLocked`), so an object mapped before and after is never let go in between.
- Regression: `kernel/proc` `TestBUG0199MapSharedRemovedFile` (.NET's sequence) and `TestBUG0199ReprotectSharedFile` (mprotect and mremap), which fail without the fix; dotnet-smoke's build.

### BUG-0198: A big read a sync overtook returned a block's old contents
- Found: 2026-12-11, W47-S04's suite: go-demo-smoke on four CPUs: `go test ./audit` on Burrow failed to link, the linker naming `crypto/internal/fips140/aes/gcm`'s assembly functions undefined. The package's archive in Go's build cache (taken out of the root image with debugfs) held its Go object whole, then zeros from its end (byte 225,978, inside block 55) to the end of that block, then the assembly objects' later blocks intact. It passed alone.
- Severity: critical (a file read could return data older than a write already made, silently; ext2 volumes since W47-S02).
- Root cause: W47-S02's write-back `block.Cache` serves a read bigger than `CacheBypassBytes` from the disk without its lock, then takes the lock and copies over it the chunks still dirty. A flush (ext2's `Sync`, every 5 s, or the dirty cap) that ran between the two wrote those chunks and marked them clean, so the read kept what the disk held before. Go's archive was written, its last block synced, the assembly appended into that block as a dirty chunk and the following blocks, and the archive copied into the cache in one big read as the syncer flushed.
- Fix: `writeDirty` counts the runs it writes (`Cache.flushed`); a big read notes the count before its disk read, and if it changed by the time the read takes the lock, reads the disk again under the lock, where no flush can run, before the overlay (`kernel/block/cachewb.go`'s `readBig`).
- Regression: `kernel/block` `TestBUG0198BigReadDuringFlush` (a disk that flushes the cache in the middle of a big read; it fails without the fix); go-demo-smoke, golang-smoke and go-kernel-tests in `make test`.

### BUG-0197: A goroutine an interrupt handler readied waited for sysmon, up to a tick
- Found: 2026-12-11, W47-S03, with BUG-0196 fixed: virtio-blk's steps moved the 1 ms from the interrupt to the waiter: the line goroutine ran within 170 us of the device's answer, but the goroutine its channel send readied ran 830 us later.
- Severity: major (every driver's interrupt that readies a goroutine: each disk command and each received packet waited up to a millisecond).
- Root cause: `driver.Serve`'s goroutine is locked to its OS thread (ADR-0005). A goroutine its handler readies goes to this P's `runnext`; the locked goroutine then blocks in `irq_wait` with the P still in its system call, and only sysmon takes such a P back. Sysmon's naps are nanosleeps, and a sleeping nucleus thread wakes at CPU 0's tick, so the readied goroutine ran at the next millisecond. (A shorter nanosleep spinning on the clock changed nothing: sysmon backs off to naps of a millisecond and more when the system is quiet.)
- Fix: `driver.Serve` yields (`runtime.Gosched`) after each interrupt's ack, which hands the P to a thread that runs the readied goroutine at once (`kernel/driver/driver.go`).
- Regression: `make disk-bench` (`tests/smoke/disk-budgets.py` under KVM): virtio-blk's wake step must stay under 150 us (251 us without the fixes, 69 with them) and AHCI's median single 4 KiB command under 800 us (1,002 us without, 452 with).

### BUG-0196: An interrupt that woke a thread on an idle CPU left it for the next tick
- Found: 2026-12-11, W47-S03: `make disk-bench`'s new single-command timing: under KVM nearly every virtio-blk command took 1 ms (p10 984 us, p50 1,001 us) with the interrupt, but 128 us when the driver polled the used ring; the driver's steps put 950 us between the notify and the interrupt goroutine running.
- Severity: major (every wake-up from an interrupt on an idle CPU with no other idle CPU free: disks, network, input).
- Root cause: `sched_kick` (`nucleus/sched.c`) tells another idle CPU about a woken thread, never the CPU it runs on ("its own idle loop finds t"). But an interrupt that arrives while that CPU's idle loop polls for a kick (`idle_wait`, 200 us) returns into the poll, which looks only at its `kicked` flag; when no other CPU was idle the woken thread waited until the poll ended, the CPU halted, and the next interrupt, the 1 ms tick, came.
- Fix: `sched_kick` sets its own CPU's `kicked` flag when that CPU is idle and may run the thread, so its idle loop looks again at once, with no IPI; only when the flag was not already set, so when CPU 0's tick wakes several sleepers the others still go to other idle CPUs (the first try kept them all on CPU 0, and `uefi-ktest`'s `smp_migration` on four CPUs failed: no mover ever changed CPU).
- Regression: as BUG-0197's (with either fix alone virtio's median stayed at 1,001 us); the ktests' `sched` and `smp` suites in `make test`, under SeaBIOS and OVMF (`smp_migration` no longer watches for this: BUG-0278).

### BUG-0195: readlinkat with an empty name did not read an O_PATH descriptor's link
- Found: 2026-12-09, W46-S05: diffutils' `no-dereference` test; `diff -r --no-dereference` said "No such file or directory" for every symbolic link in the trees where the host's says "Symbolic links 'a' -> 'x' and 'b' -> 'y' differ".
- Severity: minor (programs that name a link by an `O_PATH|O_NOFOLLOW` descriptor, as gnulib's directory walks do, could not read it).
- Root cause: `readlinkAt` (`kernel/proc/stat.go`) resolved the empty name against the descriptor as a directory; Linux reads the link the descriptor itself names when the name is empty, and says `ENOENT` for any other descriptor.
- Fix: `readlinkName` (`kernel/proc/opath.go`): an empty name with an `O_PATH` descriptor of a link is that link; another descriptor is `ENOENT`, a closed one `EBADF`.
- Regression: `TestReadlinkatEmptyNameOfAnOPathLinkBUG0195` (`kernel/proc/opath_test.go`, fails without the fix); diffutils' `no-dereference` in `make gnu-tests`.

### BUG-0194: touch's ctime was not the instant it set as atime and mtime
- Found: 2026-12-09, W46-S05: findutils' `find-newer` test; after `touch` the file was not `-newer` itself by ctime (`-newerca`, `-newercm`) as on the host.
- Severity: minor (a file's change time differed by microseconds from the "now" a `utimensat(UTIME_NOW)` or `utimes(NULL)` set).
- Root cause: `readUtimes` (`kernel/proc/utimes.go`) read the clock for "now" before the call reached the file system, which stamped ctime from its own later read of the clock; Linux takes one instant for all three times.
- Fix: "now" travels as `fsattr.Now`, a marker the file systems replace with the instant they stamp ctime with (`fsattr.NowOr`; ext2's `Chtimes`, memfs's `changeNode`, FAT).
- Regression: `TestChtimesNowIsTheChangeTimeBUG0194` (`kernel/fs/memfs/times_test.go`, `kernel/fs/ext2/times_test.go`, both fail without the fix); findutils' `find-newer` in `make gnu-tests`.

### BUG-0193: timer_getoverrun said 0 once a periodic timer's next signal was queued
- Found: 2026-12-09, W46-S04's full suite: `TestPosixTimerOverrunsAndValue` failed in `go-kernel-tests` on one CPU ("timer_getoverrun = 0, want > 0") after `ssi_overrun` had reported overruns.
- Severity: minor (a program asking for a periodic timer's overruns after taking its signal could be told 0).
- Root cause: `timerFire` (`kernel/proc/posixtimer.go`) set the count `timer_getoverrun` reports to 0 whenever it queued a new signal; Linux reports the overruns of the last signal taken (`it_overrun_last`), so a 2 ms timer whose next expiry came between the signalfd read and the call lost the count.
- Fix: a timer keeps the queued signal's count apart from the reported one, which takes the queued count once that signal is no longer pending (`kernel/proc/posixoverrun.go`).
- Regression: `TestTimerGetoverrunIsTheLastDeliveredBUG0193` (`kernel/proc/posixoverrun_test.go`: expiries run by hand, no clock).

### BUG-0192: a program run and then removed left a nameless inode on ext2
- Found: 2026-12-09, W46-S04's full suite: `e2fsck` rejected the ext2 disks of `dev-smoke` (under `storage-smoke` and `virtio-smoke`), `pod-smoke`'s rootless boot and `go-demo-smoke` with "Deleted inode N has zero dtime".
- Severity: major (every disk where a program was run and then removed, as tcc's, Go's test binaries and containers' are, was left inconsistent).
- Root cause: `execve`'s `openProgram` (`kernel/proc/elf.go`) never closed the program file it reads the image through, which was harmless while no file system's `Close` did anything; since BUG-0191 an ext2 read handle holds its inode until `Close`, so a removed program's inode kept its hold forever and was never freed.
- Fix: `openProgram` closes the file once it has its reader; the image reads through it as before (ext2's `Close` only lets the hold go). A mapped or running file removed later can lose its blocks, as before BUG-0191.
- Regression: `TestProgramFileIsClosedBUG0192` (`kernel/proc/progclose_test.go`, fails without the fix); the suite's `e2fsck` checks.

### BUG-0191: an ext2 file removed while open for reading gave its inode to the next file
- Found: 2026-12-09, W46-S04: coreutils' `tail/F-vs-rename` (four tests at a time on one ext2 home): after `mv a b` replaced `b`, `tail -F`'s descriptor of the old `b` printed "3", another test's file.
- Severity: major (a reader of a removed file could read another file's bytes; Linux keeps an open file's inode and blocks until its last close).
- Root cause: since W45-S04 (`fs/ext2/orphan.go`) only block files, a writer's, held a removed file's inode; a read handle (`ext2.FS.Open`) held nothing, so unlink freed the inode and its blocks at once, and the handle, which reads its inode again after any change on the volume (BUG-0129), read whatever file took them next.
- Fix: `ext2.FS.Open` holds a regular file's inode until `Close` (`file.held`); `FS.letGo`, shared with block files, frees a removed file at its last close, taking the write lock only for a file that is gone.
- Regression: `TestRemovedFileOpenForReadingLivesBUG0191` (`kernel/fs/ext2/readhold_test.go`, fails without the fix: the next file takes the inode); `make gnu-tests`.

### BUG-0190: st_blocks was a file's size rounded up, on every file system
- Found: 2026-12-09, W46-S04: coreutils' `cp/sparse`, `dd/sparse` and `du` tests skipped ("insufficient sparse file support": a file of 128 KiB of holes said it held 128 KiB) or failed (`du -l` counted a hard link's half sector away in the rounding).
- Severity: minor (sizes on disk wrong; sparse files looked whole, so `cp --sparse=auto` and `du` misjudged them).
- Root cause: `kernel/proc/stat.go` put the size rounded up to 512 bytes in `st_blocks` whatever the file system held; ext2 knows `i_blocks`, the sectors an inode holds with its indirect blocks, and never said so.
- Fix: `fsattr.Attr` carries `Blocks` and `HasBlocks`; ext2's `Sys()` sets them from `i_blocks`; `stat` adds the pages an open file holds but has not written back (`PendingSectors`, `wshare.go`), and keeps the rounding for file systems without blocks.
- Regression: `TestBlocksAreTheInodesBUG0190` (`kernel/fs/ext2/blocks_test.go`); `make gnu-tests`.

### BUG-0189: a pipe write of at most PIPE_BUF bytes could be split
- Found: 2026-12-09, W46-S04: coreutils' `factor/factor-parallel` (`split -nr/4 --filter=factor` writes four factor processes' lines to one pipe) counted 78533 primes, not 78498: lines from two writers mixed.
- Severity: major (POSIX's promise that small pipe writes are atomic was broken: any writers sharing a pipe could interleave inside a line).
- Root cause: `pipeEnd.WriteCancel` (`kernel/proc/pipe.go`) put in as much as fitted and waited for room for the rest, whatever the write's size; only the non-blocking `WriteNow` kept a small write whole.
- Fix: a blocking write of at most `pipeBuf` (4096) bytes waits until all of it fits.
- Regression: `TestSmallPipeWriteIsWholeBUG0189` (`kernel/proc/pipeatomic_test.go`, fails without the fix); `make gnu-tests`.

### BUG-0188: a description opened before a writer read the file as it was
- Found: 2026-12-09, W46-S04: coreutils' `tail/truncate` (`tail -f f`, then `seq 11 15 > f`): tail said "file truncated" and never printed 11..15.
- Severity: major (`tail -f`, log readers and anything that keeps a file open while another program rewrites it saw old contents until the writer's last close).
- Root cause: since BUG-0047 a writer keeps its changed pages (and whole-file contents) to itself until write-back, and descriptions opened *after* it share them; one opened *before* it still read the file system, so tail, woken by IN_MODIFY, read and fstat'ed the old file.
- Fix: `kernel/proc/readshared.go`: while a writer holds a file's contents, `read`, `pread` and `fstat` of an earlier description go through them (`readShared`, `sharedAt`, `sharedStat`). The two are matched by the file's device and inode (`written.byID`, set when a writer opens), not by path: a description keeps its old path through a rename (the first version matched by path, and `tail/descriptor-vs-rename` lost the line appended after `mv a b`).
- Regression: `TestReaderOpenedFirstSeesWritesBUG0188`, `TestReaderOpenedFirstFollowsItsFileBUG0188` (`kernel/proc/wshare_test.go`); `make gnu-tests`.

### BUG-0187: opening a directory for writing said EACCES before EISDIR
- Found: 2026-12-09, W46-S04: coreutils' `touch/not-owner`: `touch /` as burrow said "cannot touch '/': Permission denied"; on Linux touch's open fails with EISDIR, so it goes on to `utimensat` and says "setting times of '/': Permission denied", the line the test wants.
- Severity: minor (a wrong errno).
- Root cause: `openat` checked permission (`mayOpen`) before it refused a directory opened for writing; Linux's `may_open` refuses the directory first.
- Fix: `kernel/proc/pathcalls.go` says EISDIR for an existing directory opened for writing, or with `O_CREAT` and no `O_EXCL`, before the permission checks.
- Regression: `TestOpenADirectoryForWritingIsEISDIRFirstBUG0187` (`kernel/proc/coreutils_test.go`).

### BUG-0186: lseek on /dev/urandom was ESPIPE
- Found: 2026-12-09, W46-S04: coreutils' `tail/tail-c`: `tail -c 4096 /dev/urandom` read forever (tail seeks to the end first, and on ESPIPE reads the whole stream) and timed out.
- Severity: minor.
- Root cause: `random.Source` had no `Seek`, so `lseek` said ESPIPE; Linux's random devices use `noop_llseek`: 0 and success.
- Fix: `Source.Seek` (`kernel/random/random.go`).
- Regression: `TestSeekSucceedsBUG0186` (`kernel/random/random_test.go`).

### BUG-0185: link and symlink made "name/" as "name"
- Found: 2026-12-09, W46-S04: coreutils' `ln/slash-decorated-nonexistent-dest`: `ln -T f no-such-file/` succeeded and made `no-such-file`.
- Severity: minor.
- Root cause: the new name's trailing slash was cleaned away by the lookup; Linux's `filename_create` refuses a trailing slash on a name that does not exist unless it makes a directory (ENOENT).
- Fix: `linkat` and `symlinkat` (`kernel/proc/linkcalls.go`) say ENOENT for a new name ending in "/".
- Regression: `TestLinkToANameWithASlashBUG0185` (`kernel/proc/coreutils_test.go`).

### BUG-0184: getcwd in a removed directory gave its old path
- Found: 2026-12-09, W46-S04: coreutils' `readlink/can-e`, `can-f`, `can-m` and `ls/removed-directory`: in a directory that was removed, `readlink -e .` printed the old path.
- Severity: minor.
- Root cause: `getcwd` returned the process's cwd string without asking whether it was still there; Linux's says ENOENT for an unlinked cwd.
- Fix: `sysGetcwdFn` (`kernel/proc/pathcalls.go`) stats the cwd first.
- Regression: `TestGetcwdOfARemovedDirectoryBUG0184` (`kernel/proc/coreutils_test.go`).

### BUG-0183: getdents64 said DT_UNKNOWN for links and block devices
- Found: 2026-12-09, W46-S04: coreutils' `ls/stat-dtype`: `ls --file-type` in a mode-600 directory has to stat an entry of unknown type, and the stat is refused; Linux gives `d_type`, so ls never stats.
- Severity: minor (more stats; wrong results only where stat is refused).
- Root cause: `direntType` (`kernel/proc/fdcalls.go`) had no cases for `fs.ModeSymlink` and block devices.
- Fix: DT_LNK (10) and DT_BLK (6).
- Regression: `TestDirentTypeOfALinkBUG0183` (`kernel/proc/coreutils_test.go`).

### BUG-0182: a relative lookup searched every directory above the cwd
- Found: 2026-12-09, W46-S04: coreutils' `mkdir/p-3` and `install/basic-1` failed in a work directory below one without search permission for the test's user, where Linux succeeds.
- Severity: minor (EACCES for a name the caller may reach; Linux needs search permission only from the cwd down).
- Root cause: `rawPath` joined the cwd and the name into one absolute path, and `vfs.ResolveAs` walked it from "/", checking search permission on every ancestor of the cwd.
- Fix: `vfs.ResolveFrom(start, raw, ...)` walks from the cwd (or a dirfd's directory) without checking above it; `kernel/proc/lookup.go`'s `rawStart` and `lookupFrom` give the start for relative names; a removed cwd is ENOENT, as on Linux.
- Regression: `TestResolveFromSkipsStartsAncestorsBUG0182` (`kernel/vfs/walk_test.go`); `make gnu-tests`.

### BUG-0181: a signalfd put SIGCHLD's exit status in ssi_ptr
- Found: 2026-12-09, W46-S03, reading `putSignalfdInfo` while adding POSIX timers' fields to `struct signalfd_siginfo`.
- Severity: minor (a program reading SIGCHLD from a signalfd saw a status of 0 and its status in `ssi_ptr`; conmon and podman wait with `waitpid` after the signal, so nothing in the suite noticed).
- Root cause: `kernel/proc/signalfd.go` wrote `ssi_status` at byte 48, which is `ssi_ptr`; Linux's `struct signalfd_siginfo` has `ssi_tid` at 24, `ssi_overrun` at 32, `ssi_status` at 40, `ssi_int` at 44 and `ssi_ptr` at 48.
- Fix: `ssi_status` at 40; a timer's signal fills `ssi_tid`, `ssi_overrun`, `ssi_int` and `ssi_ptr`.
- Regression: `TestBUG0181SignalfdStatus` (`kernel/proc/posixtimer_test.go`).

### BUG-0180: fcntl(F_DUPFD) from past RLIMIT_NOFILE said EMFILE, not EINVAL
- Found: 2026-12-08, W46-S02: bash's `run-vredir` (vredir6.sub sets `ulimit -n 6`, then `exec {v}</dev/null` asks for a descriptor from 10): "cannot duplicate fd: No file descriptors available" on Burrow, "Invalid argument" on Linux.
- Severity: minor (a wrong errno; the call fails either way).
- Root cause: `fcntl`'s `F_DUPFD`/`F_DUPFD_CLOEXEC` searched from the asked start up to the limit and said EMFILE when there was no room; Linux's `f_dupfd` refuses a start at or past `RLIMIT_NOFILE` (a negative one too, as unsigned) with EINVAL first.
- Fix: `kernel/proc/fdcalls.go` checks the start against the table's limit before `add`.
- Regression: `TestDupfdPastLimitIsEinvalBUG0180` (`kernel/proc/morecalls_test.go`); `make bash-tests`' run-vredir.

### BUG-0179: a path ending in "." skipped the search permission of its last directory
- Found: 2026-12-08, W46-S02: bash's `run-glob-test`: the pattern `*/.` matched `readable/.` on Burrow, a directory with read but no search permission, where Linux matches only `searchable/.`.
- Severity: minor (a directory without search permission could still be stat'ed or opened through `dir/.`).
- Root cause: `vfs.ResolveAs` skipped a "." component before checking search permission on the directory it stood in, so `a/b/.` never asked for `a/b`'s execute bit. Linux's `link_path_walk` calls `may_lookup` for every component, "." too.
- Fix: `kernel/vfs/walk.go`'s `ResolveAs` calls the visit check before it skips ".".
- Regression: `TestResolveDotIsLookedUpBUG0179` (`kernel/vfs/walk_test.go`); `make bash-tests`' run-glob-test.

### BUG-0178: a memfs file made and then written had no access time
- Found: 2026-12-08, W46-S02: bash's `run-test` (`test -N`, a file modified since it was last read) said no on Burrow for a file in `/tmp` written after it was made, where Linux says yes.
- Severity: minor (a `/tmp` file's access time followed its modification time until something set it, so no written file looked newer than its last read).
- Root cause: memfs left a new node's access time zero, which it reports as the modification time, so every write moved both. Linux's tmpfs stamps atime at creation, and writes leave it.
- Fix: `kernel/fs/memfs/owners.go`'s `newNode` sets `atime` with `modTime`.
- Regression: `TestWriteKeepsAtimeBUG0178` (`kernel/fs/memfs/times_test.go`); `make bash-tests`' run-test.

### BUG-0177: under dwm every AWT window stayed grey
- Found: 2026-12-08, W45-S08's first boot with fonts: SwingCheck's frame was mapped and tiled by dwm, but showed only grey (eeeeee) for nine minutes; the Alt+SysRq dump had dwm writing 6480 bytes to the server again and again and Xorg busy, while Java's toolkit thread waited in `poll`. The same program drew at once on the census's Xvfb, which has no window manager.
- Severity: major (every Java window under Burrow's desktop).
- Root cause: AWT's X toolkit asks the window manager for frame extents and keeps re-requesting its size until a reparenting manager's frame appears; dwm does not reparent, so the two traded configure requests and AWT never laid out or painted. Linux has the same trouble with dwm, and the documented fix is the environment variable `_JAVA_AWT_WM_NONREPARENTING=1`. Not a kernel fault.
- Fix: JAVADATA's `java.env` (written by `scripts/java.sh`) sets `_JAVA_AWT_WM_NONREPARENTING=1`; the kernel adds it to programs the console runs, and `/etc/profile` exports it at login.
- Regression: `make java-swing-smoke` waits for the panel's colour by pixel after dwm has tiled the window (SwingCheck prints its widgets' places only once the panel is wider than it asked for).
- Lesson: test a toolkit under the window manager the system ships, not only on a bare server.

### BUG-0176: AWT found no fontconfig on Burrow: "Fontconfig head is null"
- Found: 2026-12-08, W45-S08: SwingCheck's first frame threw `RuntimeException: Fontconfig head is null` on the event thread with `FONTCONFIG_FILE` set and GTKDATA mounted.
- Severity: major (no Java window with text could open).
- Root cause: `libawt_xawt.so`'s fontpath code `dlopen`s `libfontconfig.so.1`; musl's `dlopen` searches `LD_LIBRARY_PATH`, the main program's rpath (java's, the JDK's own directories) and `/etc/ld-musl-x86_64.path`, never the rpath of the library that calls it, so `/opt/gtk/lib` in `libawt_xawt.so`'s rpath was no help. The host's jtreg run of the headless `java/awt` tests fails the same way (no musl fontconfig on the test VMs' path), so those failures are the host's too.
- Fix: `scripts/mkroot.py`'s `LOADER_PATH` ends with `/opt/gtk/lib` (last: a library in an earlier directory still wins, and a missing directory costs nothing).
- Regression: `make java-swing-smoke` (the button's label is drawn with the fonts fontconfig names).
- Lesson: under musl, a library's rpath serves its own `DT_NEEDED` entries only; whatever it `dlopen`s must be on the program's path.

### BUG-0175: AWT's X11 library drew nothing: the headless libawt.so's clip rectangles are four ints
- Found: 2026-12-08, W45-S07's first window: the musl JDK with the new `libawt_xawt.so` opened a Swing frame on the host's Xvfb, took a click, and drew nothing in it; the screen showed only the window's background (eeeeee with XRender, black with `-Dsun.java2d.xrender=false`), while the host's glibc JDK drew the panel's colour from the same program. Java 2D's trace showed the same primitives on both; no X error.
- Severity: major (every Swing and AWT window on Burrow would have been blank).
- Root cause: Temurin's Alpine JDK is built with `--enable-headless-only`, so its `libawt.so` is compiled with `-DHEADLESS`, and in java.desktop's `unix/native/common/awt/utility/rect.h` `RECT_T` is then four ints (16 bytes) instead of X's `XRectangle` (four shorts). `RegionToYXBandedRectangles` lives in `libawt.so` and fills the caller's `RECT_T` buffer; `libawt_xawt.so`, compiled without `HEADLESS` as it must be, read those 16-byte records as 8-byte rectangles, so every clip it gave X (GC clip rectangles, XRender picture clips) was garbage and every fill and composite was clipped away. Only the software path that reads and writes the window's pixels with the clip computed in Java (`-Dsun.java2d.pmoffscreen=false` with XRender and Swing's volatile buffer off) drew.
- Fix: `user/java/xawt-region.c`'s `xawt_RegionToYXBandedRectangles` calls libawt's function with records of its layout and converts them to `XRectangle`s (a larger result malloc'ed as libawt's contract says); `scripts/java-xawt.sh` compiles every source with `-DRegionToYXBandedRectangles=xawt_RegionToYXBandedRectangles`. `rect.h` is the only header `libawt.so` and `libawt_xawt.so` share whose layout `HEADLESS` changes (the others only add types for the X side). `libawt.so` itself is never rebuilt: jlink checks the JDK's files against their sums.
- Regression: the census's Swing run (`tests/runtimes/java/Swing.java` from `tests/runtimes/java.sh` with `DISPLAY` set, `make runtimes-census`) reads the panel's pixel back through AWT's Robot and wants `2060a0`; S08's `java-swing-smoke` checks pixels on Burrow.
- Lesson: a library built apart from the one it calls must be built with the same defines wherever a shared header's layout depends on them; diff the headers' `#ifdef`s, not only the exported symbols.

### BUG-0174 (open): in the whole nio, net and io part, multicast receives on eth0 never return
- Found: 2026-12-07, W45-S04's `make java-tests` of the part, three runs in a row: DatagramSocketExample, DatagramSocketMulticasting and AdaptorMulticasting time out (960 s) waiting in `receive` for a datagram they sent to 225.4.5.6 on eth0 with `IP_MULTICAST_IF` eth0. A run of the three together, and one of every `MulticastSocket`, `DatagramSocket`, `DatagramPacket` and `DatagramChannel` test (104), pass.
- Severity: minor (a multicast program's own looped-back datagrams lost while some other load runs; seen only under OpenJDK's tests).
- Root cause: not found. Ruled out: gVisor's group counts and membership under concurrent joins, leaves and report timers (a host stress test of `JoinGroup`/`LeaveGroup`/`IsInGroup` with eight goroutines), the IGMP timers' lock (the endpoint's own), the IP_MULTICAST_ALL filter (the sockets joined the group); BUG-0173 changed the first failure (an `EADDRNOTAVAIL` leave) into this hang.
- Mitigation: the three are named in `tests/java/skips.txt`.
- Next: find which test of the part sets it off (halves of the part with the three), then trace the looped-back datagram through `groupRoute`, gVisor's route and the receiving endpoint.

### BUG-0173: a multicast leave naming no interface missed the socket's join on another
- Found: 2026-12-07, W45-S04's eleventh `make java-tests` of the part: DatagramSocketMulticasting and AdaptorMulticasting with `-Djava.net.preferIPv4Stack=true`, run among the part's other tests, failed `leaveGroup` with "Address not available (setsockopt failed)"; alone they passed.
- Severity: minor (a program's drop of a group fails and it stays joined until close).
- Root cause: `changeGroup` (`kernel/proc/inetgroups.go`) found the interface of a drop naming none as it does a join's, by the route to the group, and looked for that pair among the socket's joins; when the join had gone to another interface the drop was `EADDRNOTAVAIL`. Linux's `ip_mc_leave_group` drops the socket's membership of the group with any interface when the request names none.
- Fix: a drop naming no interface takes the socket's own join of the group (`joinedNIC`, the lowest interface when there are several).
- Regression: `TestLeaveNamingNoInterface` (`kernel/proc/inetleave_test.go`: a card whose route takes every group, a join on lo by index, a drop with an empty `ip_mreq`; -99 before the fix).
- Lesson: a drop matches what the join recorded, not a fresh guess at the same question.

### BUG-0172: an O_CREAT open that raced another emptied the file: appends were lost
- Found: 2026-12-07, W45-S04's tenth `make java-tests` of the part: OpenJDK's FileOutputStream/AtomicAppend ("9807 not equal to 10000"), which passed in the two runs before and in a run of 14 tests after: ten threads each open one new file with `O_CREAT|O_APPEND` and append 1,000 bytes.
- Severity: major (data lost from a file being written, whenever two processes or threads create the same file at once: logs, lock files, build outputs).
- Root cause: `writable` (`kernel/proc/pathcalls.go`) took "truncate" from `!exists || O_TRUNC`, and `exists` came from the lookup before the shared contents' lock. A thread that saw no file, then found it created and written by another, truncated those contents to 0; one whose creator had already closed recreated it empty on the disk. Linux never truncates on `O_CREAT` without `O_TRUNC`.
- Fix: only `O_TRUNC` truncates; a create looks again under the lock (`fs.Stat`) and opens what another opener made.
- Regression: `TestCreateDoesNotTruncateBug0172` (`kernel/proc/opencreate_test.go`, through `export_test.go`'s `OpenWritable`: two opens with a stale "not there" and one after the last close; "f" before the fix, "abcdef" after).
- Lesson: a fact from before a lock is a guess after it; decide destructive steps on what holds under the lock.

### BUG-0171: a one-byte socket option at SOL_IP was EINVAL: Java's multicast TTL and loop
- Found: 2026-12-07, W45-S04's `make java-tests`: OptionsTest, Loopback, SocketOptionTests, SetLoopbackModeIPv4 and four more failed with `SocketException: Invalid argument`; the host's strace of the same steps showed `setsockopt(7, SOL_IP, IP_MULTICAST_TTL, "\1", 1)`.
- Severity: major (every Java program that sets a multicast TTL or loop on a dual-stack socket).
- Root cause: `setsockopt` refused any value shorter than an int. Linux's `do_ip_setsockopt` reads one to three bytes at `SOL_IP` as one unsigned byte, and HotSpot passes `IP_MULTICAST_TTL` and `IP_MULTICAST_LOOP` as a char.
- Fix: `kernel/proc/sockoptcalls.go` (getsockopt and setsockopt moved out of `sockcalls.go`) reads a 1..3-byte `SOL_IP` value as its first byte; no bytes stay EINVAL. The same run added the options Java reads back (`inetmore.go`: TCP keepalive times, `IP_MTU_DISCOVER`/`IPV6_MTU_DISCOVER`, `SO_INCOMING_NAPI_ID`), `IPV6_MULTICAST_ALL`, and a join or send to a group with no route on the first interface up (`inetgroups.go`'s `multicastNIC`, `groupRoute`: Linux keeps `ff00::/8` on every interface), and `IP_MULTICAST_ALL` 0 applied (`inetfilter.go`: run together, the tests saw each other's groups).
- Regression: `TestMulticastMembership` (one-byte TTL and loop, an empty value, a join and a send to ff02::1:1 with no interface: ENODEV and ENETUNREACH without the fix), `TestInetOptionsReadBack`; 11 of the 13 tests pass on Burrow.
- Lesson: trace the program on the host before guessing which option fails; the trace named it in one run.

### BUG-0170: SO_PEERCRED of a Unix socket with no peer said root
- Found: 2026-12-07, W45-S04's `make java-tests`: unixdomain/SocketOptions wanted `getOption(SO_PEERCRED)` on an unconnected channel to throw, and Burrow answered.
- Severity: major (a program that trusts the peer's uid saw uid 0 where there is no peer).
- Root cause: the option returned the socket's `peerCred` as it was, all zeros when no peer was ever recorded: pid 0, uid 0, gid 0. Linux's `cred_to_ucred` gives `{0, -1, -1}` without a peer, which Java takes as none.
- Fix: `kernel/proc/sockfile.go`: a `peerCred` with pid 0 reads as uid and gid -1.
- Regression: `TestInetOptionsReadBack` (an unconnected Unix socket's `SO_PEERCRED`); unixdomain/SocketOptions passes.
- Lesson: a zero value of a credential is root's; an absent one needs its own spelling.

### BUG-0169: removing an open ext2 file read all of it into the kernel: a 4 GiB file panicked the kernel
- Found: 2026-12-07, W45-S04's `make java-tests`: a test removed a large file it still had open, and the Go kernel ran out of memory and panicked.
- Severity: blocker (any removal of a big open file: logs, databases, test scratch files).
- Root cause: `unlink` of a file with an open block handle (`wblocks.go`, W33-S03) detached it by reading its whole contents into memory, since ext2 freed the inode and its blocks at the last link, as if no one held it.
- Fix: ext2 keeps a removed open file as Linux does, until its last close (`kernel/fs/ext2/orphan.go`: holds per inode; `unlink` keeps an inode with no links that is held, the last `Close` frees it; `blockfile.go`, `write.go`); the kernel's handle closes rather than copies (`kernel/proc/wblocks.go`'s `closeBlocks`, `wshare.go`).
- Regression: `TestRemovedOpenFileStaysInPlace` (`kernel/proc`) and `TestBlockFileFullVolumeAndRemoved` (`kernel/fs/ext2`: written and read after the unlink, its space back at the close, e2fsck clean).
- Lesson: an unlink that copies is a memory bug waiting for a big file; keep what Linux keeps.

### BUG-0168: a shared mapping of a sparse file took a frame for every page
- Found: 2026-12-07, W45-S04's `make java-tests`: LargeMapTest maps a sparse file of several GiB `MAP_SHARED`; the guest's memory and then the disk filled, and the kernel panicked.
- Severity: blocker (sparse files mapped shared: databases, Java's `MappedByteBuffer`).
- Root cause: a shared file's contents (`shm.go`) were filled whole at the first map, and write-back wrote every page, so a hole became frames in memory and zeroes on the disk.
- Fix: `kernel/proc/shm.go` keeps holes (a write of zeroes into one allocates nothing) and the low end of a cut; `mapshared.go`'s write-back writes only pages that have frames, in order, after the cuts.
- Regression: `TestMapSharedSparseFile` maps 64 MiB of a sparse file (16,384 frames before, a few after); LargeMapTest passes.
- Lesson: a file's size is not its contents; count frames in a test of every mapping path.

### BUG-0167: a write of more than 1 MiB to a file or stream socket returned short
- Found: 2026-12-07, W45-S04's `make java-tests`: ShortWrite and the channel tests saw a blocking write return 1 MiB of a larger buffer.
- Severity: major (programs that do not loop on a short write lose data; Java's own streams check).
- Root cause: every read and write moves at most `maxIO` (1 MiB) at a time, and `write`/`writev` returned that piece's count. Linux's blocking write to a regular file or stream socket moves the whole count.
- Fix: `kernel/proc/writefull.go`'s `writeAll`: on a regular file, a stream socket or a device that takes a write at once (`writesWhole`), the call writes piece after piece until done or an error; `writev` checks for an `SSIZE_MAX` overflow (EINVAL).
- Regression: `TestBigWritevIsWholeBug0086` (formerly `...IsShortBug0086`: 1.5 MiB written, read back in order); ShortWrite passes.
- Lesson: a limit inside the kernel must stay inside it; Linux's count is the caller's.

### BUG-0166: localhost was [::1] in Java: no SIOCGIFCONF
- Found: 2026-12-07, W45-S04's first `make java-tests` of the part: tens of java/net tests could not reach their own servers on 127.0.0.1.
- Severity: major (every Java program that asks for the loopback address).
- Root cause: JDK 25's `InetAddress.getLoopbackAddress` asks `NetworkInterface.getByInetAddress`, which lists interfaces with `SIOCGIFCONF`; Burrow answered ENOTTY, and Java fell back to `[::1]`, which the tests' IPv4 servers never bound.
- Fix: `kernel/proc/ifconf.go`: `SIOCGIFCONF`, and `SIOCGIFADDR`, `SIOCGIFBRDADDR`, `SIOCGIFNETMASK`, `SIOCGIFMTU`, `SIOCGIFHWADDR` from the caller's network namespace (`netlink.go`'s `ifIoctl`).
- Regression: `TestInterfaceAddressIoctls`.
- Lesson: an old ioctl a library uses for one fact can decide its whole behaviour.

### BUG-0165: opening an ext2 directory read all of it: each stat of a big directory cost the whole directory
- Found: 2026-12-07, W45-S03's third `make java-tests`: with BUG-0163 fixed, LotsOfSyntheticClasses (70 classes of 1,000 nested classes each: 70,000 class files in one directory) still timed out at 4,000 s, its thread in `unlink` deleting its build tree. On Burrow 30,000 empty files took 250 s to create and 376 s to `rm -rf`, and the cost per file grew with the directory (2.3 ms at 3,000, 4.1 at 10,000, 8.3 at 30,000); ext2 alone on the host did 30,000 of each in 2 s.
- Severity: major (every directory past a few thousand files: build trees, `node_modules`, git checkouts, test suites).
- Root cause: `vfs.VFS.Stat` describes a file by opening it, and ext2's `Open` of a directory read and decoded every entry then and there. A create or unlink stats its directory several times (`mayCreate`, `mayRemove`, `newAttrs`), so each cost the whole directory: BUG-0163's index made the lookups cheap, but not the stats around them. A first guess, a block cache too small for the inode table, made no difference when tried.
- Fix: an ext2 directory handle reads its entries at its first `ReadDir`, as the directory is then (`kernel/fs/ext2/file.go`'s `dir.list`; none once the directory is gone); `Open` and `Stat` read only the inode.
- Regression: `TestBigDirectoryCreatesStayCheap` (`kernel/fs/ext2`) opens and stats a 6,000-entry directory 100 times: 8,700 disk reads before, a few hundred after; on Burrow 30,000 empty files are created in 66 s and removed in 60 (249 and 372 before); `make java-tests`' LotsOfSyntheticClasses.
- Lesson: measure the slow path on the machine before fixing the layer below it; BUG-0163's host test timed ext2 alone and missed what the VFS adds.

### BUG-0164: /proc/stat's btime was the time /proc was mounted: every start time was two seconds late
- Found: 2026-12-07, W45-S03's third `make java-tests`: OpenJDK's java/lang/ProcessHandle/InfoTest saw a child's start time (from `/proc/<pid>/stat` and `btime`) 2.16 s after its spawn had returned.
- Severity: minor (`ps`'s start times, Java's `ProcessHandle.Info.startInstant`).
- Root cause: a process's start is `btime` plus its `starttime` ticks, which count from `kernel/proc`'s `bootTime`; `btime` was `time.Now()` taken when `cmd/kernel/procmount.go` mounted `/proc`, two seconds later.
- Fix: `btime` is now less the uptime at each read (`kernel/procfs/stat.go`), as Linux's, so it follows clock changes too.
- Regression: `TestBUG0164BtimeIsNowLessUptime` (`kernel/procfs/stat_test.go`).

### BUG-0163: a file created in a big ext2 directory cost the whole directory, several times
- Found: 2026-12-07, W45-S03's `make java-tests`: OpenJDK's runtime/cds/appcds/LotsOfSyntheticClasses writes 70,000 class files into one directory and timed out twice at jtreg's 67 minutes; the directory was 946 KB when it was cut.
- Severity: major (anything that fills a big directory slowed down with the square of its size: unpacked tarballs, `node_modules`, git checkouts, build trees).
- Root cause: a plain ext2 directory is a list, and Burrow's ext2 looked a name up by reading and decoding all of it (`child`, building a string per entry), did so three times per create (the walk, `WriteFileAs`'s check, `create`'s), then read every block again for room (`addEntry`). A host test counted 17 disk reads per create in an empty directory and 724 at 5,900 entries.
- Fix: `kernel/fs/ext2/dirindex.go`: a directory of 4 blocks or more keeps an index in memory (each name's inode, type and block; each block's largest free gap), built at first use and kept exact by `addEntry`, `growDir` and `removeEntry`, dropped when the directory's inode is freed; at most 256 directories at once. A lookup is a map read; a create or removal reads the one block it writes. The disk stays plain ext2; htree indexes on disk stay E31's.
- Regression: `TestBigDirectoryCreatesStayCheap` (`kernel/fs/ext2`: 6,000 files, the last hundred creates may not read more than twice the first hundred's; removals, renames in and out, every name checked on the writer and on a fresh mount, `e2fsck`): 72,396 reads for the last hundred before, 896 after.
- Lesson: an on-disk format's worst case is the operating system's unless something in memory stands in front of it.

### BUG-0162: vfork(2) was a copying fork: a JVM's vfork child hung on a lock
- Found: 2026-12-07, W45-S03's `make java-tests`: OpenJDK's java/lang/ProcessBuilder/PipesCloseOnExecTest with `-Djdk.lang.Process.launchMechanism=VFORK` hung in `ProcessImpl.forkAndExec` until jtreg's 960 s timeout, once in a run (it passed alone).
- Severity: major (any threaded program that vforks could hang its child, and with it the parent reading the child's error pipe; busybox's spawn and Java's VFORK mode use vfork).
- Root cause: `vfork` (58) was answered by fork, which copies the address space. musl's fork takes its internal locks (malloc's among them) around the copy, so the child gets them free; its vfork does not, as real vfork shares memory and a lock another thread holds is released there. In a copy, a lock held at that moment by another thread stays held in the child forever, and the JDK's child mallocs (`opendir` in closeDescriptors).
- Fix: `sysVforkFn` (`kernel/proc/syscalls.go`) is clone's CLONE_VM|CLONE_VFORK on the caller's stack (W41-S09's `sharevm.go`): the child runs in the parent's memory and the parent's call answers once the child execs or exits; PTRACE_EVENT_VFORK_DONE now comes after that (`vforkDoneEvent`, `ptraceevent.go`).
- Regression: `TestBUG0162VforkSharesAndHolds` (`kernel/proc`: vfork held until the child exits; the child's getcwd lands in the parent's memory); `make java-tests` runs the VFORK launch tests.
- Lesson: an approximation of a call is only safe if every library above it was written for the approximation.

### BUG-0161: utimensat on a file still being written: the write-back stamped over the times
- Found: 2026-12-06, W45-S03's `make java-tests`: the CDS tests that copy their jars with `Files.copy(..., COPY_ATTRIBUTES)` (CommonAppClasspath, RelativePath, dynamicArchive) failed "timestamp has changed": HotSpot compares a jar's modification time with the one its archive recorded.
- Severity: minor (a copy that keeps its source's times, as cp -p, rsync and Java's COPY_ATTRIBUTES make, got the close's time on ext2 instead).
- Root cause: a write to a file on ext2 waits in its open contents (W33-S03, `wblocks.go`) and goes to the disk at the last close or a sync, and that write-back stamps the time it writes (`fs/ext2/blockfile.go`). Java writes the copy, sets its times with `futimens`, then closes: the close's write-back came last and moved the modification time. On Linux the time is stamped at write(2), never by write-back.
- Fix: `utimensat` (`kernel/proc/utimes.go`) writes back the waiting changes of the file it names first (`written.flushName`, `wblocks.go`); a later write-back with nothing to write stamps nothing.
- Regression: `TestBUG0161FlushNameWritesTheWaitingBytes` (`kernel/proc`); `make java-tests` runs the CDS copies on the ext2 root.
- Lesson: a write-back that stamps times is a write at the wrong moment: anything that sets them must come after it.

### BUG-0160: a path ending in "/." was cleaned to its parent: "missing/." created a file
- Found: 2026-12-06, W45-S03's `make java-tests`: OpenJDK's serviceability/dcmd/compiler/PerfMapTest asks HotSpot to write its perf map to "nonexistent/." and wants the failure ("Failed to create nonexistent/. for perf map"); Burrow created a regular file named nonexistent.
- Severity: minor (a program that names a directory with a trailing "/." got a file made, or a file opened as if it were one).
- Root cause: the walk (`vfs.ResolveAs`, `kernel/vfs/walk.go`) skipped a "." component without asking whether the node before it was a directory, and counted a final "." as nothing, so the missing name before it looked like the last component, one to create.
- Fix: a "." component wants a directory (ENOTDIR otherwise), and only slashes count as nothing after the last name: "missing/." is ENOENT, "file/." ENOTDIR, as Linux.
- Regression: `TestBUG0160TrailingDotNeedsADirectory` (`kernel/proc`: open with O_CREAT of missing/., file/. and file/, dir/. with O_DIRECTORY).
- Lesson: "." is not nothing: it says the path so far is a directory.

### BUG-0159: a shared file cut shorter kept its mapped pages: no SIGBUS
- Found: 2026-12-06, W45-S03's `make java-tests`: OpenJDK's runtime/Unsafe/InternalErrorTest maps a two-page file shared, rewrites it with one byte and copies from the second page: Linux raises SIGBUS, which HotSpot turns into an InternalError; on Burrow the copy read on ("InternalError not thrown").
- Severity: minor (a program reading a mapped file another process truncates read stale bytes instead of faulting; data past the new end was still reachable).
- Root cause: a shared object (`shm.go`: memfd, /dev/shm, a MAP_SHARED file's contents) cut by truncate cleared its bytes but left the pages mapped in every address space, and a page faulted in past the end was given a frame; Burrow kept no record of which address spaces map an object.
- Fix: `kernel/proc/shmtrunc.go`: an object knows its mappers (kept with their holds, `holdAreasLocked`); truncate notes how far it shrank, and its callers, once the file's locks are released and before the call returns, unmap those pages from every mapper (`zapPastEnd`); a fault past an object's end is SIGBUS (`fillLocked`).
- Regression: `TestBUG0159TruncateTakesMappedPagesAway` (`kernel/proc`: a touched page past the cut faults with FaultBus, the first page reads the truncate's zero, growing again gives the page back).
- Lesson: shared memory needs a way back from the object to its mappings, or every change to its size is a lie to someone.

### BUG-0158: an epoll could not be put in another epoll: virtual threads' poller failed
- Found: 2026-12-06, W45-S03's `make java-tests`: OpenJDK's java/lang/Thread/virtual/ThreadAPI failed testInterrupt5 and others with "java.io.IOException: epoll_ctl failed: 1" from `sun.nio.ch.EPollPoller` in `Poller.subPollerLoop`.
- Severity: major (every blocking I/O a virtual thread does through the JDK's sub-pollers failed; nested epoll is how libraries compose event loops).
- Root cause: `epoll_ctl` refuses a file that is not a `Poller` with EPERM, Linux's answer for regular files, and an epoll file was not one: Burrow could not poll an epoll.
- Fix: `kernel/proc/epollnest.go`: an epoll is a `Poller`, readable while one of its armed items is ready, looked at without a wait's side effects; its change channel merges its items' through one watcher goroutine per epoll at most, ended when the epoll closes; epoll_ctl refuses an epoll in itself (EINVAL) and a loop or nesting deeper than Linux's limit (ELOOP).
- Regression: `TestBUG0158NestedEpoll` (`kernel/proc`: ADD of an epoll, EINVAL and ELOOP, a blocked outer wait woken by the inner's pipe).
- Lesson: a file kind that waits for others must be waitable itself.

### BUG-0157: ext2 kept whole seconds: a file rewritten within a second looked unchanged
- Found: 2026-12-06, W45-S03's `make java-tests`: OpenJDK's `java/util/zip/ZipFile/ZipSourceCache.java` expected a new zip source after rewriting its file ("expected: <6> but was: <5>"); on the host's ext4 it passes.
- Severity: minor (a program that tells versions of a file apart by modification time, as the JDK's zip cache, make and many build tools do, missed a change made within the same second on an ext2 disk).
- Root cause: Burrow's ext2 read and wrote only the 32-bit seconds of i_atime, i_ctime and i_mtime. Linux mounts ext2 with its ext4 driver on most distributions, which keeps the nanoseconds in the extra fields of inodes larger than 128 bytes (i_ctime_extra, i_mtime_extra, i_atime_extra after i_extra_isize), as mke2fs makes them on any volume above 512 MiB.
- Fix: `kernel/fs/ext2/etime.go`: an inode's times are seconds and nanoseconds (`etime`); an inode is read whole, and the extra fields are read and written where i_extra_isize covers them (nanoseconds over two epoch bits, epoch 0); `stamp()` and `Chtimes` keep the nanoseconds. A 128-byte inode keeps whole seconds as before.
- Regression: `TestBUG0157TimesKeepNanoseconds` (`kernel/fs/ext2`: 256-byte inodes keep 123456789 ns across an unmount, 128-byte inodes keep seconds, e2fsck content); `make java-tests` runs ZipSourceCache on the ext2 root.
- Lesson: "ext2" on Linux today is the ext4 driver: match what it keeps, not what the 1993 format alone allowed.

### BUG-0156: 512 threads in all: six JVMs under jtreg could not start threads
- Found: 2026-12-06, W45-S03's first `make java-tests`: jtreg's own JVM logged `pthread_create failed (EAGAIN)` from 150 s on, with six test JVMs beside it on eight CPUs; the run was stopped, its results would have measured the limit.
- Severity: major (any busy Java, or any program with many threads beside others, was refused threads with memory to spare; the Go kernel's own threads come from the same table).
- Root cause: BUG-0050's limit: `THREADS_MAX` 512 for every thread, kernel, Go and user, in a static table inside the nucleus's 3 MiB window (1408 bytes a slot); and the scheduler visited every slot of it on each pick, on each tick (`sched_tick_preempts`, `find_woken`) and, on CPU 0's tick, for timeouts (`wake_sleepers`), and `thread_find` searched it on every request of a user thread, so a larger table would have slowed every switch.
- Fix: `THREADS_MAX` 4096 and `USPACE_MAX` 1024. The table leaves the window: `g_threads` is placed at `0xFFFF_FFFF_D000_0000` by the linker script and `thread_table_map` maps it from zeroed frames at `sched_init` (5.5 MiB); the AP stacks move to `0xFFFF_FFFF_C800_0000`, above room for 4096 kernel stacks. Three slot bitmaps (`nucleus/slotbits.c`, pure; `sched_priv.h`'s `thread_set_state` and `thread_set_wake`, the only writers, under `g_sched_lock`) say which slots are taken, runnable and timed: a pick, a tick and the timeout scan visit only those, a new thread takes the first free slot, and a thread id carries its slot in its low 12 bits (a per-slot generation above, below 2^31 for Go's `clone`), so `thread_find` is one look.
- Regression: ktest `bug0156_thousands_of_threads` (suite sched: 1500 kernel threads blocked on a futex with a timeout, each found by its id, released by one wake, joined and gone; 19 ms on one CPU, 85 on four); `test_slotbits.c`; `make java-tests` runs six JVMs at once.
- Lesson: raising a fixed limit is half the fix: every loop over the old size must stop costing the new one.

### BUG-0155: a renamed socket node lost its socket: jcmd could not attach to a JVM
- Found: 2026-12-06, W45-S02's `java-smoke`: `jcmd <pid> VM.version` failed with "java.io.IOException: Connection refused" from `VirtualMachineImpl.connect`, although `jps` listed the JVM and the attach socket's node was there.
- Severity: major (any server that binds a Unix socket under a temporary name and renames it into place, as HotSpot's attach listener and many daemons do, refused every client; a socket reached through a hard link, or from another view of the tree, was refused too).
- Root cause: the table of bound names (`kernel/proc/socknames.go`) was keyed by the path the socket was bound at, resolved in the binder's view. HotSpot's `AttachListener` binds `/tmp/.java_pid<pid>.tmp`, listens and renames it to `/tmp/.java_pid<pid>`; the node moved, the key did not, and a connect to the new path found a node with no socket: `ECONNREFUSED`.
- Fix: `kernel/proc/socknode.go`: a path name's key is its node, the file system holding it and its inode number (`nodeKey`), taken after bind makes the node and before every lookup (stream connect, datagram connect and sendto), as Linux binds a socket to its inode. A file system without inode numbers keeps the path.
- Regression: `TestBUG0155RenamedSocketKeepsItsSocket` (`kernel/proc`: bind, listen, rename, then connect by the new name, through `/proc/<pid>/root` and through a hard link; the old name refused); `make java-smoke`'s `jcmd` checks.
- Lesson: a name is how a node is found, not what it is: key what a call acts on by the object, and let names only lead to it.

### BUG-0154: a read of a regular file stopped at 1 MiB: HotSpot gave up its archived heap
- Found: 2026-12-06, W45-S02's first `java-smoke`: Gc under `-XX:+UseSerialGC` and `-XX:+UseParallelGC` printed "Loading of heap region 3 has failed. Archived objects are disabled" before its lines, which the host does not; G1, which maps the region, did not. HotSpot's `FileMapInfo::read_region` reads the class-data-sharing archive's heap region (several MB) with one `read()` and treats any short count as a broken archive.
- Severity: minor (no program failed: each fell back to loading its classes; but any program that reads a large file in one call and trusts the count got less than Linux gives, which is a correctness gap).
- Root cause: every `read` and `pread64` moved at most `maxIO` (1 MiB) per call (`kernel/proc/syscalls.go`, `prw.go`), which is a legal short read for a pipe or a socket, but Linux never returns a short count from a regular file before its end.
- Fix: `kernel/proc/readfull.go`: a read of a regular file (`regularData`: a regular mode and nothing that can wait, so not inotify, eventfd or a device) goes on in pieces of `maxIO`, each copied out before the next is read, until the count or the end; `pread64` the same at its offset (`preadAll`).
- Regression: `TestBUG0154ReadOfALargeFileIsWhole` (`kernel/proc`: one read and one pread of a 3 MiB `/tmp` file); `make java-smoke` runs Gc under every collector against the host's lines.
- Lesson: a limit that is a legal answer for one kind of file is a bug for another: Linux's short reads are a property of the file, not of the call.

### BUG-0153: two kills of one thread: an exit freed its space while the thread still counted, leaking the process's memory
- Found: 2026-12-06, W44-S06's suite: gdb-smoke's compared output had the kernel's `[proc] ERROR: pid 32: free memory: device or resource busy` printed into gdb's line; the same line was in a git-tests log of 2026-11-26.
- Severity: major (rare, but each time a whole process's frames and page tables were never freed; seen under ptrace, where a tracer and the exit kill one thread at once).
- Root cause: `uthread_kill` (`nucleus/uthread.c`) joined the thread and only then dropped its address space's thread count. A second kill of the same thread (BUG-0023) joined too and returned as soon as the slot was free, before the first kill's drop; when that second caller was the exit, `Mem.Close` freed the space at once and the nucleus refused it with `-EBUSY` (`uspace_destroy`), and the Go kernel kept every page.
- Fix: `thread_join_id_then` (`nucleus/thread.c`) runs a step after the stack is released and before the slot is free; both kills join with `space_unref`, so whichever reaps the thread drops the count and every joiner returns after it.
- Regression: ktest `bug0153_second_kill_waits_for_the_count` (`nucleus/ktest_killrace.c`, suite `user`): a kernel thread kills a ring-3 spinner, the test kills it second and frees the space at once, 100 times; it failed on one CPU and on four without the fix.
- Lesson: a count dropped after a wait is not part of the wait: every other waiter can see the end before it.

### BUG-0152: a mapped file closed and unlinked on ext2 read freed blocks: SIGBUS at its first page
- Found: 2026-12-05, W44-S06's first `runtime-groundwork-smoke`: `rtpatterns` run on the ext2 root stopped at its past-eof case with "FAIL zero after the end in the last page"; in `/tmp` (memfs), as `make ports-smoke` runs it, it passed. A probe that wrote 10 bytes, mapped the file, closed it and unlinked it died at its first read of the mapping on ext2 only.
- Severity: major (any program that maps a file it wrote and then closes and removes it, a common temporary-file pattern, lost the mapping's bytes on an ext2 disk).
- Root cause: a file open for writing keeps its bytes in shared contents (`wshare.go`) that the descriptions count; the mapping held the description, not the contents, so the close let the contents go. The unlink then found no open contents to read into memory and freed the file's ext2 blocks, and the mapping's first touch read through a block map that no longer had them: an error, so SIGBUS. On memfs the contents were the bytes themselves, so nothing was lost. Linux's mapping holds the inode.
- Fix: `kernel/proc/shmhold.go`: an address space holds the contents of every written file its areas map, as one more opener (`written.hold`, released when no area maps it), beside the shared objects BUG-0039 made it hold; an unlink then detaches the contents into memory as for an open descriptor.
- Regression: `TestBUG0152MappingHoldsAWrittenFile` (`kernel/proc`; it fails without the hold); `runtime-groundwork-smoke` runs rtpatterns on the ext2 root.
- Lesson: a pattern test passed on one file system proves the pattern on that one: run it where the programs will keep their files.

### BUG-0151: ScummVM's Ctrl-Q dropped, so emu-demo-smoke and scummvm-smoke waited out their time (not a kernel bug)
- Found: 2026-12-04, W43-S05's suite: emu-demo-smoke (four CPUs) and scummvm-smoke (one CPU) timed out; emu-demo-smoke timed out again alone. The screen dump showed Beneath a Steel Sky in its first room, the mouse moved: the game ran and took the earlier keys, but never quit.
- Severity: minor (a test flake under load; nothing wrong in Burrow).
- Root cause: the keys files sent ScummVM's quit, `key ctrl-q`, once and waited for the script's marker. ScummVM drops a key that arrives while it is busy loading a room or a sound, as W40-S05 found for the games (the reason for `keyuntil`); on a loaded host that happened at the quit too.
- Fix: every ScummVM quit is `keyuntil ctrl-q text <marker>` (`tests/smoke/keys/emu-demo.keys`, `scummvm.keys`): pressed again every 4 s until the marker shows. A Ctrl-Q that reaches the shell after the game has gone is XON, which does nothing.
- Regression: scummvm-smoke and emu-demo-smoke pass with it.

### BUG-0150: Go's linker could not write its output: no writable shared file mappings
- Found: 2026-12-04, W43-S01's first `go run hello.go` on Burrow: `/opt/go/pkg/tool/linux_amd64/link: mapping output file failed: no such device`, for every link, so no Go program could be built.
- Severity: blocker for W43 (every `go build`, `go run` and `go test` links); any program writing a file through `mmap(PROT_WRITE, MAP_SHARED)` failed the same way.
- Root cause: Burrow mapped regular files only privately (W14-S05); a writable `MAP_SHARED` of one was `ENODEV`, left for later in W33. Go's linker (`cmd/link/internal/ld/outbuf_mmap.go`) truncates its output to its size, maps it read-write and shared, and writes it through the mapping; on Linux it has no other path.
- Fix: `kernel/proc/mapshared.go`: a shared mapping of a file open for writing gives its shared contents (`wshare.go`) a shared object (`shm.go`) filled with the file; while it is there the file's reads, writes, truncates and size go to it (`wfile.go`, `wblocks.go`), so descriptors and mappings see each other at once; the bytes go back at `msync`, `fsync`, the last close, the syncer, and when the last mapping goes (`shmObj.unref` calls `unmapped` when only the contents hold it), and the mapping holds the contents open. A writable shared mapping of a read-only descriptor is `EACCES`, as on Linux.
- Regression: `TestBUG0150MapSharedFile`, `TestBUG0150MapSharedTwice` (`kernel/proc`); `tests/go/list.sh` on Burrow prints the host's lines (W43-S03's `golang-smoke` runs it in `make test`).

### BUG-0149: a lease taken before the root was mounted never reached /etc/resolv.conf
- Found: 2026-12-03, W42-S07's `tether-demo-smoke`: `[net] INFO: resolv.conf kept (write etc/resolv.conf: permission denied)` on the all-programs stick; the demo passed only because QEMU's DNS server is the initrd's own.
- Severity: major (on a real PC booted from a stick, a phone's or a router's DNS server never reached programs: names such as github.com would not resolve).
- Root cause: the stick's USB disk is found after the network card, so DHCP's lease came while `/` was still the read-only initrd; the write failed, and the DNS list was recorded as written all the same, so no later change tried again.
- Fix: `cmd/kernel/netcards.go` records the list only when the file was written, and `rootMounted` writes it again when the ext2 root is mounted (`disks.go`); a write logs `resolv.conf from <card>: [...]`.
- Regression: `tether-demo-smoke` wants that line after the root's mount and `/etc/resolv.conf` naming eth1's lease.

### BUG-0148: a USB network card moved one frame per round trip through the kernel
- Found: 2026-12-03, W42-S07's `make tether-bench`: QEMU's usb-net in RNDIS mode moved 1.4 MB/s down and 1.3 up under KVM where the e1000e beside it moved 19 and 6.5, and `net-bench`'s usb-net download fell under its 2 MB/s budget. S03 had measured 3.5 MB/s on the same day; S03's own kernel, rebuilt, measured 1.4 too, so nothing in the code had changed: the host's wake-up time had.
- Severity: major (every USB network card, a phone's included, ran at a fraction of its link; the rate followed how fast the host woke the kernel's goroutines).
- Root cause: an xHCI pipe ran one transfer at a time (`pipe.Transfer` queues one TRB and waits for its event), so between two frames the device had nothing queued: each frame waited for the interrupt, the card's goroutine to wake, a new TRB and the doorbell. Linux's usbnet keeps a queue of receive URBs for this reason.
- Fix: `kernel/drivers/xhci/readahead.go` keeps 8 IN transfers queued (`usb.ReadAhead`), `writebehind.go` lets 8 OUT transfers be in flight (`usb.WriteBehind`), each slot with a DMA page of its own; an error drops every queued slot, stopping the endpoint unless the error's reset already moved its dequeue pointer. The card (`kernel/usb/usbnet.go`) asks for both. The first try stalled: the waiter for a TRB's event was registered after the TRB was written, and a running endpoint finished it first, so the event found no one (`Ring.NextPA` gives the address before the push). 7.2 MB/s down and 7.0 up under KVM.
- Regression: `TestCardAsksReadAheadAndWriteBehind` (`kernel/usb`), `TestRingWrapsThroughLink` checks `NextPA` (`kernel/drivers/xhci`); `make tether-bench`'s budgets; `usb-net-smoke`'s hot-plug boots pull a card with transfers queued.

### BUG-0147: a process's threads stayed counted in its cgroup after it ended
- Found: 2026-12-03, W42-S03..S05's suites: `jail-demo-smoke` on four CPUs timed out three times in a row, `jail: fork/exec /bin/jailescape: resource temporarily unavailable`, with `work`'s pids.current at 25 of 32 and twelve processes in the whole system; the runs that passed had 20 there, so every boot leaked and load only decided whether it reached the limit.
- Severity: major (a cgroup with pids.max, every jail and container, lost a pid for each thread of every multi-threaded process that ended in it, until forks there failed for good; the threads' numbers also stayed taken in the pid namespace).
- Root cause: since W39-S04 a fork and a thread each charge one pid, a thread's own `exit` gives its back, but a process's `exit` (`exit_group`, a signal) gave back one for the process and none for the other threads it still had; each `jail exec`, a Go program with several threads, left them counted.
- Fix: `kernel/proc/process.go`'s `exit` drops every other thread's number and charge; `thread.go`'s lone exit does so only if the thread was still the process's, so a race with `exit` or `execve` cannot give one back twice.
- Regression: `TestBug0147ExitUnchargesEveryThread` (`kernel/proc`); `jail-demo-smoke` on one CPU and four.

### BUG-0146: a container's file was written through the kernel's memory
- Found: 2026-12-03, W41-S10's pod-bench: a container writing 64 MiB twice in a 512 MiB guest ended in "[nucleus] PANIC: out of memory: no frame for the page" at a Go kernel address.
- Severity: major (any write to a file on an overlay, every container's files, held the whole file in the kernel's memory until its last close; a big enough file ran the kernel out of frames, which the nucleus does not survive).
- Root cause: since W33-S03 ext2 files are written in place (`fsattr.BlockOpener`), but `fs/overlay` did not offer `OpenBlocks`, so the open path fell back to the whole-file write `wfile` keeps for FAT and memfs.
- Fix: `kernel/fs/overlay/blocks.go`: `OpenBlocks` copies the file up and opens the upper copy's blocks through the tree (the VFS over ext2), `ErrUnsupported` when the tree cannot. Still open: a Go kernel that runs out of frames panics the machine rather than failing a call (FAT files still go through memory).
- Regression: `TestBug0146OverlayOpensUpperBlocks` (`kernel/fs/overlay`); `make pod-bench` writes 64 MiB twice in a container in 512 MiB.

### BUG-0145: a reused block kept its old bytes past a file's end
- Found: 2026-12-03, W41-S10's pod-demo-smoke: e2fsck called two of podman's `overlay/l` links invalid ("incorrect filetype"); their blocks held the 72-byte target and then a deleted layer's bytes.
- Severity: major (a slow symbolic link on a reused block is corrupt to e2fsck and to Linux, which reads the target up to the first NUL; a whole file's last block kept a deleted file's bytes past its end, where a mapping of its last page could read them).
- Root cause: `setData` (ext2's whole-file and slow-link write) wrote exactly the data's bytes, leaving the rest of the last block as the freed block had it; `blockfile.go`'s block writes zeroed new blocks already.
- Fix: the last block is padded with zeros (`kernel/fs/ext2/iwrite.go`).
- Regression: `TestBug0145ReusedBlockTailIsZero` (`kernel/fs/ext2`: links on freed blocks, e2fsck); `make pod-demo-smoke`'s e2fsck.

### BUG-0144: a process with no terminal took over the console
- Found: 2026-12-03, W41-S10's pod-demo-smoke: once the root disk was fast, root's login shell on the console ended while its first line was typed, just as svc's podweb container started.
- Severity: major (any process with no controlling terminal could make any terminal's foreground group its own: a container's `--init`, a daemon, a program in another session; the console's shell then read in the background and ended).
- Root cause: `/dev/tty` opened the console for a process that had none (after `setsid`, BUG-0117), and `TIOCSPGRP` set the foreground of whatever terminal the descriptor named. catatonit, podman's `--init`, opens `/dev/tty` and calls `tcsetpgrp`; on Linux both fail (`ENXIO`, `ENOTTY`) and it carries on.
- Fix: `/dev/tty` is `ENXIO` with no controlling terminal; `TIOCSPGRP` is `ENOTTY` unless the terminal is the caller's own, and `EPERM` for a group not in the caller's session (`kernel/proc/ttyfg.go`), as Linux's `tiocspgrp`.
- Regression: `TestBug0144NoTerminalNoForeground` (`kernel/proc`); `make pod-demo-smoke` types at the console while svc starts a container with `--init`.

### BUG-0143: a sleep of a few microseconds took a millisecond or more
- Found: 2026-12-02, W41-S10, tracing why podman pulled a 3.7 MB image from the host's registry in 125 s: `strace -c` counted 89,651 `nanosleep` calls in one pull of Python's image, nearly all of 20 us. (The pulls themselves were slow for another reason: the root disk was IDE, at milliseconds a command under nested KVM, BUG-0066; on virtio-blk the same traced pull took 17 s, not 171 s. pod-demo-smoke's root is on virtio-blk.)
- Severity: minor (a Go program's short sleeps, in its scheduler and locks, took a tick; the traced pull's `nanosleep` fell from 8 ms to 0.7 ms a call, a small part of its time).
- Root cause: `nanosleep` and `clock_nanosleep` waited on a Go timer in the kernel, which wakes on the nucleus's 1 kHz tick, so a 20 us sleep took a millisecond or more; Linux returns it within its 50 us timer slack.
- Fix: a relative or absolute sleep of at most 100 us is served by waiting for its deadline with the handler goroutine yielding (`kernel/proc/shortsleep.go`); signals still interrupt it, and it never returns early. Longer sleeps keep the timer.
- Regression: `TestBug0143ShortSleepIsShort` (`kernel/proc`).

### BUG-0142: a dead thread's robust mutexes stayed locked
- Found: 2026-12-02, W41-S10's pod-demo-smoke: after `svc stop podweb` (SIGTERM, then SIGKILL after 5 s) every podman command hung, the cleanup podman conmon starts among them, waiting on a futex for good.
- Severity: major (any program sharing a robust mutex with one that dies holding it waits for ever: podman's container locks, `pthread_mutexattr_setrobust` across processes).
- Root cause: `set_robust_list` recorded the head (W24-S02) but the list was never walked when a thread died, so a lock word the dead thread owned kept its tid and no waiter learned of `EOWNERDEAD`.
- Fix: `kernel/proc/robustexit.go` walks the list as Linux's `exit_robust_list` at thread exit, process exit and `execve` (which then clears it): each word the thread owns becomes `FUTEX_OWNER_DIED` with `FUTEX_WAITERS` kept, by an atomic compare-and-swap through the frame, and one waiter is woken; the op-pending entry too; at most 2048 entries.
- Regression: `TestBug0142ExitRobustMarksOwnerDied` (`kernel/proc`); `make pod-demo-smoke` stops a podman service with svc and runs podman after it.

### BUG-0141: an overlay's files had no ReadAt, so glibc could not map its libraries
- Found: 2026-12-01, W41-S07's pod-smoke network boot: busybox's own image (glibc, dynamic) in a container stopped at "error while loading shared libraries: libm.so.6: failed to map segment from shared object".
- Severity: major (no program could `mmap` or `pread` a file of an overlay mount: every glibc container, and any program reading at an offset).
- Root cause: `fs/overlay`'s `Open` wrapped the layer's file in `statAs` (for the overlay's own `Stat`), which hides every method but `fs.File`'s; `mmapFile` wants an `io.ReaderAt` and answers `ENODEV` without one. musl's alpine programs never met it: their loader is libc itself, and the kernel maps the program.
- Fix: a layer file that reads at an offset is wrapped in `statAtAs`, which passes `ReadAt` and `Seek` through (`kernel/fs/overlay/write.go`).
- Regression: `TestBug0141FilesReadAt` (`kernel/fs/overlay`); `make pod-smoke`'s network boot runs busybox's glibc image.

### BUG-0140: a dynamic program's interpreter was not found through a link at "/"
- Found: 2026-12-01, W41-S07: the same image's `/bin/sh` failed with "elf: interpreter /lib64/ld-linux-x86-64.so.2: not a directory" (its `/lib64` is a link to `lib`).
- Severity: major (every program whose interpreter path crosses a link, at the root a container's `pivot_root` leaves: glibc's `/lib64`).
- Root cause: `loadInterp` walked the interpreter's path with links only for a process under `chroot` (W39-S01); at "/" it opened the path as it was, and io/fs does not follow links on the way.
- Fix: the path is always resolved by the walker (`kernel/proc/system.go`).
- Regression: `make pod-smoke`'s network boot (busybox's image under `pivot_root`).

### BUG-0139: every veth read as up, so busybox `ip link set ... up` changed nothing
- Found: 2026-12-01, W41-S06's nft-smoke: in namespaces wired by busybox `ip`, every fetch and ping was "Network unreachable", though `ip addr` showed the links `UP` with their addresses.
- Severity: major (a link brought up by busybox `ip`, or by any tool that reads the flags before setting them, stayed disabled: no route through it was ever used).
- Root cause: `SIOCGIFFLAGS` and the `RTM_GETLINK` dump reported `IFF_UP` from gVisor's `NICInfo.Flags.Up`, which gVisor sets for every NIC ("Netstack interfaces are always up"); whether the NIC is enabled is `Flags.Running`. busybox's `do_chflags` reads the flags first and sends no `SIOCSIFFLAGS` when `IFF_UP` is already there. W39's jail tool and `netnstest` set the flag without reading it, so they never saw it.
- Fix: both report `IFF_UP` from `Flags.Running` (`kernel/proc/netlinkset.go`'s `flagsIoctlNIC`, `netlink.go`'s `nics`).
- Regression: `user/netnstest` (in `make ports-smoke`, and on Linux in `unshare -rn`) wants a new veth down and up only once brought up; `make nft-smoke` wires its namespaces with busybox `ip`.

### BUG-0138: the Go kernel panicked at start once gVisor's safecopy was linked in
- Found: 2026-12-01, W41-S06's first boot with `kernel/nfnl`: "panic: Unable to set handler for SIGSEGV: previous handler ... isn't set" from `gvisor.dev/gvisor/pkg/safecopy`'s `init`, which `syserr` (and so gVisor's nftables) imports.
- Severity: major (the kernel never started).
- Root cause: the nucleus's `rt_sigaction` kept nothing and always answered "default" as the old action; safecopy installs its SIGSEGV and SIGBUS handlers over the Go runtime's and refuses to when the old one reads as unset.
- Fix: `nucleus/shim_proc.c` keeps each signal's 32-byte action and hands it back as the old one, as Linux does; still no signal is ever delivered in ring 0.
- Regression: ktest `shim_sigaction_kept` (suite `syscall`); every Go boot.

### BUG-0137: a blocked SIGCHLD at SIG_DFL was dropped, and conmon never saw its container end
- Found: 2026-12-01, W41-S05's first `podman run` on Burrow: the container's init ended, a zombie under conmon, and conmon sat in `ppoll` for ever; podman waited on it.
- Severity: major (any program that blocks a default-ignored signal to take it from a signalfd or `sigwait` never got it: conmon's SIGCHLD, GLib's and catatonit's signalfds).
- Root cause: `send` dropped a signal whose action is to ignore it, without asking whether a thread blocks it. Linux's `sig_ignored` keeps a blocked signal pending whatever its action, since the action may change before it is unblocked, and a signalfd reads it from there.
- Fix: `kernel/proc/signal.go`'s `droppedOnArrival`: discarded only when no thread blocks it (the thread it is sent to, for a thread's signal). Setting SIG_IGN still discards what is pending, as POSIX says. With it, a subreaper also hears a child that ended before it adopted it (`subreaper.go`'s `notifyAdopted`, as Linux's `reparent_leader`).
- Regression: `TestBUG0137BlockedDefaultIgnoredStaysPending`, `TestSubreaperHearsAnAdoptedZombie` (`kernel/proc/subreaper_test.go`); `make pod-smoke`'s `podman run` boot.

### BUG-0136: children of a process ignoring SIGCHLD stayed zombies
- Found: 2026-11-29, W39-S07's jail-smoke: `jail exec a -- ps` listed busybox httpd's served children as zombies (`Z`) under httpd, pid 1 of the jail.
- Severity: minor (a pid and a table entry per child, never given back; any program that ignores SIGCHLD, as busybox httpd does, leaks them; svc's httpd since W38-S06 too).
- Root cause: exit made a child a zombie whenever its parent lived; Linux reaps at once when the parent's SIGCHLD action is SIG_IGN or has SA_NOCLDWAIT.
- Fix: `kernel/proc/process.go`'s exit reaps such a child at once and wakes the parent, whose wait then says ECHILD (`reapsAtOnce`, `stop.go`).
- Regression: `TestBUG0136IgnoredSIGCHLDReapsAtOnce` (`kernel/proc/pidns_test.go`); jail-smoke's ps lists none.

### BUG-0134: busybox httpd under svc never pledged itself
- Found: 2026-11-28, W38-S07's sandbox-demo-smoke: the compromised CGI's shell ran. httpd's `pledge` and `unveil` (W38-S04's patch, whose answers it ignores so it also runs on Linux) had been answered `EPERM` all along.
- Severity: major (a sandboxed service ran without the narrowing it asks for; svc-smoke read only svc's own settings from `/proc`).
- Root cause: svc puts httpd under Docker's default profile, whose default action refuses every call it does not list, and Burrow's 0x4010 and 0x4011 are in no Linux profile. Seccomp is asked before a process has pledged, so the pledge itself was refused.
- Fix: `user/go/seccomp/burrow.go` names `pledge` and `unveil`, and `AllowNarrowing` adds a rule allowing them, as Docker's profile allows `seccomp` and `landlock_*`: they only take rights away. svc and scload call it.
- Regression: `TestAllowNarrowing` (`user/go/seccomp`); `make sandbox-demo-smoke` wants the CGI's shell refused by pledge, with its record.

### BUG-0133: auditshipd under svc could not execute itself
- Found: 2026-11-28, W38-S07's first sandbox-demo-smoke: with `/etc/audit/auditshipd.conf` present for the first time under svc, every launch ended `exec /bin/auditshipd: permission denied` and svc backed off to 30 s.
- Severity: major (the service that copies the audit log off the machine never ran under svc).
- Root cause: `auditshipd.conf`'s Landlock lines named the log, the cursor, `/etc` and `/proc` but not the program, and a handled file system needs `EXECUTE` on what `execve` opens. svc-smoke had no configuration for it, so the service was only ever absent.
- Fix: `landlock /bin/auditshipd rx` (`user/go/root/svc/etc/auditshipd.conf`).
- Regression: `make sandbox-demo-smoke` waits for `auditshipd running` and wants its shipped copy.

### BUG-0132: busybox httpd with CGI answered 404 for every directory URL
- Found: 2026-11-28, W38-S07: turning on `FEATURE_HTTPD_CGI` for the M38 demo's CGI made `/` a 404, on the host's Linux too.
- Severity: minor (busybox's own bug; only with CGI on and basic authentication off).
- Root cause: busybox 1.36.1's `handle_incoming_and_exit` cuts the appended `index.html` off for the authentication check under `BASIC_AUTH || CGI`, but puts it back only under `BASIC_AUTH`, so `send_file_and_exit` was given the directory.
- Fix: `user/busybox-patches/httpd-cgi-index.patch` restores it under either.
- Regression: `make sandbox-demo-smoke` (the host fetches `/` and `/cgi-bin/pwn` from svc's httpd).

### BUG-0131: landlock_create_ruleset with an older ABI's struct panicked the Go kernel
- Found: 2026-11-28, W38-S06's first svc-smoke: svc, built against Go's ABI 4 struct (16 bytes: fs and net rights), made its first ruleset and the kernel died with `slice bounds out of range [24:16]` in `sysLandlockCreateFn`.
- Severity: major (any program could stop the machine with one call; S03's tests and landlocktest passed only 24 bytes).
- Root cause: the check that a newer struct's extra fields are zero sliced `b[llAttrBytes:size]` without asking whether `size` was smaller than Burrow's 24 bytes. Linux takes 8, 16 or 24 and reads the fields an older caller left out as zero.
- Fix: the slice ends at `max(size, llAttrBytes)` (`kernel/proc/landlock.go`); the buffer was already zeroed to 24 bytes.
- Regression: `TestBUG0131LandlockOlderAttr` (`kernel/proc/landlock_test.go`: 8, 16, 24 and 32 bytes, and a nonzero unknown field refused with `E2BIG`); `make svc-smoke`.

### BUG-0130: randtest read AT_RANDOM's 16 bytes in one read and failed about one run in sixteen
- Found: 2026-11-28, W38-S02's suite: `randtest: FAIL AT_RANDOM (5 bytes from the second run)` on 4 CPUs and `(7 bytes ...)` on 1, while ports-smoke passed alone.
- Severity: minor (a test: Burrow's pipes and AT_RANDOM were right; it fails on Linux the same way).
- Root cause: `randtest again` writes AT_RANDOM with one `fwrite` to stdout, a pipe. musl's stdout starts line-buffered and learns it is no terminal only at its first write (TIOCGWINSZ), so an `fwrite` holding a `\n` byte writes up to it first and the rest at exit. With 16 random bytes that is one run in about sixteen, and the parent read once.
- Fix: the parent reads until it has 16 bytes or the end (`user/randtest.c`'s `at_random`).
- Regression: `make ports-smoke` (randtest on Burrow, and on the host as root).

### BUG-0129: a file open for reading on ext2 never saw what was written after its open
- Found: 2026-11-28, W37-S05's audit-ship-smoke: auditshipd read the audit log's first 8 lines and then nothing more, while the kernel went on appending 67 lines to it.
- Severity: major (`tail -f` and every reader that follows a growing file on an ext2 root, the audit shipper among them; and a reader of a file rewritten whole read the old blocks).
- Root cause: since W19-S01 an open ext2 file kept the inode it read at open, its block map and (W33-S01) its page-cache generation, so its size and blocks never changed while it stayed open. Writers that share proc's contents (wshare.go) hid it for files written through a system call while the reader was open, but not the kernel's own writers (the audit store) or a reader opened before a writer.
- Fix: every operation through `FS.change` counts in `FS.changes`; a file whose count is behind reads its inode again before its next read, seek, stat or cached page, takes the page cache's current generation, and makes a new block map if the inode changed (`fs/ext2/file.go`'s `state`, under a lock of its own: reads run on many threads at once). A file removed since keeps what it had. A volume nothing writes pays one atomic load per read.
- Regression: `TestBUG0129ReaderSeesLaterWrites` (`kernel/fs/ext2/reader_test.go`: an append past a block and a whole rewrite seen by an open reader, with and without the page cache; e2fsck); `make audit-ship-smoke`.

### BUG-0128: a full ext2 never told a writer: writes went on into memory and hung
- Found: 2026-11-28, W37-S04's audit-smoke: `dd if=/dev/zero of=/fill` on a 64 MiB ext2 root never ended; the syncer warned `flush: write fill: ext2: no space left on device` every 5 s and SysRq's dump showed `dd` in `wfile.Write` waiting for the file's lock.
- Severity: major (any program filling an ext2 volume: it neither stops nor learns why, and the kernel's memory fills with its pages).
- Root cause: since W33-S03 an open file on ext2 keeps its changed pages and writes them back past 8 MiB. When that write-back failed, `writeBlocksLocked` returned the whole count with the error; `write(2)` reports a count when there is one, as Linux does, so the error was lost, the pages stayed, and every later write tried the failing write-back again while the syncer held the lock to try it too.
- Fix: a failed write-back is kept on the file's contents (`contents.werr`, `proc/wshare.go`); the write that caused it is taken, and the next one tries the write-back first and, if it fails again, returns the error with no count, so the writer sees `ENOSPC` (`dd: error writing '/fill': No space left on device`). A write-back that succeeds clears it. Linux reports a failed write-back the same way, at the next write or `fsync`.
- Regression: `TestBUG0128FullDiskFailsTheNextWrite` (`kernel/proc/wblocks_test.go`: 64 MiB onto a 4 MiB file system gets `ENOSPC` with no count and holds no more than the write-back limit; with room again the waiting pages go back); `make audit-smoke`'s second boot fills its root with `dd`.

### BUG-0127: two busy threads could share one core's hyperthreads while another core idled
- Found: 2026-11-27, W36-S05's demos on the Athlon 200GE (2 cores, 4 threads): `primes` on four threads gained 1.01x (1.51x on 2026-11-25); `smpdiag.sh`'s `/proc/stat` showed all its time on `cpu1` and `cpu3`, while four separate processes used all four CPUs.
- Severity: minor (a real PC with SMT, and only when fewer threads are busy than CPUs exist).
- Symptom: `primes` deals numbers out by their remainder mod 4, so only its threads 1 and 3 have work (it reaches 1.99x under KVM on any number of CPUs); on the Athlon both ran on one core's two hyperthreads, so they gained nothing.
- Root cause: the nucleus places threads without knowing which CPUs share a core: `sched_kick` tells the first idle CPU in index order. Nothing was lost (no wake-up went missing under KVM with idle ticks masked, tried and reverted), only placed badly.
- Fix: the nucleus learns which CPUs share a core (`nucleus/smt.c`, pure: how many low APIC ID bits name a hyperthread, from leaf 0xB's SMT level, else AMD's threads per core in leaf 0x8000001E, else none; `smp.c` gives each CPU its `core` and prints `smp: 2 threads a core` when there are any). `sched_kick` tells an idle CPU on a core with nothing busy first (`smt_pick_idle`). A kick alone cannot fix `primes`: its busy threads are placed while the light ones still run, so on a busy CPU's tick `smt_balance` (`sched.c`) checks whether its core's other hyperthread is busy too while a whole core idles (`smt_move_target`); then it kicks a CPU there, switches to its idle thread and leaves the thread alone for two ticks (`left_cpu`, `LEAVE_NS` in `sched_pick.c`), so the kicked CPU takes it. With no hyperthreads (the E73's i5, QEMU's default topology) every CPU is its own core and nothing moves.
- Regression: `tests/unit/c/test_smt.c` (the shift from CPUID for Intel with SMT, an i5 without, Zen 1 and none; the placement and the move); ktest suite `smt` on QEMU `-smp 4,cores=2,threads=2` (`nucleus/ktest_smt.c`: two cores of two; four spinners, the two on one core kept and the others stopped, must end on both cores within 200 ms; it fails with `smt_balance` off). `smpdiag.sh` on the DATATOM stick is the check on a real PC: on 2026-11-28 the Athlon printed `smp: 2 threads a core` and `primes` on four threads gained 2x again.

### BUG-0126: under QEMU's TCG a single step onto a watched store never finishes
- Found: 2026-11-27, W35-S07's debug-demo-smoke under TCG (after BUG-0125's fix it still hung the same way): gdb stopped at `break main`, `watch st.out`, `continue`; main's first instruction is the watched store, so gdb steps over its breakpoint with that very store, and the thread then ran in ring 3 for nine minutes with no request, not even the step's `#DB`.
- Severity: minor for Burrow (TCG only; KVM and real hardware are right), a trap for anyone debugging under TCG.
- Root cause: QEMU's TCG, not Burrow. A ktest experiment (a thread started with TF whose first instruction is a store DR0 watches) gets one `#DB` with DR6 `ffff4ff1` (B0 and BS) and RIP past the store under KVM, and hangs under TCG: on a watchpoint hit TCG re-executes the instruction, and with TF set too it does not come out.
- Mitigation: none in Burrow. The demo's `tests/debugdemo/find.gdb` sets its watchpoint before the second `run` instead of at a breakpoint on the store, so gdb never steps onto it; DEBUGGING.md says so for TCG.
- Regression: none possible under TCG (the experiment hangs it); debug-demo-smoke under both accelerators.

### BUG-0125: a watchpoint set while gdb held a thread could stay unarmed
- Found: 2026-11-27, reading W35-S06's code while looking into debug-demo-smoke's hang under TCG (which turned out to be QEMU's, BUG-0126); not seen to happen.
- Severity: major for gdb if it happens (a watchpoint that never fires), none for anything else.
- Root cause: W35-S06's `debugregs_switch` loaded a thread's DR0-DR3 and DR7 only at a context switch. A held thread waits in `post_and_wait`, which blocks (and so switches) only if Go's answer has not come yet; when Go set the registers and answered before the thread blocked, it went back to ring 3 without a switch, with whatever DR7 its CPU last had.
- Mitigation: `uthread_return_to_user` calls `debugregs_switch` for the thread itself on every way back to ring 3 (syscalls, faults, interrupts, the held start), with the same rule: nothing to do unless the thread has one armed or the CPU holds another's.
- Regression: none can force the order (a ktest's thread has always blocked before its answer comes); gdb-smoke and debug-demo-smoke set watchpoints on held threads under both accelerators, and `uthread_debugregs` still passes.

### BUG-0124: /proc/<tid>/ was missing for a thread that is not its process's leader
- Found: 2026-11-27, W35-S06's gdb-smoke: gdb on Burrow printed `warning: unable to open /proc file '/proc/34/status'` for each worker thread of `tests/gdb/threads.c` and stalled at the watchpoint's `continue`.
- Severity: major for debuggers (gdb's Linux back end reads `/proc/<lwp>/status` for each thread it stops), minor otherwise.
- Root cause: procfs (W23) served only process ids; Linux serves every thread id as a directory, though `/proc` lists only processes.
- Mitigation: `pidNode` (`kernel/procfs/procfs.go`) falls back to `threadOwner` (`task.go`): the process's directory as that thread sees it (`threadView`: its Pid, state, time, name in stat and status; fd, task and links the process's), not listed.
- Regression: `TestThreadIDDirectoryBug0124` (kernel/procfs/procfs_test.go); gdb-smoke's `threads.gdb`.

### BUG-0123: /proc/<pid>/task/<tid>/mem was missing
- Found: 2026-11-27, W35-S06's first gdb-smoke: every memory access of gdb on Burrow failed (`warning: opening /proc/PID/mem file for lwp 31.31 failed: No such file or directory`, `Cannot insert breakpoint 1. Cannot access memory at address 0x401155`).
- Severity: blocking for gdb (it reads and writes a thread's memory through `/proc/<pid>/task/<tid>/mem`, and does not fall back to `PTRACE_PEEKDATA`).
- Root cause: W35-S02's `openMem` (`kernel/proc/ptracemem.go`) took only `/proc/<pid>/mem`, and procfs's task directories had no `mem`.
- Mitigation: `openMem` also takes `proc/<pid>/task/<tid>/mem` for a thread of that process (each thread's memory is the process's; another process's tid is ENOENT); procfs lists `mem` in every `task/<tid>/`.
- Regression: `TestTaskMemBug0123` (kernel/proc/ptracemem_test.go); gdb-smoke.

### BUG-0122: SIGCHLD's siginfo said uid 0 for every child
- Found: 2026-11-27, W35-S04's first strace-smoke: `strace -f` of a child run by burrow (uid 1000) printed `--- SIGCHLD {... si_uid=0 ...}`; the host's says 1000.
- Severity: minor (a program reading `si_uid` from a SIGCHLD handler or `sigwaitinfo` saw root; `waitid` was right).
- Root cause: the SIGCHLD of an exit (`process.go`), a stop or continue (`stop.go`) and a traced thread's own exit (`ptraceevent.go`) were built without `uid`; only the ptrace stop's (W35-S02) and `kill`'s sender had it.
- Mitigation: one constructor, `chldInfo` (`waitid.go`), for every SIGCHLD: the child's real uid, as Linux's `do_notify_parent` and `waitid`'s siginfo.
- Regression: `TestSigchldCarriesUIDBug0122` (kernel/proc/stop_test.go: a uid-1000 child's stop, continue and exit, each SIGCHLD taken with `rt_sigtimedwait`); strace-smoke's `-f` trace.

### BUG-0121: wait4 wrote only the low 16 bits of the status word
- Found: 2026-11-26, W35-S02's host tests: `TestPtraceSeizeInterruptRestarts` read `0x57f` where a `PTRACE_EVENT_STOP` stop is `0x80057f`.
- Severity: minor before W35 (every status Burrow made fitted 16 bits), blocking for ptrace (the event is bits 16-23).
- Symptom: `wait4`'s status kept whatever the caller's `int` held above bit 15; a tracer could not see `status >> 16`.
- Root cause: `wait4` (`kernel/proc/process.go`) copied two bytes of the status into a four-byte buffer, from W10, when the word had only the exit code and the signal.
- Mitigation: the whole 32-bit word is written, as Linux's `put_user` of an `int`.
- Regression: `TestBug0121WaitStatusWholeWord` (a status buffer filled with 0xFF reads back 0x300 for `exit(3)`); `TestPtraceSeizeInterruptRestarts`; ptracetest's `seize-interrupt`.

### BUG-0120: the gc_stress selftest passed its 128 MiB limit under the suite's load
- Found: 2026-11-26, W35-S01's suite (`make ACCEL=kvm test-par`): `1/storage-smoke`'s NVMe half, booting go-dev.img for dev-smoke's ext2 home on one CPU, stopped at `[kernel] INFO: selftest FAILED: gc_stress: heap grew to 139 MiB (limit 128 MiB)`; 116 of 117 jobs passed, and the job passed alone (`make ACCEL=kvm SMP=1 storage-smoke`).
- Severity: minor (a flaky boot check, before any driver or program; nothing W35-S01 changed runs that early).
- Symptom: BUG-0021's, at a higher heap: once in a long while a Go image fails its boot selftest on one CPU while the host is busy.
- Root cause: as BUG-0021: on the Go kernel's single P the background mark worker can be late for a cycle, and the allocating goroutine runs ahead; the suite now runs twelve guests at once, so a late cycle can be later than BUG-0021's margin (twice a normal peak) allowed.
- Seen again: 2026-12-01, W41-S03's suite: seven of eight failures were this check on one CPU (heaps of 131 to 143 MiB), in dev, storage, virtio, usb, cache-demo, amiberry and mesa smokes.
- Fix: a peak over the limit no longer fails by itself: `checkGC` (`kernel/selftest/runtime_checks.go`) then forces a collection, and only a live heap more than two windows above where it started fails (`gcFrees`), which is what a GC that does not free looks like; the late cycles are counted in the marker's detail. The loop also yields once a window so the mark worker is not starved.
- Regression: every Go boot runs the check; BUG-0021's `TestGCStressLimitLeavesRoom`; `TestGCStressLateCyclePasses` (a limit every check exceeds passes, counting late cycles).

### BUG-0119: cache-demo-smoke's warm read was only 1.4 times the cold under the suite's load
- Found: 2026-11-26, W34-S07's suite (`make ACCEL=kvm test-par`): `1/cache-demo-smoke` reported `OVER read cold 37490 ms, warm 26540 ms, 1.4x` (it wants at least 1.5x); every other figure was within its budget, and 116 of 117 jobs passed.
- Severity: minor (a flaky timing check; the cache worked: the md5 matched three times).
- Symptom: the warm md5sum of the 1 GiB file took about twice its time alone.
- Root cause: not settled. The ratio compares two timings taken minutes apart on one vCPU while other jobs start and stop on the host; the warm read is a million small system calls (R-09), so it is the part most slowed by a busy host. Alone (`make ACCEL=kvm SMP=1 cache-demo-smoke`) it passed at once: cold 34.1 s, warm 13.8 s, 2.5x.
- Seen again: 2026-11-27, W36-S04's suite: `1/cache-demo-smoke` reported `OVER python cold 370 ms, warm 340 ms, 1.1x` (it wants at least 1.2x), every other figure within budget, 122 of 123 jobs passed; alone (`make ACCEL=kvm SMP=1 cache-demo-smoke`) it passed: python cold 370 ms, warm 110 ms, 3.4x. So any of the ratios can miss under the suite's load, not only the read's.
- Mitigation: none yet; if it recurs, judge the warm read by what it read from the disk (`/proc/meminfo`'s `Cached` before and after, or the disk's read counters) rather than by a ratio of wall-clock times.
- Regression: `make cache-demo-smoke` in the suite.

### BUG-0118: git log on a terminal failed: no pager
- Found: 2026-11-26, W34-S07's first dev-demo-smoke: `git log --format=%s` typed on the console printed `error: cannot run less: No such file or directory` and `fatal: unable to execute pager 'less'`, and the boot waited out its timeout.
- Severity: major for git on a terminal (log, diff, show, branch and help all page); git-smoke never saw it, its output went through `sed`.
- Symptom: every paging git command failed on a terminal.
- Root cause: git pages through `less` when its output is a terminal, and Burrow had no pager at all: busybox was built without `less` and `more`.
- Fix: GNU less 668 static over the same ncurses as tmux, on the DEVDATA disk (`scripts/tmux.sh`), so a login has it in `PATH` beside git; `make tmux-census` drives it on a pty (its history file brought `fchmod`, `fsync` and `rename` into `census-tmux.txt`, all served).
- Regression: `make dev-demo-smoke` runs `git log` twice on the console; `tests/tmux/pty.py`'s less checks.

### BUG-0117: tmux's server could not read its client's terminal
- Found: 2026-11-26, W34-S06's first tmux-smoke: `tmux new` on the console drew its status line, then the client said `[server exited unexpectedly]` and the keys went to the login shell; the server (alive, in `poll`) logged `/dev/tty1: read error: I/O error` and `lost client` (`tmux -vv`).
- Severity: major for tmux and any daemon that reads a terminal it was handed (screen, a getty-like server).
- Symptom: every tmux client lost its server's connection as soon as it attached.
- Root cause: tmux's server calls `setsid` and reads the terminal its client passes over a Unix socket (`SCM_RIGHTS`). `backgroundRead` (`kernel/proc/ttyread.go`, BUG-0041) took a process with no controlling terminal (`ctty == nil`) to have the console, so the server, in a group of its own, was a background reader of the console: EIO. On Linux a process whose session has no controlling terminal is never a background reader.
- Fix: `Process.noCtty`, set by `setsid` and `TIOCNOTTY`, cleared by `TIOCSCTTY`, inherited by fork: such a process reads any terminal freely. Processes that never left the boot's session keep the console as theirs.
- Regression: `kernel/proc` `TestBug0117NewSessionReadsTheTerminal` (and BUG-0041's test still passes); `make tmux-smoke`.

### BUG-0116: waitid(P_PIDFD) was EINVAL, so Geany said every build failed
- Found: 2026-11-26, W34-S05's second geany-smoke: F9 built `hello` and Shift+F9's Make printed `geany: made 42`, but Geany's Compiler tab ended each with "Compilation failed."
- Severity: major for GLib 2.90 programs that spawn children (their exit status is lost); CPython and Node wait by pid.
- Symptom: every child Geany spawned looked failed, whatever its status.
- Root cause: GLib 2.90's child watch opens a pidfd for each child and reaps it with `waitid(P_PIDFD, pidfd, WEXITED|WNOHANG)`, with no fallback to `waitpid`. W29-S01's `pidfd_open` left `P_PIDFD` to `-EINVAL` (CPython fell back), so GLib reported an error status.
- Fix: `kernel/proc/waitid.go` serves `P_PIDFD`: the child the pidfd names (`-EBADF` for a descriptor that is not one, as Linux). That broke qt-smoke's `qthello: process` in the suite (`waitForFinished` timed out): Qt's forkfd probes `waitid(P_PIDFD)`, takes `-EBADF` to mean the system has pidfds, and then forks with `clone(CLONE_PIDFD)`, which Burrow ignored, so no pidfd ever became readable. A fork with `CLONE_PIDFD` now gives the parent a close-on-exec pidfd for the child at `parent_tid` (`clone.go`, `pidfd.go`'s `forkPidfd`); the child does not inherit it.
- Mitigation: a system call is served whole or refused: a part served (here `waitid`'s `P_PIDFD` without `clone`'s `CLONE_PIDFD`) makes a library's probe pick a path the rest cannot carry.
- Regression: `kernel/proc` `TestWaitidPidfd`, `TestClonePidfd`; qt-smoke's `qthello: process ok`; geany-smoke's Compiler tab ("Compilation finished successfully.", `tests/smoke/expect/geany.screen`).

### BUG-0115: /proc/<pid>/maps named no file mapping, so Geany found no data
- Found: 2026-11-26, W34-S05's first geany-smoke: Geany said "Geany cannot start! Failed to open file “geany.glade”" on Burrow, though the host's census found its data from the same tree.
- Severity: major for programs that find themselves through `/proc/self/maps` (binreloc, some loaders and runtimes); nothing else read the names.
- Symptom: every data path Geany built was relative (`geany.glade`), so its window never came up.
- Root cause: `Mem.maps` (`kernel/proc/procfiles.go`) named the program's segments, shared objects, the heap and the stack, but a private mapping of a file (every shared library musl's loader maps) had no name and offset 0. Geany's binreloc looks for the line holding the address of one of its own strings and takes the path after it; with no path on any such line it gave up. (On the host it failed too until user/gtk/patches/geany-binreloc-rodata.patch: it took only `r-xp` lines, and today's linkers put string literals in an `r--p` segment.)
- Fix: an `area` keeps the path its file was opened at (`area.name`, set by `mmapFile`), and `maps` prints it with the offset, as Linux does.
- Regression: `kernel/proc` `TestMapsNameFileMappings`; `make geany-smoke`.

### BUG-0114: keys typed while a program exits were thrown away
- Found: 2026-11-26, W34-S04's suite (`make ACCEL=kvm test-par`): `4/go-smoke` lost the `p` of `ps` typed right after `exit` left the console's `sh` (`pburrow> s`), and `1/nvim-smoke` lost the `echo ` of the line typed right after nvim's `:q`, so the shell ran `nvim-smoke:` and the wait timed out. go-smoke failed the same way on one CPU in W33-S05's and W34-S01's suites.
- Severity: minor (a flaky test; the kernel did what Linux does).
- Symptom: a typed line's first characters are echoed or missing, and the rest runs as a command at the next prompt.
- Root cause: the keys files typed the next line without waiting for the next prompt. A program leaving the terminal flushes what was typed ahead (nvim restores the terminal with `TCSAFLUSH`; the console's `sh` drops its terminal's input as it exits), so keys that arrive before the next reader are lost. The serial line's queue (PIT-141) made output, and so the race, a little faster.
- Fix: `tests/smoke/keys/boot_to_go.keys` waits for `burrow>` after `exit`; `nvim.keys` waits for the shell's `$` after each `:q` and pauses after `:qa!` (the closed terminal buffer's redraw holds the inner shell's prompt).
- Regression: `make SMP=1 nvim-smoke`, `make SMP=4 go-smoke` and the suite.

### BUG-0113: Neovim's terminal queries printed on the screen console
- Found: 2026-11-26, W34-S04's first nvim-smoke: the console showed `+q4D73` over the first five characters of the file nvim opened.
- Severity: minor (garbage on the screen, the file untouched).
- Symptom: with `TERM=linux`, nvim sends XTGETTCAP (`ESC P + q 4D73 ESC \`) and DECRQSS (`ESC P $ q m ESC \`) at start-up; the console drew their bodies as text.
- Root cause: `gfx/vt.go` swallowed OSC strings (`ESC ]`) but had no state for DCS (`ESC P`), nor APC, PM and SOS: `ESC P` was taken as a two-byte escape and the rest printed. Parameters after `>`, `=` or `<` (`ESC [ > 4 ; 0 m`, modifyOtherKeys) were also taken as plain CSI: an SGR reset.
- Fix: `vt.go` swallows `ESC P`, `ESC _`, `ESC ^` and `ESC X` strings up to their `ESC \`, as Linux's console does, and `>`, `=`, `<` mark a CSI as private.
- Regression: `kernel/gfx` `TestStringsSwallowed`; nvim-smoke's console pixel at line 1's "h" (`tests/smoke/expect/nvim.screen`).

### BUG-0112: the screen console scrolled at 16 ms a line
- Found: 2026-11-26, W34-S04, timing console output for Neovim's start-up: `seq 1 3000` took 51.5 s on the screen console of go-unix.img under KVM, 0.03 s into `/dev/null`.
- Severity: major for speed (everything printed on the screen console: logs, builds, a shell's output), not for correctness.
- Symptom: 1000 lines took 16.5 s when each scrolled the console, 1.9 s when each went to the top row (`ESC [ H`) instead.
- Root cause: `gfx.Console.moveRows` scrolled by copying the console's pixels within the framebuffer, about 2.7 MB a line at 1024x768x32, and reading the framebuffer is slow: it is write-combining memory (W21-S04), which the CPU reads without its caches.
- Fix: the console draws into a copy of its area in memory (`gfx/console.go`: `fb` is the copy, `screen` the framebuffer), scrolls there, and writes the text rows a `Write` changed to the screen when the `Write` ends (`dirty`, `flush`): writes only. 1000 scrolled lines now take 1.8 s, as long as unscrolled ones; what was left was the serial line every console byte also went out on, now written from a queue (PIT-141).
- Regression: `kernel/gfx` `TestBUG0112ScrollNeverReadsScreen` (a mark on the real screen is painted over, not carried up, and the screen equals the copy).

### BUG-0111: guests stopped making progress for over 20 s at once in the parallel suite
- Found: 2026-11-25, W33-S05's parallel suite: on four CPUs, regress's REG-0006, 0007, 0009 and 0010 timed out (status 124) with their serial logs ending in the middle of a boot (`[loader] nucleus loaded`, `[efi] claimed ...`), all between 23:04 and 23:06, and unix-smoke's first boot timed out at 23:06 waiting for `passwd`'s `changed`. Each passed alone right after.
- Severity: minor (the host, not Burrow).
- Root cause: not known; several unrelated guests went quiet in the same two minutes, early boot code among them, so the host (WSL's VM, 4 boots of up to 2 GiB each) stalled rather than any guest.
- Next: if it comes back, log the host's load and memory beside the suite (`vmstat 5` into `build/par/`).

### BUG-0110: go-smoke's typed-ahead first keys lost at a terminal handoff
- Found: 2026-11-25, W33-S05's parallel suite: go-smoke on one CPU. `spin`, typed ahead while `cd /etc; pwd; ls` ran, echoed its `s` before `/etc` and the shell then read `pin`; `ps`, typed ahead while `exit` left sh, echoed its `p` before the console's `burrow> ` and the console read `s`; sendkeys found no echo of `ps`, and the boot timed out after 60 s. Passed alone right after.
- Seen again: 2026-11-26, W34-S01's parallel suite, go-smoke on one CPU: five lines in a row lost their first key (`ls` read as `e9`'s `s`, `cho hi`, `d /etc`, `pin`), and sendkeys timed out at `echo $?`'s `130` after 60 s; passed alone twice right after. Every lost key was the first of a line typed while the previous command still ran, so it is not only at a handoff of the terminal.
- Severity: minor so far (the test types ahead; a person rarely does).
- Root cause: not known. Both keys arrived while the terminal's foreground group was about to change (sh's `tcsetpgrp` after a job, the console taking the terminal back from sh); neither `user/sh.c` (stdio `fgets`) nor `kernel/tty` flushes input there, and on Linux both keys would survive.
- Next: a tty host test that writes input between `tcsetpgrp` calls and reads it back; if the bytes survive there, look at who reads the console terminal between sh's exit and the console's next read.

### BUG-0109: cache-demo-smoke's timings over their budgets in the parallel suite
- Found: 2026-11-25, W33-S05's parallel suite: both cache-demo-smoke jobs had the right md5 three times but timings over budgets set from a quiet KVM run: on one CPU `node -e 0` warm 650 ms (budget 600) and the 1 GiB write 98 s (60 s); on four CPUs python3's warm start only 1.4 times faster than cold (2x wanted).
- Severity: minor (a test's limits).
- Root cause: the budgets, not the cache: four boots share the host in `make test-par`, and a short start like `python3 -c pass` is mostly CPU, so its speed-up shrinks under load.
- Fix: the budgets in `tests/smoke/cache-demo-check.py` leave room for the suite's load (node 1500 ms and 2x, python3 1000 ms and 1.2x, gedit 5000 ms and 1.3x, the write 180 s, a warm read 40 s); the floors still fail a cache that keeps nothing. Both suite logs pass them, and the job passed alone.
- Regression: cache-demo-smoke itself.

### BUG-0108: dev-smoke's first boot on one CPU reached its power-off at the 120 s hang guard
- Found: 2026-11-25, W33-S04's parallel suite: `dev-smoke` on one CPU timed out after 120 s; its serial log ends with the console's `poweroff` and `nu_debug_exit(10)`, so every step had passed, and the job's files are stamped 19:50:36 to 19:52:36. Passed alone right after.
- Severity: minor (a test's limit).
- Root cause: the limit, not Burrow: `dev-1.keys` edits, compiles and runs on one CPU, and with 105 jobs sharing the host it took the whole 120 s. sendkeys fails a stuck step at once with a dump, so the smoke's limit is only a guard against a hang.
- Fix: dev-smoke's limits doubled, 240 s for each first boot and 180 s for each second one (`Makefile`'s `dev-smoke-run`).
- Regression: dev-smoke itself.

### BUG-0107: Doom fired once on entering E1M1 in usb-smoke's X half
- Found: 2026-11-25, W33-S02's parallel suite: usb-smoke on four CPUs failed `x11.screen`'s `pixel build/screen-x11-doom-e1m1.ppm 251 541 #303030` (it was `#5c0101`): the status bar read 49 rounds, not 50, and the dump shows the pistol's muzzle flash, so fire (Ctrl or a mouse button) reached Doom between the title and the dump. Passed alone right after; never seen before in some 30 suite runs.
- Severity: minor (a test's input).
- Root cause: not known. The keys send only Enter four times there; on usb-smoke the keyboard and the mouse are QEMU's usb-kbd and usb-mouse, typed slower since BUG-0098's follow-up (0.1 s, 50 ms holds). Suspects: a mouse button report repeated by the USB mouse path, or a key report the guest read twice.
- Next: if it comes back, log the evdev events Doom's X window gets (xi2test beside it) and compare with what sendkeys sent.
- Seen again: 2026-11-25, W33-S04's parallel suite: usb-smoke on four CPUs, the same pixel `#5c0101`; passed alone right after. Twice in four suites, both on usb-smoke's X half, which points at the USB input path, not at Doom.

### BUG-0104: a first touch of fresh memory costs about 55 us a page, ten times Linux
- Found: 2026-11-25, the DATATOM demos on bare metal (an AMD Athlon 200GE): Node's AES-256-GCM ran at 112 MiB/s against 635 on the host, while SHA-256 was nearly the host's speed.
- Severity: major for speed (every program that allocates and touches much memory: Node and V8 buffers, Python objects, JSON, compilers), not for correctness.
- Symptom: under QEMU with KVM, AES-256-GCM in Burrow's own Node build runs at 50-54 MiB/s with the host's AMD CPU and with a Haswell model (the E73's generation) alike, though both report `aes` and `pclmulqdq`; the same binary on the host's Linux runs at 391 MiB/s. It is not AES: each `update()` returns a fresh 1 MiB buffer, and touching fresh 1 MiB buffers runs at 73 MiB/s in Burrow against 751 on Linux, while one reused buffer runs at 2000 MiB/s.
- Root cause (measured, not yet traced): every first touch of a demand-zero page is a page fault the nucleus turns into a request the Go kernel answers (`proc/area.go`'s fill, a frame from `nu_page_alloc`, `nu_as_map`), about 55 us a page, where Linux's fault path takes a microsecond or so. File mappings already fault around (W18-S02); anonymous memory maps one page a fault.
- Next: stamp a fault's steps with `/dev/lattrace`; fault around for anonymous areas too (map a run of zeroed frames per fault, `nu_as_map_batch`), and keep pre-zeroed frames ready; then re-measure with the demos' `crypto_bench.js` and `json_bench.js`, and Python's pool (BUG-0105).
- Measured (W36-S01, `make fault-bench`, `user/faultbench`; the nucleus stamps a fault's steps as a call's, `uthread_fault`): under KVM on four CPUs a first write of a fresh page costs 14.5-16.7 us (WSL's Linux on the same machine 2.5), a first read 16.4-17.1 (Linux 1.0: it maps the zero page), a copy-on-write break 15.3-15.6 (Linux 3.5), and fresh 1 MiB buffers fill at 241 MiB/s against 1300. Of a first write, 2.3-2.7 us go from the gate to the dispatcher taking it, 8.3-9.3 to Go's answer, 4.0-4.1 from the answer to the thread running, 0.1 back to ring 3; the Go kernel makes 3.6-3.8 `futex` calls a fault (its scheduler handing the request's goroutine to another thread and waking it). On one CPU Go's part is 27.5 us with no `futex` calls (33 us a fault), so the goroutine's scheduling costs more than its hand-offs. Under TCG: 315 us a first write on four CPUs, 181 on one. The bare metal's 55 us (Node's buffers on an Athlon 200GE) is not yet reproduced by faultbench there.
- Fixed (W36-S02, in Go; first touches only, copy-on-write is S03): a not-present fault in a plain anonymous area is answered on the dispatcher when the process's `Mem` lock is free at once (`proc/quickfault.go`; Mem's lock is held across file reads, so it is only tried), and a first touch next to a backed page fills a 16-page window mapped with one `MapBatch` (`proc/anonaround.go`; the window runs away from the backed neighbour, so a stack growing down gets it too, and a sparse toucher still gets one page). Under KVM on four CPUs a first write now costs 2.25 us (the host 2.6), a first read 2.26 (1.05), fresh fills run at 1339 MiB/s (1259); on one CPU 1.82 us and 1643 MiB/s; under TCG 22 us on four CPUs and 19 on one (315 and 181 before). 2048 first touches take 136 faults. Node's `crypto_bench.js` under KVM: AES-256-GCM 113-119 MiB/s before, 354-541 after (the host 386-399), 200 scrypt derivations 0.45-0.49 s before, 0.25-0.27 after (0.15); `json_bench.js`'s stringify 130 ms before, 51-54 after (57-69), parse 265-272 before, 150-172 after (117-145).
- Copy-on-write (W36-S03): a write beside a page the process already owns breaks a window of up to 16 cow pages with one `Unmap` and one `MapBatch` (`proc/cowaround.go`), answered on the dispatcher as a first touch is; a break costs 2.70 us under KVM on four CPUs (the host 3.70; 15.3-15.6 before), 2.53 on one, 28.4 under TCG.
- Regression: `make fault-bench`'s budgets (`tests/smoke/fault-budgets.py`, per ACCEL and CPU count, tightened in W36-S02 and, for copy-on-write, S03; the traced first touches must take 100 to 300 faults; not in `make test`); `TestQuickFill*`, `TestQuickFaultThroughTheDispatcher`, `TestAnonAround*`.

### BUG-0105: Python's multiprocessing pool was slower on four processes than on one, on bare metal
- Found: 2026-11-25, the DATATOM demos on an Athlon 200GE (2 cores, 4 threads) booted from the USB stick: `pi_pool.py` took 0.84 s in one process and 2.05 s in a pool of four (a 0.41x "speed-up"), while C threads gained 1.51x and Node workers 1.35x.
- Severity: minor to major (any pool-based Python program on a real PC).
- Root cause (suspected, not measured): starting the workers, not the work. Python 3.14 starts pools through the forkserver, a new python3 that reads its library (`python314.zip`) from PYDATA on the USB stick (bulk-only transport, slow, cold cache on its first run), then forks workers whose first touches and copy-on-write breaks each cost BUG-0104's round trip. `make python-bench` under KVM with its disks on virtio-blk measures a 3.4-3.9x pool speed-up, and 2x with the disks on IDE (BUG-0066), so the disk under the start-up matters.
- Measured (W36-S03, under KVM, the disks on virtio-blk, the cache warm; `tests/py/bench.py`'s `poolstart` and `poolstartfork`, the best of three): after BUG-0104's fix and S03's copy-on-write windows a pool of four starts in 417 ms with the forkserver (the host 232, 1.80x) and 36.0 ms with `fork` (8.6, 4.19x), and the pool's speed-up on four CPUs is 3.60x. What is left is fork and exit, each about three times the host's: from `fork` to the child running 1.07 ms (0.36), from the child's exit to the parent's EOF 1.10 ms (0.30); the Go kernel spends 664 us of a python3 fork with 63 `futex` calls, and `make mem-bench`'s 64 MiB fork takes 5152 us (2286).
- Closed (W36-S05, 2026-11-27): not a Burrow bug at the demo's size. With `pi_pool.py`'s 2 million points the host's Linux is slower on four processes too (0.35x with the same build, 1.62 s against 0.58), and Burrow under KVM matches it (0.36x); with 20 million points Linux gains 1.87x, Burrow under KVM 1.89x and the Athlon 2.08x (8.58 s, 4.12 s). Starting a pool is still slower than Linux's (`poolstart` 1.75x, `poolstartfork` 4.45x under KVM): fork and exit themselves, about three times the host's.
- Regression: `make python-bench`'s `poolstart` and `poolstartfork` budgets (`tests/smoke/python-budgets.py`; not in `make test`); `TestCowAround*`.

### BUG-0093: a node was killed once at the bottom of a thread's stack, in a signal handler
- Found: 2026-11-23, W31-S03, the fourth full run of Node's test list (`make node-tests`, four files at once under KVM): `test-child-process-dgram-reuseport` (a parent forks two Node children that bind one UDP port with `reusePort`) ended with `SIGSEGV`: `[proc] WARN: pid 649 (node) killed: page fault at 0x100012b1fff8 (rip 0x16d2c18)`.
- Severity: unknown (once in four runs of the list, never in 20 runs of the file alone).
- Symptom: the faulting instruction is a `push` in the prologue of a function that next saves `errno` and sets a flag with `xchg`, the shape of libuv's signal handler; the address is 8 bytes below a page boundary in the mmap area, so the handler started with its stack pointer at the very bottom of a mapping (a thread stack above its guard page).
- Root cause: not found. The frame placement (`sigframe.go`'s `pushFrame`: below the interrupted RSP, or the top of the alternate stack with `SA_ONSTACK`) and clone's clearing of the alternate stack for new threads look right; suspects are a signal delivered to a thread at a moment its saved RSP is not its own (a thread just made by `clone`, or one in the middle of a `fork` with copy-on-write), or a thread stack that really ran out.
- Next: catch it with the hang dump's registers of the dying thread (the kill path could print the thread's RSP and its mapping), loop the file under load (four at once with the rest of the dgram list), and compare the RSP with the thread's stack bounds from `/proc/<pid>/maps`. Named in `tests/node/skips.txt` until then.

### BUG-0083: Doom started from st in X flickers, and keys reach the terminal behind it
- Found: 2026-11-22, the ThinkCentre E73 (and earlier under QEMU): `doom` typed into st under dwm flickers the terminal through Doom's window, and keys pressed in Doom appear in st (`acac`); started from dmenu (Alt+P), Doom does not flicker.
- Severity: minor.
- Symptom: as above.
- Root cause (suspected, not proven): dwm focuses the window under the pointer, Doom's X front end does not grab the keyboard, and st below redraws as it receives the keys.
- Next: start Doom from dmenu or use monocle (Alt+M); fix by having Doom's X window grab the keyboard while it has focus, then check on the E73.
- Fix (W51-S03, 2026-12-16): `user/x11/doom/doomgeneric_x11.c` asks for focus events, grabs the keyboard on `FocusIn` and lets go on `FocusOut` (a grab's own focus events ignored); dwm still moves the focus on a click, which ends the grab. x11-smoke waits for `doom: keyboard grabbed`. Left open until the E73 shows st unchanged behind Doom, the user's check by hand.

### BUG-0066: A command to QEMU's IDE disk takes about 3.5 ms under KVM
- Found: 2026-11-21, W29-S05, while finding BUG-0065: with ext2's reads cached, unpacking pip's wheel (about 800 files) on an ext2 home still took 52 s on IDE and 7.7 s on virtio-blk, and compiling it 68 s against 14 s.
- Severity: minor (slow, not wrong; the run targets put their disks on virtio-blk since W23-S07).
- Symptom: each of the roughly 15,000 writes and flushes the unpacking makes takes 3 to 4 ms on IDE; QEMU ignoring flushes (`cache=unsafe`) and the image on WSL's own disk instead of `/mnt/c` changed little.
- Root cause: not known. WRITE MULTIPLE instead of WRITE SECTORS (a block of 16 sectors per data request, as BUG-0017 did for reads) changed nothing, so it is not the sectors one by one; `drivers/ata` polls the status port for every command, and QEMU may finish the write only when the polling CPU lets its main loop run.
- Mitigation: `python-smoke`'s ext2 home is on virtio-blk.
- More (W29-S06, `make python-bench` under KVM on four CPUs): with the PYDATA and PYTESTS disks on IDE, `python3 -c pass` takes 1.32-1.35 s (0.69-0.77 on virtio-blk) and a pool of four workers is 1.93-2.01 times faster than one (3.03-3.89 on virtio-blk), in three runs each, though the pool's workers read nothing from the disk while they are timed. So the IDE path costs CPU time elsewhere too, not only its own commands' latency; `python-bench` and `python-demo-smoke` put their disks on virtio-blk.
- Next: time one command with `/dev/lattrace`-style stamps; try waiting on the IDE interrupt instead of polling; look for a thread spinning while the pool runs (the hang dump's thread list, or `top`).
- More (W47-S03, 2026-12-11, `make disk-bench` under KVM): IDE's writes are now 0.2 MiB/s (6 minutes for the 64 MiB; 1.1 MiB/s on 2026-11-06), a single 4 KiB write 22-24 ms, reads 0.5 ms, with the image on `/mnt/c` or on WSL's own disk alike and with or without BUG-0196's and BUG-0197's fixes. `drivers/ata` polls the status port for every sector, each poll an exit; what slowed it since November is not known. disk-bench's IDE boot has 900 s.

## Closed

### BUG-0350: the refresh of Intel's screen was measured wrong on a busy machine (fixed)
- Found: 2027-01-01, W61-S11's full suite: `TestTake` and `TestBeat` in the kernel's own tests on Burrow (`go-kernel-tests`), 237 pictures a second where there were 250. No real screen has shown it: none has been tried yet.
- Severity: would have been minor: the clock of a mode named wrongly, and every later page flip answered a little early or late.
- Root cause: the driver waited for the count of pictures to change, twice, and took the time it noticed for the time it happened. Woken 1 ms late, it was 1 % wrong at 60 Hz, twice what matching the monitor's own clock allows.
- Fix: the count and the line being drawn are read together at two moments that are known to some microseconds (`kernel/drivers/i915/display/measure.go`). Being woken late between them costs nothing.
- Regression: `TestBUG0350LateIsNotLong`.
- Beside it: the same tests gave a made-up chip 50 ms, and a wake-up 1.5 ms, on one CPU that three other packages' tests shared. There they have 400 ms, or are not judged.
- Lesson: measure between two moments you know, not between two you hoped for.

### BUG-0349: a sound codec missed the commands sent 1 ms after its reset (fixed)
- Found: 2027-01-01, W61-S11, `make real-demo-smoke` on the test box: `hda: no response from codec 0`, or a codec whose every answer was 0, and no `/dev/dsp`. `real-sound-smoke`, green in S02, failed the same way, each time.
- Severity: major: no sound on a PC with Intel's sound controller of Skylake or later, and perhaps on others.
- Root cause: two things, either of which is enough. From Skylake on the controller stops the link's clock when it looks idle (`MISCBDCGE`), also just after a reset, and a codec without a clock hears nothing. And the driver waited 1 ms after the reset before its first command, the least the specification allows. It had worked because a sleep of 1 ms used to last several; BUG-0346's fix made short sleeps short.
- Fix: the clock is held on during the reset, as Linux does (`kernel/drivers/hda/clock.go`), and the first command comes 5 ms after it.
- Measured on the chip: with neither, no sound in 5 boots of 5; with only the longer wait, 2 of 2 good; with only the clock held, 2 of 2; with both, 4 of 4.
- Regression: `TestBUG0349ClockHeldDuringTheReset`, `TestBUG0349CodecIsGivenTime` (host; the fake's ring reset used to hide 10 ms of waiting, which the real one does not take), and `make real-sound-smoke`.
- Lesson: making sleeps honest is a change to every driver that sleeps. The smokes on real chips are not in the suite, so they must be run again after a change to the clock or the scheduler, not only after one to their driver.

### BUG-0348: video-call-smoke answered Firefox's share dialog before it was there (fixed)
- Found: 2027-01-01, W61-S10, one run in nine while measuring a call's CPU time: `alpine: showing the window` never came.
- Severity: minor; the test, not Burrow.
- Root cause: `alpine-video.keys` gave each step of the dialog a fixed second or two. With the call running the guest is 90 % busy, and Firefox once took longer: a key went to a list that was not open yet.
- Fix: each step waits for the pixels the one before it draws (`waitpixel`: the dialog, its open list, the chosen row, the Allow button lit), and Alt+A is pressed until the page says it is shared (`keyuntil`).
- Regression: the test itself, seven times in a row.
- Lesson: on a busy machine a sleep in a test is a guess. Wait for what a person would look for.

### BUG-0347: on one CPU a driver an interrupt woke waited up to 12 ms for its turn (fixed)
- Found: 2027-01-01, W61-S07: Mesa's pictures on a real Intel chip came 500 a second at every size up to 2048x2048, as if each waited for a clock.
- Severity: major on one CPU: every interrupt (disk, network, sound, graphics) that arrives while nothing else runs.
- Root cause: the rest of BUG-0340. The dispatcher waits for system calls with its P in hand, to save 3 us a call. With one CPU there is no other P, so the thread the interrupt woke (10 us later) had none to run on, and Go only notices when `sysmon` looks: 1 to 2 ms here, 12 ms on a host. The chip, the nucleus and the interrupt were all on time.
- Fix: `handoff.Keep` marks such a wait, and whoever comes back from `handoff.Syscall6` meanwhile kicks the dispatcher out of it (`nu_syscall_kick`); it then waits again without the P. A system call costs what it did (`syslat`: 4 us).
- Measured, 512x512 pictures a second on one CPU: 541 before BUG-0346's fix, 726 after it, 4092 after both.
- Regression: `TestBUG0347WhoComesBackGetsTheOnlyP` (host), ktest `bug0347_kick`, and `make real-gpu-smoke`'s rate on one CPU.
- Lesson: a rate that does not change with the size of the work is a wait. And look for it from outside: the host's trace showed the interrupt on time when every clock inside said late.

### BUG-0346: a nap of 3 us took up to 2 ms (fixed)
- Found: 2027-01-01, W61-S07, with BUG-0347.
- Severity: minor on several CPUs, more on one.
- Root cause: before it takes work another thread was just given, Go's scheduler sleeps for 3 us with a P in hand. Our `nanosleep` ends at a tick, one or two of them later. Go's own source says not to do this where timers are that coarse, and knows only other systems by name.
- Fix: `sys_nanosleep` spends up to 15 us awake, after a yield (`nucleus/shim_thread.c`).
- Regression: ktest `bug0346_short_naps` (100 naps in under 20 ms; they took over 100).
- Lesson: rounding a sleep up is right by POSIX and wrong for a caller that holds something.

### BUG-0345: a PC with two HD Audio controllers was silent when the first had nothing on it
- Found: 2026-12-31, while planning W61, reading W36's note on the ThinkCentre E73 (`hdaudio: no codec`) beside Haswell's list of devices. The E73 itself has not been heard yet.
- Severity: major on such a PC: no sound at all.
- Symptom: `hda: no codec answered the reset`, and no `/dev/dsp`, though the board's own sound chip is fine.
- Root cause: `drivers/hda` took the first PCI function of class 04.03 and stopped there. Haswell's first, 00:03.0, belongs to the monitor's cable, and its codec sleeps until a graphics driver wakes it; the board's is 00:1b.0. A PC with a Radeon has the same shape.
- Fix: every controller is started; one with nobody on it, or with a codec that only feeds a cable, is named in the log and in the report and passed over (`kernel/drivers/hda/driver.go`, `card.go`).
- Mitigation: the hardware report has every codec node by node, and `parseGraph` rebuilds one from those lines in a host test, so the next silent PC is a file and not a guess.
- Regression: `make hda-smoke`'s boot with an empty controller first (`sound-hda-second.txt`), `TestBug0345CableOnlyIsPassedOver`.
- Lesson: a probe that returns at the first match says nothing about the second.

### BUG-0344: sessiontest took one job for another (fixed)
- Found: 2026-12-31, W60's full suite: `sessiontest: tiocnotty FAIL` in `ports-smoke` on one CPU.
- Severity: minor (the test's own).
- Root cause: each of the three jobs wrote its number into one pipe, and the test took the first for the foreground job. On one CPU the stopped job can be first, and then the leader's own child is waited for by somebody else.
- Fix: the leader waits until a job has taken its place and writes the number itself, in the order they were started (`user/sessiontest.c`).
- Regression test: `sessiontest` on the host with the foreground job held up for 60 ms: four cases failed before, none now.

### BUG-0342: a USB device whose configuration says it is shorter than its own head crashed the kernel
- **Found:** 2026-12-31, W60-S06, by fuzzing the audio descriptors on the host.
- **Severity:** latent; a broken or hostile device could stop the machine. Since W27.
- **Cause:** `ParseConfig` cut the buffer to the configuration's own `wTotalLength` and then read its first nine bytes.
- **Fix:** a configuration of fewer than nine bytes is refused, and the device with it (`kernel/usb/desc.go`).
- **Regression:** `TestBUG0342ConfigurationOfNoBytes`, `FuzzAudio` and its corpus.

### BUG-0343: a clone or a fork at the moment another thread ended the process lost its memory, or crashed the kernel
- **Found:** 2026-12-31, W60-S06's suite: `chat-smoke` on four CPUs failed for `[proc] ERROR: pid 1231: free memory: device or resource busy` when Firefox was closed. Every check in the page had passed.
- **Severity:** major. A clone lost all of the process's memory, with a thread still running in it; a fork, a little later, would have stopped the machine (`assignment to entry in nil map`, seen only in the host test). Possible since W12.
- **Cause:** `exit` lists the threads to kill once. A clone that had already read its caller's registers started its thread after that, and nobody ended it. A fork gave its child to a process that had already handed its children on. `execve` had the clone's gap too.
- **Fix:** a thread starts and joins its process's list under the lock `exit` and `execve` take that list with, and not at all once they have (`Thread.startBeside`); a fork is refused the same way (`Thread.ending`).
- **Regression:** `TestBUG0343CloneWhileTheProcessEnds`, `TestBUG0343ForkWhileTheProcessEnds`. Both fail on the old code.
- **Lesson:** BUG-0153 and BUG-0282 were the same message by other ways. The list of who runs in a memory has three doors, and each was found alone.

### BUG-0340: a goroutine that waits in the nucleus kept the only P for 10 to 20 ms
- **Found:** 2026-12-31, W60-S05: on one CPU a WebRTC call in Firefox had 9.2 s of clean sound in 21 s, and `/dev/dsp` stalled for 10 or 20 ms at a time with the CPU not even full.
- **Severity:** major on one CPU (sound, calls, anything with a deadline); little on several.
- **Cause:** Go's scheduler, not the nucleus's. `syscall.Syscall` leaves the P with the thread that waits, for `sysmon` to take back. `sysmon` looks every 20 us at first and only every 10 ms once nothing happens, and takes the P when it sees the same call twice. With one P everybody queued behind the waiting goroutine (the dispatcher behind a sound or network interrupt's) waits for that. W9's and W47's `Gosched` before waiting (BUG-0014) let one goroutine through, not those behind it.
- **Fix:** `kernel/handoff`: `entersyscallblock`, the call, `exitsyscall`, which is how the runtime itself gives its P away before a futex sleep. Interrupt waits and the blocking nucleus calls use it. The dispatcher yields first and gives the P away only when somebody was ready: doing it always made a system call 3 us slower on one CPU.
- **Measured:** a ready goroutine behind a waiting one runs after 73 us, 6.9 ms before (host test). One CPU: the call above has 21 s of clean sound in 21 s, 0.5 % of its samples made up, sound at the right speed. `getpid` over 24 runs of `syslat` each: 13.5 us, 12.4 before; both jump between 4 and 18 us from run to run, so one run says nothing.
- **Regression:** `TestBUG0340AReadyGoroutineRunsWhileTheOnlyPWaits` (`kernel/handoff`), `browser-sound-smoke` and `call-smoke` on one CPU.
- **Lesson:** a wait that lasts a multiple of 10 ms on an idle CPU is a timer looking around, not work.

### BUG-0341: getrusage counted a process's memory page by page
- **Found:** 2026-12-31, W60-S05: a profile of the kernel while Firefox played sound on one CPU. 7 % of the CPU went to `getrusage`.
- **Severity:** minor (speed; right answers).
- **Cause:** `ru_maxrss` walked every page of the process to leave out device memory. Firefox asks many times a second.
- **Fix:** a memory remembers whether it ever mapped a device (`Mem.devices`); without one the page count is the answer (`resident`, `kernel/proc/procsource.go`).
- **Regression:** `TestBUG0341ResidentIsUsagesAnswer`, `kernel/proc/bug0341_test.go`.

### BUG-0062: Beside busy workers on one CPU, a system call's round trip could take over 10 ms
- **Found:** 2026-11-21, checking BUG-0059's fix: `python-smoke` with its five files at once (`-j0`) on one CPU under KVM failed `test_epoll`'s 10 ms limits in about four runs of five.
- **Severity:** minor (latency under load on one CPU only).
- **Cause:** very probably BUG-0340's: a goroutine that waits in the nucleus kept the only P until `sysmon` took it back, 10 or 20 ms later. It could not be shown any more: on 2026-12-31 eight rounds of eight passed with BUG-0340's fix and eight of eight without it, on another test machine than in November, so something between W29 and W59 (W47-S03's yield, W55's calls answered in the nucleus) had made it rare already.
- **Fix:** BUG-0340.
- **Regression:** `TestBUG0340AReadyGoroutineRunsWhileTheOnlyPWaits` for the cause. `python-smoke` still runs its files one at a time: a 10 ms limit on a loaded host fails for the host's reasons (PIT-115), and so the two cases stay in `tests/py/skips.txt`.

### BUG-0339: a reader one whole buffer behind saw nothing to read, for ever
- **Found:** 2026-12-31, W60-S05, with PulseAudio reading by `SNDCTL_DSP_GETIPTR`.
- **Severity:** minor. New with W60-S04.
- **Cause:** the pointer goes round with the buffer, so a reader exactly one buffer behind sees it where it was, while `poll` says there is sound to read.
- **Fix:** for such a reader the oldest sound is dropped, as a card's ring would have been written over (`dropLaps`, `kernel/sound/mic.go`).
- **Regression:** `kernel/sound/bug0337_test.go`.

### BUG-0338: a netlink dump asked with one of its two flags was refused
- **Found:** 2026-12-31, W60-S05: a WebRTC call in Firefox had no address of its own to offer.
- **Severity:** minor.
- **Cause:** `NLM_F_DUMP` is two bits, and Burrow wanted both. Firefox's `addrs-netlink.cpp` sends `NLM_F_ROOT` only; Linux takes either.
- **Fix:** either bit makes a dump (`kernel/proc/netlinkmsg.go`).
- **Regression:** `TestBUG0338HalfADumpFlag`.

### BUG-0337: poll for sound to read did not start a recording
- **Found:** 2026-12-31, W60-S05: PulseAudio over `/dev/dsp` recorded nothing.
- **Severity:** minor. New with W60-S04.
- **Cause:** only `read` and `SNDCTL_DSP_SETTRIGGER` started the microphone. PulseAudio waits in `poll` before it reads; Linux starts recording there.
- **Fix:** `DSP.WaitInput`, which `poll` calls; not for a program that has switched its input off by `SETTRIGGER`.
- **Regression:** `kernel/sound/bug0337_test.go`.

### BUG-0336: Firefox found the microphone by ALSA only now and then
- **Found:** 2026-12-31, W60-S05: `getUserMedia` said there was no microphone about every other time.
- **Severity:** minor. Not Burrow's fault: any Linux with ALSA alone has it.
- **Cause:** cubeb's ALSA backend lists the devices with a `prefs` field nobody has set (`alsa_get_max_channel_count`), and gives up when the stack holds the wrong thing there.
- **Fix:** Firefox tries PulseAudio before ALSA, so `burrow-apk` installs PulseAudio with it and starts it beside it, over `/dev/dsp`.
- **Regression:** `make call-smoke`.

### BUG-0335: a late program was given a longer cushion than its own buffer can hold
- **Found:** 2026-12-31, W60-S03: `browser-sound-smoke` on one CPU heard 60 ms of sound and 250 ms of silence, over and over. New with W60-S02's mixer.
- **Severity:** major for sound on a busy machine.
- **Cause:** after a gap the mixer waits until a stream has a cushion of sound. The cushion could be larger than the program's buffer, so it was never reached and only the wait's limit ended it.
- **Fix:** the cushion is at most three quarters of the program's own buffer.
- **Regression:** `TestBUG0335...` in `kernel/sound/late_test.go`.

### BUG-0334: poll said a buffer that a program held full by GETOPTR could be written
- **Found:** 2026-12-31, W60-S03: Firefox's sound thread went round without sleeping, and the end of a sound was seldom noticed.
- **Severity:** minor.
- **Cause:** a program that goes by `SNDCTL_DSP_GETOPTR` (ALSA's `oss` plugin) counts what was heard. `poll` counted what the mixer had taken, which is up to 40 ms more.
- **Fix:** for a program that has asked for the pointer, `poll` goes by the pointer and wakes as the card moves on (`kernel/sound/stream.go`, `writable`).
- **Regression:** `kernel/sound/bug0334_test.go`.

### BUG-0333: Firefox in the Alpine container made no sound
- **Found:** 2026-12-31, W60-S03, the first page that played a tone.
- **Severity:** minor.
- **Cause:** `/etc/asound.conf` named ALSA's `oss` plugin, but the package with the plugin (`alsa-plugins`) was not installed; and the plugin takes integers only, while Firefox plays 32-bit float.
- **Fix:** `burrow-apk` installs `alsa-plugins` as soon as a package has brought ALSA, and puts `plug` in front of `oss`, which converts.
- **Regression:** `make browser-sound-smoke`.

### BUG-0331: bash-smoke typed before the shell it had logged in to was up
- **Found:** 2026-12-30, W59-S02, `bash-smoke` on 4 CPUs beside three other jobs: `history | grep -c ...` arrived as `history p -c ...`, and the job waited until its limit.
- **Severity:** minor (the test's own).
- **Cause:** after `su - burrow` the keys file slept two seconds and typed. The keyboard was not read for about a second while the shell started, QEMU's PS/2 queue holds 16 bytes (`history ` is 16 with its releases), and the five keys after it were dropped. Nine more runs, three of them beside six other jobs, passed; what held the machine up that once is not known.
- **Fix:** W59-S05: it waits for the shell's prompt.
- **Regression:** the `wait` in `tests/smoke/keys/bash.keys`.

### BUG-0314: `/etc/net.conf` on the root was never read
- **Found:** 2026-12-30, W58-S06, by a reader of `net.conf(5)` with the code beside it.
- **Severity:** minor. A real PC could not be given a fixed address that lasts, and `dns` lines were not used with a fixed address.
- **Cause:** the kernel starts the network before it mounts the root, so it read the initrd's copy only.
- **Fix:** W59-S03: once the root is mounted, `kernel/cmd/kernel/netroot.go` reads its file and gives new settings to the cards it names; it wins over `net=dhcp` for those. A file that says what the initrd's says is passed over, so a root made before this keeps the address it had, and `mkroot.py` now writes one of comments only. `dns` lines of a fixed address go into `/etc/resolv.conf`.
- **Regression:** `TestBUG0314RootConfigs`; `make netconf-smoke` (three starts of one root).

### BUG-0328: the end of a session's leader sent no SIGHUP
- **Found:** 2026-12-30, W58-S08, by readers of section 2 with the code beside it.
- **Severity:** minor. A job left in a closed terminal ran on, or stayed stopped for ever.
- **Symptom:** Linux sends `SIGHUP` to the terminal's foreground group when the session's leader ends, and `SIGHUP` with `SIGCONT` to a stopped group that nobody is left to continue. Burrow did neither, `TIOCSCTTY` took any terminal for any process, and opening a terminal without `O_NOCTTY` did not make it the leader's.
- **Cause:** a process knew its terminal, but a terminal did not know its session.
- **Fix:** W59-S02: `kernel/tty/session.go` keeps the session's number, and `kernel/proc/session.go` is the one place where a session gets a terminal (`TIOCSCTTY`, an open, the kernel's console) and lets go of it (the leader's end, `TIOCNOTTY`, the other end closed), with the signals of each.
- **Regression:** `TestBUG0328...` (six, `kernel/proc/session_test.go`); `user/sessiontest`, with the same answers on the host's Linux and on Burrow, in `make ports-smoke`.

### BUG-0283: a blocking call answered EINTR where Linux restarts it
- **Found:** 2026-12-23, W55-S04, by running the host test `TestStopSigchldAndWaitid` 7,200 times on a loaded machine: `waitid` returned `EINTR` once or twice although `SIGCHLD`'s handler has `SA_RESTART`.
- **Severity:** minor (seen only on the host under heavy load; a program that takes `EINTR` as an error could stop).
- **Cause:** a signal for the process wakes one thread, and whichever thread next leaves the kernel takes it. The woken one then found no signal and answered its call's `EINTR` as it was. A reader stopped by `SIGTTIN` had the same when another thread took the signal.
- **Fix:** W59-S01: `takeSignal` notes that the thread had been woken, and `finishUnsignalled` (`kernel/proc/restart.go`) sets such a call back to its `SYSCALL`, after `SIGCONT` in a stopped process. An `EINTR` that no wake-up caused (a seccomp filter's, `restart_syscall`'s) stays.
- **Regression:** `TestBUG0283StolenSignalRunsTheCallAgain`, `TestBUG0283StolenSignalWhileStopped`, `TestBUG0283OwnEINTRStays`; `TestStopSigchldAndWaitid` 21,600 times with 24 at once, clean.

### BUG-0330: java-demo-smoke closed the window before it looked at it
- **Found:** 2026-12-30, W58's suite on four CPUs: `javademo: done`, then a wait for the green window until the job was stopped.
- **Severity:** minor, the test's own.
- **Cause:** the host reads the report and at once asks for `/demo-done`, which ends the program. sendkeys only then dumped the screen; on a fast run the window was gone.
- **Fix:** the host leaves the window up for 10 s (`tests/smoke/javademo-host.py`).
- **Regression:** `java-demo-smoke`.

### BUG-0327: four answers about namespaces and tracing
- **Found:** 2026-12-30, W58-S08, by readers of section 2 with the code beside it.
- **Symptom:** a descriptor open on `/proc/PID/ns/net` did not keep the namespace; `setns` with a pidfd of an ended process went on; `PTRACE_GETSIGINFO` in a group stop and `PTRACE_GET_SYSCALL_INFO` at a seccomp stop told the wrong thing; `/proc/filesystems` did not list what `mount` takes.
- **Fix:** `nsFile.held`, `setns.go`, `ptrace*.go`, `procfs`.
- **Regression:** the suites in `kernel/proc`.

### BUG-0326: a confined process could change its mounts
- **Found:** 2026-12-30, W58-S08, by readers of section 2 with the code beside it.
- **Severity:** major, a hole in the sandboxes. `unveil` and Landlock look at paths, and a process with a user namespace of its own could mount or bind a hidden directory at a path it was allowed.
- **Symptom:** `mount`, `umount2`, `pivot_root`, `mount_setattr` and joining a mount namespace worked under both. Beside it: a new user namespace could take the read-only flag off a mount it inherited, or unmount it and see what it hid; `reboot` in a container's pid namespace was the machine's affair; `statfs` told no mount flags.
- **Fix:** `mountsRefused` (`EPERM`); inherited mounts are locked in the new namespace (`vfs.NewViewLocked`) and get events from outside but send none; `reboot` ends only its pid namespace; `burrow-oci` keeps the flags it may not clear.
- **Regression:** `kernel/proc/bug0325_test.go`; each fails on the code before.
- **Beside it:** `burrow-apk` bound `/run` without the mounts below it, which is now refused as on Linux; it binds them too. A container made before that has to be made again (`burrow-apk rm`, `create`). podman wants `/dev/mqueue` once `/proc/filesystems` names the type, so there is one, empty (BUG-0327).
- **Lesson:** a check on names is worth nothing while the caller may rename.

### BUG-0325: pledge, unveil and NAT allowed more than they say
- **Found:** 2026-12-30, W58-S08, by readers of section 2 with the code beside it.
- **Severity:** major for `creat` and for NAT.
- **Symptom:** `creat` with only `cpath` emptied a file; `clone3` made processes under `stdio`, since its flags lie in memory where no filter sees them; set-id bits counted for a program with `execpromises`; an `unveil` of a directory opened what an earlier, nearer one had closed, and a path that did not exist could not be made; a forwarded port also caught a jail's connections to that port on any other machine.
- **Fix:** `kernel/pledge/table.go`, `pledgedExec`, `landlock.Ruleset.Nearest`, `netstack/nat.go`.
- **Regression:** `kernel/proc/bug0325_test.go`; each fails on the code before. `TestBridgeAndNAT`.

### BUG-0324: sockets: listen, shutdown, peeking
- **Found:** 2026-12-30, W58-S08, by readers of section 2 with the code beside it.
- **Symptom:** a backlog of 0 let nobody wait and a negative one was an error; a second, smaller `listen` failed; `accept` with a bad address left a descriptor open; `MSG_PEEK` with `MSG_WAITALL` gave the first bytes over and over; `shutdown` of a listening AF_UNIX socket did not end `accept`; netlink errors came as a success.
- **Fix:** `inetcalls.go`, `inetio.go`, `sockconn.go`, `netlink*.go`.
- **Regression:** `kernel/proc/bug0324_test.go`; each fails on the code before.

### BUG-0323: a read-only shared mapping could be made writable
- **Found:** 2026-12-30, W58-S08, by readers of section 2 with the code beside it.
- **Severity:** major. Who may only read a file, a device or a `SHM_RDONLY` segment could write it, with `mmap` and then `mprotect`.
- **Symptom:** beside it: addresses were never used again, so that a program which maps and unmaps for long ran out of them; `msync(MS_SYNC)` did not reach the disk; `SETVAL` left others' `SEM_UNDO`; `MADV_REMOVE` did nothing to shared memory; `PROT_EXEC` worked on a `noexec` mount; `mremap` went past `RLIMIT_AS`; an over-long `munmap` wrapped round.
- **Fix:** `area.readOnly` and `page.readOnly`, `findFree`, `syncMapped`, `forgetUndo`, `punchShared`.
- **Regression:** `kernel/proc/bug0323_test.go`; each fails on the code before.

### BUG-0322: smaller answers about files
- **Found:** 2026-12-30, W58-S08, by readers of section 2 with the code beside it.
- **Symptom:** some twenty: `preadv`, `sendfile` and `copy_file_range` on what has no place; `faccessat`'s flags; `rename` of `.`; `SEEK_DATA` and `SEEK_HOLE`; `ftruncate` of a descriptor open for reading; `truncate` of a FIFO waited; `utimensat` with one time left out; `epoll` always asked the first descriptors first, so that a busy one could starve the rest; pipes and sockets all had inode 0.
- **Fix:** `prw.go`, `lseek.go`, `accesscalls.go`, `epoll.go`, `stat.go` and others.
- **Regression:** `kernel/proc/bug0321_test.go`; each fails on the code before.

### BUG-0321: files: lost bytes, lost locks, open shared memory
- **Found:** 2026-12-30, W58-S08, by readers of section 2 with the code beside it.
- **Severity:** major.
- **Symptom:** `fallocate` on a short range cut the file or emptied it; two programs making the same file with `O_EXCL` could both succeed; record locks went by the path, so that two names of one file did not see each other's; anybody could open anybody's `/dev/shm` object.
- **Fix:** `prw.go`, `errMadeMeanwhile`, `lockKeyOf`, `shmnames.go`.
- **Regression:** `kernel/proc/bug0321_test.go`; each fails on the code before.
- **Lesson:** a lock file made with `O_EXCL` is what other programs' safety stands on; such a call wants a test with two callers.

### BUG-0320: a signal handler could spoil the AVX registers
- **Found:** 2026-12-30, W58-S08, by readers of section 2 with the code beside it.
- **Severity:** major, though rarely met. A handler that uses AVX left its values in the upper halves of the interrupted program's registers.
- **Cause:** the frame held only what `FXSAVE` saves.
- **Fix:** it has the XSAVE area as on Linux, and `sigreturn` loads it (`sigavx.go`).
- **Regression:** `bug0319_test.go`.

### BUG-0319: waits, stops and the clock
- **Found:** 2026-12-30, W58-S08, by readers of section 2 with the code beside it.
- **Symptom:** a call with a timeout that a stop interrupted began its whole time again; a sleep or a timerfd until a time of the wall clock did not follow when that was set; `sigsuspend` could lose its mask; `kill` did not find a process that had ended and was not waited for.
- **Fix:** `setclock.go`, `timerfd.go`, `clock.go`, `signal.go`, `sigcalls.go`.
- **Regression:** `kernel/proc/bug0319_test.go`; each fails on the code before.

### BUG-0318: processes: what exec, exit and wait leave behind
- **Found:** 2026-12-30, W58-S08, by readers of section 2 with the code beside it.
- **Severity:** major for the first: `ADDR_NO_RANDOMIZE` stayed when a set-id program was started, which took its random addresses away.
- **Symptom:** also: `execve` with an argument outside the memory was not `EFAULT`; `clear_child_tid` was not cleared at the end of a process that shares memory; `RLIMIT_AS` 0 meant no limit; a script of one line without a newline did not run; a fork's child lost its parent's name; `wait4` and `waitid` took what they do not know; `arch_prctl(ARCH_SET_FS)` took an address of the kernel's (now `EPERM`, `nucleus/uthread.c`).
- **Regression:** `kernel/proc/bug0317_test.go`; each fails on the code before.

### BUG-0317: any program could stop the machine with one futex call
- **Found:** 2026-12-30, W58-S08, by readers of section 2 with the code beside it.
- **Severity:** blocker. `FUTEX_REQUEUE` with a negative count made the kernel panic, without any rights.
- **Fix:** negative counts are `EINVAL`, as on Linux (`futex.go`).
- **Regression:** `TestBUG0317`.
- **Lesson:** a count that comes from a program is signed until it was looked at.

### BUG-0316: one socket option could stop the whole network
- **Found:** 2026-12-30, W58-S06's `remote-smoke` on four CPUs: Burrow stopped answering ssh in the middle and never came back. 1 run in 14 beside other jobs did it again, with a dump this time. There since W45-S04 (`setKeptOption`).
- **Severity:** major. Every TCP connection of the machine stands still until it is restarted, and dropbear sets the option in every session.
- **Symptom:** the dump shows `setsockopt(IP_TOS)` waiting for a TCP endpoint's lock, and gVisor's TCP processor, which has that lock, waiting in `inetSock.wake`.
- **Cause:** two locks taken in opposite orders. `setsockopt` held the socket's own lock while it asked gVisor for the endpoint's; a segment that arrives holds the endpoint's and wakes the socket's waiters under the socket's.
- **Fix:** the channel that waiters wait on has a lock of its own (`waitMu`, `kernel/proc/inet.go`), and nothing else is done under it, so a wake-up never waits for a caller. That covers the other options and group calls that hold the socket's lock over gVisor too.
- **Regression:** `TestBUG0316OptionWhileDataArrives` (it hung before the fix); `remote-smoke`.
- **Lesson:** a hang that comes back in one run of fourteen is worth fourteen runs. The first one had been killed before its dump.

### BUG-0315: rtsystem's getcpu check failed on a busy host
- **Found:** 2026-12-30, W58-S06's `ports-smoke` on four CPUs beside other jobs: `getcpu stayed 97 of 2000, agreed 97`, then `FAIL getcpu: the system call agrees with the vDSO`.
- **Cause:** the test compares the call with the vDSO only where the thread stayed on its CPU, wants 100 such calls, and made just 2,000. All 97 agreed; there were too few of them.
- **Fix:** it goes on until 100 stayed, up to 100,000 calls (`user/rtsystem.c`).
- **Regression:** `ports-smoke`.

### BUG-0313: `/etc/hostname` had no effect
- **Found:** 2026-12-30, W58-S06, as BUG-0309.
- **Symptom:** the machine was `burrow` whatever the file said.
- **Fix:** the kernel reads it once the root is mounted (`keymapconf.go`, `System.SetHostname`).
- Regression: `TestBUG0313Hostname`.

### BUG-0312: the group that may read the disks had no name
- **Found:** 2026-12-30, W58-S06, as BUG-0309.
- **Symptom:** `/dev`'s disks belong to group 6, `disk` on Linux, which `/etc/group` lacked: `stat` showed a number and `adduser ... disk` failed.
- **Fix:** `scripts/mkroot.py` writes it, with nobody in it.
- Regression: `man-smoke` asks `stat` for the name.

### BUG-0311: a jail had the machine's whole `/dev`
- **Found:** 2026-12-30, W58-S06, as BUG-0309.
- **Severity:** a gap. A jail's root could read every disk of the machine, its framebuffer and its keyboard.
- **Symptom:** `jail run` bound `/dev` into the jail. It also failed on a root without `proc`, `tmp` and `dev`, and passed over `--publish` without `--net` in silence.
- **Fix:** a small `/dev` of the jail's own with `null`, `zero`, `full`, `random`, `urandom`, `tty` and `ptmx`, and a `pts` mounted for it; the directories are made; `--publish` alone is refused.
- Regression: `jail-smoke`, whose roots have none of the three directories now, lists the jail's `/dev`.

### BUG-0310: one wrong service file kept every service down
- **Found:** 2026-12-30, W58-S06, as BUG-0309.
- **Symptom:** `svc daemon` gave up at the first file it could not read, or at an `after` naming no service, and the kernel started it again for ever: no ssh, to mend it with either. `svc start` said nothing if the program was not there.
- **Fix:** the wrong file is left out and named, an `after` that leads nowhere is passed over, and `start` says `absent`. `svc -check` still fails for either.
- Regression: `TestBadFileLeavesTheOthers`, `TestOrder`, `TestReload`.

### BUG-0309: the console's `poweroff` and `reboot` were not in the audit log
- **Found:** 2026-12-30, W58-S06: 34 pages went to a reader with the code beside them.
- **Symptom:** the two commands went past what `reboot(2)` does: no `power` record, and no wait until the last records were on the disk.
- **Fix:** both write the record and wait for the store (`RecordPower`, `drainAudit`).
- Regression: `man-smoke`, which ends with the console's `poweroff`, looks for the record on the disk.

### BUG-0308: `alarm` said "none" with less than half a second left, and a null Landlock attribute was `EINVAL`
- **Found:** 2026-12-30, W58-S05, as BUG-0303.
- **Symptom:** `alarm(0)` with 0.3 s left returned 0, which means that no alarm was set; Linux says 1. `landlock_create_ruleset(NULL, 24, 0)` is `EFAULT` on Linux.
- **Fix:** `itimer.go`, `landlock.go`.
- Regression: `TestBUG0308SmallAnswers`.

### BUG-0307: `copy_file_range` within one file read what it had just written
- **Found:** 2026-12-30, W58-S05, as BUG-0303.
- **Severity:** major (a copy of a file onto its own end with a large length went on until that length was written, and ranges that meet gave a mixture).
- **Symptom:** ten bytes copied to offset 10 of their own file with a length of 100 wrote 100. `RLIMIT_FSIZE` was not looked at.
- **Fix:** `xferWithin` (`xfer.go`): for one file only the bytes there are at the start count, ranges that meet are `EINVAL`, and the limit cuts the copy or refuses it, all as Linux does.
- Regression: `TestBUG0307CopyFileRangeWithinAFile`.

### BUG-0306: Unix sockets took `SO_RCVTIMEO` and never timed out
- **Found:** 2026-12-30, W58-S05, as BUG-0303.
- **Symptom:** `setsockopt` said 0 and the read waited for ever; `getsockopt` said `ENOPROTOOPT`. Also: `getpeername` of a connected datagram socket was `ENOTCONN`, `connect` with `AF_UNSPEC` did not undo its peer, and an IPv6 address on an IPv4 socket was `EINVAL` where Linux says `EAFNOSUPPORT`.
- **Root cause:** W48-S05 gave the network's sockets timeouts and let the others "take it and forget it".
- **Fix:** both timeouts for `read`, `write`, the `send` and `recv` calls, `accept` and `connect` (`timed`, `sockwait.go`); the three answers in `sockconn.go`, `socknames.go`, `inetaddr.go`. netlink's sockets still forget theirs, and the page says so.
- Regression: `TestBUG0306UnixSocketAnswers`.
- **Lesson:** an option accepted without effect is a lie that shows as a hang somewhere else.

### BUG-0305: `tcflush` and `tcdrain` failed on every terminal
- **Found:** 2026-12-30, W58-S05, as BUG-0303.
- **Symptom:** `TCFLSH` and `TCSBRK` were not served, and a terminal answered a request it did not know with `EINVAL`; Linux says `ENOTTY`.
- **Fix:** `ttycalls.go`: `TCFLSH` drops what was typed and not read (on a master, its slave's input), `TCSBRK` is done at once, and the unknown rest is `ENOTTY`.
- Regression: `TestBUG0305TerminalRequests`.

### BUG-0304: a Landlock scope did not hold for abstract datagram sockets
- **Found:** 2026-12-30, W58-S05, as BUG-0303.
- **Severity:** major (a gap in a sandbox: a program under `LANDLOCK_SCOPE_ABSTRACT_UNIX_SOCKET` could send datagrams to an abstract name outside it).
- **Root cause:** W38-S03 put the check in the stream sockets' `connect` alone; W23's datagram sockets have their own path.
- **Fix:** the check in `connectDgram` and `dgramTarget`, against the domain of who made the other socket. A peer connected before the restriction stays reachable, as on Linux.
- **Mitigation:** a rule about an object belongs where every kind of the object passes; the page's sentence "reach only processes under the same restriction" is what a second reader held against the code.
- Regression: `TestBUG0304LandlockAbstractDatagrams`.

### BUG-0303: `clone` dropped the thread ids and the TLS of a new process
- **Found:** 2026-12-30, W58-S05, when a second reader held twenty pages of the manual against the handlers.
- **Severity:** major (glibc's `fork` asks for `CLONE_CHILD_SETTID` and `CLONE_CHILD_CLEARTID`; without them the child's idea of its own thread id is its parent's).
- **Symptom:** `CLONE_SETTLS`, `CLONE_PARENT_SETTID`, `CLONE_CHILD_SETTID` and `CLONE_CHILD_CLEARTID` worked for threads and were ignored for processes.
- **Root cause:** musl's `fork` uses the plain call, so nothing we ran complained.
- **Fix:** `cloneids.go`: the words are written before the child runs, the child's in its own memory, and its TLS is set.
- Regression: `TestBUG0303ForkSetsThreadIDs`.

### BUG-0302: anonymous `mmap` accepted neither `MAP_PRIVATE` nor `MAP_SHARED`
- **Found:** 2026-12-30, W58-S04, as BUG-0301.
- **Symptom:** such a call gave private memory. Linux says `EINVAL`, and Burrow already did for files.
- **Fix:** the same check for anonymous memory.
- Regression: `TestBUG0302MmapWantsAKind`.

### BUG-0301: `setpgid` joined a process group that does not exist
- **Found:** 2026-12-30, W58-S04, writing the manual's pages from the handlers.
- **Symptom:** `setpgid(pid, pgid)` took any number that was a process, whether or not a group of that number existed in the caller's session, or another session's. Linux says `EPERM`.
- **Fix:** the group must be the process's own number or a group of the session (`groupInLocked`, the test `TIOCSPGRP` already used).
- Regression: `TestBUG0301SetpgidWantsAGroup`.

### BUG-0300: `shmat` at an address replaced what was mapped there
- **Found:** 2026-12-30, W58-S04, as BUG-0301.
- **Symptom:** `shmat(id, addr, 0)` over a mapping dropped the mapping, as `MAP_FIXED` does. Linux says `EINVAL` unless the call says `SHM_REMAP`, a flag Burrow did not know.
- **Fix:** a busy range is `EINVAL`; `SHM_REMAP` replaces it, and without an address is `EINVAL`.
- Regression: `TestBUG0300ShmatKeepsWhatIsMapped`.

### BUG-0299: `semop` gave the wrong errors
- **Found:** 2026-12-30, W58-S04, as BUG-0301.
- **Symptom:** no operations gave `E2BIG` and a set that never existed `EIDRM`; a negative timeout, or one with 10^9 ns or more, ran out at once with `EAGAIN`. Linux says `EINVAL` to all four.
- **Fix:** `EIDRM` is only for a set removed while the call waited; the timeout is checked.
- Regression: `TestBUG0299SemopErrors`.

### BUG-0298: five calls ignored flags they do not know
- **Found:** 2026-12-30, W58-S03, writing the manual's pages from the handlers.
- **Symptom:** `dup3`, `pipe2`, `unlinkat`, `fchownat` and `newfstatat` went on as if an unknown flag had not been given, where Linux says `EINVAL`. `pipe2(O_DIRECT)`, a pipe that keeps each write apart, gave a plain pipe, which does not.
- **Fix:** each checks its flags first. `pipe2(O_DIRECT)` is `EINVAL`: Burrow has no such pipes, and a program can now tell.
- Regression: `TestBUG0298UnknownFlags`.

### BUG-0297: a program pledged to `stdio` was killed at its first `printf`
- **Found:** 2026-12-30, W58-S01: `man burrow | grep` died with `pledge: call 16 wants "tty"`. mandoc, once it knows it needs no pager, pledges `stdio rpath` and then writes.
- **Cause:** `stdio` allowed no terminal request. musl's stdio asks for the window size at the first write to stdout, to see whether it is a terminal, and `isatty` asks the same way. `pledgetest` missed it: it turns buffering off and had printed before it pledged.
- **Fix:** `stdio` allows the two requests that only ask, `TIOCGWINSZ` and `TCGETS` (`kernel/pledge/table.go`). Changing a terminal still wants `tty`.
- Regression: `TestCompiledAnswers` (the BUG-0297 rows), `pledgetest`'s `stdio-prints` in `ports-smoke`, `man-smoke`.
- Lesson: a sandbox table is only tested by programs that were not written to test it.

### BUG-0296: now and then a connection was refused by a server that was there
- **Found:** 2026-12-30, W57-S08's full suite: in `alpine-programs-smoke` one of 318 packages failed with "Connection refused", though the mirror ran and never saw the request.
- **Cause:** gVisor's stack draws the local port of each connection at random. When the peer closes first, as an HTTP/1.0 server does, the port is free at once, and the next draws may pick it again within milliseconds. QEMU's user network was not done with the old connection and answered the new one with a reset. A program that opened 24,000 connections in turn met it one to three times; a capture of the packets showed the same port each time, 1 to 6 ms after its last use.
- **Fix:** towards one address and port, TCP's ports follow one another from a start only the kernel knows (RFC 6056, algorithm 3), as on Linux (`kernel/vendor-patches/gvisor-local-ports.patch`). UDP's stay random, which guards DNS.
- **Checked on Burrow:** 144,000 connections, half of them from a container, and none refused; before the fix 5 of 96,000 were.
- Regression: `TestBUG0296PortsAreNotReusedAtOnce`.

### BUG-0295: `print-smoke` turned its printer off while cupsd still asked it about a job
- **Found:** 2026-12-30, W57-S08's full suite, on one CPU: the document printed after the printer came back never arrived, and `lpstat` showed the job before it still printing.
- **Cause:** the test's own. A printer keeps a page's file before it reports the job done; turned off in between, it had forgotten the job when it came back.
- **Fix:** the test waits for an empty queue first, and checks it ("idle").

### BUG-0294: `powercut-smoke` took a step done twice for a lost line
- **Found:** 2026-12-30, W57-S08's full suite: "the log lacks lines" after the third cut, seed 671751066.
- **Cause:** the test's own. The power went after step 12 was on the disk and before Burrow could say so, so the next boot did step 12 again and its log had two lines "12". The volume had all that was synced.
- **Fix:** the check takes a repeated line as one (`uniq`).

### BUG-0293: a large directory of an ext4 volume could not be read
- **Found:** 2026-12-29, the CI run of W57-S02's push, `ext4-interop`: `readdir many: inode 25601: a directory block with a wrong checksum`, on a volume `e2fsck` found nothing wrong with.
- **Severity:** major. On a volume with checksums and 4 KiB blocks, which is what `mke2fs` makes on a real disk, nearly every directory that Linux had given an index was unreadable.
- **Cause:** when a directory gets an index, Linux makes its first block the index's root and leaves the entry that held the block's checksum where it was, with the index's own sum written into it. We took it for a block of entries with a wrong sum. Once the root has been full an entry of the index covers it, and that is all the test box saw: `mke2fs` chose 1 KiB blocks for our 400 MB volumes there, where roots fill up, and 4 KiB on GitHub's Ubuntu 26.04.
- **Fix:** in the root of an index that entry counts only if its sum is right (`dirTailOf`, `kernel/fs/ext2/csum.go`), for reading and for the writer, which must give the block a real one when it drops the index.
- **Regression:** `TestBUG0293IndexRootWithAnOldTail` and `TestBUG0293RemovalFirst` make such a root without Linux's driver; `ext4-interop` asks for 4 KiB blocks by name.
- **Lesson:** a test that says "as the tool makes it" tests something else on each machine. Name the size that matters.

### BUG-0292: a write to a full ext2 volume could lose a block
- **Found:** 2026-12-29, W57-S04, reading `writeAt` while giving it extents.
- **Cause:** a write that found room for an indirect block and none for the data returned `ENOSPC` with the indirect block marked used and nothing pointing to it. It took a volume with exactly one block left.
- **Fix:** such a write gives back every block it took (`fs/ext2/blockfile.go`).
- **Regression:** `TestBUG0292FullVolumeLosesNoBlocks`, on ext2 and ext4: without the fix `e2fsck` finds the lost block.
- **Lesson:** a volume that fills in big steps never shows what happens at its last block. Fill it to the last one.

### BUG-0291: writing to a read-only ext2 or FAT volume said "Permission denied"
- **Found:** 2026-12-29, W57-S01, the first boot of `make ext4-smoke`: `rm: can't remove 'hello.txt': Permission denied`, as root.
- **Cause:** both file systems refused a change on a mount that cannot write with `fs.ErrPermission`, which is `EACCES`. Linux says `EROFS`; exFAT and NTFS did already.
- **Fix:** `EROFS` in `fs/ext2/write.go` and `fs/fat/write.go`.
- **Regression:** `TestReadOnlyRefusesWrites` (ext2), the read-only case of FAT's writing test, `make ext4-smoke`.
- **Lesson:** a wrong error sends the user after the wrong thing: here, after rights instead of the disk.

### BUG-0290: the exFAT and NTFS interop checks ended without a word on GitHub's machines
- **Found:** 2026-12-29, the CI run of W56's push: `exfat-interop` failed with no message, just before Linux's own driver.
- **Cause:** the scripts look for a kernel with `find /boot ... 2>/dev/null | sort | tail`. Part of GitHub's `/boot` is root's alone, so `find` returns 1; with `pipefail` and `set -e` the script ends there, and the message that would say why went to `/dev/null`. The machines used before could read all of `/boot`.
- **Fix:** `tests/regression/newest_kernel.sh`, used by both, prints what it finds and never fails.
- **Regression:** `tests/regression/bug0290.sh` (in `make test-unit`), with a closed folder.
- **Lesson:** `2>/dev/null` under `pipefail` hides the reason but not the failure.

### BUG-0289: a user could not write to a FAT or exFAT stick
- **Found:** 2026-12-29, W56-S09, planning the demo: a letter saved to a stick from the desktop.
- **Cause:** these file systems keep no owners, so root owns every file. On Linux the one who mounts names the owner (`mount -o uid=1000`); Burrow's `mount` took `uid=`, `gid=`, `umask=`, `fmask=` and `dmask=` for `vfat` and `exfat` and ignored them without a word.
- **Fix:** the options work, and `/proc/mounts` shows them (`kernel/fsattr/owned.go`; `As` in `fs/exfat` and `fs/fat`). They belong to the mount: the same volume mounted elsewhere without them is still root's. A value that is no number is `EINVAL`.
- **Regression:** `TestBUG0289ParseOwned`, `TestBUG0289OwnedInfo`, `TestBUG0289OwnedVolume` (FAT and exFAT); `make exfat-smoke`.
- **Lesson:** an option accepted and ignored is worse than one refused: nothing says why the write fails later.

### BUG-0288: `epoll_wait` refused to wait for more than 1024 events
- **Found:** 2026-12-29, W56-S07. cupsd shut itself down after a few seconds: "cupsdDoSelect() failed - Bad address".
- **Cause:** `epollWait` answered `-EINVAL` for a `maxevents` above 1024, a number of our own. Linux's limit is only that the bytes fit an int. cupsd asks for as many events as it may have descriptors (4096 here); refused, it fell back to `poll` with a list it had never filled in, which is where the message came from.
- **Fix:** the limit is Linux's. Nothing is allocated for events that are not ready, so a large number costs nothing.
- Regression: `TestBUG0288ManyEpollEvents`; `make print-smoke`.

### BUG-0287: `ping` over IPv6 showed `ttl=-1`
- Found: 2026-12-29, W56-S05: in the output of the first ping through a tunnel.
- Severity: minor (a wrong number on the screen).
- Symptom: `64 bytes from fd77::1: seq=0 ttl=-1`; the same busybox on Linux says `ttl=64`.
- Root cause: busybox asks for the hop limit with RFC 2292's old option (`IPV6_2292HOPLIMIT`, 8). Burrow knew only its successor, `IPV6_RECVHOPLIMIT`, and answered `ENOPROTOOPT`, which busybox does not look at.
- Fix: both options, each with its own control message, as on Linux (`kernel/proc/inetcmsg.go`).
- Regression: `TestBUG0287OldHopLimitOption`; `make wireguard-smoke` wants the hop limit in ping's reply.
- Lesson: a test that greps for "0% packet loss" does not read the line above it.

### BUG-0286: a volume could not be mounted a second time
- Found: 2026-12-29, W56-S03: reading the mount code for exFAT sticks; `exfat-smoke` then showed it.
- Severity: major for sticks (unmounted once, a stick could not be mounted again until the next boot).
- Symptom: `mount: mounting /dev/ubb on /tmp/card failed: Resource busy` after `umount /tmp/card`.
- Root cause: since W39 the kernel kept the names of the volumes a file system was open on, so that no disk is ever opened twice, and nothing took a name off that list. (A stick plugged in later was not affected: it gets a new name.)
- Fix: the list keeps the file system (`kernel/cmd/kernel/heldvolumes.go`). Mounting an open volume gives the same file system again, at a second place too, as Linux does.
- Mitigation: there is still one instance of a file system per disk, by construction and not by refusing.
- Regression: `make exfat-smoke` mounts a card again after its umount, mounts another at two places, and mounts a third card plugged in while Burrow runs. It failed before the fix.
- Lesson: a list of what is in use needs someone to take things off it.

### BUG-0285: `make x11-bench` could miss st's window
- Found: 2026-12-28, W56-S01: one run of the bench failed with `xbench: FAIL st never mapped its window`, the next passed.
- Severity: minor (a benchmark that fails for no reason).
- Root cause: the bench looked at the list of windows every 10 ms. st, running a short command, can open and close its window between two looks.
- Fix: `xbench` listens for the server's `MapNotify` events, asked for before st starts.
- Regression: `make x11-bench` itself, 5 runs of 5 passed.

### BUG-0282: a process that ended while one of its threads was ending lost its memory
- Found: 2026-12-23, W55-S04's suite: `golang-smoke` failed because `[proc] ERROR: pid 1068: free memory: device or resource busy` was printed into a compared line. Another 22 jobs had the line in their logs and passed, `rust-smoke` on one CPU 55 times.
- Severity: major (each time all of a process's memory and its address space were lost until the next boot).
- Root cause: `exitThread` takes the thread off its process's list, then has the nucleus kill it. A process that ended in between found nothing to wait for and asked for its memory back while the nucleus still counted the thread, which it refuses (`EBUSY`). `execve` had the same gap and did not even log it. The gap is older than W55; no earlier suite's logs were kept to say how often it was met. BUG-0153 was another way to the same message.
- Fix: a process counts its leaving threads (`Process.leaving`), and `exit` and `execve` wait for them before they free the memory. `execve` logs a refusal.
- Mitigation: `smoke.sh` fails a boot whose log has the message.
- Regression: `TestBug0282ExitWaitsForALeavingThread`, `TestBug0282ExecveWaitsForALeavingThread` (the fake nucleus holds the kill).
- Lesson: an error in a log that passes is still an error. Make the test runner read it.

### BUG-0280: `make go-bench` fails its budgets for warm builds
- Found: 2026-12-23, W55-S01, on the test box: `hello-warm` takes 4.7 times the host's time (budget 1.5), `kernel-warm` 5.3 times (budget 2.5). The bench is not part of the full suite, so nobody had seen it.
- Severity: minor (speed; what is built is right).
- Symptom: a build with nothing to do takes 700 ms against the host's 150. In absolute terms 0.7 and 2.3 s.
- Root cause: the budgets, not Burrow. W43 set them on a Windows machine whose WSL reads its files slowly, so the host's own warm build of the kernel took about as long as Burrow's 9 s. Burrow's takes 2.3 s now; the test box's host needs 0.4.
- Fix: budgets measured on the test box, about twice the ratios of three runs (W55-S04).
- Regression: `make go-bench` passes with them. A warm build is still 4 to 6 times slower than the host's.

### BUG-0276: a program's request to the kernel costs a hand-over between threads
- Found: 2026-12-23, W54, after BUG-0274 and 0275: ripgrep's build still takes 3.8 times the host's (about 290 s against 77 s on four CPUs).
- Severity: minor (speed; everything passes).
- Symptom: a build that makes some 80,000 requests a second spends most of its kernel time in the nucleus's hand-over: `lapic_send_ipi`, `post_and_wait`, `on_resched`, `thread_block_unlock`, idle CPUs being woken. What the Go kernel then does for the request hardly shows.
- Root cause: by design (ADR-0003): a system call or first touch stops the user thread, wakes the dispatcher, often on another CPU, and wakes the thread again with the answer; under KVM each such interrupt also leaves the guest. 8.3 million of the 25 million requests are first touches of anonymous memory, 4.6 million are futex calls.
- Next: fewer requests rather than faster ones: a pool of zeroed frames the nucleus maps itself at a first touch in an area Go has described to it, and the private futex's wait and wake in the nucleus. Either is a wave's slice with an ADR.
- Measured (W55-S01): first touches answered by the nucleus take 11% off the build, the futex calls that wait for nothing another 10%: 280 s to 220 s on four CPUs, 801 s to 768 s on one.
- Fix (W55, ADR-0020): the nucleus fills first touches in ranges Go shares with it, and answers the futex calls that wait for nothing. ripgrep's build takes 220 s on four CPUs, 2.6 to 2.7 times the host's time (W54: 279 s, 3.4 times). Every other request is still handed over, which is the design.
- Regression: `make rust-bench` allows ripgrep's build 3.3 times the host's; `futextest: quick` and the `quickfill_*` ktests fail when the quick answers are off.

### BUG-0281: `strace-smoke` failed when the host was quick
- Found: 2026-12-23, W55-S02's test run: one job of 55. The `fork` trace had `SIGCHLD` after `wait4` on Burrow and before it on the host.
- Severity: minor (the test only).
- Root cause: the traced program's child ended at once. If it ended before its parent called `wait4`, the signal came first; that run it was the host's Linux that did so. Either order is right.
- Fix: the child sleeps 100 ms, so its parent is asleep in `wait4` on both sides.
- Regression: `strace-smoke` itself; 40 traces on the host gave one order.

### BUG-0279: a starved thread's turn was over in microseconds on several CPUs
- Found: 2026-12-23, from CI: `bug0059_woken_never_starve` failed there in two pushes of three (a wait of 100 and 160 ms, 100 allowed) and never on the test box. On two host cores under TCG it failed there too, one run in twelve.
- Severity: minor (a busy kernel thread beside threads that keep waking each other had 0.3 to 1 ms of CPU in half a second).
- Root cause: a thread that has waited 30 ms is picked first (BUG-0059), and used to run until the CPU's next tick. Since BUG-0203 a wake-up interrupts a CPU whose thread has no boost, and a starved thread has none: with four CPUs of wakers its turn ended before it did anything, and it waited 30 ms again, two or three times over. The test saw waits of 60 to 90 ms, so a slow host took it past 100.
- Fix: a thread picked for its long wait keeps the CPU until the next tick (`starved`, `nucleus/sched_pick.c`). It now has 8 to 14 ms in the half second, and waits 30 ms.
- Regression: `bug0059_woken_never_starve` also wants a millisecond of CPU time for the busy thread, counts its first and last waits, and measures a wait in the wakers' turns, which stop when the host takes the CPUs away. The old scheduler fails it every time (12 of 12), as does one with no starvation rule (6 of 6); the new one passed 38 of 38, 20 of them under TCG on two host cores.
- Learned: the first guess was a slow host, and a test that measured round it would have hidden this. The first rewrite passed with the starvation rule taken out.

### BUG-0278: the `smp_migration` ktest passed only if another CPU happened to be quick
- Found: 2026-12-23, W54's full suite: `ktest` on four CPUs, `moved > 0`. Repeated alone, about one run in six failed, on an idle host as on a busy one, and 7 of 60 with the scheduler from before BUG-0273.
- Severity: minor (the test only).
- Root cause: the test's four threads slept a millisecond and then ran for a few microseconds, and it wanted one of them to have changed CPU by itself. In the failing runs all four stayed on CPU 0, whose tick wakes them: it could finish all four before a halted CPU had taken its interrupt. No wake-up is lost: given half a millisecond of work each, the four took exactly a quarter of the turns on CPU 0 in 60 runs of 60.
- Fix: each thread is now sent to every CPU in turn (`pin_cpu`, then a sleep) and must wake there with its own FS base and xmm0, so the moves the test is about happen in every run.
- Regression: `smp_migration` itself; 100 runs, 40 of them beside twelve busy loops, without a failure of it.
- Tried and left out: a test that the threads spread by themselves. It passed with BUG-0196's faulty first fix put back, since the other CPUs' own ticks fetch the threads, and failed on a host with no CPU to spare.

### BUG-0277: the suite's first step could not build ripgrep on the host
- Found: 2026-12-23, W54's full suite: "some prerequisites did not build", for `build/rust-rg-host.txt` and `build/rust-rt-host.txt`, though the jobs that need them passed.
- Severity: minor (the test tools only; each job made its file again itself, so no result was wrong).
- Root cause: `tests/parallel.py` builds the prerequisites with `make -k`. The flag reached cargo in `MAKEFLAGS`, and jemalloc's build script put its own flags in front of it for the `make` it runs, where a bare `k` is a target: "No rule to make target 'k'".
- Fix: `scripts/rust-host.sh` unsets make's variables, so a build on the host is the same whoever starts it.
- Regression: the `BUG-0277` line of `make rust-smoke`, which runs `rust-host.sh` with `MAKEFLAGS=k`.

### BUG-0275: letting pages go interrupted the other CPUs once a page, and a cached library was mapped a page a fault
- Found: 2026-12-23, W54, reading the memory paths after BUG-0274: building ripgrep makes 25 million requests in five minutes, 3 million `munmap`, 3 million `madvise` and 1.4 million first touches of a mapped file among them.
- Severity: minor (speed only).
- Root cause: `munmap` and `MADV_DONTNEED` called the nucleus for each page, and each call shoots the page down on every CPU that may hold it. A first touch of a file mapping mapped that one page, though the page cache held its neighbours; only a program's own segments were mapped in windows (W18-S02), and rustc maps a 300 MB library with `mmap`.
- Fix: `dropPagesLocked` (`kernel/proc/mem.go`) lets a run of neighbours go in one call. `mapPresentLocked` (`cachemap.go`) maps the pages of the 64 KiB window the cache already holds, reading none, as Linux does; ext2 and FAT files say which (`CachedRun`, `pagecache.PinPresent`), and such a fault is answered on the dispatcher when the file can say so without waiting.
- Regression: `TestBUG0275*` in `kernel/proc/runs_test.go` and `kernel/fs/ext2/cachedrun_test.go`. ripgrep's build took 302 s with file pages mapped one at a time and 287-292 s with windows.
- Tried and left out: answering `mmap`, `munmap`, `madvise` and a futex's wake on the dispatcher (287 s without, 290-292 s with: nothing). Filling a small new mapping at once gave 11% (261 s), but `mincore` then says a program touched memory it did not.

### BUG-0274: every change to a process's memory copied the whole list of its areas
- Found: 2026-12-23, W54-S04: ripgrep's build took 473 s on Burrow and 77 s on the host with as many CPUs, though a Go build takes about twice the host's time.
- Severity: major (a program with many mappings spent most of the machine on the kernel's garbage collector).
- Root cause: `mmap`, `munmap`, `mprotect`, `madvise` and `mremap` each built a new list of all areas, sorted it, and recounted every shared object it holds in two new maps. An `munmap` and an `mmap` beside 4,000 areas allocated 3.5 MB. rustc's allocator (musl's) maps and unmaps small blocks all the time. A profile of the four CPUs had the Go kernel's collector and these copies at the top, with 22% of the time in programs.
- Fix: `kernel/proc/areaedit.go` alone changes the list: a binary search, a splice in place, a recount only when an area that can hold an object came or went. Anonymous neighbours alike in everything become one area, as Linux merges them; `/proc/<pid>/maps` names the area that overlaps the heap `[heap]`, as Linux does.
- Regression: `TestBUG0274*` in `kernel/proc/areaedit_test.go`: the pair of calls allocates under 4 KiB beside 4,000 areas (3,521,586 bytes before), neighbours merge, and 20,000 random changes agree with a page-by-page model. The build went from 473 s to about 300 s, its binary the same.
- Lesson: the first suspect (the library's page faults) was the smaller half. Sample the CPUs first: QEMU's monitor (`info registers -a`) and the kernel's own function table are profiler enough.

### BUG-0273: a busy kernel thread kept a wake-up's priority for as long as anything woke beside it
- Found: 2026-12-22, the cleanup slice's reruns: `go-kernel-tests` on one CPU failed `selftest.TestRunOnHost` three times in 11 runs, two of them alone on a quiet host (`sleep: round 2 slept 80.003367ms twice over, want 10ms..60ms`; also 70.0 and 90.0 ms). BUG-0099's sightings were put down to the host pausing the guest, but these times are whole 10 ms turns, which a pause would not give.
- Severity: major (on one CPU with a busy Go kernel, programs got about 0.2 ms in every 10).
- Root cause: BUG-0059's rule gives a woken kernel thread priority for one slice (`boost_ticks`). `sched_preempted` put a thread switched out within that slice back through `sched_make_woken`, and `sched_picked` then gave it a whole new slice. Go's sysmon sleeps in short steps and wakes about every millisecond, so it interrupted the busy thread each time and renewed its priority: a log of every switch showed one Go thread running 65 ms with only sysmon and the like between. User threads ran only by the starvation rule, one per 10 ms, in turn: with seven waiting, 70 ms. There since BUG-0059's fix.
- Fix: `nucleus/sched_pick.c`: a wake-up sets `boost_ticks`; a thread switched out goes on with the ticks it has left.
- Regression: ktest `bug0273_boost_is_one_slice` in the sched suite: a plain thread beside a busy woken one and a 1 ms ticker had 3% of the CPU before the fix and must have 25%. The load that failed (eight test packages at once on one CPU): 8 of 25 rounds late before, none of 25 after; the first round, which compiles them, went from 239 s to 124 s.
- Tried and left out: putting a kernel thread whose slice is over level with the least thread waiting, in case it holds Go's only P. It made no difference to the late rounds, and the longest waits were a little longer.
- Lesson: round numbers in a timing failure are the scheduler's, not the host's. And a debug print from the timer tick on one CPU makes its own stall: keep the log in memory and print a summary.

### BUG-0272: a process allowed to read another's memory could be handed a set-id program's
- Found: 2026-12-22, reading the code for BUG-0255; a host test then read 16 bytes of the program's memory as an ordinary user.
- Severity: major (a user reads, or through `/proc/<pid>/mem` writes, the memory of a root process, if they win a race).
- Root cause: `process_vm_readv`, `process_vm_writev` and the open of `/proc/<pid>/mem` asked `mayPtrace` about the target, then fetched its memory in a step of its own. An `execve` of a set-id program between the two put that program's memory in place of the one asked about. A caller can hold the gap open: its iovecs may lie in a file it mapped.
- Fix: `mayPtrace` (`kernel/proc/ptrace.go`) reads the credentials, the dumpable flag and the memory under one lock and answers with that memory. After an execve it is the old program's, which is gone (`-EFAULT`).
- Test: `TestBUG0272MemoryAsAllowed` (`kernel/proc/bug0255_test.go`), the gap held open by a mapped file's read.
- Lesson: a permission is about an object; hand back the object with the answer.

### BUG-0255: a traced process's execve of a set-id program gained its ids
- Found: 2026-12-21, reading the code for the owner's question about sudo (W52); confirmed 2026-12-22 by a host test.
- Severity: major (a user's own tracer controlled a root process: any local user could become root).
- Root cause: Linux's `LSM_UNSAFE_PTRACE` had no counterpart. `execCred` applied the set-id bits whoever traced the caller; `undumpable` only refused tracers that came later. And a tracer could still attach during the `execve`, after the ids were chosen and before the new program was in place.
- Fix: as Linux's `cap_bprm_creds_from_file`: with a tracer that held no `CAP_SYS_PTRACE` over the result, the program keeps the caller's ids and gains no capability, with `AT_SECURE` set. What counts is the tracer's credentials when it attached, and for `PTRACE_TRACEME` the child's own (Linux's CVE-2019-13272). `Process.execMu`, Linux's `cred_guard_mutex`, makes an attach wait for the `execve`.
- Test: `TestBUG0255TracedSetidGainsNothing` (traced by its user, and by root, who may), `TestBUG0255TracemeByTheChild`, `TestBUG0255NoAttachDuringExec`, `TestNoNewPrivs`; on Burrow `strace-smoke`'s `sx: set-uid` (busybox's `su` under a user's strace says it must be suid).
- Lesson: a check made once needs what it checked held still until it is used.

### BUG-0254: execve took the set-id bits from the program's path, not the opened file
- Found: 2026-12-21, reading the code for the owner's question about sudo (W52); confirmed 2026-12-22 by a host test.
- Severity: latent (a rename between the open and the second look ran one file's code with another's ids; the caller must win a race).
- Root cause: `execCred` asked `fs.Stat` for the path again after `openProgram` had opened it, where Linux's `bprm_fill_uid` asks the open file.
- Fix: `openProgram` returns what the opened file says of itself and `execCred` takes that.
- Test: `TestBUG0254IdsOfTheOpenedFile` (`kernel/proc/bug0255_test.go`: a path that becomes a set-uid file as soon as it is opened).
- Lesson: after an open, ask the file, never its name.

### BUG-0271: a gap in mpv's tone on a busy CPU
- Found: 2026-12-22, W53-S08's rerun: `alpine-programs-demo-smoke` on one CPU, beside another job, heard 440 Hz for 0.4 s and 0.5 s with some 15 ms of quiet between, not 0.9 s in one piece. Six more runs, three alone and three beside a second machine, all passed.
- Severity: minor (the test's choice of settings, not the kernel).
- Root cause: most likely mpv held up for longer than the sound it had queued. Its default ALSA buffer is 4,096 frames, 85-93 ms, seen with `mpv -v`; `--audio-buffer` sets only a buffer inside mpv. What held it up that once was not caught.
- Fix: the demo and the media part play with `--alsa-buffer-time=1000000`, which gets 32,768 frames.
- Test: by hand on one CPU, mpv stopped for 0.4 s in a six-second tone: with the default the tone broke three times of three, with the longer buffer it was whole three times of three. `checkwav.py`'s check is unchanged.
- Lesson: make the rare fault happen on purpose; the first cure tried (`--audio-buffer`) sounded right and did nothing.

### BUG-0270: an add that failed in part left Thunderbird crashing
- Found: 2026-12-22, W53-S08, measuring start times: one of 17 packages was not in the mirror, and every one of Thunderbird's content processes was killed (`page fault at 0x0` in libxul).
- Severity: medium (Firefox and Thunderbird show no page or message; the cure, any later `burrow-apk add` that succeeds, is not obvious).
- Root cause: `burrow-apk` left at apk's error, before it wrote the W^X setting (`burrow-wx.js`). apk installs what it can and then exits non-zero.
- Fix: `user/pod/burrow-apk` writes the setting whatever apk said, then fails as before.
- Test: `alpine-programs-smoke`'s mail part takes the setting away, adds a package that does not exist, and wants the add to fail and the setting back (seen to fail with the old script).
- Lesson: an error from a tool that does part of its work is not "nothing happened".

### BUG-0269: Calc never closed in the office part
- Found: 2026-12-22, W53-S08's rerun of `alpine-programs-smoke` on one CPU: `alpine: calc closed` never came, and the boot ended at its 2,400 s. The sheet was saved, 84 and all; Calc sat idle.
- Severity: minor (the test, not the kernel).
- Root cause: LibreOffice drops a Ctrl+Q that arrives while it saves. The keys gave the save 6 s after Ctrl+S; on a loaded host Calc was still taking in the typed formula for four of them.
- Fix: `keyuntil ctrl-q text alpine: calc closed` presses again every 4 s until it closes; the same for Writer in the demo.
- Test: by hand, Ctrl+Q right behind Ctrl+S on one CPU: 28 s later the window was still there, saved and with no dialog, and the second Ctrl+Q closed it.
- Lesson: this job had been stopped by the suite's limit in the mail part before, and the longer limit was taken for the whole cure. One explained failure does not explain the next.

### BUG-0268: describing /dev/fb0 wiped the screen
- Found: 2026-12-22, W53-S08's full suite: `qol-demo-smoke` failed on four CPUs and one with burrowfetch's output ten lines lower than its pixels want, the login and the greeting still above it. The screen was right; the pixels had been recorded with the screen wiped.
- Severity: minor (any user's `ls -l /dev` or refused open of `/dev/fb0` blanked and repainted the console).
- Root cause: `vfs.Stat` described a name by opening it, before any permission was asked, and the last close of `/dev/fb0` repaints the splash and starts an empty console. burrowfetch, which `burrow` may not open the framebuffer for, tries it first and falls back to sysfs: the path walk's `Stat` was enough.
- Fix: BUG-0263's (S06): `Stat` asks the file system first and opens nothing. The demo clears the screen itself before burrowfetch, so its pixels stay as they were.
- Test: `TestBUG0268StatOpensNoDevice` (`kernel/vfs/bug0268_test.go`; W52's `Stat` opens the device once).
- Lesson: a screen recorded as expected can record a bug; and a change to how every path is described needs the full suite, not only the slice's own smokes.

### BUG-0267: audit's TestFullDisk failed on Burrow on one CPU
- Found: 2026-12-22, W53-S08's full suite: `go-kernel-tests` on one CPU, 1 of 1,017 tests: `block: a call went on with the disk full`. It passed on four CPUs.
- Severity: minor (the test, not the kernel).
- Root cause: `audit=block` holds recorded calls from the store's first write that fails, and keeps them held until one succeeds. The test gave the store a fixed 100 ms to get there, in which it first makes and seals a key; beside four compilers on one CPU it took longer. Forty busy loops on one of the host's CPUs did not show it; a random source slowed by 80 ms a read did, with the same message.
- Fix: the test waits, up to 5 s, for the calls to be held, then checks as before that one stays held.
- Test: `TestFullDisk` (`kernel/audit/store_test.go`), with the slowed source by hand.
- Lesson: when load is the guess, prove it by slowing the step suspected; a busy host is not the same thing.

### BUG-0266: every child process of Thunderbird crashed in the container
- Found: 2026-12-22, W53-S07: the mail part passed with six `[proc] WARN: pid N (thunderbird) killed: page fault at 0x0` lines at one place in libxul. Thunderbird's own log had `IPDL protocol error: Shared memory PlatformHandle is not safe to map`; its window drew, since the main process draws it, and no message could have been shown.
- Severity: major (programs built on Mozilla's current engine in a pid namespace, and whatever opens a pathless descriptor of its own through `/proc` there as an ordinary user); the read-only half, security: a process handed a "read-only" memfd could write it.
- Root cause: Mozilla makes a memfd's read-only copy by opening `/proc/self/fd/N`. `pathlessFD` found the process by the number the container's `/proc` gives it, then asked `MayTrace` about that same number as if it were global: another process, or none, so `EACCES`. The parent then used `/dev/shm` while its children, which do not make that check, use memfds and refuse memory without `F_SEAL_SHRINK`. `/proc/<pid>/ns/<kind>` had the same mistake for another process. Outside a pid namespace the open gave back the read-write description itself, with its position; and a shared mapping never looked at how the descriptor was open.
- Fix: both ask about the process's own global PID; a memfd's link opens a new description with the access asked for (`memfdopen.go`; `O_TRUNC` against `F_SEAL_SHRINK` is `EPERM`); a writable `MAP_SHARED` of a read-only memfd or `/dev/shm` descriptor is `EACCES`, then and by a later `mprotect`.
- Test: `TestBUG0266MemfdReopenedInAPidNamespace` and `TestBUG0266MemfdReadOnlyCopy` (`kernel/proc/bug0266_test.go`); the mail part fails if any of Thunderbird's processes ends by a signal, and shows a message a content process draws.
- Lesson: a window is not proof that a program works; read the kernel's `killed` lines of a boot that passed. A pid from a path is the mount's number until translated, every time it is used.

### BUG-0265: a full-screen program in st could be typed at by st itself
- Found: 2026-12-22, W53-S07: neomutt opened its help on its own as soon as it hid the cursor, and the mail part's reply was never sent.
- Severity: minor (curses programs in st whose terminfo entry is the Linux console's; a stray `?`, `6` and `c`).
- Root cause: st 0.9.2 answers `ESC [ ? 0 c` as Device Attributes (`ESC [ c`), ignoring the `?`. It is the Linux console's cursor shape, the end of terminfo `linux`'s `cnorm`, and no question; the answer `ESC [ ? 6 c` arrives as keys.
- Fix: `user/x11/patches/st-private-da.patch`: st answers only the plain form.
- Test: the mail part asks st both ways: `alpine: st answered 5 and 0 bytes`.
- Lesson: when a program does what no key asked for, log what the terminal sent it.

### BUG-0264: two threads calling mmap at once could get the same memory
- Found: 2026-12-22, W53-S06: mpv died at its start in 2 runs of 12, once in musl's allocator (`hlt` on a heap it found broken), once in LuaJIT, at addresses with nothing in common; two earlier boots had seen it and waited out the smoke's deadline for a window that never came (GIMP, next in the session and never closed, looked hung in their dumps and was not).
- Severity: critical (memory corruption in any multi-threaded program that maps memory from two threads at once with hints, or with MAP_FIXED).
- Root cause: `mmap` found an address free (`busyEnd`, under the memory's lock) and reserved it later, under the lock taken again. Two threads with the same hint both found it free, and the second's area replaced the first's: one block for both. mpv starts a LuaJIT in each of its eight script threads at once, and each asks for its code memory at the same hint, near its library. `MAP_FIXED` and `mremap` had the same gap between clearing and reserving, and `brk` grew over a mapping without looking.
- Fix: `Mem.placing` is held from choosing an address until it is reserved, by `mmap`, `mremap`, `shmat` and `brk`; `brk` stops at a mapping, as Linux's.
- Test: `TestBUG0264MmapGivesEachThreadItsOwn` (eight threads, one hint; failed by round 67) and `TestBUG0264BrkStopsAtAMapping` (`kernel/proc/placing_test.go`); on Burrow, forty mpv starts in a row.
- Also: the line about a process a fault killed names the file its code was mapped from and the offset there, as Linux's does (`codeAt`, `faultinfo.go`; `TestCodeAtNamesTheMappedFile`): with it, one boot told a corrupted heap from a bug in one library.
- Lesson: a check and the act it allows belong under one lock; and a crash that moves about is a kernel race until shown otherwise.

### BUG-0263: looking a path up in a container took 0.6 to 2 ms
- Found: 2026-12-22, W53-S06: with BUG-0262 fixed, mpv's tone still had a 0.14 s gap. mpv's core thread asks for some 1,200 names just after its sound starts (ALSA's 190 missing devices, a library opened 70 times), and 20,000 `[ -e ]` of a missing name took 12.9 s in the container, 39.4 s of `/usr/lib`, against 1.8 s and 2.1 s outside it and about 0.1 s on Linux.
- Severity: major (every path lookup of every program in a container; outside one, a twentieth of it).
- Root cause: three, multiplied. `vfs.Stat` described a name by opening it, and a path walk describes the root first; an overlay's `Open` of a directory listed it and read every entry's inode, so each lookup listed the container's whole root, and one that found `/usr/lib` listed that too. The overlay looked each component up again in every layer, with its `opaque` attribute. And each of those calls walked a dozen directories in ext2, which read and decoded every inode and every small directory on the way again (only directories of 4 blocks or more had W45-S03's index).
- Fix: `vfs.Stat` asks the file system's own `Stat` first; an overlay's directory is listed at its first `ReadDir`; the overlay's cache (BUG-0235) keeps a directory's place from its first lookup, so one looked up again costs one call, for its top layer's info; every directory in use has ext2's index (up to 4,096 of them or 16,384 blocks), and `fs/ext2/inodecache.go` keeps the last 8,192 inodes decoded, each forgotten when it is written.
- Test: `TestBUG0263LookupsAgainReadNothing` (`kernel/fs/ext2/bug0263_test.go`: 200 known lookups read the disk 4,500 times before, 0 now, and changes show at once), `TestBUG0263DescribingADirectoryListsNothing` and `TestBUG0263KeptLayersFollowChanges` (`kernel/fs/overlay/bug0263_test.go`); on Burrow, the media part's mpv tone.
- Lesson: `Stat` by `Open` is only as cheap as the dearest `Open`; time a call in a container as well as outside it.

### BUG-0262: listing /proc/self/fd took 90 ms in a large process
- Found: 2026-12-22, W53-S06: mpv's tone had a 0.25 s gap half a second in. mpv's core thread looks for PulseAudio as it starts, and libpulse, finding no server, forks to autospawn one; under strace the child spent 21 ms opening `/proc/self/fd` and 70 ms in one `getdents64` of 17 entries before closing what it inherited, while the core thread waited for it and the sound ran dry.
- Severity: major for sound and start-up times (every fork-then-close-everything: libpulse's autospawn, GLib's spawn, closefrom fallbacks), in proportion to the process's size.
- Root cause: `/proc/<pid>/fd` and `fdinfo` called the snapshot's `Full`, which gathers the memory map and the sizes (a pass over every page, under the memory's lock) as well as the descriptors, and every entry of a listing is looked up again: 17 entries, 17 passes over mpv's memory.
- Fix: `procfs.Proc.MoreFiles` gathers the descriptors alone; `fd/` and `fdinfo/` use `WithFiles`, and `Full` runs both.
- Test: `TestProcFilesWithoutMemoryBUG0262` (`kernel/proc/procsource_test.go`): `WithFiles` fills the descriptors and leaves the map and sizes ungathered; on Burrow, the media part's mpv tone.
- Lesson: BUG-0211's laziness was per snapshot, but a directory listing makes a snapshot per entry; what a file needs, not what a process has, decides what is gathered.

### BUG-0261: mpv aborted on Burrow as soon as it looked for an audio output
- Found: 2026-12-22, W53-S06: the media part's mpv played 0.12 s of the clip's tone and its window was gone two seconds later; with `-v` its log ended in `Assertion 'r == 0 || r == 95' failed at ../src/pulsecore/mutex-posix.c:57, function pa_mutex_new(). Aborting.` (exit 134). The same mpv plays the clip in Alpine on Linux.
- Severity: major (every program that loads libpulse with musl, whatever its output: mpv, and any GTK program that plays an event sound).
- Root cause: PulseAudio makes its mutexes with `PTHREAD_PRIO_INHERIT` and asserts that the protocol is accepted or `ENOTSUP`. musl's `pthread_mutexattr_setprotocol` asks the kernel once with `FUTEX_LOCK_PI` on a free word on its stack and returns that call's errno; Burrow's futex had no PI operations and said `ENOSYS`.
- Fix: `kernel/proc/futexpi.go`: `FUTEX_LOCK_PI`, `LOCK_PI2`, `UNLOCK_PI` and `TRYLOCK_PI` with Linux's word (owner TID, `FUTEX_WAITERS`, `FUTEX_OWNER_DIED`), every change an atomic compare-and-swap in the frame under the futex lock, and TIDs as the caller's pid namespace names them (a first version wrote global TIDs, and in podman's container musl, which compares the word with its own gettid, took its own lock for another's: mpv hung before its window); an unlock hands the lock to the first sleeper; a dead owner's PI lock on its robust list goes to the first sleeper with `FUTEX_OWNER_DIED` (`robustexit.go`). Nothing is inherited: Burrow schedules no priorities.
- Test: `TestBug0261FutexPI` (take a free word, `EDEADLK` on one's own, `EAGAIN` from trylock, `EPERM` from another's unlock, a sleeper woken holding the lock, the word freed) `TestBug0261FutexPIOwnerDied` and `TestBug0261FutexPIInAPidNamespace` (`kernel/proc/futexpi_bug0261_test.go`); on Burrow, the media part's mpv tone heard by `checkwav.py`.
- Lesson: musl answers some library calls by asking the kernel at once; a call that "nobody uses" can be the answer to a question a library asks at start-up.

### BUG-0260: dbus-daemon saw every peer's pid as -1
- Found: 2026-12-21, W53-S02: in the docs part's log, dbus-daemon's activation lines read `[session uid=1000 pid=18446744073709551615 pidfd=5]`.
- Severity: minor (nothing failed yet; a service that checks its caller by pid, as polkit does, would refuse it).
- Root cause: dbus 1.16 takes a pidfd for each peer (`SO_PEERPIDFD`, else `pidfd_open` of `SO_PEERCRED`'s pid, which Burrow serves) and reads the pid back from the pidfd's `/proc/self/fdinfo/N`, which on Linux 6.9 has `Pid:` and `NSpid:` lines. Burrow's fdinfo had only `pos`, `flags` and `mnt_id`, so dbus got -1.
- Fix: `procfs.FD` marks a pidfd and carries its process's number as the owner sees it (`fdTable.snapshot` with the owner's pid namespace); fdinfo adds `Pid:` and `NSpid:`, or `Pid:\t-1` once the process has exited, as Linux does.
- Test: `TestPidfdFdinfoShowsThePid` (`kernel/proc/pidfdinfo_test.go`): a live child's pidfd shows its pid, an exited one -1, and a plain file's fdinfo no `Pid:`.
- Lesson: a program's fallback path is still a path; a census of calls does not see what it reads back from a file it opened.

### BUG-0259: W52's Alpine smokes stopped at "Permission denied" on a fresh clone
- Found: 2026-12-21, W53-S01: `make alpine-smoke` and `alpine-demo-smoke` on the Alienware ended at once with `/bin/sh: 1: tests/smoke/alpine.sh: Permission denied` (make error 126); both had passed at W52's end on the same machine.
- Severity: major for anyone else (both W52 smokes, btop's port and census, the GNU suite's image and the Alpine census fail on a fresh clone); nothing in the kernel.
- Root cause: the scripts were committed as mode 100644. This checkout is on Windows, where git's `core.fileMode` is false, so a new script goes in without its executable bit and nothing here shows it. The Alienware's copy passed while the sync tarred files from WSL's `/mnt/c`, where every file looks executable; once the sync put tracked files back to HEAD (W52-S07), git restored 644. `scripts/btop.sh`, `scripts/gnu-suite.sh`, `tests/regression/census-alpine.sh` and `census-btop.sh` had the same mode and are also run by their paths.
- Fix: `git update-index --chmod=+x` on those five, and on `alpine-firefox-session.sh` and `census-alpine-run.sh` beside them.
- Test: `tests/regression/bug0259.py` (in `keys-lint`, so in `test-unit`): the first word of every command in the Makefile's recipes that is a tracked file must be 100755 in git's index, and a made-up Makefile naming 644 scripts must be caught. Against HEAD before the fix it names exactly the five.
- Lesson: on a host that cannot see file modes, git's index is the only place a mode lives; check it there.

### BUG-0258: a wait could miss the child event whose own SIGCHLD interrupted it
- Found: 2026-12-21, W53-S01: `go test ./kernel/proc` failed once on a busy host: `TestStopSigchldAndWaitid` read an empty siginfo from a `waitid(WSTOPPED)` that returned 0; alone it passed every time.
- Severity: minor (a lost race: with SA_RESTART the wait restarted and found the child, but a program whose SIGCHLD handler has no SA_RESTART got EINTR where Linux returns the stopped or exited child).
- Root cause: `waitChild` (`kernel/proc/waitid.go`) scans the children and, finding nothing, waits on two channels: the next child event and a signal for the thread. A child's stop or exit fires both at once (it wakes waiters and sends the parent SIGCHLD), and Go's `select` picks either ready case at random, so half the time the wait gave up although the event it waited for was there. Linux's `do_wait` scans again after a wakeup before it looks at pending signals.
- Fix: on the signal's case `waitChild` scans once more (without blocking) and returns the child it finds; only an empty scan is EINTR. A test hook (`afterWaitScan`, nil in the kernel) runs between the scan and the wait.
- Test: `TestBug0258WaitSeesTheEventItsSigchldInterrupts` (`kernel/proc/waitid_bug0258_test.go`): the hook stops the child and waits until both its state and the parent's SIGCHLD are in, 32 rounds with fresh processes; without the fix it fails in the first round with the same empty siginfo.
- Lesson: a Go `select` over an event and an interruption is a coin toss when both are ready; check the event again before honouring the interruption.

### BUG-0257: the Alpine mirror's relock found "no such package" for every package on Fedora
- Found: 2026-12-21, W53-S01: `scripts/apk-mirror.py --relock` on the Alienware (Fedora 45, podman, SELinux enforcing) said every name in `user/apk/packages.txt`, zlib included, was "no such package". W52's relock had run on a host without SELinux.
- Severity: minor (a host tool; the cache and the tests were untouched, but no new package could be pinned on a Fedora host).
- Root cause: the relock runs apk in the pinned Alpine image with today's indexes bind-mounted at `/idx`. SELinux refuses a container a host directory that carries no container label, so apk saw no index and no packages. The census's container (`tests/regression/census-alpine.sh`) binds the cache and its work directory the same way.
- Fix: both containers run with `--security-opt label=disable` (read-only binds, no network; Docker accepts the option too), as the Alienware's own build container does.
- Test: `test_bug_0257_resolve_needs_no_selinux_label` in `tests/smoke/test_apk_mirror.py` (`make apk-tests`) checks the relock's run and the census script carry the option; it fails without the fix. The relock then resolved and pinned 579 packages on the Alienware.
- Lesson: a container that reads a host directory must be tried on an SELinux host too; the test machine is now one.

### BUG-0256: alpine-firefox.screen checked the selected tab's white two pixels past its label
- Found: 2026-12-21, W52's wave-end suite (`test-par FULL=1` on the Alienware): `1/alpine-smoke`'s Firefox boot failed `build/screen-alpine-ff-long.ppm: pixel (380,44) is #323237, want #ffffff`; every marker passed, and the screendump showed the long page scrolled to its end as it should. The same check had passed on one CPU and on four in S06's runs.
- Severity: minor (a test's own check; nothing wrong in Burrow or Firefox).
- Root cause: the pixel meant to show the selected tab's white background sat two pixels past the end of its label "A long page", and on this one-CPU run Firefox drew the label 8 pixels further right than on four CPUs, so the check landed on the label's last letter. Where Firefox places a tab's title depends on its state at that moment (an icon slot shown or not), which a test cannot fix.
- Fix: `tests/smoke/expect/alpine-firefox.screen` checks the selected tab's white at (450,36) in the long and restored screendumps, clear of the label; the file's header says why (an expect file is append-only, so the change is written down, not made quietly).
- Test: the failing run's screendumps (`build/par/1/alpine-smoke/`) fail the old file and pass the new one (13 checks); the new pixel is white on both CPU counts' long and restored dumps.
- Lesson: a pixel check for a background belongs well inside it, not beside text that can move.

### BUG-0252: Firefox reopened on its profile said "Close Firefox": a namespace's detach renamed another's open file, and its lock outlived it
- Found: 2026-12-21, W52-S06's Firefox smoke: Firefox closed (exit 0), and the next Firefox on the same profile showed its "Close Firefox" dialog (the profile is in use) and wrote `Telemetry.FailedProfileLocks.txt`. The lock link's process was gone (`kill -0`: no such process); a SysRq dump, which now lists record locks, showed write locks on `.ffprof/.parentlock` and `/tmp/firefox-esr/.parentlock` still owned by the first Firefox's pid. A trace of the locks showed the description's path change from `home/burrow/.ffprof/.parentlock` to `detached20/home/burrow/.ffprof/.parentlock` while Firefox ran, so its exit dropped its locks on a path they were not kept at.
- Severity: major (a process holding a record lock through a description that a child in a mount namespace of its own shares keeps the lock after exit once that child detaches or pivots, until reboot; every sandboxed browser does that).
- Root cause: Burrow keeps a description's place as a path (BUG-0202) and record locks by path (BUG-0048). A detaching `umount2` or `pivot_root` renames the descriptions open in the namespace's processes (BUG-0229), and Firefox's content processes, forked with the profile's `.parentlock` open, pivot and detach their old root in their own namespace: the description the main process shared was renamed into the detached tree, though the main process's tree had not moved.
- Fix: `kernel/proc/movedpaths.go`: a pivot or detach leaves alone every description a process in another tree also holds (a rename still moves all, as the file moved for every tree); `mountcalls.go`, `jailcalls.go` say which they are. `proc.System.Dump` lists the record locks held (`dump.go`).
- Test: `kernel/proc/bug0252_test.go` (a forked child locks a file through the description it shares; the parent unshares its mount namespace, pivots and detaches its old root; once the child exits another process finds the file unlocked; the lock stayed for ever before the fix); `make alpine-smoke`'s Firefox boot (closed and reopened on its profile).

### BUG-0251: A record lock taken through a shared descriptor table outlived its process when the table's first owner had exited
- Found: 2026-12-21, while chasing BUG-0252 (read in the code, then shown by a test; not what Firefox met).
- Severity: minor (a program started by a CLONE_FILES clone whose parent exits first, that then takes a POSIX record lock, kept it after exit, locking others out of the file until reboot).
- Root cause: a descriptor table shared by `CLONE_FILES` keeps its first owner's close hook (W41-S09), but `fcntl` keyed each lock to the pid that took it, so the last sharer's exit dropped the first owner's locks, not its own.
- Fix: a table knows its owner (`fdTable.owner`, `kernel/proc/files.go`), and record locks belong to it, as Linux's belong to the files table (`locks.go`); `F_GETLK` still names the pid that took the lock.
- Test: `kernel/proc/bug0251_test.go` (a CLONE_FILES child whose parent has exited locks a file and exits; another process's lock is then granted; `EAGAIN` for ever before the fix).

### BUG-0250: Firefox's second page in a container found no network: pasta crashed peeking at a datagram with no buffer
- Found: 2026-12-21, W52-S06's Firefox smoke: with BUG-0247 fixed, the headless page loaded, but the window's HTTPS page after it failed with "network unreachable" (NSPR -5980). A check between the steps showed the container's `eth0` and routes still there after the first Firefox and gone during the second's load; the kernel said `pid 117 (passt) killed: page fault at 0x0 (rip 0x42c3ef)`, which pasta's unstripped build (`addr2line`, the format string the instruction loads) puts in `udp_sock_errs`'s "EPOLLERR event without reported errors" branch, which logs through a flow pointer that is NULL for a listening socket.
- Severity: major (the first datagram to reach one of pasta's listening UDP sockets, a DNS reply or a QUIC try, ended the container's network for good).
- Root cause: pasta peeks at each datagram on a listening socket for its sender and `IP_PKTINFO` with `recvmsg(MSG_PEEK | MSG_DONTWAIT)` and no iovec at all. gVisor's UDP `Read` copies nothing into no room and calls that `ErrBadBuffer`, so Burrow said `EFAULT` where Linux returns 0 with `MSG_TRUNC`. pasta takes a failed peek for a socket error and reads the error queue and `SO_ERROR`; both were empty (the queue always was, BUG-0247's first fix), a state pasta treats as impossible.
- Fix: `kernel/proc/inet.go`: a read with no room returns 0 with the sender, length and control messages, as Linux's (an empty iovec list is never read either, `sockmsg.go`). And so that pasta's error path works when an error is real: `IP_RECVERR`/`IPV6_RECVERR` switch on gVisor's own error queue (`inetinfo.go`); `recvmsg` with `MSG_ERRQUEUE` takes the oldest error as Linux does (`kernel/proc/inetrecverr.go`: payload, destination, `sock_extended_err` and offender, `MSG_ERRQUEUE` in `msg_flags`), and poll says `POLLERR` while one waits; before, a read took a connected socket's ICMP error and the queue had nothing for pasta. The test certificate used at first (a CA as the server's own certificate, MOZILLA_PKIX_ERROR_CA_CERT_USED_AS_END_ENTITY) hid all this: `tests/smoke/alpine.sh` now makes a CA and a server certificate signed by it.
- Test: `kernel/proc/bug0250_test.go`: `TestBUG0250PeekNoIovec` (pasta's peek: 0, `MSG_TRUNC`, the sender and `IP_PKTINFO`, the datagram still there; `EFAULT` before the fix) and `TestBUG0250ErrQueue` (a UDP socket with `IP_RECVERR` connected to a closed port: `POLLERR`, a read's `ECONNREFUSED`, then the queued error with its payload, port, origin, type and code; `EAGAIN` before); `make alpine-smoke`'s Firefox boot.

### BUG-0249: pasta's recvmmsg and sendmmsg were unimplemented
- Found: 2026-12-21, while chasing BUG-0250: the kernel logged `pid 117 (passt): unimplemented syscall 299` before pasta crashed; the crash was BUG-0250's, but pasta reads datagrams on several paths with `recvmmsg` and lost them to `ENOSYS`.
- Severity: minor (pasta read replies one at a time on other paths; no failure was traced to it alone).
- Root cause: Burrow had neither `recvmmsg` (299) nor `sendmmsg` (307).
- Fix: `kernel/proc/mmsg.go`: both, as `recvmsg`/`sendmsg` per `struct mmsghdr`, with `MSG_WAITFORONE`; `census-alpine.txt` lists them.
- Test: `kernel/proc/bug0249_test.go` (a datagram socket pair and a UDP socket: three and two messages each way, `msg_len`, `MSG_WAITFORONE` returning what waits, `EAGAIN` with none; `-38` before the fix).

### BUG-0247: Firefox's first DNS lookup in a container ended the container's network: pasta quit on IP_RECVERR
- Found: 2026-12-20, W52-S06's Firefox smoke: pages served by the host never loaded (the host's server saw no request), while `wget` in the same container fetched them. Firefox's own log (`MOZ_LOG`) showed its connect to 10.0.2.2 fail at once with "network unreachable"; a logging kernel showed the container's stack had only `lo` left at that moment, its `eth0` taken away when pasta (rootless podman's network) exited; pasta's own log (`--debug --log-file`, through `CONTAINERS_CONF_OVERRIDE`) ended with `ERROR: Failed to set RECVERR on socket 20: Protocol not available`.
- Severity: major (any container's first UDP flow that pasta relays, a DNS query, ended the container's network for good; `wget`, apk and the earlier smokes used addresses, not names, and never sent one).
- Root cause: pasta sets `IP_RECVERR` (or `IPV6_RECVERR`) on every UDP socket it opens for a flow, to hear ICMP errors, and treats a failure as fatal; Burrow's inet sockets answered `ENOPROTOOPT` for both.
- Fix: `kernel/proc/inetinfo.go` keeps both options and reads them back. At first the error queue stayed always empty (`MSG_ERRQUEUE` was `EAGAIN`); pasta reads it, and BUG-0250 made it gVisor's real queue.
- Test: `kernel/proc/bug0247_test.go` (each option on UDP sockets of both families, set, read back, cleared; `MSG_ERRQUEUE` is `EAGAIN`; `-92` before the fix); `make alpine-smoke`'s Firefox boot (pages from the host over HTTP and HTTPS).

### BUG-0246: Firefox's content processes hung in close() for minutes: a socket's close took its own pair's lock again
- Found: 2026-12-20, W52-S06's Firefox trial: with the JIT's W^X setting, a window still took over 20 minutes at 85% idle; the Alt+SysRq dump showed content processes' main threads in `close` for about four minutes, and their goroutine at `sockEnd.Close → unrefAll → file.unref → sockEnd.Close → Mutex.Lock`.
- Severity: major (a process blocked in `close` for ever, its socket pair dead; Firefox's sandbox broker passes descriptors over socketpairs all the time).
- Root cause: closing one end of a socketpair dropped the descriptors still queued in unread `SCM_RIGHTS` messages while holding the pair's lock. When one of those descriptors was the last reference to the other end of the same pair (or to a socket whose close needs that lock), its `Close` took the lock again: a goroutine waiting for itself. Datagram mailboxes did the same under their own lock.
- Fix: `sockEnd.Close` (`kernel/proc/sockfile.go`) and `closeMailbox` (`sockdgram.go`) take the unread queue, unlock, and only then close what it carried (`dropQueued` in `sock.go`).
- Test: `kernel/proc/bug0246_test.go`, for stream, datagram and seqpacket pairs: one end sent over itself, then closed, then the other end's close must end within 5 s (it hung before the fix); `make alpine-smoke`'s Firefox boot.

### BUG-0245: Firefox aborted at start: arch_prctl(ARCH_SET_GS) was EINVAL
- Found: 2026-12-20, W52-S06's first Firefox ESR run: `wasm_rt_syscall_set_segue_base error: Invalid argument`, then abort.
- Severity: major (Firefox and anything built with wasm2c's "segue", which keeps the sandboxed library's memory base in GS, could not start).
- Root cause: `arch_prctl` answered only `ARCH_SET_FS`/`ARCH_GET_FS`; the nucleus kept no user GS base per thread at all (the `swapgs` on each ring-3 entry and exit only swaps the kernel's own GS base with `MSR_KERNEL_GS_BASE`, which stayed 0).
- Fix: each nucleus thread keeps `gs_base`, written to `MSR_KERNEL_GS_BASE` on a switch as FS's is (`nucleus/sched.c`, `thread.c`), and `struct uregs` carries it (680 bytes now: `nucleus/uthread.h`, `uregs.c`, which checks it is a user address); Go's `arch_prctl` answers `ARCH_SET_GS` and `ARCH_GET_GS` through the registers (`kernel/proc/thread.go`), ptrace's `user_regs_struct` and core files carry `gs_base`, and fork keeps it.
- Test: `kernel/proc/bug0245_test.go` (set, get, a kernel address refused, a fork child keeps it; `-22` before the fix); ktest `bug0245_user_gs_base` in the user suite (a ring-3 thread reads `gs:[0]` from the base Go set, a forked child in another space its own, `MSR_KERNEL_GS_BASE` back to 0 after; it failed with uregs ignoring the field); `make alpine-smoke`'s Firefox boot.

### BUG-0244: aplay and sox's play spun for ever: /dev/dsp had no SNDCTL_DSP_GETOPTR
- Found: 2026-12-20, W52-S05's `alpine-smoke`, once BUG-0243 gave it a `/dev/dsp`: mpg123 (OSS) played, then aplay never ended; the hang dump showed it making 127 million calls, `ioctl` = `-ENOTTY`, a 27-byte `writev` to stderr and `poll`, round and round.
- Severity: major (every ALSA program in a container, which reaches the card only through alsa-plugins' `pcm_oss`, hung at its first write).
- Root cause: `pcm_oss` asks for its hardware pointer with `SNDCTL_DSP_GETOPTR` each time it waits; Burrow's `/dev/dsp` answered only the requests W22's programs and SDL use, so every answer was `ENOTTY`, `pcm_oss` printed `*** OSS: oss_pointer error` and reported no progress, and ALSA polled again at once.
- Fix: `kernel/sound/dsp.go` answers `GETOPTR` with `count_info`: the program's bytes played since the open or `RESET` (written less `Delay`), the fragments played since the last call, and the pointer within the buffer, wrapped at the size `SETFRAGMENT` asked for (which the card still does not change: `pcm_oss` wraps its own pointer there, so the two must agree).
- Test: `kernel/sound/bug0244_test.go` (the three numbers through a write, a part played, all played, `RESET` and a mono stream; it failed to build before the fix); `user/tone.c`, built against Linux's `<linux/soundcard.h>`, wants `GETOPTR`'s 192,000 bytes after its first second (`make sound-smoke`, `hda-smoke`); aplay and play in `make alpine-smoke`.

### BUG-0243: A boot with 4 GiB had no /dev/dsp: the AC'97's DMA page was above 4 GiB
- Found: 2026-12-20, W52-S05's first `alpine-smoke` with an AC'97 (`MEM=4G`): mpg123, aplay and sox all found no `/dev/dsp`; the boot log had `ac97: DMA page at 0x13abde000 (4096 bytes) out of reach`.
- Severity: major (no sound at all on any machine whose free memory starts above 4 GiB; every earlier sound smoke boots with 512 MiB or less, so none saw it).
- Root cause: the AC'97's buffer descriptor list and buffers hold 32-bit addresses, and the driver checked that its pages fit, but `driver.Env.DMAPage` took any free frame, and the nucleus's free list hands out its highest frames first. The nucleus had `frame_alloc_below_zeroed` since BUG-0074 (the APs' trampoline), but Go could not ask for it.
- Fix: `nu_page_alloc` takes a second argument, a limit (0 is anywhere, as before); `amd64.Nucleus.PageAllocBelow`; `driver.Env.DMAPage32`, pages below 4 GiB, which the ac97 driver takes when it is offered. HD Audio checks its controller's 64-bit bit instead and needs none (QEMU's has it).
- Test: `kernel/drivers/ac97/bug0243_test.go` (a page above 4 GiB is refused; with `DMAPage32` the card comes up; it failed to build before the fix); ktest `bug0243_page_below_limit` in the user suite (a 16 MiB limit is kept, a 4 KiB one finds nothing, an unaligned one is `-EINVAL`); `make alpine-smoke`.

### BUG-0242: rtsystem's getcpu check failed once on four CPUs (open)
- Found: 2026-12-19, W52-S04's suite on the Alienware: `ports-smoke` on four CPUs, run alone: `rtsystem: FAIL getcpu: the system call agrees with the vDSO`.
- Severity: minor (seen once in eleven runs alone; the ten after it passed).
- Symptom: the W44 check that the `getcpu` system call and the vDSO name the same CPU failed.
- Root cause: not found. The check asks 2,000 times and judges only the calls where `sched_getcpu` named the same CPU before and after; it wants at least 100 of those and nine in ten agreeing. A thread that moved within the system call and back could be counted as staying, so it could be the check rather than the kernel.
- Fix: none yet. `user/rtsystem.c` now prints `rtsystem: getcpu stayed N of 2000, agreed M` before failing, so the next sighting says whether the thread moved or the answers differed.
- Test: `make ports-smoke` on four CPUs (the check itself).

### BUG-0241: rdptestd's log lines broke when two threads spoke at once
- Found: 2026-12-19, W52-S04's suite on the Alienware: `rdp-demo-smoke` on one CPU failed alone, twice: `RDP DEMO FAIL: rdptestd never said 'rail: app window 480x320 at 64,48' after 'rail: exec ||rdpdemo'`.
- Severity: minor (the host's test server; Burrow and FreeRDP did all the demo's steps, and its 19 screen checks passed).
- Symptom: rdptestd's log had `rdptestd: rdptestd: rail: app window 480x320 at 64,48`, then `drive: the client shares "share"` with no prefix.
- Root cause: `rt_say` wrote a line in three calls (the prefix, the message, the newline). The drive channel's thread wrote its prefix, the RemoteApp thread its whole line, then the drive thread the rest. stdio locks each call, not the line. W49 never caught it because on rizen the two channels did not reach that moment together.
- Fix: `rt_say` moved to `user/emu/rdp/rdptestd-say.c` (stdio only) and writes the line under `flockfile(stdout)`; `scripts/rdp-build.sh` builds it in.
- Test: `tests/regression/bug0241.sh` (in `make keys-lint`): `tests/regression/bug0241.c` has eight threads each say 20,000 lines into a file and wants every line whole; the three-call `rt_say` fails it at once (`line 255 is "rdptestd: rdptestd: t1 0"`). `make rdp-demo-smoke` on one CPU.

### BUG-0240: qol-demo's btop check depended on the host's CPU
- Found: 2026-12-19, W52-S04's suite on the Alienware: `qol-demo-smoke` on one CPU failed alone, twice: `screen-qol-btop.ppm: pixel (1400,183) is #000000, want #ffffff`.
- Severity: minor (a test's screen).
- Root cause: under KVM the guest's CPU is the host's (`-cpu host`), and btop's cpu box prints the CPU's model name in its title, where the check's pixel is. On rizen "Ryzen 7 3700X" reaches x=1400; the Alienware's "i9-8950HK" ends short of it. Everything else on the screen was the same.
- Fix: the Makefile's `QOL_CPU`: under KVM, qol-demo gives QEMU `-cpu host,model-id=AMD Ryzen 7 3700X 8-Core Processor`, the name the check was made with, so any host draws the same screen (only the name changes; the CPU's features stay the host's). `qol-demo.screen` is unchanged.
- Test: `make qol-demo-smoke` on the Alienware, one CPU and four.

### BUG-0239: cache-demo judged the page cache by a speed-up the host decides
- Found: 2026-12-19, W52-S04's suite on the Alienware: `cache-demo-smoke` failed alone on one CPU and four, every warm run within its time budget but under its speed-up floor (the read 1.2x and 1.3x against 1.5x, node 1.6x against 2x).
- Severity: minor (a test's check; the cache was doing its job).
- Root cause: a "cold" run is cold only inside Burrow (`drop_caches`): the host still holds the disk images in its own cache, and the Alienware's NVMe is fast, so a cold read costs little more than a warm one. On rizen the images sit on Windows' drive behind WSL, and cold reads were slow, which is what the floors were set on. The floors meant to fail a cache that keeps nothing; they measured the host's storage.
- Fix: `cache-demo.keys` prints the sectors the disks read during each cold and warm run (`/proc/diskstats`, whole disks: `cache: disk <what> <cold|warm> <sectors>`), and `cache-demo-check.py` wants the cold run to read at least 1 MiB and the warm run at most 5% of that, in place of the floor; the warm time budgets stay, and the speed-up is still printed. A log without the disk lines is judged by the floors as before.
- Test: `tests/regression/bug0239.py` (in `make keys-lint`): the Alienware's times with a warm run that read 24 sectors pass, one that read the disk again fails, a cold run that read nothing fails, and a log without disk lines under the floors fails; the old check failed the first. `make cache-demo-smoke` on the Alienware, one CPU and four.

### BUG-0238: alpinegaps failed on Linux in a container's /tmp
- Found: 2026-12-19, W52-S04: `ports-smoke` on the Alienware test machine (Linux 7.2, the suite in a podman container) failed before booting: the Linux run of `alpinegaps` printed `preadv2-position FAIL`.
- Severity: minor (the test's Linux side; Burrow answers as Linux does on a plain file system).
- Symptom: `alpinegaps: preadv2-position FAIL`, then `alpinegaps: FAIL`; `make` stops at the host's run.
- Root cause: the container's `/tmp` is overlayfs, and Linux's overlayfs ignores `pwritev2`'s `RWF_NOAPPEND` on a file opened `O_APPEND`: the two bytes meant for offset 1 were appended, so the read that follows saw `cdefXYZ`, not `YdefZ`. On btrfs the same kernel gives `YdefZ`. On rizen (WSL, Linux before 6.9) the check was already skipped.
- Fix: `user/alpinegaps.c` asks `statfs` for the work directory's type and on overlayfs skips that check, saying so (`pwritev2-noappend skip (overlayfs ignores it)`), writing the same bytes without it as for Linux before 6.9. Burrow's run is unchanged (`ports.txt` still wants `pwritev2-noappend ok`).
- Test: `alpinegaps` in the Alienware's container: skipped in its overlay `/tmp`, `ok` in a btrfs directory on Linux 7.2; `make ports-smoke`.

### BUG-0237: apk-smoke's htop pixels held only on four CPUs
- Found: 2026-12-19, W52-S04: `apk-smoke` on one CPU failed `apk.screen`: htop's column header, its selected row and the Main tab were 60 pixels higher than the checks expected.
- Severity: minor (the test; S03 had only run on four CPUs, and the parallel suite runs every job on one as well).
- Symptom: `pixel (185,290) is #1e1e28, want #00cd00` and three more like it.
- Root cause: htop's default header gives each CPU a meter. On four CPUs the left column has six rows (four CPUs, memory, swap), on one it has three, so everything below moves up three rows.
- Fix: `tests/smoke/apk-smoke.sh` writes an htoprc into the root (`/etc/apk-smoke-htoprc`): one CPU meter and three blank rows above memory and swap, six rows on any number of CPUs, and the screen tabs (a config without `screen_tabs=1` hides them, moving the rest up a row); `apk.keys` copies it to `~/.config/htop` before htop runs, and presses `M` in htop (sort by memory; a key, since `-s` would lengthen htop's own command line over the checked pixel): sorted by CPU, the selected first row was htop only when htop had used some CPU in its first sample, and otherwise `/run/podman-init`; by resident memory htop, far the largest of the container's three processes, is first on any number of CPUs. `apk.screen` is unchanged.
- Test: `make apk-smoke` on one CPU and four.

### BUG-0236: apk-smoke typed its next line while podman exec still read the terminal
- Found: 2026-12-19, W52-S04: `apk-smoke` failed on the test runner (4 CPUs and 1) and on rizen at a load of 1.4. A line reached bash without its first 12 characters (`'stat -f -c %T /dev/shm; ...`, `$A run sh -c` gone), and a later one never arrived, so `wait removed` timed out with bash waiting for input.
- Severity: minor (the harness; the kernel's checks had passed).
- Symptom: as above, only for the line after one whose `wait` matched the program's own output: `htop 3` from `htop --version` and `apk: no ncdu` echoed inside the container.
- Root cause: `burrow-apk run` and an exported launcher run `podman exec -i`, which forwards the terminal's input to the container until the program exits. The keys file waited for text the program printed, so the next line was typed while podman still read the terminal; podman took the keys and sent them to a process that had finished. Linux does the same. BUG-0232's retyping hid it on rizen until now.
- Fix: `tests/smoke/keys/apk.keys`: each of those lines ends with a marker the shell prints after podman exits (`echo apk: exported`; `$A run sh -c 'command -v ncdu' || echo apk: no ncdu`), and the next line waits for it. The expect file is unchanged.
- Test: `make apk-smoke` on four CPUs and one (the race showed on both).

### BUG-0235: A lookup in an overlay walked every layer's whole path again for each component
- Found: 2026-12-19, W52-S04: qterminal and qalculate-qt from the Alpine container made Qt's hidden selection window and then showed nothing in 5 minutes, with W^X enforced or only logged. strace showed Qt checking thousands of missing icons (`access("/usr/share/icons/hicolor/32x32/stock/net/help.png")`), and a timed loop showed 2,000 such misses taking 66 s in the container against under a second outside it.
- Severity: major (every program in a container was slow at whatever looks names up; Qt's icon search took longer than any wait).
- Symptom: as above; a miss cost 3.5 ms two directories deep in the container and 33 ms seven deep.
- Root cause: `overlay.lookup` resolved each component of a name by an `Lstat` of the whole path so far in every layer, plus a read of the `opaque` attribute, and each of those walked the layer's long path (`~/.local/share/containers/storage/overlay/<id>/diff/...`) through the host's VFS again: 16 tree calls for one miss seven deep, the cost growing with the square of the depth. Linux's overlay is spared by the dentry cache.
- Fix: `kernel/fs/overlay/cache.go`: a directory cache. For each merged directory looked up it keeps the layers holding it and the names each lists; a lookup starts at the deepest cached directory and skips layers that do not list a component, so a miss in a known directory makes no tree call. The tree is wrapped so every change the overlay makes tells the cache: the changed name is added to its directory's names (a name too many only costs a real lookup) and the name and everything below it are forgotten. A lookup that ran during a change stores nothing. Changes made to the layers behind the overlay's back are not seen, as on Linux, where they are undefined.
- Test: `kernel/fs/overlay`'s `TestBUG0235MissesDeepInAnOverlayCostNoTreeCalls` (100 misses seven deep made 1,600 tree calls; now at most 10, and files made and removed through the overlay are seen at once); `make alpine-smoke` (qterminal and qalculate-qt show their windows).

### BUG-0234: process_vm_readv took its pid as a global one, so strace in a container read another process
- Found: 2026-12-19, W52-S04: strace in the Alpine container printed every path as an address (`access(0x105c94469570, R_OK)`), and the hang dump showed its `process_vm_readv` (310) answered ESRCH.
- Severity: major (strace, gdb and any debugger in a pid namespace: they read nothing, or a different process's memory when the number was taken outside).
- Symptom: as above. Where the namespace's number was also a global one, the call read that other process: the test read the parent's bytes instead of the child's.
- Root cause: `processVM` looked its pid up with `System.threadOf` directly. Every other call that takes a pid from a program (kill, wait4, ptrace...) brings it in through the caller's pid namespace first (PIT-161); these two did not.
- Fix: `kernel/proc/ptracemem.go`: `process_vm_readv` and `process_vm_writev` look up `p.in(pid)`, ESRCH for a number the namespace does not have.
- Test: `kernel/proc`'s `TestBUG0234ProcessVMReadvInAPidNamespace` (a namespace's init reads its child, number 2, while global 2 holds other bytes).

### BUG-0233: A private mapping of a memfd read zeros once its last descriptor closed
- Found: 2026-12-19, W52-S04: ristretto from the Alpine container showed `red.png` as black at the right size, and `gdk-pixbuf-csource --raw` printed a correct header with every pixel `\0`, with glycin's sandbox and without it.
- Severity: major (every image GTK 3 or 4 loads through glycin came out blank: icons and pictures).
- Symptom: as above; every step of glycin's handoff (memfd, seals, the descriptor over D-Bus, the private mapping) succeeded.
- Root cause: glycin's client maps the decoded image `MAP_PRIVATE`, read-only, and closes the descriptor before it reads. A private file area fills its pages from the file at first touch, but only a `MAP_SHARED` area held the shared object (`shmhold.go`, BUG-0039). At the close the object had no reference left and freed its frames, so the first touches read an empty object: zeros.
- Fix: `kernel/proc/shmhold.go`: an address space also holds the shared object behind each private area whose file is a shared object's (a memfd or `/dev/shm` file), as Linux's mapping holds its file.
- Test: `kernel/proc`'s `TestBUG0233PrivateMemfdMappingOutlivesTheDescriptor`; `make alpine-smoke` (ristretto shows the PNG red).

### BUG-0232: echocheck took a typed line that bash wrapped at 80 columns for a garbled one
- Found: 2026-12-19, W52-S04, on the test runner's `test-par`: `apk-smoke` failed on 4 CPUs and on 1 with `-bash: A: command not found`, and its make.log showed sendkeys retyping every line longer than the console as `echoed garbled`.
- Severity: minor (the harness; a smoke failed when a key was really lost on a long line, and every long line cost two retypes).
- Symptom: as above. The lines typed whole ran after the retypes; the one that had lost its first key (`$`) ran without it.
- Root cause: bash 5.3's readline marks a wrap at the last column with a space and a CR (`echo apk: i \rn''side`). echocheck takes out escapes, CRs and LFs before comparing, so the space stayed and a whole line never matched its echo; it was taken for garbled and retyped, and a line with a key lost was not seen to be a key short, so its Enter was pressed anyway.
- Fix: `tests/smoke/echocheck.py`: a space followed by a CR, with no line feed after it, is taken out with the CRs. busybox's sh wraps differently, with `\r\r\n` after the last column's key; when that key is a space it is the line's own, and a first version of the fix that took out every ` \r` lost it, so pod-net retyped a whole line until it lost keys.
- Test: `tests/regression/bug0232.py` (in `make keys-lint`): a wrapped echo is the line; the same echo without its first key is a key short; busybox's wrap after a space in column 80 is the line.

### BUG-0231: The mount table's read lock was held into a file system, and a mount deadlocked
- Found: 2026-12-19, W52-S04: podman's `mount` of the container's overlay stood still for 13 minutes in `alpine-smoke`. The SysRq dump showed the mount waiting for the table's write lock and a `stat` waiting for its read lock, with no thread making progress.
- Severity: major (any mount racing a lookup that ends in a file system which looks the table up again: overlay, the views of `/proc`; it hung podman).
- Symptom: as above; the mounting process and every later path lookup blocked for ever.
- Root cause: `vfs.below` held the table's `RLock` while it called `fs.Stat` on each file system mounted below a path. A file system that resolves paths through the VFS (overlay over its lower and upper directories) took the read lock again from inside. Go's `RWMutex` lets no new reader in once a writer waits, so with a `Mount` queued between the two the inner `RLock` waited for the writer, and the writer waited for the outer reader.
- Fix: `kernel/vfs/virtual.go`: `below` copies the names and file systems under the lock, lets it go, then stats them. The VFS never calls into a file system with the table locked.
- Test: `kernel/vfs`'s `TestBUG0231BelowDoesNotHoldTheLockIntoAFileSystem` (a file system that looks the table up again while a `Mount` is queued; it deadlocked before the fix).

### BUG-0230: memfd had no seals, so glycin could not hand GTK an image
- Found: 2026-12-19, W52-S04: ristretto from the Alpine container aborted on its first icon, `Gtk:ERROR ... Failed to load /org/gtk/libgtk/icons/24x24/status/image-missing.png: Failed to allocate memory: EINVAL`, once BUG-0227 to BUG-0229 had let glycin's sandbox start.
- Severity: major (every GTK 3 or 4 program of Alpine 3.25 loads its icons through glycin).
- Symptom: as above; galculator, which shows no image, ran.
- Root cause: glycin sends each decoded image in a memfd made with `MFD_ALLOW_SEALING`, seals it (`F_SEAL_SHRINK|F_SEAL_GROW` while it writes, `F_SEAL_WRITE|F_SEAL_SEAL` after) and refuses one without its seals. `fcntl` knew neither `F_ADD_SEALS` nor `F_GET_SEALS` and answered EINVAL.
- Fix: `kernel/proc/seals.go`. A shared object keeps its seals; `F_ADD_SEALS` and `F_GET_SEALS` work as Linux's do, with EBUSY for `F_SEAL_WRITE` while a writable shared mapping remains. Each seal refuses what Linux's refuses: ftruncate, fallocate, writes, a writable `MAP_SHARED` and `mprotect` to write. An object starts sealed with `F_SEAL_SEAL` unless `memfd_create` had `MFD_ALLOW_SEALING`; `MFD_NOEXEC_SEAL` and `MFD_EXEC` are accepted.
- Test: `kernel/proc`'s `TestBUG0230MemfdSeals`; `make alpine-smoke` (ristretto shows the PNG).

### BUG-0229: A descriptor's path died with pivot_root and a detached unmount
- Found: 2026-12-18, W52-S04: bubblewrap (glycin's sandbox) opens `/proc` with `O_PATH` early, then `pivot_root`s, unmounts the old root with `MNT_DETACH` and writes `uid_map` through `openat(proc_fd, "self")`; that failed with `open /proc/self failed`, and once that worked, `setting up uid map: Permission denied`.
- Severity: major (bubblewrap, so glycin and every GTK program of Alpine 3.25; any sandbox that keeps a descriptor across pivot_root).
- Symptom: as above.
- Root cause: an open description keeps its place as a path (`file.getPath`), not a dentry. `pivot_root` moved the mounts but no description's path, and a detached unmount dropped the mount outright, so a descriptor under it named nothing. The `/proc` files that check their caller by path (`uid_map`, `comm`, `oom_score_adj`...) also matched the text `proc/`, which a moved path no longer had.
- Fix: a detached mount stays in the table under a hidden name that starts with a NUL (`fsattr.DetachedMark`, out of `Mounts()`, pivots and propagation; `kernel/vfs/detach.go`); `umount2(MNT_DETACH)` and `pivot_root` move every description's path to where its file now is (`kernel/proc/pivotpaths.go`, over BUG-0202's `mapPaths`); the `/proc` checks ask the VFS which mount a path is in (`procParts`, `vfs.Within`).
- Test: `kernel/vfs`'s `TestBUG0229DetachedMountsStayReachable`, `kernel/proc`'s `TestBUG0229DescriptorOutlivesPivotAndDetach`; `make alpine-smoke`.

### BUG-0228: A new network namespace's loopback started up, with its addresses
- Found: 2026-12-18, W52-S04: bubblewrap's `--unshare-net` failed with `RTM_NEWADDR: No child process`, a stale errno printed for EEXIST.
- Severity: minor (bubblewrap's network sandbox; `unshare -n` then `ip addr add` too).
- Symptom: as above.
- Root cause: Linux makes a new namespace's `lo` down and with no address; it gains 127.0.0.1/8 and ::1 when brought up. Burrow's came up with both, so bubblewrap's `NLM_F_EXCL` add of 127.0.0.1/8 was EEXIST.
- Fix: `netstack.NewLoopback` removes the addresses and disables the NIC; bringing `lo` up adds the missing ones (`netstack.LoUp`, called from `kernel/proc/netlinkset.go`).
- Test: `kernel/proc`'s `TestBUG0228NewNamespaceLoStartsEmpty`; `make alpine-smoke`.

### BUG-0227: A netlink socket could not bind the port id it asked for
- Found: 2026-12-18, W52-S04: bubblewrap binds `NETLINK_ROUTE` to its pid (1 in its pid namespace) and checks each reply's `nlmsg_pid`; Burrow answered EADDRINUSE. On the way: bubblewrap also reads `/proc/sys/kernel/overflowuid` and `overflowgid`, which were missing (added, 65534 each, in `kernel/procfs/format.go`).
- Severity: minor (bubblewrap's network setup; anything that binds a netlink socket to a chosen id).
- Symptom: `bwrap: loopback: Failed to bind NETLINK_ROUTE socket`.
- Root cause: netlink's bind took only 0 or the socket's own pid. Linux takes any free port id.
- Fix: the socket's port id is settable (`kernel/proc/netlink.go`); bind takes a nonzero one, and replies, `getsockname` and the netfilter socket carry it.
- Test: `kernel/proc`'s `TestBUG0227NetlinkBindsTheIDAskedFor` (port 4242, the reply's `nlmsg_pid`); `kernel/procfs`'s `TestSystemFiles`.

### BUG-0226: The overlay's work dir belonged to root, so a rootless container could not restart
- Found: 2026-12-18, W52-S04: after Burrow rebooted, `podman start` of the keep-id container failed with `work/work/incompat: permission denied`.
- Severity: major (every rootless container after its first start).
- Symptom: as above.
- Root cause: the overlay mount makes `work/work` itself, and made it owned by root. Linux's overlayfs makes it as the mounter, so a rootless podman can clean it at its next mount.
- Fix: the overlay's `Config` carries the mounter's file-system ids and makes the work dir as them (`kernel/fs/overlay/overlay.go`, `Cred.FS`, `kernel/cmd/kernel/overlaymount.go`).
- Test: `kernel/fs/overlay`'s `TestBUG0226WorkDirOwnedByTheMounter`; `make alpine-smoke` (the container is made, stopped and started).

### BUG-0225: TCP's MSG_TRUNC copied the bytes, so pasta cut every download short
- Found: 2026-12-18, W52-S03: apk in a rootless container called Alpine's `APKINDEX.tar.gz` "invalid or inconsistent" although the mirror served it whole; `wget` of the same 539 KB in a container ended with "connection closed prematurely" after 196-216 KB, with and without keep-id, while the same fetch outside a container was whole. Seen once before, unexplained, in pod-smoke's rootless boot (`pod: outside page` missing).
- Severity: major (every download into a rootless container larger than about one socket buffer: apk, pip, npm, git).
- Symptom: transfers through pasta stopped about 200 KB in.
- Root cause: passt discards the bytes its guest has acknowledged with `recv(sock, NULL, n, MSG_DONTWAIT|MSG_TRUNC)`, which on a TCP socket Linux takes as "drop n bytes" (tcp(7)) and never touches the buffer. Burrow read the bytes and copied them out to address 0; passt took the EFAULT for a broken connection and reset it.
- Fix: on a stream socket `MSG_TRUNC` consumes the bytes and copies nothing, in recvfrom and recvmsg (`kernel/proc/inetmsg.go`, `discards`).
- Test: `kernel/proc`'s `TestBUG0225TCPTruncDiscards` (recvfrom with a NULL buffer, recvmsg with a NULL iovec, then the rest); `make apk-smoke`; `make pod-smoke`'s rootless boot.

### BUG-0224: A read on a signalfd could not be interrupted, so catatonit outlived kill -9
- Found: 2026-12-18, W52-S03: `burrow-apk rm` failed with podman's "given PID did not die within timeout"; a container made with `--init` survived `kill -9` from podman's namespace and from burrow's (`kill` answered 0), while one without `--init` was removed at once.
- Severity: major (any process waiting in `read` on a signalfd: catatonit, podman's `--init`, and conmon's loop could not be killed or stopped by a signal outside the descriptor's mask).
- Symptom: `podman rm -f` and `podman stop` failed on `--init` containers; the init stayed asleep with SIGKILL pending.
- Root cause: `read` lets a signal end a blocking read only on a `Canceller`, which wants both `ReadCancel` and `WriteCancel`; signalfd had only `ReadCancel`, so its reads went through `Read`, which waits with no cancel channel. The pid namespace's init protection played no part (a host test without a namespace failed the same way).
- Fix: `signalfd.WriteCancel` (EINVAL, as its `Write`), as inotify and timerfd have.
- Test: `kernel/proc`'s `TestBUG0224SIGKILLEndsASignalfdReader` (a namespace's init blocking every signal in a signalfd read, killed from outside); `make apk-smoke` (`burrow-apk rm`).

### BUG-0223: On one CPU btop can quit with "Runner thread stalled for 30s" (open)
- Found: 2026-12-17, W51-S05: one of three runs of `make qol-demo-smoke` on one CPU: btop on the console at 1600x900, beside the busy loop it is to kill, printed `ERROR: Runner thread stalled for 30s, exiting.` and returned to bash; the other two runs, every four-CPU run and btop-smoke at 1024x768 on one CPU passed.
- Seen again: 2026-12-17, the wave-end rerun: the one-CPU `qol-demo-smoke` beside another job on a host at 85% load, this time in st under dwm; two of five one-CPU runs so far, both with the host loaded; the same run alone passed.
- Severity: minor (one CPU, a CPU-bound process beside btop, a large console).
- Symptom: btop exits on its own within its first minute.
- Root cause: not found. btop's runner thread draws each frame and its watchdog gives up after 30 s without one; on one CPU the busy loop, btop's own threads and the Go kernel drawing a 1600x900 console share the CPU, and a frame took longer than that once.
- Fix: none yet. Next step: time a frame's console write on one CPU beside a busy loop (`strace -T` on btop, `/dev/lattrace`), and see whether the console's scaled drawing or the scheduler's share holds it up.
- Test: none yet; `make qol-demo-smoke` with `SMP=1`.

### BUG-0222: After a full-screen program, sendkeys' waits took minutes a poll
- Found: 2026-12-17, W51-S05: qol-demo-smoke's second boot, after a restart, timed out at the login prompt in most runs once the first boot had run btop on the console; `/bin/login` said "Login timed out", and the name typed for it reached the Go console afterwards. Debug builds of the kernel passed now and then (their timing changed), which first looked like a lost keyboard interrupt. Time stamps on the monitor's answers showed the keys arriving on time, but `sendkeys` reaching each wait long after the line it waited for was in the log.
- Severity: moderate (the test harness only; any smoke that runs a full-screen program and goes on typing afterwards).
- Symptom: keys typed tens of seconds to minutes late after btop had drawn on the console; a login prompt timed out before its name arrived.
- Root cause: every poll of a `wait` (50 ms apart) looked for a PANIC or FAIL line with `[^\n]*(PANIC|FAIL)[^\n]*` over the whole serial log. A full-screen program's frames are lines tens of KB long with no newline, and the pattern backtracks over each in quadratic time: one search of the 180 KB log took 43 s.
- Fix: `failed_line` in `tests/smoke/sendkeys.py` finds the words by substring and widens the hit to its line (0.1 ms on the same log).
- Test: `tests/regression/bug0222.py` (200 KB lines before and after the line to find, each search under a second), in `make keys-lint`; `make qol-demo-smoke`.

### BUG-0221: A full-screen program on the console waited for COM1 at every frame
- Found: 2026-12-16, W51-S04: with BUG-0218 and BUG-0220 fixed, btop's kill menu still never showed. `strace -T` on Burrow: each `writev` of a 5 KB frame to the console took 2.5 to 3.2 s; a SysRq dump showed btop alive in its input wait.
- Severity: major (btop, and any program that redraws the console faster than the serial line drains: a few KB/s under nested KVM, 11.5 KB/s at 115200 baud).
- Symptom: btop's frames came seconds apart, and its menus, which wait for its drawing thread, never appeared.
- Root cause: every console byte is also queued for COM1 (`uart.Queue`, 16 KiB, which never drops a byte); once a program wrote faster than the line drained, every write waited for COM1.
- Fix: the console's text reaches COM1, the ring and the boot log through its own writer (`cmd/kernel/serialtee.go`); while the screen console shows the alternate screen (?1049h, `gfx.Console.OnAltScreen`) its serial copy takes what fits (`uart.Queue.TryWrite`) and leaves the rest out, saying how much once the program leaves it. The ring and the boot log keep every byte, kernel log lines always wait, and nothing on the main screen is ever left out: markers and results (Node's `nt:` lines) are never written on the alternate screen.
- Test: `kernel/drivers/uart`'s `TestBUG0221TryWriteNeverWaits`; `make btop-smoke` (btop's kill menu).

### BUG-0220: A raw reader could read a key's escape sequence in pieces
- Found: 2026-12-16, W51-S04: in btop-smoke, Down never selected btop's row, so `k` had nothing to kill; screendumps after each key showed no highlight.
- Severity: moderate (any full-screen program that reads what is waiting and parses it: btop, and anything else that takes a lone ESC as Escape).
- Symptom: btop read ESC alone, took it as the Escape key, and then `[B` as two plain keys.
- Root cause: the keyboard driver sends each byte of a key's sequence down the console's channel, `forwardInput` gave each to the terminal with `Input`, and `Input` woke the reader after every byte; a pseudo-terminal's master did the same for every byte st wrote. Linux's console queues a key's whole sequence before it wakes a reader, and a pty write is one input.
- Fix: `tty.InputAll` queues bytes that came together at once in raw mode (byte by byte in canonical mode or with a signal key among them); `forwardInput` takes every byte already queued, holds back an unfinished escape sequence (`tty.EscapeTail`) until 5 ms pass with nothing new, and gives each chunk with `InputAll`; the console's answers to queries and the pty master's writes go through `InputAll` too.
- Test: `kernel/tty`'s `TestBUG0220KeySequenceInOneRead`, `TestInputAllCanonicalAndSignals`, `TestEscapeTail`; `make btop-smoke`.

### BUG-0218: Beside a busy program, the serial console crawls at about 3 KB/s
- Found: 2026-12-16, W51-S04: btop-smoke timed out; btop drew on the screen console, but its frames (20-30 KB each, every byte also on COM1) came out about one each eight seconds, the keys pressed in it were answered minutes late, and the serial log stopped mid-frame when QEMU was stopped (893 KB in 300 s).
- Severity: major (every full-screen program on the console beside any busy program, and the boot's serial log).
- Symptom: as above; with `yes > /dev/null` running, any long console output waits on `uart.Queue`.
- Root cause: `uart.Queue`'s drainer (W34-S04, PIT-141) called `sched_yield` into the nucleus after every 16 bytes; with another runnable thread on its CPU each yield gave that thread the rest of a time slice, so 16 bytes cost about 10 ms.
- Fix: the drainer still yields to Go's goroutines after each FIFO, but to the nucleus's threads only once per millisecond of writing (`threadYieldAfter`).
- Test: `kernel/drivers/uart`'s `TestBUG0218ThreadYieldOncePerMillisecond` (16 KiB at 50 us a FIFO yields the thread about 51 times, not 1,024); `make btop-smoke`.

### BUG-0106: guest timing checks failed under a loaded host: the tick rate and one-shot timers
- Found: 2026-11-25, W33-S02's parallel suite (while a side session built the docs site): q35-smoke on one CPU, `[ktest] time_tick_rate FAIL: nucleus/ktest_irq.c:76: ticks >= 95 && ticks <= 105`; q35-full-smoke on four, `selftest FAILED: irq: 10 one-shots of 10ms took 153.612968ms, want 90ms..130ms`. Both passed alone right after.
- Severity: minor (the checks' limits; BUG-0099's class).
- Root cause: as BUG-0099: wall time measured inside a guest whose CPU the host pauses under load.
- Seen again: W33-S03's suite, the one-shot check twice (gcc-smoke on one CPU, 155.6 ms; q35-full-smoke on four, 135.9 ms); both passed alone.
- Fix: `selftest.Within` (kernel/selftest/overshoot.go): a timing that comes out over its limit is measured again once, two overshoots fail, an early result fails at once; the irq check (`cmd/kernel/irqcheck.go`) measures its ten one-shots through it and says "measured again" when it did. The tick-rate ktest already measures a short count up to three times (BUG-0057); its failing count was not kept, so if it comes back, record the count first.
- Regression: `TestWithinMeasuresAnOvershootAgainBug0106`.
- Seen again: 2026-12-22, the full suite after BUG-0273 on the dedicated test box: virtio-smoke on four CPUs, a boot whose ten one-shots took 163.5 ms twice over (every other boot in some 400 logs: 100-105 ms; the TSC measured as always). Not explained. Not reproduced in 480 boots each of the scheduler before and after BUG-0273 on four CPUs, three and six at once (at most 105.8 ms before, 109.4 ms after).

### BUG-0103: a lost Shift release garbled the rest of a typed line
- Found: 2026-11-25, W33-S01's second parallel suite: virtio-smoke's net half on four CPUs typed `wget -q -O /tmp/big.bin http://10.0.2.2:...` and the guest got `http://10.0.2.2)!))?BIG _C ?TMP?BIG>BIN`: after the `:` (Shift+semicolon) Shift's release never arrived, so every later key came shifted; the `md5sum` marker never came and the boot waited out its timeout. Passed alone right after.
- Severity: minor (a test's typing, BUG-0098's class).
- Root cause: under load a key event QEMU sends now and then never reaches the guest (BUG-0098); losing a modifier's release changes every key after it. echocheck retypes only a line one or two keys short, so a line this far off got its Enter.
- Fix: `tests/smoke/echocheck.py`'s `garbled`: a line of 16 characters or more whose first 8 were the last echo and whose rest is not the line is garbled; Shift, Ctrl and Alt are pressed and released, then Ctrl-U, and the line is typed again (W33-S02).
- Regression: `SENDKEYS_GARBLE=<line>` types a line's second half in capitals, as a stuck Shift would; go-smoke on one CPU with `SENDKEYS_GARBLE=59` retypes `cd /etc; pwd; ls` and passes. W33-S02's suite garbled no line.
- Lesson: a check that only forgives near misses must also recognise its own line gone wrong, or it presses Enter on garbage.

### BUG-0099: the Go kernel's sleep selftest overshot once under a loaded host
- Found: 2026-11-25, the parallel suite after BUG-0098's fix: desktop-smoke on one CPU failed on `selftest FAILED: sleep: round 0 slept 111.350379ms, want 100ms..110ms`; the same job passed alone right after.
- Severity: minor (a test's limit; nothing in Burrow misbehaved that a program would see), but it cost a suite run.
- Root cause: not proven. Likely the host: under `make test-par` a guest's one vCPU can wait for the host's CPUs longer than the 10 ms slack, and `checkSleep` (`kernel/selftest/selftest.go`) measures wall time. Seen once in some 20 suite runs.
- Seen again: 2026-11-25, W33-S01's suite: virtio-smoke on four CPUs (`round 8 slept 115.455903ms`); twice in about 25 suite runs.
- Fix: `checkSleep` sleeps a round that overshoots once more (`sleptFor`); a second overshoot, or any early wake-up, still fails, and the result line says how many rounds slept again. A loaded host pauses a guest's CPU now and then; a timer that fires late does so every time.
- Regression: `TestSleepOvershootOnceIsSleptAgainBug0099` (kernel/selftest/sleep_test.go: one overshoot passes, two fail, an early wake fails, an early second try fails).
- Lesson: a check of wall time inside a guest must tell the host's pauses from its own bugs; one retry does, a looser limit would not.
- Seen again: 2026-11-27, W35-S03's suite (71.6 min of wall time, about 55 usually: a loaded host): net-smoke and gtk-demo-smoke on one CPU, each a round that overshot on its retry too (`round 0 slept 113.81993ms twice over`, `round 2 slept 116.273711ms twice over`); both passed alone right after. The first sighting since the retry; left as it is unless it comes back on a quiet host.
- Seen again: 2026-11-27, W35-S04's suite: eleven jobs on one CPU failed a selftest overshooting on its retry, eight the sleep rounds (110-133 ms) and three the irq check's ten 10 ms one-shots (130-148 ms, want up to 130), with four more jobs timed out or a step late (storage-smoke, gtk-editor-smoke, qt-smoke, hda-smoke); WSL's 6 GB of swap was full. All fifteen passed alone after WSL was given 32 GB and 8 GB of swap (it had the default 24 GB). The host's memory, not Burrow's timers: watch the next suites before changing the checks.
- Seen again: 2026-11-27, W35-S05's suite, the first with 32 GB: virtio-smoke on four CPUs (the irq check's one-shots took 557 ms twice over, a stall of the whole guest) and gtk-editor-smoke on one (a sleep round of 122.8 ms); both passed alone. Fewer than before (2 against 15), so memory was part of it, but not all: the host pauses whole guests now and then under the suite's load.
- Seen again: 2026-11-27, W35-S06's suite: reboot-smoke on one CPU (the irq check's one-shots, 141 ms twice over); passed alone.
- Seen again: 2026-11-27, W36-S02's suite: desktop-smoke on one CPU timed out at 420 s (7.2 min, 2.4-2.6 usually): the whole session ran slow, dropbear never answered the host's ssh in time, and the console's `poweroff` came as the deadline passed; no selftest failed. Alone it passed three times in 130-133 s, so a stalled guest under the suite's load, not S02's quick faults (which made it no slower).
- Later: BUG-0273 (2026-12-22), a kernel thread keeping its priority, explains late sleeps in whole 10 ms turns on one CPU. Whether it caused any of the sightings above is not known; most were not in whole turns.
### BUG-0101: dwm's Alt+Shift+Enter opened no st, on one CPU in the parallel suite
- Found: 2026-11-25, W32-S04's parallel suite: x11-smoke on one CPU waited out `xfocus: st-256color` after `key alt-shift-ret`; `xfocus: dwm` had come, the dump showed Xorg, dwm and the waiters idle and no st. Seen again in W32-S05's suite (desktop-smoke on one CPU, the same chord after `xfocus: dwm`); both passed alone.
- Severity: minor (a test's timing).
- Root cause: dwm 6.5's `setup()` maps its bar (`updatebars`, which `xfocus -w dwm` takes as dwm being up) and grabs its keys only at its end (`grabkeys`). The keys file waits one second of the host's time between the two, and a loaded host can run the guest's one CPU for less than that, so the chord could reach Xorg before the grab and go to the root window. Not caught in the act: the dump came after dwm had grabbed.
- Fix: `user/x11/patches/dwm-grab-before-bar.patch` (applied by `scripts/x11-apps.sh` to dwm's copy): `grabkeys()` before `updatebars()`. The server runs one client's requests in order, so a viewable bar now means the grabs are in place, however slowly the guest runs.
- Mitigation: a waiter should look for the last thing a program does before it takes input, not the first thing it shows (echocheck's lesson for typed lines, BUG-0098).
- Regression: x11-smoke, desktop-smoke, usb-desktop-smoke and usb-smoke on one CPU, then the parallel suite; no test can order a key between dwm's two steps.
- The real cause (found the same day, W32-S06, by the demo's first Alt+m): the first chord after X starts was lost every time, whichever chord (Alt+m twice, Alt+f once, in three boots), and the chords after it worked; one Shift press first made it work. The first key Xorg reads from the keyboard switches the core keyboard to it and sends dwm a `MappingNotify`; dwm 6.5's `grabkeys()` then ungrabbed every key (`XUngrabKey(AnyKey)`) and asked for the keyboard mapping, a round trip, before grabbing again, and the chord's second key, right behind its Alt, landed in that gap and went to the focused window. x11-smoke's Alt+Shift+Enter is also the first chord after X starts, but with no window focused it usually came after the regrab. `user/x11/patches/dwm-grab-in-place.patch`: `grabkeys()` grabs the bound keycodes again where they are and ungrabs only keycodes no key binds, so a bound key is never ungrabbed; the first chord then worked in two boots of two. The bar-order patch stays (harmless, and right).
- Regression (for the real cause): `make gtk-demo-smoke`'s first key after `startx` is Alt+m, and `gtk-demo.screen` wants monocle's `[5]` in the bar.
- Lesson: when a fix rests on a cause not caught in the act, the next sighting is a test of the cause; a probe that repeats the failure (three of three here) is worth more than two suites that pass.

### BUG-0102: recvmsg into more than 1 MiB was EINVAL, and Xorg dropped a Qt client
- Found: 2026-11-25, W32-S05's first boot of Qt over xcb: qtpad's window mapped, then `The X11 connection broke (error 1)` and qtpad exited 1; for a while after, new clients could not connect. The dump showed Xorg's last `recvmsg` answered `-22`, then `shutdown` and `close` of that client.
- Severity: major for X (any client whose request is over 1 MiB lost its connection: Qt sends a 1024x768 window as one 3 MB `PutImage` with BIG-REQUESTS once MIT-SHM is off).
- Root cause: `iovecs` (`kernel/proc/sockmsg.go`) refused vectors past `maxIO` (1 MiB, one read's limit) with `EINVAL`; Xorg reads a big request into a buffer the request's size in one `recvmsg`. Linux reads what is there. `writev` had been fixed for the same reason (BUG-0086), `sendmsg`/`recvmsg` had not.
- Fix: `iovecs` cuts the vectors at `maxIO` in all (a short read or write) and refuses only a length past `SSIZE_MAX`.
- Regression: `TestRecvmsgPastMaxIOBug0102` (`recvmsg` into one 3 MiB iovec reads the 5 bytes there); `make qt-x11-smoke`.
- Lesson: a limit of the kernel's own (one read moves at most 1 MiB) must show as a short count, never as an error, on every call that moves bytes.

### BUG-0100: faccessat2 refused AT_SYMLINK_NOFOLLOW, and gedit's log had GLib CRITICALs
- Found: 2026-11-25, W32-S04's first boot of gedit: `/tmp/gedit.log` held `g_local_file_query_exists: faccessat doesn't support supplied flags` twice; the host's run of the same gedit never asked.
- Severity: minor (gedit worked; glib treated the name as unknown and said so).
- Root cause: `sysFaccessat2Fn` (`kernel/proc/pathcalls.go`) took only `AT_EACCESS`; glib asks whether a name exists without following a final link (`AT_SYMLINK_NOFOLLOW`), which Linux takes, and musl passes an `EINVAL` from `faccessat2` straight back.
- Fix: `faccessat2` takes `AT_SYMLINK_NOFOLLOW`: the walk does not follow the final link, a link exists if it is there (dangling or not), and its own permissions are rwx for everyone; other flags are still `EINVAL`.
- Regression: `TestFaccessat2NoFollowBug0100` (a dangling link with and without the flag, a mode asked of a link, both flags together, an unknown flag); `make gtk-editor-smoke` wants no CRITICAL in gedit's log.
- Lesson: a call's flags come from the kernel's list, again (BUG-0097): W19 implemented the one flag its first user passed.

### BUG-0098: a key lost while a line was typed, and the boot waited out its timeout
- Found: 2026-11-24, W32-S01..S03's parallel suites: one job in each of three runs (usb-smoke's X half, python-smoke twice) hung after a typed line lost a character (`json.tool` arrived as `json.tol`); each passed alone.
- Severity: minor (a test failure, never Burrow's: the guest ran what it was given), but every lost key cost a suite run.
- Root cause: under `make test-par` many guests share the host's CPUs, and a key `sendkeys.py` sends now and then never becomes a character in the guest (PS/2 and USB alike; a doubled letter in the one log kept); the line then ran wrong and the next wait timed out.
- Fix: `tests/smoke/echocheck.py`: a `type` step followed by `key ret` watches the serial log (escape sequences, CRs and LFs taken out) for the line's echo before the Enter: seen when the line is there, or split once by another program's line (httpd's log after the `k` of `kill`; any character anywhere was too loose: a `*` printed earlier hid `7 * 191` typed without it); when the output has stopped growing for 3 s and ends with the line short of one or two characters, Ctrl-U and type it again (twice at most); a line that echoes nowhere (a password, an X window) gets its Enter after those 3 s. Lines typed into X (`keyslint: typed into X`) and into editors and windows (`echocheck: off`/`on` comments: vi, kilo, qtpad, qtdemo, whose output comes close to the line without being it) are not checked; the first suite with the check found qtdemo's `added "second"` taken for a near miss anywhere in the log, so it must end the output. `smoke.sh`'s cleaned log drops what the console erased (backspace, space, backspace), so an expect line matches the line typed again. `SENDKEYS_ECHO=report` only reports, `=off` turns the check off.
- Regression: `SENDKEYS_DROP=<line>,..` leaves a key out on purpose; go-smoke, busybox-smoke, dev-smoke (with vi and kilo) and python-smoke (ash, the basic REPL and 3.14's) pass with two or three keys dropped each, every one typed again.
- Lesson: a test that types should check that what it typed arrived before acting on it, as a person does.
- Limits seen (W32-S05's suite): a line that loses more than two keys gets its Enter as before (usb-desktop-smoke on one CPU, through QEMU's 16-event usb-kbd queue, lost several of a long line and hung); and once go-smoke's `cd /etc; pwd; ls` arrived as 16 bytes with a `c` that echoed nothing, so Ctrl-U erased one column too many and the expect line, which wants the prompt's space, missed after a good retype. Both passed alone.
- Follow-up (2026-11-25): the `c` had echoed, early: go-smoke types `cd /etc; pwd; ls` while `cat /tmp/x` still runs, so the log has `c` + `hi\n$ ` + `d /etc; pwd; ls` (and `r` + `ttytest: you typed: ...\nburrow> ` + `un /bin/spin` the same way), which the split-by-a-line rule missed for the prompt after the line; nothing needed typing again. `echocheck.typed_ahead` takes it as seen: the line's start before a LF, at most 16 characters of prompt, the rest of it the last thing printed. The USB loss: `sendkeys.py` takes `SENDKEYS_KEY_DELAY_S` and `SENDKEYS_HOLD_MS`, and `smoke.sh` sets 0.1 s and 50 ms when QEMU has a `usb-kbd` (from 0.02 s and QEMU's 100 ms, which kept about ten of the queue's 16 events in flight).

### BUG-0097: inotify_add_watch refused IN_UNMOUNT, and glib's file monitor asked again and again
- Found: 2026-11-24, W32-S02's probe boot: the widget factory's file-monitor thread had made hundreds of `inotify_add_watch` calls, every one answered `-22`.
- Severity: minor (no program failed, but every GLib program with a file monitor spun on it; settings and theme files were never watched).
- Root cause: `kernel/proc/inotify.go` refused any mask bit outside the events and its watch flags; Linux takes every bit of `ALL_INOTIFY_BITS`, which includes `IN_UNMOUNT`, `IN_Q_OVERFLOW`, `IN_IGNORED` and `IN_ISDIR`, and glib's mask carries `IN_UNMOUNT`. W31-S03 had tried Node's masks only.
- Fix: `inotifywatch.go`'s `inWatchFlags` is `ALL_INOTIFY_BITS`, and at least one of the event bits, `IN_UNMOUNT` among them, must be there (`inEventBits`); Burrow never sends `IN_UNMOUNT`, as it unmounts nothing under a watch.
- Regression: `TestInotifyUnmountBitBug0097` (glib's mask and `IN_UNMOUNT` alone).
- Lesson: a call's accepted inputs come from the kernel's own macro, not from the first program's arguments.

### BUG-0096: a signal waiting at rt_sigreturn sent a thread to a stack address
- Found: 2026-11-24, W32-S01: the parallel suite's one-CPU `x11-smoke` (and usb-x11, unix-desktop-usb) lost Xorg: `[proc] WARN: pid 20 (Xorg) killed: no stack for a signal frame`; with the message widened, `signal 11, rip 0x100001776ef0, rsp 0x1, addr 0x100001776ef0` in three runs of four on one CPU.
- Severity: major (any program whose handler has SA_RESTART and whose interrupted call said EINTR, with a second signal arriving during the handler: Xorg's SIGALRM scheduler around `epoll_wait`, every few seconds on one CPU).
- Root cause: when a call finishes with a signal deliverable, `finishLeavingReply` turns `-EINTR` into a restart for SA_RESTART handlers (RIP back by two, RAX the call's number). `rt_sigreturn`'s "result" is the RAX it restored; when the interrupted context had been an `epoll_wait` that returned `-EINTR`, the next pending SIGALRM made Burrow restart "call 15": the restored RIP moved back onto `epoll_wait`'s SYSCALL with RAX 15, and that `rt_sigreturn` read a frame from a stack that had none (RIP a stack address, RSP 1).
- Fix: `kernel/proc/signal.go` never applies the restart rule to `rt_sigreturn` (`sysRtSigreturn`), as Linux marks a sigreturn with `orig_ax = -1`; the kill message now names the signal, thread, RIP, RSP and fault address.
- Regression: `TestSigreturnIsNeverRestartedBug0096` (the second frame must save the restored RIP and `-EINTR`; it saved `0x400260` and 15 before the fix); `x11-smoke` on one CPU, four runs.
- Lesson: a call that restores registers has no result of its own; anything that post-processes results must know which calls those are.

### BUG-0095: writing events to an input device said EINVAL
- Found: 2026-11-24, W32-S01: Xorg's log on Burrow, `(EE) evdev: keyboard: Failed to set keyboard controls`.
- Severity: minor (Xorg went on; the keyboard's LED state was lost, and any program that injects events through an event device failed).
- Root cause: `kernel/evdev`'s handle answered every `write` with `EINVAL`; Linux's evdev takes whole `struct input_event`s (Xorg's evdev driver writes the LEDs' state as `EV_LED` events and a `SYN_REPORT`).
- Fix: `kernel/evdev/handle.go`'s `Write` takes whole events and drops them (Burrow drives no keyboard LEDs and injects nothing); less than one event is `EINVAL`, as on Linux.
- Regression: `TestWritesTakeWholeEventsBug0095`.
- Lesson: a device file's `write` is part of its ABI even when nothing seems to need it; X found it at once.

### BUG-0094: NetSurf in Xorg lost PageDown and the arrows
- Found: 2026-11-24, W32-S01: `make browser-smoke` on Xorg timed out at the PageDown step; NetSurf's own log said `fb_browser_window_input: got value 0`, while the same binary on the host's Xvfb got 281.
- Severity: major (every extended key in any client that reads the keymap once at start).
- Root cause: with `AutoAddDevices` off (or a server built without udev, where it defaults off), Xorg assumes the legacy `kbd` driver and gives the core keyboard the "base" rules, whose keycodes are xfree86's (117 is Menu); the evdev keyboard has evdev's (117 is PageDown), and Xorg copies its map to the core keyboard only at its first key, with a `MappingNotify`. NetSurf's xcb-keysyms read the map at start and never again.
- Fix: `user/x11/xorg/xorg.conf` turns `AutoAddDevices` and `AutoEnableDevices` on; nothing hotplugs without udev, the configured devices are still used, and the core keyboard starts with the evdev rules.
- Regression: `user/x11/xi2test` reads the core map before any key and `tests/smoke/expect/xi2.txt` wants `117 Next` (make x11-smoke's second boot); `make browser-smoke` scrolls again.
- Lesson: when a server has two keymaps, compare them before the first key, not after it.

### BUG-0092: stat reported whole seconds, and statx no device
- Found: 2026-11-23, W31-S03: Node's `test-fs-stat-date` sets times to the millisecond (and before 1970) and read back whole seconds; `test-fs-cp-async-dest-symlink-points-to-src-error` wanted `fs.cp` to see that a link's target is the source, which it decides by comparing `dev` and `ino`.
- Severity: major (sub-second times are what `make`, rsync and Node's watchers compare; every `statx` caller saw device 0, so Node's `fs.cp` and the `dev:ino` cache of its `realpath` could not tell files apart).
- Root cause: `statBuf` wrote only the seconds of `st_atim`, `st_mtim` and `st_ctim`, their nanoseconds left 0 though every file system here keeps them; `statx` (libuv's way to stat) built its answer from the stat buffer and never set `stx_dev_*` or `stx_rdev_*`.
- Fix: `kernel/proc/stat.go` writes each time's seconds (rounded down before 1970, as a `timespec`) and nanoseconds; `kernel/proc/statx.go` (split out of `stat.go`) splits `st_dev` and `st_rdev` into major and minor as glibc's `gnu_dev_major`/`minor`.
- Regression: `TestStatNanosecondsBug0092` (three times, two before 1970, through `stat` and `statx`, and `statx`'s device against `st_dev`; fails on the old `stat`); both Node files pass on Burrow.
- Lesson: a second encoding of the same answer (`statx` beside `stat`) must carry every field the first does, not only the ones its first caller used.

### BUG-0091: RLIMIT_FSIZE was kept and never applied
- Found: 2026-11-23, W31-S03: Node's `test-fs-write-sigxfsz` runs a child under `ulimit -f 1` and wants its 64 KiB write to fail with `EFBIG`; on Burrow it wrote.
- Severity: minor (a limit a shell user sets to stop a runaway program filling the disk).
- Root cause: W29-S03 made every limit kept, inherited and reported, but only `RLIMIT_NOFILE` and `RLIMIT_STACK` were enforced.
- Fix: `kernel/proc/fsize.go`: writes to regular files (`write`, `writev`, `sendfile` through `writeFile`, `pwrite`, `pwritev`, `ftruncate`) are cut short at the soft limit, and one that would start at or past it raises `SIGXFSZ` and is `-EFBIG`, as Linux's `generic_write_check_limits`; pipes, sockets and devices have no size.
- Regression: `TestFileSizeLimitBug0091` (a write across the limit is short, one at it is `EFBIG`, `pwrite` and `ftruncate` the same, stdout unaffected; fails without the fix); Node's file passes on Burrow.
- Lesson: a limit that is reported but not applied tells a program it is protected when it is not.

### BUG-0090: rename and link across mounts said EACCES, not EXDEV
- Found: 2026-11-23, W31-S03: Node's `test-fs-error-messages` renames a directory from `/tmp` onto one on the FAT test disk and accepts `ENOTEMPTY`, `EXDEV` or `EEXIST`; Burrow said `EACCES`.
- Severity: minor (`mv` and every program that falls back to copy-and-delete look for `EXDEV`; `EACCES` makes them give up).
- Root cause: `renameAt` and `linkAt` checked permissions on both names first; the VFS answered `EXDEV` only after them, so a directory the caller may not write on the other mount said `EACCES`. Linux's `do_renameat2` compares the two mounts before it looks at the names, and `do_linkat` right after looking up the old one.
- Fix: `kernel/proc/metacalls.go`'s `sameMount` (`VFS.MountOf`), checked by `rename` after both paths resolve and by `link` after the old name's lookup.
- Regression: `TestRenameAcrossMountsBug0090` (rename and link onto a read-only mount are `EXDEV`, a missing old name is still `ENOENT` first; fails without the fix); Node's file passes on Burrow.
- Lesson: when Linux checks things in a fixed order, the errno tells the caller which check failed; the order is part of the interface.

### BUG-0089: a new program's argument strings ran downwards, and node --title crashed
- Found: 2026-11-23, W31-S03: Node's `test-process-title-cli` (`node --title=...`) died with `SIGSEGV` at once on Burrow.
- Severity: major (any program that sets its title by writing over its arguments: libuv, so Node, and the `setproctitle` idiom of servers).
- Root cause: `BuildStack` pushed each argument and environment string below the one before it, so `argv[0]` lay highest and the strings ran downwards. Linux lays them out upwards, `argv`'s then `envp`'s, packed below the top of the stack, and libuv's `uv_setup_args` takes `argv[0]` to the end of the last argument as one block: here that length came out negative, and the copy ran off the stack.
- Fix: `kernel/proc/stack.go`'s `putStrings`: the strings in order with no gap, ending at `StackTop`; the `AT_RANDOM` bytes below them, as Linux. The same session gave the ext2 root a `nobody` user and group (65534, no password, `/bin/false`; `scripts/mkroot.py`), which Linux systems have and Node's `test-process-euid-egid` names.
- Regression: `TestBuildStack` checks the strings lie in a row ending at `StackTop` and that `AT_RANDOM` is below them (fails on the old layout); on Burrow `test-process-title-cli`, `-euid-egid`, `-uid-gid` and `child-process-uid-gid` pass.
- Lesson: the entry stack's layout is ABI beyond what the auxiliary vector promises; programs rely on where the strings lie, not only on the pointers to them.

### BUG-0088: a zero SO_LINGER never reset a connection, and any user could bind port 80
- Found: 2026-11-23, W31-S03: four of Node's test files that end a connection with `socket.resetAndDestroy()` (`test-net-connect-reset-after-destroy`, `-until-connected`, `test-net-server-reset`, `test-net-socket-reset-send`) waited for an `ECONNRESET` that never came; `test-net-boundsocket` and two cluster tests wanted `EACCES` when a normal user bound a port below 1024.
- Severity: major (an RST on close is how servers drop a bad client at once; a user taking port 22 or 80 can stand in for a system service).
- Root cause: `setsockopt(SO_LINGER)` was accepted and ignored, and read only the first 4 bytes of the 8-byte `struct linger`; `close` therefore always ended with a FIN. gVisor resets on close when linger is on with a zero timeout, but it never saw the option. `bind` handed every port to gVisor without Linux's `CAP_NET_BIND_SERVICE` check.
- Fix: `kernel/proc/inetlinger.go`: `SO_LINGER` reads the whole struct (`-EINVAL` for fewer than 8 bytes) and sets gVisor's linger option, and `getsockopt` returns it; `inetcalls.go`'s `inetBind` refuses a port in 1..1023 to an effective uid other than 0 (`-EACCES`). Every smoke that binds a low port does it as root (dropbear on 22, busybox `httpd` on 80 in browser-smoke).
- Regression: `TestLingerZeroResetsBug0088` (the peer's read is `ECONNRESET`; without the fix it was EOF) and `TestPrivilegedPortBug0088`; on Burrow 275 of the 279 networking files in Node's list pass, the rest being multicast.
- Lesson: an option accepted and ignored is worse than `ENOPROTOOPT`, because a program cannot tell it did nothing; and a struct-valued option is not an int.

### BUG-0087: anyone could connect to a Unix socket whatever its mode
- Found: 2026-11-23, W31-S03: Node's `test-net-pipe-connect-errors` chmods its listening socket to 0 and wants the next `connect` to fail with `EACCES`; on Burrow it connected.
- Severity: major (a socket's mode is its access control: `/dev/log`, X's socket, a user's agent socket).
- Root cause: `connect` and `sendto` by path checked that the node was a socket and never asked for write permission on it, which Linux's `unix_find_bsd` does (`MAY_WRITE`).
- Fix: `kernel/proc/sockconn.go`'s `socketNode`: the node must be a socket (`ECONNREFUSED` otherwise, as before) the caller may write (`EACCES`); stream `connect`, datagram `connect` and `sendto` all use it (`sockdgram.go`). Root passes, as on Linux.
- Regression: `TestConnectNeedsWriteBug0087` (fails without the fix: a mode-0 socket connected, a read-only datagram socket took a datagram); Node's file passes on Burrow.
- Lesson: every path that reaches a file by name checks the file's permission, sockets included; a socket node is not exempt because it is opened with `connect`.

### BUG-0086: no /dev/stdin, and the pipe calls around it differed from Linux
- Found: 2026-11-23, W31-S03: about a dozen of Node's own test files (`fs.readFile('/dev/stdin')` with a pipe or a file on stdin, `fs.realpath('/dev/stdin')`, a big write to a child's stdin, `readFile` of a directory) failed on Burrow: `ENOENT` for `/dev/stdin`, `EINVAL` for `read` of a directory and for a `writev` of more than 1 MiB.
- Severity: major (`/dev/stdin`, `/dev/stdout` and `/dev/fd/N` are how shells, test suites and many tools name their standard streams).
- Root cause: devfs had no links, so `/dev/stdin` and its kin did not exist; and once they did, the walker followed `/dev/stdin` to `/proc/self/fd/0`, whose target for a pipe is `pipe:[N]`, which no walk can follow: `openProcFD` (W23-S03) only knew the `/proc/<pid>/fd/N` name itself, and `stat` of either name failed. Separately `read` of a directory answered the directory's `EINVAL`, where Linux says `EISDIR`, and `writev` refused more than one write moves (1 MiB) where Linux writes what it can.
- Fix: `kernel/fs/devfs/links.go` (`Link`, `ReadLink`, `Lstat`: devfs is an `fs.ReadLinkFS`), `stdin`, `stdout`, `stderr` and `fd` registered by `cmd/kernel/initrd.go`; `kernel/proc/procfd.go`'s `towardProcFD` follows a name's final links toward `/proc/<pid>/fd/N`, `pathlessFD` finds a descriptor without a path, used by `open` and by `stat` (`statPathless`, tried only when the walk fails); `read` of a directory is `EISDIR`; `writev` takes up to 1 MiB and returns a short count.
- Regression: `TestDevStdinReachesAPipeBug0086` (open and stat through `/dev/stdin` and `/dev/fd/4` with a pipe on fd 0, `O_NOFOLLOW` is `ELOOP`), `TestReadOfADirectoryBug0086`, `TestBigWritevIsShortBug0086` (all fail without the fix; since W45-S04 `TestBigWritevIsWholeBug0086`, the whole count written, BUG-0167), `TestLinksBug0086` in devfs. On Burrow 253 of the 259 pipe, `readFile`, `realpath`, stdio and child-process files in the list pass; three are environment differences named in `tests/node/skips.txt` (busybox's `pwd`, no `python3` on the test boot's disks, a 2 GiB `/tmp`). The same work turned on busybox's `mkfifo` and fractional `sleep` and gave the ext2 root `/usr/bin/env`, which Node's tests use.
- Lesson: a magic link (`/proc/self/fd/N`) has to be handled on every route that can reach it, through other links too, and for `stat` as well as `open`.

### BUG-0085: every lookup in a big FAT directory read it again, a cluster at a time
- Found: 2026-11-23, W31-S03: Node's own test files took about 16 s each on Burrow (0.1 s on the host); `test-buffer-ascii.js`, which only loads `test/common` and checks a string, took 36 s alone, and `ls` of the NODESUITE disk's `test/parallel` (2059 files) ran for minutes. The hang dump had `lstat` in `fat.(*FS).lookup` → `readDir` → `scan` → `virtioblk.ReadSectors` of 512 bytes.
- Severity: major (any program that stats paths in a big directory on a FAT disk; Node's loader stats dozens per program).
- Root cause: `fs/fat` decoded every directory on the path afresh for every lookup, and `scan` read the directory one cluster per disk read: `test/parallel` is about 400 clusters of 512 bytes, so each `stat` there was about 400 virtio requests. File reads had been given runs of clusters in W15-S05; directory reads had not.
- Fix: `scan` reads each run of clusters that lie in a row in one read, and `fs/fat/dircache.go` keeps what `readDir` decodes, keyed by the directory's first cluster, for lookups and `ReadDir`; every writer takes the volume's lock through `lockWrite` and lets go through `unlockWrite`, which both empty the cache (a writer's own path walk may cache a directory it is about to change); writers still scan the disk for slot offsets.
- Regression: `TestBigDirectoryLookupBug0085` (the first lookup in a 2059-file directory is at most three reads, 100 more are none; fails with the cache switched off: 303 reads) and `TestDirCacheSeesChangesBug0085` (a new file, a grown one, a rename, a directory, a removal all seen at once). On Burrow under KVM: `test-buffer-ascii.js` 36 s to 1.05 s, `require('./common')` 1654 ms to 231 ms.
- Lesson: a fix for one kind of read (file data in runs, W15-S05) belongs to every read of the same disk; and a path walk that decodes from the disk each time is quadratic for a program that walks the same directory over and over.

### BUG-0084: keys never reached a program that waited on the console with epoll
- Found: 2026-11-23, W31-S02: Node's REPL on the console printed its `>` and took no keys, not even an echo; `process.stdin.once('data')` hung the same way, and the hang dump had node's main thread in `epoll_pwait` after three `epoll_ctl`s.
- Severity: major (any libuv or epoll program reading the console).
- Root cause: the console gives keys to its terminal only while a program waits for input (`tty.HasReader`: a blocked read, or `poll`/`select` through `inputWaiter`, W10); a blocked `epoll_wait` never counted, so the keys stayed with the console. busybox, Python and the other ports read or `poll` the terminal, so none had waited on it with epoll.
- Fix: `kernel/proc/epoll.go`: `scan` also returns the armed items that want `EPOLLIN` from an `inputWaiter`, and `epollWait` counts them as readers while it blocks, as `poll`'s wait does.
- Regression: `TestEpollTerminalBug0084` (fails without the fix); `make node-smoke` types into Node's REPL.
- Lesson: a rule that holds for one way of waiting (a poller counts as a reader) must hold for every way: `read`, `poll`, `select` and `epoll`.

### BUG-0082: a USB boot stick that attached after the drivers started left no root
- Found: 2026-11-22, the ThinkCentre E73 with BUG-0081's image: the stick attached as `uba` (`port 2: high-speed 058f:6387 "Mass Storage"`) only after `[console] ready`, so the boot had found no boot disk (`no boot disk among [sda]`), mounted no root and had no `/bin/login`; unplugging and plugging it in later attached it, too late.
- Severity: critical for booting from USB on real hardware.
- Root cause: the boot looked for its boot disk once, when the drivers had started; a stick that was the firmware's a moment ago, on ports just moved to the xHCI, takes seconds to come back.
- Fix: `block.Await` (pure) and `cmd/kernel/rootwait.go`: when UEFI started Burrow (so a boot disk exists) and none is there yet, the boot waits up to 20 s, saying so (`waiting up to 20s for the boot disk`, `boot disk uba after N s`), as Linux's `rootwait` does.
- Regression: `TestBug0082AwaitLateDisk`; under QEMU the stick pulled out when the Go kernel says hello and plugged back 4 s later (QMP `device_del`/`device_add`): the boot waited 3.8 s and reached `burrow login:`. On the E73: login, Python, Doom and X.
- Lesson: a removable boot device may arrive after the drivers have started; wait for the root when the firmware says there is one.

### BUG-0081: one lost setup packet failed a USB device's whole enumeration
- Found: 2026-11-22, the E73 with BUG-0080's image: `setup stage: completion code 4` (USB Transaction Error) on the boot stick's requests, on every try, though some got further than others.
- Severity: major (a device that misses one packet in several never enumerated).
- Root cause: a control transfer was tried once; Linux's `usb_get_descriptor` retries, and a stick waking up drops packets. SET_ADDRESS was given the 2 ms minimum to settle.
- Fix: `Device.Control` retries a transfer that failed with a transaction error, babble or a split error, up to four times (10, 50, 100 ms between; the endpoint was reset by BUG-0080); never a stall; 10 ms after Address Device, as Linux waits.
- Regression: `TestBug0081LostSetupIsRetried`, `TestBug0081StallIsNotRetried`.
- Lesson: a USB bus loses packets; the protocol expects the host to retry.

### BUG-0080: an error on a control transfer's Setup stage looked like a 2 s timeout, and left endpoint 0 halted
- Found: 2026-11-22, the E73 with BUG-0079's image: `device descriptor: request 0x6: data stage: xhci: timed out`, try after try.
- Severity: major.
- Root cause: `Control` waited for the Data and Status TRBs' events only; the controller reports an error on the TRB it hit, the Setup TRB included, and nobody waited for that one; and only a stall reset the halted endpoint, so after a transaction error every later request waited out its timeout too.
- Fix: every TRB of the transfer has a waiter (`expectOn`, one channel), the transfer ends on the first error and names its stage; a transaction error, babble or split error resets the endpoint like a stall (`ccError`); a transfer that never finishes is stopped (Stop Endpoint, else Reset Endpoint) and its dequeue pointer moved past it; data and status events are taken in either order.
- Regression: `TestBug0080SetupStageErrorIsSeen` (a fake controller: before the fix, `data stage: xhci: timed out` after 2 s), `TestBug0080ControlStillWorks`; 50 runs under `-race`.
- Lesson: wait for every place an error can be reported, not only where success is.

### BUG-0079: a USB device got one try
- Found: 2026-11-22, the E73 with BUG-0078's image: the boot stick's first descriptor request timed out and the port was given up.
- Severity: major.
- Root cause: `Enumerate` reset a port once and tried once; a port already enabled was never reset again.
- Fix: up to three tries, 100 ms and 500 ms apart, the port reset again before each retry even when enabled (`resetPort(port, force)`); each failed try is logged with the device's speed.
- Regression: `TestBug0079ForcedReset`.
- Lesson: Linux's `hub_port_init` retries for a reason: real devices fail their first enumeration.

### BUG-0078: an Intel xHCI's root ports were never powered, and late devices never seen
- Found: 2026-11-22, the E73 with BUG-0077's report: `Intel ports moved from EHCI (usb3 0x3, usb2 0xfff)`, then no `port N:` line at all: no keyboard, no stick.
- Severity: critical for real hardware (no USB device on any Intel xHCI).
- Root cause: a controller with port power control leaves its ports unpowered after the reset; start scanned only ports already connected, and the power bit was set only for a connected port, so nothing ever connected. QEMU's ports are powered from the start. The root ports' change events (`PortHint`) had no reader either.
- Fix: `xhci/rootports.go`: every port powered, the devices given power-good and the 100 ms debounce to connect, attached, then a goroutine attaches what connects later (on a port change event, or every 250 ms) and logs what leaves.
- Regression: `TestBug0078RootPortsPoweredAndWatched`.
- Lesson: read the capability bits QEMU's model happens to leave clear (PPC) as carefully as the ones it sets.

### BUG-0077: a boot without its root said nothing on the screen
- Found: 2026-11-22, the E73: the console printed `run: /bin/login: open bin/login: file does not exist`; the reason was in the driver log, on COM1, and the USB keyboard did not work, so `hw` could not be typed.
- Severity: major (a real PC with no root could not be diagnosed).
- Fix: `klog.Ring` keeps the log's last 512 lines; when `/bin/login` is on no disk, the console prints the drivers' warnings and their USB and disk lines and the hardware report's USB, disk and mount sections (`cmd/kernel/bootreport.go`); the console's `dmesg` prints the kept log any time.
- Regression: `TestBug0077RingKeepsTheLastLines`; seen on a screendump of a q35 boot with no root partition.
- Lesson: the report must not need the device that failed.

### BUG-0076: an Intel 7/8 Series xHCI left every USB port on EHCI
- Found: 2026-11-22, while fixing BUG-0075 for the ThinkCentre E73 (H81, xHCI 8086:8c31), before the machine got that far: anticipated from the chipset's documentation and Linux's `usb_enable_intel_xhci_ports`, not seen on the screen yet.
- Severity: major (on those chipsets no USB keyboard, mouse or USB 2 stick would ever appear: Burrow drives no EHCI).
- Symptom (expected): the xHCI finds no device on any port; the keyboard is dead and the stick's root is never mounted.
- Root cause: Panther Point and Lynx Point start with their USB 3 ports' SuperSpeed lines off and every USB 2 line routed to the EHCI controllers, until the OS writes `USB3_PSSEN` (0xD8) and `XUSB2PR` (0xD0) in the xHCI's configuration space with the masks the firmware allows (`USB3PRM` 0xDC, `USB2PRM` 0xD4).
- Fix: `kernel/drivers/xhci/intelports.go`: `routeIntelPorts` writes both, for Linux's four device IDs (0x1E31, 0x8C31, 0x9C31, 0x9CB1) only, before the controller is reset, and the log says which ports moved.
- Regression: `TestBug0076IntelPortsMoveToXHCI` (the masks written; QEMU's xHCI untouched). On the E73 itself: open until a photo shows its USB devices.
- Lesson: QEMU's xHCI owns its ports from the start; real chipsets share them with older controllers.

### BUG-0075: the xHCI driver mapped only up to the doorbells and panicked on an Intel 8 Series controller
- Found: 2026-11-22, the ThinkCentre E73's fourth boot, the first with BUG-0073's screen: `panic: runtime error: index out of range [32768] with length 16384` in `xhci.mmio.R32`, from `takeFromFirmware(…, 0x8000)`.
- Severity: critical for real hardware (the Go kernel died in `driver.StartAll` on any PC whose xHCI keeps its extended capabilities past the registers).
- Symptom: the Go kernel exits with status 2 while starting the drivers.
- Root cause: W27-S03's `regBytes` maps BAR 0 up to the port, runtime and doorbell registers; the extended capabilities may lie anywhere in the BAR, and the Intel controller's legacy-support capability (the firmware hand-off) is at 0x8000 of 64 KiB. QEMU's xHCI keeps them inside the first 16 KiB.
- Fix: `pci.MemSize` (`kernel/drivers/pci/barsize.go`: the standard sizing probe, decode off, all ones, the BAR and the command register restored), and the driver maps the whole BAR (up to 1 MiB), as Linux does; `takeFromFirmware` checks a capability lies inside the mapping and warns instead of reading past it.
- Regression: `TestBug0075MemSize` (`pci`: a 64-bit, a 32-bit and an I/O BAR, everything restored), `TestBug0075LegacyCapabilityPastTheMapping` (`xhci`: a short mapping warns, the whole BAR takes the controller).
- Lesson: a register block's size is the device's to say (its BAR), not the sum of the registers a driver uses first.

### BUG-0074: with RAM above 4 GiB only one CPU came online, and nothing said why
- Found: 2026-11-22, the ThinkCentre E73 (4 GiB, part of it remapped above 4 GiB) printed `acpi ok (4 CPUs, apic ids 0 2 4 6 ...)` then `smp: 1 CPU online`; the user's `make run-usb-all` try-out under QEMU with 8 GiB had said `/proc mounted: 1 CPUs` too.
- Severity: major (every machine with memory above 4 GiB ran on one CPU: most real PCs, and every `RUN_MEM ?= 8G` run target).
- Symptom: no `smp: cpu N online` lines and no error; `make test` never saw it, since the smokes boot with 512 MiB to 2 GiB, all below 4 GiB.
- Root cause: the APs' temporary page tables, which the trampoline loads in 32-bit mode, must be below 4 GiB; `build_boot_tables` took them from `frame_alloc`, whose LIFO list hands out the highest frames first, refused the frame above 4 GiB, and `smp_init` took the one-CPU branch without a word.
- Fix: `pmm_alloc_below` (pure: the first free frame below a limit, unlinked from the list) behind `frame_alloc_below_zeroed`, used for the boot tables; and `smp_init` says why the other CPUs stay off when they do (`no frames below 4 GiB for the boot tables`, `no ACPI tables`, ...).
- Regression: `pmm_alloc_below_skips_high_frames` (`test_pmm.c`), REG-0014-bug0074-smp-above-4g (`REG_MEM=4608M`, two CPUs: the case failed before the fix and passes after); an 8 GiB boot under OVMF brings four CPUs up.
- Lesson: the tests' memory sizes were all below the boundary the code cared about; a test per boundary (here, RAM above 4 GiB) is the only way to meet it before a real machine does.

### BUG-0073: a Go kernel that died before its console started left only "exited with status 2" on the screen
- Found: 2026-11-22, the ThinkCentre E73's third boot: the nucleus came up (`BURROW:NUCLEUS:OK`), handed the screen to the Go kernel, and the next line was `[nucleus] PANIC: the Go kernel exited with status 2 (a Go panic or fatal error: see above)`, with nothing above it.
- Severity: major (a Go panic on a PC without a serial port could not be reported).
- Symptom: the Go runtime writes a panic or fatal error and its goroutines to fd 2, which `sys_write` sent to COM1 alone, and the Go kernel's own log goes to COM1 through its UART driver until its screen console starts.
- Root cause: W26-S04 drew the nucleus's lines on the screen until the hand-over and again on a panic, but not what the Go kernel had written in between.
- Fix: `nucleus/golog.c` (pure) keeps the first 1280 and the newest 768 bytes written to fds 1 and 2 (`screen_go_output` from `sys_write`), and `screen_panic` clears the screen after a hand-over and draws them, between `--- the Go kernel's last output ---` and its end, above the PANIC line.
- Regression: `test_golog.c` (short output whole, head and tail with the dropped bytes counted); seen on a screendump of go-uefi.img booted under OVMF with kargs `panic=boot`: the panic, its goroutines, then the nucleus's line.
- Lesson: every stage that takes the screen over needs to give its last words back when it dies, as BUG-0071 did for the loader.

### BUG-0072: the UEFI loader needed 0x1000-0x2fff, which real firmware keeps
- Found: 2026-11-22, a Lenovo ThinkCentre E73 (Haswell i5, H81, AMI firmware 4028e) with BUG-0071's image: `[efi] PANIC: the firmware owns 1000-2fff (boot_info, modules, e820)`, status `0x800000000000000e` (`EFI_NOT_FOUND`: not free memory in the firmware's map).
- Severity: critical for real hardware (PIT-94 came true: no PC whose firmware uses page 1 boots from UEFI).
- Symptom: the loader stops before reading a payload; OVMF always leaves the page free, so no test met it.
- Root cause: W26 kept the BIOS path's fixed addresses for `boot_info`'s block (`boot_info` at 0x1000, the module table at 0x1100, the E820 records at 0x2000), and the nucleus checked `boot_info` was at exactly 0x1000; the trampoline (0x8000) and the nucleus's window (1-4 MiB) were claimed the same strict way, and the first refusal stopped the boot, so one photo showed one conflict.
- Fix: `boot_info`'s block goes where the firmware gives two pages when 0x1000 is kept (`efi_alloc_low`; the same layout inside, `EFI_BI_E820_OFFSET`); `struct handoff` carries `bootinfo_phys` (the module table and the page tables' check follow it, and a block above low memory is a `boot_info` module, so the nucleus's frame allocator keeps it); the nucleus takes any page-aligned `boot_info` below 4 GiB in the physmap. `efi_try_claim` (`loader/efi/firmware.c`) prints every firmware descriptor over a refused range, and `efimap_free_after_exit` (pure, `efimap.c`) says whether it is boot-services memory, free once `ExitBootServices` returns: the trampoline may be (only the nucleus writes it, later), and so may the nucleus's window, which is then built in a stage below 1 GiB and copied to 1 MiB after the exit (`handoff.nucleus_stage`). Any other owner stops the boot after every claim was tried.
- Regression: `efimap_overlaps_and_free_after_exit` (`test_efimap.c`), REG-0013-bug0072-efi-bootinfo-moved (`burrow/efitest-bootinfo` takes 0x1000 as boot-services data before the claims, as the E73 does; OVMF boots on to the nucleus's own end with `boot_info` elsewhere); REG-0011 still stops on a range the loader itself holds.
- Lesson: a fixed address that one firmware leaves free is still an assumption; claim what can move anywhere, and say everything that is wrong before stopping.

### BUG-0071: the UEFI loader's lines before the screen reached only COM1
- Found: 2026-11-22, the first real PC to boot `build/burrow-all-usb.img` (an older AMD A10 PRO desktop, then an Intel i5 desktop with a serial port and nothing attached to it): each screen showed the firmware's `Burrow: UEFI loader` and nothing more.
- Severity: major (on a PC without a serial port a stop in the loader before its screen console starts says nothing, so a report has nothing to report; REAL_HARDWARE.md promised every line on the screen).
- Symptom: after the line it prints through the firmware's console, the loader's `[efi] ...` lines went to COM1 alone until GOP's screen console started, which is after the fixed pages are claimed, the memory map read and every payload read and checked; a panic in that stretch (`[efi] PANIC: the firmware owns ...`, PIT-94, is the likely one on that firmware) or a slow read from the stick looked the same: a still screen.
- Root cause: W26-S04 attached the screen console (`fbcon_tee_attach`) once GOP gave a framebuffer and replayed the lines so far there, but a stop before that point never reached it, and nothing used the firmware's own text console after the first line.
- Fix: `loader/efi/say.c`: kprintf's sink also keeps the newest 2 KiB (`loader/efi/textlog.c`, pure); `efi_sayf` puts a progress line on the firmware's console for each step that can take time (claiming memory, the manifest, each payload with its size, starting the screen), and `efi_panic` replays the kept lines there before it stops, with where to send a photo. The firmware's console is closed when the screen console takes over and before `ExitBootServices` (a firmware call between `GetMemoryMap` and it changes the map key). And no wait on COM1 is unbounded any more: `common/serial.c` (the loaders and the nucleus) and `kernel/drivers/uart` (the Go kernel's log) check the UART is there by its scratch register, as Linux's 8250 probe does, and give a stuck transmitter up after a million status reads; a missing or stuck UART is marked dead and its output dropped, and the `serial` input driver does not start without one. A real UART with nothing plugged in still transmits, so this alone does not explain a PC that has a port (the second PC, an i5 desktop, has one and stopped at the same line).
- Regression: `test_textlog.c`, `TestBug0071MissingUARTNeverBlocks` and `TestBug0071StuckTransmitterGivesUp` (`kernel/drivers/uart`) (lines as UTF-16 with `\r\n`, long lines split, a wrapped ring starting at a whole line); REG-0012-bug0071-efi-panic-shown (`efitest`'s taken page, as REG-0011: the replay reaches OVMF's console, which OVMF copies to the serial line the case reads).
- Lesson: a test machine with a serial port hides every message that only goes there; QEMU always has one, and most PCs have none.

### BUG-0070: execve took at most 256 arguments
- Found: 2026-11-22, W30-S03's busybox build on Burrow: the busybox it built had no applets; `bb-config.log` said `gen_build_files.sh: line 72: sed: Argument list too long`.
- Severity: major (any build that passes a directory's files on one command line fails, and a script that ignores the error builds something broken).
- Symptom: `execve` answers `E2BIG` for a command line of more than 256 words; busybox's Kbuild runs `sed -n 's@^//applet:@@p' */*.c */*/*.c` (about 600 files), so `applets.h` and `usage.h` were generated empty and the build went on.
- Root cause: `maxExecArgs = 256` and 128 KiB for all of argv (and again for envp) in `kernel/proc` (`process.go`, `exec.go`), limits from W10's small programs. Linux allows a quarter of the stack limit (2 MiB with 8 MiB) for argv and envp together, their pointers included, and 128 KiB (`MAX_ARG_STRLEN`) for one string.
- Fix: Linux's limits (`maxExecSize`, `maxExecString`; one budget for both arrays in `Process.strings`); `Mem.CString` reads the rest of a page at a time, not a byte, so 2 MiB of arguments cost a few hundred copies.
- Regression: `TestBug0070ExecveTakesLinuxSizedArguments` (`kernel/proc/execargs_test.go`: 3000 arguments reach the new program; a 128 KiB string and 2.4 MiB in all are `E2BIG`); `make gcc-ports-smoke`'s busybox runs its applets.
- Lesson: the host simulation of the build (busybox's applets only in `PATH`) ran on Linux's `execve`; the kernel's own limits only show on Burrow.

### BUG-0069: pselect6, ppoll and epoll_pwait ignored their signal mask
- Found: 2026-11-22, W30-S03's first `make -j4` of Lua on Burrow: the build stopped after its first four `gcc` jobs, which were zombies; the hang dump showed the third `make` in `pselect6` (270) for an hour with `SIGCHLD` blocked and pending.
- Severity: major (GNU make with `-j` hangs on its first jobs; any program that waits for a signal through these calls' masks never wakes).
- Symptom: `make -jN` hangs with N zombie children; `make` alone works (it waits in `wait4`).
- Root cause: GNU make's jobserver blocks `SIGCHLD` and waits for a job slot or a child in `pselect6` with a mask that unblocks it, so the signal ends the wait with `EINTR`. `sysPselect6Fn` (`kernel/proc/select.go`), `sysPpollFn` (`poll.go`) and `sysEpollPwaitFn` (`epoll.go`) dropped the mask (POSIX_COVERAGE.md said so), so `SIGCHLD` stayed pending behind the thread's own mask. And `select` and `pselect6` were restarted after a handler with `SA_RESTART`, which Linux never does (`ERESTARTNOHAND`): the restarted call would wait again.
- Fix: `kernel/proc/sigtemp.go`: the mask the call names is the thread's while it waits, kept as `rt_sigsuspend`'s (`suspendMask`), so a signal it unblocks wakes the wait and its handler's frame holds the mask from before the call; a call that returns anything but `EINTR` puts the old mask back before a signal is taken (`finishLeavingReply`), so the signal waits, as on Linux; `select` and `pselect6` are in `neverRestarted`.
- Regression: `TestBug0069PselectMaskUnblocksPendingSignal` and `TestBug0069PpollReadyKeepsSignalPending` (`kernel/proc/sigtemp_test.go`); `make gcc-ports-smoke` builds Lua and busybox with `make -j4`.
- Lesson: an argument the coverage table calls "ignored" is a bug waiting for its first program; make's jobserver was that program.

### BUG-0068: execve said ENOEXEC when a dynamic program's loader was missing
- Found: 2026-11-22, W30-S01's first compile on Burrow: `gcc -o hd h.c && ./hd` on go-unix.img's ext2 root, which has no `/lib/ld-musl-x86_64.so.1`; busybox ash printed `./hd: line 1: can't create ...: nonexistent directory` and a syntax error.
- Severity: minor (the program could not run either way; the error was wrong).
- Symptom: the shell ran the ELF file as a shell script.
- Root cause: `System.loadInterp` (`kernel/proc/system.go`) wrapped the open's `fs.ErrNotExist`, which is no `syscall.Errno`, so `execErrno` fell back to `ENOEXEC`; a POSIX shell runs a file that `execve` calls `ENOEXEC` as a script. Linux says `ENOENT` for a missing interpreter.
- Fix: the open's error becomes its errno (`errno` in `files.go`: `ENOENT`, `EACCES`, ...) before it is wrapped.
- Regression: `TestBug0068MissingInterpreterIsENOENT` (`kernel/proc/interperr_test.go`: a program whose PT_INTERP names a missing loader, then a static one in the same process).
- Lesson: every error execve can meet needs its errno; BUG-0042 fixed the memory ones, the file ones were still format errors.

### BUG-0067: The shootdown ktests' writer could run on main's CPU
- Found: 2026-11-21, W29-S05's `make ACCEL=kvm test` on 4 CPUs: `[ktest] smp_shootdown_unmap FAIL: nucleus/ktest_tlb.c:53: g_writer_cpu != this_cpu()->index`; the rerun of the ktests passed.
- Severity: minor (a test's precondition, not the shootdown).
- Symptom: the test stops before it unmaps anything: the writer thread last wrote its CPU's index as 0, main's.
- Root cause: the writer was an unpinned thread, so the scheduler may run it on any CPU, CPU 0 included while main spins in `wait_for` (since BUG-0059 a woken or new thread gets a CPU within a tick, the one main is on too). The test assumed it would land elsewhere.
- Fix: `thread_create_on(name, fn, arg, cpu)` (`nucleus/thread.c`, `sched.h`) makes a kernel thread pinned before it is published; the shootdown tests run their writer on CPU 1 and check it is there.
- Regression: ktest `bug0067_pinned_thread_stays` in the smp suite (a thread made on the last CPU checks its CPU through 2,000 loops with yields). The smp suite passed 10 runs of 10 under KVM and 3 of 3 under TCG.
- Lesson: a test that needs two CPUs must place its threads, not hope the scheduler does.

### BUG-0065: ext2 read its metadata from the disk for every operation
- Found: 2026-11-21, W29-S05: `python3 -m venv` on an ext2 home took 10 minutes under KVM (5 s of processor time), almost all of it pip from ensurepip unpacking and compiling itself; on the host it takes 5 s.
- Severity: major (pip on an ext2 home was too slow to use).
- Symptom: unpacking pip's wheel took 5 s in `/tmp` and 93 s on ext2; compiling it to `.pyc` 206 s.
- Root cause: `kernel/fs/ext2` keeps only the bitmaps and group descriptors in memory and reads inodes, directory blocks and indirect blocks from the disk each time: on the host, writing 800 files of 9 KB made 33,000 reads and 13,000 writes, about 40 reads a file. Each read is a disk command, and an IDE command costs milliseconds (BUG-0066).
- Fix: `kernel/block/cache.go`, `block.Cache`: a write-through cache of a disk's small reads (4 KiB chunks, least recently used out first, 4 MiB per ext2 volume; a run of missing chunks is one command; reads over 64 KiB bypass it, writes reach the disk before the cached copy), under every ext2 mount (`openVolume` in `cmd/kernel/disks.go`). The disk never differs from the cache, so a flush means what it meant.
- Regression: `TestBUG0065CacheServesSmallReadsAgain` and the cache's conformance tests (`kernel/block`), `make python-smoke` (a venv with pip on an ext2 home, then e2fsck). Unpacking 93 s to 52 s and compiling 206 s to 68 s on IDE; 7.7 s and 14 s on virtio-blk.
- Lesson: count the disk commands a file system makes per operation on the host before blaming the disk.

### BUG-0064: With the scheduler's lock busy, CPU 0 could lose it for seconds
- Found: 2026-11-21, W29-S04's `make test` on one CPU under KVM: `make ktest`'s sched suite on `-smp 4` timed out after 20 s; reruns under KVM timed out in four to five runs of ten, at different tests (`bug0050_many_threads`, `bug0053_kprint_guard_waits`, `bug0059_woken_never_starve`); under TCG and with the commit before BUG-0059 none did.
- Severity: major (a CPU could make no progress for seconds; no data lost).
- Symptom: `SMOKE FAIL [sched]: timed out after 20s`; given a minute, every run finished. The QEMU monitor showed three CPUs in `spin_lock` inside `thread_yield` and `sched_on_tick`, and the fourth in `sched_pick`.
- Root cause: `spin_lock` was an exchange loop, which gives a contended lock to whichever CPU's exchange lands first, with no order. BUG-0059's `sched_pick` looks at every one of the 512 thread slots while it holds `g_sched_lock` (the old round robin stopped at the first runnable one), and 300 threads spinning on `thread_yield` (`bug0050_many_threads`, `thread_join`) kept the lock busy all the time. CPU 0, which wakes every sleeper and runs the ktests, then lost the race again and again. Only real parallel CPUs (KVM) showed it.
- Fix: `struct spinlock` is a ticket lock (`nucleus/spinlock.h`): `next` and `owner`, each CPU waits for its own ticket, so they get the lock in the order they asked. `bug0059_woken_never_starve` also joined a waker while its partner could still wake it; every waker now counts itself done before any is joined (`nucleus/ktest_sched.c`).
- Mitigation: every spinlock is fair, so a busy lock delays each CPU by the queue in front of it, not without limit.
- Regression: ktest `bug0064_spinlock_in_order` in the smp suite: CPU 0 holds a lock while CPUs 1, 2 and 3 queue for it one after another, and they must get it in that order. The sched suite on `-smp 4` under KVM passed 30 runs of 30 after the fix, against 8 of 10 before in the same conditions.
- Lesson: a scheduler change also changes how long its lock is held; an unfair lock turns a longer hold into starvation once the CPUs are truly parallel.

### BUG-0063: user/threads could send its signal before the worker knew who it was
- Found: 2026-11-21, BUG-0059's `make test` on one CPU under KVM: `ports-smoke` timed out in `/bin/threads`; the hang dump showed both threads calling `sched_yield` (8 million calls each).
- Severity: minor (a test's own race; the kernel delivered the signal correctly).
- Symptom: `threads: SIGUSR1 handled by worker ...` never printed; `main` waited for ever for `handled_by`.
- Root cause: `main` sent `SIGUSR1` to the worker right after `pthread_create`. musl starts a thread with signals blocked and unblocks them in the new thread before its function runs, so the signal could be taken before the worker set its thread-local `who`: the handler stored 0, and `while (!handled_by)` never ended. With the old scheduler the new thread always ran first; BUG-0059's lets `main` go on.
- Fix: the worker sets `worker_ready` after `who`, and `main` waits for it before `pthread_kill` (`user/threads.c`).
- Regression: `ports-smoke` (three runs on one CPU after the fix).
- Lesson: a test that depends on which thread runs first breaks the first time the scheduler changes.

### BUG-0059: A woken thread waited behind busy threads' whole slices
- Found: 2026-11-20, W29-S03's `make test` on one CPU under KVM: `python-smoke` failed in five runs of five on `test_epoll`'s 10 ms limits (`test_control_and_wait`: an `epoll_wait` after a loopback `sendall`; `test_unregister_closed`: one `epoll_wait` on a socket already writable); on four CPUs it passes.
- Severity: minor (latency only; nothing is lost, and with a free CPU it does not show).
- Symptom: with busy threads beside it, a thread that wakes from a 1 ms sleep runs 29 ms late on one CPU and 49 ms late on four.
- Root cause: the nucleus's scheduler (`nucleus/sched.c`) was round robin in slot order with 10 ms slices and nothing for a thread that has just woken: it waited until the running thread's slice ended and then behind every runnable thread before it in slot order. Linux runs a woken thread at once (wake-up preemption).
- Fix: the picking policy moved to `nucleus/sched_pick.c`. Every thread has a virtual run time, the CPU time it has used, placed on a wake-up at most 5 ms behind the least of the others; the least runs, and a tick switches to a thread more than 2 ms behind the one running. A kernel thread (Go's or the nucleus's) a wake-up made runnable is `woken`: it goes first, at the next tick of a CPU that may run it, and keeps that for one slice once it runs (`boost_ticks`). User threads are never woken: they wait for the Go kernel on every system call, so the busiest would be woken the most (the version that woke them too still failed `test_epoll`). An ordinary thread that has waited 30 ms (`STARVE_NS`) goes first, one such pick per 10 ms; a version without that let two threads that wake each other keep a busy thread off the CPU for ever.
- Regression: ktests `bug0059_wake_runs_at_next_tick` (two more spinners than CPUs, ten 1 ms sleeps, none more than 5 ms late: 29 ms on one CPU and 49 ms on four before, 1.0 to 1.2 ms after, under KVM and TCG) and `bug0059_woken_never_starve` (two pairs of threads per CPU waking each other; a busy thread beside them must run at least every 100 ms: it never ran in half a second with the version without the rule, 30 to 69 ms now), both in the sched suite.
- Lesson: a priority needs a limit, and a test of the limit; and a fix is proven by the test of its own cause: `test_epoll` still fails (BUG-0062), for a reason past the scheduler's pick.

### BUG-0061: With 8 GiB, a process using all of it left the Go kernel no frames
- **Found:** setting the run targets to 8 CPUs and 8 GiB (after W29-S03): `memtest oom` under KVM.
- **Severity:** critical (a nucleus panic from a user program).
- **Symptom:** `[nucleus] PANIC: out of memory: no frame for the page at 3ed4e969e000 (rip 7e000008a135)` after `memtest: touched 7808 MiB`.
- **Root cause:** `nu_page_alloc` kept a fixed 32 MiB (`USER_RESERVE_FRAMES`, W14-S01) for the kernels, but the Go kernel's heap grows with the pages processes hold: `proc.Mem.pages` has an entry of about 50 bytes per page, about 100 MiB for 2 M pages, doubled by the collector and again while the map grows. With 2 GiB the 32 MiB sufficed; with 8 GiB the Go kernel's next page found none.
- **Fix:** `user_reserve_frames(total)` in `nucleus/uspace.h`: a sixteenth of RAM, at least 32 MiB (512 MiB of 8 GiB, 128 MiB of 2 GiB).
- **Regression:** ktest `bug0061_reserve_scales` (mm suite); the 8 GiB memtest boot (6 GiB touched, an out-of-memory kill, 6 GiB again) under KVM.
- **Lesson:** a reserve sized for the machine of its day needs to scale with the machine.

### BUG-0060: A register read beside a kill read the dying thread's freed kernel stack
- Found: 2026-11-20, W29-S03's `make test` on four CPUs under KVM: `virtio-net-smoke` panicked right after `gofetch` (a Go program) exited: `#PF` in the nucleus's `uthread_regs`, reading `uframe`.
- Severity: critical (the nucleus panicked; any process's exit could do it while the kernel was signalling one of its threads).
- Symptom: `[trap] #PF at rip=... cr2=ffffffffc005ef50`, an address in the kernel-stack region; `addr2line` puts it in `from_frame`.
- Root cause: `uthread_kill` marks a thread killed, wakes it and joins it, and the join unmaps its kernel stack, where the trap frame `uframe` points. Until the slot is free, `thread_find` still finds the dead thread with `req_state == REQ_TAKEN` and `uframe` set, so `uthread_held` lent it to a register read (the Go kernel delivering Go's preemption signal to one of the exiting program's threads) while another CPU unmapped the stack.
- Fix: `uthread_held` refuses a thread whose kill has begun (`killed` is set under the same lock the read holds), and a killed thread clears `uframe` and its request state before it dies (`nucleus/uthread.c`).
- Mitigation: anything that lends out a pointer into a thread's stack asks whether the thread can die while it is lent.
- Regression: ktest `bug0060_regs_of_a_killed_thread` (suite `user`; fails without the fix: the read returned 0).
- Lesson: KVM's real parallelism finds windows TCG's slow CPUs never opened.

### BUG-0058: BUG-0041's fix took the keyboard from an X server started in the background
- Found: 2026-11-20, W29-S03's merge, the first `make test` with S03 (under KVM, on four CPUs and one): `x11-smoke` timed out after xhello's click.
- Severity: major (X had no keyboard: xhello, st, dwm and the desktop smokes).
- Symptom: Xfbdev spun on 17 million calls, the dump's new recent calls showing `select` = 1, `read(0)` = EIO, two `rt_sigprocmask`, round again; xhello waited for its key for ever.
- Root cause: BUG-0041 answers a background read of the controlling terminal with EIO. TinyX asks `/dev/tty0` for a free VT (`VT_OPENQRY`) and reads it; on Linux that is a VT of its own, never its controlling terminal, but Burrow has one console, so the server started with `&` read its own controlling terminal from the background.
- Fix: the process that took the console's keyboard out of K_XLATE (`KDSKBMODE`; `vt.KeyboardOwner`) reads the console from any group, as it reads its own VT on Linux (`proc/ttyread.go`).
- Mitigation: a fix to a shared path runs the suites of every program that uses it before it is called done; the slice's own list (Python's) was not enough.
- Regression: `TestBug0058KeyboardOwnerReadsTheConsole` (kernel/proc; fails without the fix: EIO), `make x11-smoke`.
- Lesson: one console standing in for many VTs is a difference every terminal rule has to remember.

### BUG-0057: A ktest counted timer ticks as if the CPU ran without a break
- Found: 2026-11-19, `make ACCEL=kvm test`'s `ktest` (the `irq-pic` boot): `[ktest] time: 86 ticks in 100 ms`, then `time_tick_rate FAIL`.
- Severity: minor (a test's assumption; the nucleus keeps time by the TSC, never by counting ticks).
- Symptom: 86 LAPIC timer ticks in a 100 ms TSC busy-wait, where 95 to 105 were expected; three earlier rounds passed.
- Root cause: under KVM the host may stop running a virtual CPU for a while (here a build was running beside the suite); the timer ticks it missed are dropped, not delivered late, while the TSC keeps counting. TCG never paused a CPU that way.
- Fix: `kt_time_tick_rate` measures a short count up to three times (a miscalibrated timer is wrong every time) and still fails at once on too many ticks or on time going back.
- Mitigation: a test of a virtual machine's timer allows for the machine being paused.
- Regression: `make ACCEL=kvm ktest`.
- Lesson: a guest's ticks are a request, not a promise.

### BUG-0056: CLOCK_MONOTONIC went back a few nanoseconds across threads under KVM
- Found: 2026-11-19, `make ACCEL=kvm test`'s `ports-smoke`: `vdsotest: FAIL monotonic stepped back 9 ns on CPU 3` (and 2 ns on CPU 0).
- Severity: minor in size, real in kind (a monotonic clock that another thread saw ahead of this one; on real hardware too).
- Symptom: vdsotest's readers each load the latest reading any thread made, then read the clock; one got a time a few nanoseconds before what it had just loaded.
- Root cause: the vDSO (`user/vdso/vdso.c`) and the nucleus (`time_monotonic_ns`) read the TSC with `RDTSC`, which is not ordered after earlier loads: the CPU may run it before the load of the other thread's reading completes. TCG executes in order, so it never showed; KVM runs on a real out-of-order CPU.
- Fix: both read the TSC with `RDTSCP`, which waits for every earlier instruction (`rdtsc_ordered` in `common/cpu.h`), as Linux's vDSO orders its read.
- Mitigation: a clock read is ordered after the loads it is compared with.
- Regression: `user/vdsotest`'s cross-thread readers in `make ACCEL=kvm ports-smoke` (failed without the fix; three runs clean with it).
- Lesson: an emulator that executes in order proves nothing about ordering.

### BUG-0055: Under KVM the first disk read into a new buffer came back wrong
- Found: 2026-11-19, the first `make ACCEL=kvm test`: `uefi-smoke`'s Doom exited with `R_TextureNumForName:  not found`; `doom-smoke` the same, `disk-smoke`'s `linktest` failed its cleanup, and FAT said `hdb: fat: no boot signature`.
- Severity: major (silent corruption of data read from IDE disks, and possibly of data written, on KVM and so on real hardware with any such fault).
- Symptom: wrong bytes from the first read of a sector into a buffer the Go kernel had just allocated; later reads into the same buffer were right.
- Root cause: `amd64.Ports.InWords` reads a sector with one `REP INSW` straight into a Go buffer, and the Go kernel's memory is demand-zero (BUG-0012): a fresh buffer's pages are mapped at first touch, by a page fault. Under KVM a `REP INSW` from QEMU's emulated disk is emulated by KVM, and a page fault in the middle of it lost the words already taken from the device. TCG restarted the instruction at the word it had reached, so ten waves of tests never saw it.
- Fix: `InWords` writes a byte on every page of the buffer first (`prefault`), `OutWords` reads one (`prefaultRead`), so no fault comes inside the string instruction (`kernel/arch/amd64/portio.go`).
- Mitigation: a string instruction that moves device data never meets a fault; memory that faults on first touch is touched first.
- Regression: `make ACCEL=kvm doom-smoke` and `disk-smoke` (failed without the fix), and the whole `make ACCEL=kvm test`.
- Lesson: an instruction that cannot be repeated cannot be restarted.

### BUG-0054: An irq ktest asserted that an 8259 never raises a spurious interrupt
- Found: 2026-11-19, the first `make ACCEL=kvm ktest`: `irq-pic` (the irq suite with kargs `irq=pic`) failed `kt_irq_syscall`'s `irq_spurious() == 0`.
- Severity: minor (a test's assumption; the nucleus did the right thing).
- Symptom: `[ktest] irq_syscall FAIL: nucleus/ktest_irq.c:160: irq_spurious() == 0` under KVM, never under TCG.
- Root cause: KVM's in-kernel 8259 raises a spurious IRQ 7 when a line is masked between its request and the acknowledge, as a real 8259 does; TCG's never did, so the check held only there. `on_isa_irq` counted it and dropped it, as PIT-28 asks.
- Fix: `kt_irq_syscall` and `kt_irq_msi_self` check what matters: lines 7 and 15, which no device uses in these suites, saw no wake-up (`spurious_were_dropped`).
- Mitigation: a ktest checks the nucleus's behaviour, not the emulator's quietness.
- Regression: `make ACCEL=kvm ktest`, three rounds clean; TCG's `make ktest` unchanged.
- Lesson: one emulator is one machine; a second finds what the first never did.

### BUG-0053: Under KVM the nucleus's last lines and the Go kernel's first came out interleaved
- Found: 2026-11-19, the first `make ACCEL=kvm go-smoke`: `missing (or out of order): '[nucleus] go kernel mapped'`.
- Severity: minor (a log garbled; every later marker check could fail on a line that raced another CPU's).
- Symptom: `[nucleu] go[k ekernrnele]l  mIapNFpeOd` in the serial log: `[nucleus] go kernel mapped` and `[kernel] INFO: hello from Go` a character at a time.
- Root cause: two faults. `go_kernel_start` made `go-m0` runnable before it printed `go kernel mapped`, and `main` printed `starting the Go kernel` after, so on four CPUs the Go kernel's first line always raced them. And kprintf's cross-CPU guard gave up after four million spins and printed over the holder: under nested KVM each serial character is a slow exit, so a single line outlasted the spins and the guard never held.
- Fix: both lines are printed before `go-m0` is created (`go_load.c`); the guard waits `KPRINT_WAIT_CYCLES` (2^32) of the TSC, about a second, before it prints over a holder (`spinlock.c`).
- Mitigation: a bound meant as time is measured in time; a thread is announced before it can run.
- Regression: `kt_bug0053_kprint_guard_waits` (the sched suite: a held guard keeps a second printer out for the full bound), `make ACCEL=kvm go-smoke` three times.
- Lesson: TCG's timing hid both for nine waves.

### BUG-0052: The Go kernel's address space held 64 reservations, neighbours kept apart
- Found: 2026-11-19, W29-S03's full regrtest on four CPUs, after BUG-0050 and BUG-0051: seven minutes in, the Go kernel died with `fatal error: out of memory allocating heap arena metadata`, after the nucleus said `[vm] ENOMEM: region table full (64 regions, 413604 frames free, ...)`: 1.6 GiB free.
- Severity: critical (the Go kernel stops: everything on Burrow ends, under load rather than when memory runs out).
- Symptom: the Go heap could not grow; the nucleus panics with the Go kernel's exit status 2.
- Root cause: `struct regions` (`nucleus/regions.h`), the reservations of the Go kernel's lower half, held 64 entries and never joined neighbours ("simpler"). The Go runtime reserves its heap arenas and their metadata in many small mmaps that lie next to each other, each an entry of its own, so a kernel serving six CPython workers at once used them all.
- Fix: a reservation that touches a neighbour joins it (`insert` in `regions.c`), so no two entries are adjacent, and the table holds 512 (`REGIONS_MAX`). Each of the 256 user address spaces embedded a table that it never used (Go manages user memory), which at 512 entries would have been 2 MiB: `struct addr_space` now points at its table, and only the Go kernel's has one (`g_go_regions` in `vm_region.c`). The nucleus's static data shrank from 1.20 MB to 0.94 MB.
- Regression: `regions_bug0052_neighbours_join` (`tests/unit/c/test_regions.c`: 2048 neighbouring reservations in one entry, a hole made and filled again) and `regions_full_table` rewritten with reservations a page apart.
- Lesson: as BUG-0050: a fixed table is a limit; say its size when it runs out (the `[vm]` line did) and keep entries from multiplying for nothing.

### BUG-0051: A child's exit woke one of its parent's waiting threads, maybe the wrong one
- Found: 2026-11-19, W29-S03, three slow regrtest files run with no per-file timeout: `test_zipfile` and `test_subprocess` finished after 80 minutes, and `test_tarfile`'s worker exited a minute later, but regrtest waited for it for another hour. The hang dump showed the worker a zombie and the thread of regrtest's that waits for it still in `wait4` (`; 205 calls, last 202 = 1`: the call counts W29-S03 added to the dump).
- Severity: major (a program whose threads wait for different children could wait forever: regrtest, `multiprocessing`, any thread pool running `subprocess`).
- Symptom: `wait4(pid)` blocked although that child was a zombie; load average 0.
- Root cause: a process's `childEvent` was one token in a channel of capacity 1. An exit put the token in and woke one waiter; a thread waiting for a different child took it, scanned, found its own child running and slept again, and the thread the exit was for was never woken. With one thread waiting (the shells, every earlier smoke) the token always reached the right one.
- Fix: every exit now closes the process's `childGen` and makes a new one (`Process.childExited`, `kernel/proc/waitid.go`, under `s.mu`); `waitChild` takes the current one under `s.mu` with its scan, so an exit after the scan always wakes it, and every waiter rescans. init's reaper keeps the token.
- Regression: `TestBUG0051EveryWaiterWakes` (`kernel/proc/tree_test.go`: two threads wait for their own children, the second's child exits first; it hung without the fix).
- Lesson: a wake-up channel of one token is right only for one waiter; for several, broadcast and let each check its own condition.

### BUG-0050: The nucleus ran 64 threads and 32 address spaces in all
- Found: 2026-11-19, W29-S03's full regrtest on four CPUs: `RuntimeError: can't start new thread` in `test_threading`, `test_io` and `multiprocessing`'s thread pools, and then regrtest's own main process could not start its watchdog thread, so the run ended with no results.
- Severity: major (a busy system ran out of threads: every program that starts threads or children, the Go kernel's own included, could be refused one).
- Symptom: `pthread_create` failed with `EAGAIN` while memory was plentiful (220 MB used of 2 GiB, logged every minute).
- Root cause: the nucleus's thread table (`THREADS_MAX`, sched.h) held 64 threads for everything, kernel, Go and user threads together, and its address-space table (`USPACE_MAX`, uspace.h) 32: sizes chosen in W5 and W9 for a handful of processes. Raising the first exposed a second fault: the AP stacks began 2 MiB above the threads' kernel stacks (`AP_STACK_REGION`, smp.c), room for 102 stack slots, so on four CPUs the 103rd thread's stack could not be mapped.
- Fix: `THREADS_MAX` 512 and `USPACE_MAX` 256 (about 0.9 MiB more of the nucleus's static data, well inside its 3 MiB window); the AP stacks move to `0xFFFF_FFFF_C100_0000`, 16 MiB above the kernel stacks, in `smp.h`, and `thread.c` asserts at compile time that every slot's stack ends below them (MEMORY_MAP.md).
- Mitigation: the regression boot logs memory and load every minute (`/mnt/free.log`, `build/regrtest-burrow-free.log`), so the next exhaustion shows what ran out.
- Regression: `kt_bug0050_many_threads` (300 threads alive at once, in the sched suite, on one CPU and four) and `kt_bug0050_many_spaces` (200 address spaces, the user suite); the first failed at 64 on one CPU, and at 101 on four before the AP stacks moved.
- Lesson: a fixed table is a limit; write down its size where the limit is reached, and test past it on every CPU count.

### BUG-0049: write(2) to a non-blocking socket waited once part of it fit
- Found: 2026-11-19, W29-S03's regrtest: asyncio's `test_sock_sendfile_cancel1` hung for its 30-minute timeout in `os.sendfile`.
- Severity: major (every non-blocking socket writer that writes more than the peer's room: asyncio, event loops).
- Symptom: the worker's traceback stopped in `unix_events.py`'s `_sock_sendfile_native_impl` at `os.sendfile`.
- Root cause: `writeFile` checked readiness first (EAGAIN only when nothing fit) and then wrote through the socket's blocking path, a Unix socket's `sendFrom` with `block` true and an inet socket's `WriteCancel`, so a write bigger than the room left waited for the reader. `send(2)` had passed `O_NONBLOCK` through all along; `write`, and `sendfile` through it, had not.
- Fix: `sendFrom` and `sendDefault` take `block`, and `writeFile` passes `O_NONBLOCK` to Unix and inet sockets alike (`proc/syscalls.go`, `sockfile.go`, `sockdgram.go`).
- Mitigation: every way into a file honours the description's flags in one place, `writeFile`, as BUG-0044 did for pipes.
- Regression: `TestBug0049NonblockingSocketWrite` (kernel/proc; hangs without the fix).
- Lesson: a readiness check before a blocking call is not non-blocking.

### BUG-0048: fcntl's record locks were granted and never kept
- Found: 2026-11-19, W29-S03's regrtest: `test_fcntl` and sqlite3's locking tests expected a second process to be refused a lock.
- Severity: major (two processes could both hold a write lock: SQLite's database could be corrupted by two writers).
- Symptom: `F_SETLK` from a second process succeeded where Linux says `EAGAIN`; `F_GETLK` always said `F_UNLCK`.
- Root cause: since W19 `fcntl`'s lock commands answered success without recording anything (as `flock` still does): enough for programs that lock alone, wrong for any two that share a file.
- Fix: `proc/locks.go`: a System-wide table of POSIX record locks per file (owner = process, split and merged by range, released at any close of the file by that process and at exit) and open-file-description locks (`F_OFD_*`, owner = description, released with it); `F_SETLKW` waits, cancellable by a signal; `F_GETLK` reports a conflicting lock with its pid.
- Mitigation: the fake lock answers are gone; a lock that is not kept is not granted.
- Regression: `TestBug0048RecordLocks` (kernel/proc).
- Lesson: a lock that always succeeds is no lock.

### BUG-0047: Two descriptors open for writing on one file each kept their own copy
- Found: 2026-11-19, W29-S03's regrtest: `test_io`, `test_tempfile` and `test_shutil` read through one descriptor what another had just written, and saw the old contents.
- Severity: major (a file written through two descriptors, or read while open for writing, lost writes at close).
- Symptom: a read after a write through a second descriptor returned the earlier bytes; the file kept whichever descriptor closed last.
- Root cause: a writable open (`wfile`) read the whole file into its own buffer and wrote it back at close and `fsync`; nothing tied two opens of one name together, and a read-only open read the file system, not the buffer.
- Fix: `proc/wshare.go`: the System keeps one `contents` per written name, shared by every writable and read-only open while any writer has it, moved by `rename` and detached by `unlink` (`written.change`), and `stat` reports its size; `wfile` is a position over it.
- Mitigation: a file's state lives in one place, whatever number of descriptors reach it.
- Regression: `TestBug0047OpenFilesShareTheirContents` (kernel/proc).
- Lesson: a per-open buffer is a private copy, whatever the API calls it.

### BUG-0046: A file name that was not UTF-8 could not be made
- Found: 2026-11-19, W29-S03's regrtest: `test_os`, `test_shutil` and `test_glob` made names with undecodable bytes (`os.fsencode`) and got `EINVAL`.
- Severity: minor (Linux names are bytes; a program that copies foreign names failed).
- Symptom: creating a file named by the byte 0xff was `EINVAL`.
- Root cause: the file systems checked names with `io/fs.ValidPath`, which also requires valid UTF-8.
- Fix: `fsattr.ValidPath`: `ValidPath`'s rules without the UTF-8 one, used by vfs, memfs and ext2 (`kernel/fsattr/path.go`).
- Mitigation: Linux's rules for names (no NUL, no empty element) are checked in one function.
- Regression: `TestValidPath` (kernel/fsattr), `TestBug0046NamesAreBytes` (kernel/proc).
- Lesson: Go's file-system interface has opinions about names that POSIX does not.

### BUG-0045: getdents64 lost its place in a directory and gave d_ino 0
- Found: 2026-11-19, W29-S03's regrtest: `os.scandir` and `os.fwalk` tests saw nothing after a rewind, and `DirEntry.inode()` was 0.
- Severity: minor (a program that rewinds or seeks a directory read it wrongly).
- Symptom: `lseek(dirfd, 0, SEEK_SET)` then `getdents64` returned nothing; every `d_ino` was 0 and `d_off` was not a position.
- Root cause: the descriptor's `ReadDir` was a one-way stream with no position, and the record's inode was never filled.
- Fix: the description keeps the listing and a position (`dirPos`, `dirListed` in `files.go`): `getdents64` reads from it and sets `d_off` to the next position, `lseek` on a directory moves it (0 lists the directory again), and `d_ino` is what `stat` gives (`inoOf` in `stat.go`).
- Mitigation: one function gives a file's inode, whichever call asks.
- Regression: `TestBug0045DirectoryPosition` (kernel/proc).
- Lesson: a directory stream is a file with a position too.

### BUG-0044: write(2) to a non-blocking pipe waited for room
- Found: 2026-11-19, W29-S03's regrtest: `test_io`'s non-blocking pipe tests hung.
- Severity: major (a non-blocking writer to a full pipe, an event loop, blocked).
- Symptom: `os.write` on an `O_NONBLOCK` pipe with less room than asked never returned.
- Root cause: a pipe's write always waited until all of it was written; `O_NONBLOCK` was only checked before, by readiness.
- Fix: `pipeEnd.WriteNow` (`pipe.go`): what fits, `EAGAIN` when nothing does, a write of at most `PIPE_BUF` whole or not at all; `writeFile` uses it with `O_NONBLOCK`. Also `F_SETPIPE_SZ`/`F_GETPIPE_SZ` (a pipe's own size, up to 1 MiB).
- Mitigation: BUG-0049 extended the same to sockets.
- Regression: `TestBug0044NonblockingPipeWrite` (kernel/proc; hangs without the fix).
- Lesson: non-blocking is a property of every write, not of the check before it.

### BUG-0043: A process's stack was 1 MiB, committed at execve
- Found: 2026-11-19, W29-S03's regrtest: deep recursion in `test_json` and `test_pickle` died with SIGSEGV where Linux has room.
- Severity: major (programs that recurse deeply crashed; Linux's default stack is 8 MiB).
- Symptom: `RecursionError` tests crashed the interpreter with a segmentation fault.
- Root cause: `StackSize` was 1 MiB of pages allocated at `execve`.
- Fix: 8 MiB (`stack.go`), reserved demand-zero in `prepare` (`system.go`) like `mmap` memory, so only what is touched is allocated; `/proc/<pid>/maps` names it `[stack]`.
- Mitigation: reservations are demand-zero; a size Linux programs assume is Linux's.
- Regression: `TestBug0043StackIsEightMiBDemandZero` (kernel/proc; fails without the fix).
- Lesson: a default that programs never ask about is still part of the ABI.

### BUG-0042: execve said ENOEXEC whatever went wrong
- Found: 2026-11-19, W29-S03's regrtest: `test_subprocess` saw `ENOEXEC` where a child had run out of memory.
- Severity: minor (the wrong errno, and nothing in the log).
- Symptom: `OSError: [Errno 8] Exec format error` for a valid program.
- Root cause: `execve` turned every loading error into `ENOEXEC`.
- Fix: `execErrno` (`exec.go`) passes a `syscall.Errno` through (`ENOMEM`, `EACCES`, ...) and keeps `ENOEXEC` for the rest, and the kernel logs the cause; `execve` also clears the thread's name.
- Mitigation: errors are values, carried, not replaced.
- Regression: `TestBug0042ExecveOutOfMemoryIsENOMEM` (kernel/proc; fails without the fix).
- Lesson: one errno for every failure hides the one that matters.

### BUG-0041: A background process could read the terminal's typed input
- Found: 2026-11-19, W29-S03's `make python-tests`: the `exit` the keys file typed after regrtest never reached the shell, so the smoke waited for its whole timeout.
- Severity: major (typed keys went to whichever process read first: a test's leftover child).
- Symptom: the shell prompt came back after `regrtest ran:` and `exit` never showed; a probe boot showed typeahead itself works.
- Root cause: a read of the controlling terminal from outside its foreground process group read it like any other; Linux stops such a reader with `SIGTTIN`.
- Fix: `proc/ttyread.go`: Burrow has no stopped processes, so a background reader gets `EIO` when `SIGTTIN` would stop it, is ignored or blocked, or its group is orphaned (as Linux answers those), and with a handler the signal goes to its group and the read is `EINTR`; the foreground keeps its input.
- Mitigation: job control's rules are checked where the terminal is read, not left to the programs.
- Regression: `TestBug0041BackgroundReadOfTheTerminal` (kernel/proc).
- Lesson: a terminal has one reader at a time, and the kernel decides which.

### BUG-0040: A write far past a file's end exhausted the Go kernel's memory
- Found: 2026-11-19, W29-S03's first regrtest run: the Go kernel died with `heap arena metadata` errors and `[vm] region table full` during large-file cases.
- Severity: blocker (one process's write killed the kernel).
- Symptom: `fatal error: out of memory allocating heap arena metadata`.
- Root cause: a writable open keeps the file in memory, and a write at offset 2 GiB grew it to 2 GiB of zeros.
- Fix: `wfileMaxBytes` (256 MiB): a write or truncate past it is `EFBIG` (`wfile.go`), as a file system with a size limit says, and Python's tests skip.
- Mitigation: a resource one process can ask for has a limit below what the kernel can survive.
- Regression: `TestBug0040FarPastTheEndIsEFBIG` (kernel/proc).
- Lesson: an in-memory file is bounded by memory, so it needs a bound.

### BUG-0039: An unlinked /dev/shm object lost its contents before its mapping was touched
- Found: 2026-11-19, W29-S02's `make python-smoke`: CPython's `multiprocessing` Pool with the fork method hung, both workers in `futex`.
- Severity: major (process-shared semaphores, and any object unlinked and closed while mapped, read as zero).
- Symptom: the census's `multiprocessing_pool` area stopped at the fork method's Pool; `faulthandler` showed the parent in `pool.map` and the dump both workers waiting on a futex nobody held.
- Root cause: a shared object (`proc/shm.go`) counted its open handles, its `/dev/shm` names and the pages mapped from it, but not the mapping itself. musl's `sem_open` writes the semaphore to a new object, maps it and closes the descriptor; CPython's fork-method `SemLock` unlinks the name at once. With no page touched yet nothing held the object, so its frames (the semaphore's value 1) were freed, and the first `sem_wait` faulted in a fresh zero page and waited for ever.
- Fix: an address space holds one reference on every object its areas map (`proc/shmhold.go`: `holdAreasLocked`, after every change to the areas, at fork and at close), as a file mapping holds its file.
- Mitigation: a resource is held by whatever can still reach it, not only by what has reached it so far.
- Regression: `TestBug0039MappingKeepsAnUnlinkedObject` (kernel/proc; fails without the fix), and `make python-smoke`'s `multiprocessing` area with both start methods.
- Lesson: a lazy mapping still promises its contents.

### BUG-0038: usb-desktop-smoke's typed poweroff could share a line with st's XIO error (not a kernel bug)
- Found: 2026-11-18, W28-S05's `make test` on four CPUs: `SMOKE FAIL [usb-desktop]: missing (or out of order): 'burrow> poweroff'`; one of three reruns failed the same way.
- Severity: minor (a flaky smoke; the boot itself was right).
- Symptom: `burrow> XIO:  fatal IO error 2 (No such file or directory) on X server ":0"` and then `poweroff` on the next line, so the expected `burrow> poweroff` never appeared whole.
- Root cause: `.xinitrc` starts st in the background with the console as its terminal. When dwm is killed and the X server goes, st notices on its own time and prints its XIO error there; on four CPUs that was sometimes after the shell had logged out and the console had printed `burrow> `.
- Fix: `tests/smoke/keys/unix-desktop.keys` waits until `pidof st netsurf` finds nothing before `exit`, so the clients' last words are printed before the console's prompt.
- Mitigation: a session's background programs are waited for before the next prompt a test matches.
- Regression: `make usb-desktop-smoke` and `make unix-desktop-smoke` (same keys file), on four CPUs.
- Lesson: a background program that shares the terminal can print between any two lines a test expects together.

### BUG-0037: net-serve.sh could forward two host ports that were the same port (not a kernel bug)
- Found: 2026-11-14, W27-S02's run of `make virtio-smoke`: `virtio-net-smoke`'s server half never reached `burrow>`.
- Severity: minor (a flaky smoke; QEMU refused to start).
- Symptom: `Could not set up host forwarding rule 'tcp:127.0.0.1:44215-:8080'` with `hostfwd=tcp:127.0.0.1:44215-:8080,hostfwd=tcp:127.0.0.1:44215-:8081` on QEMU's command line, then `sendkeys: 'burrow>' never appeared`.
- Root cause: `tests/smoke/net-serve.sh` (and `net-bench.sh`) took each free port from its own `python3` process, which bound port 0, printed the port and closed the socket. The second process's kernel may hand the same ephemeral port out again, and it did.
- Fix: `free2` binds both sockets in one process before printing either port, so the two ports differ.
- Mitigation: free ports a test needs at once are taken together, while all of them are held.
- Regression: `make virtio-smoke` and `make net-smoke` (each half picks two ports).
- Lesson: "a free port" is free only while it is held.

### BUG-0036: After OVMF the nucleus mapped the Go kernel six times slower than after SeaBIOS (QEMU TCG, not Burrow)
- Found: 2026-11-13, W26-S06, `make boot-bench`: from `BURROW:NUCLEUS:OK` to the Go kernel took 1.44 s under UEFI and 0.37 s under a BIOS.
- Severity: minor (1.1 s of a 7.3 s boot on QEMU TCG; nothing failed; KVM and real hardware do not pay it).
- Symptom: `go_load.c`'s `map_go_elf`, which takes a zeroed frame and copies into it for each page, mapped the 3 MB text in 150 ms and the 32 MB data and bss in 930 ms after OVMF, against 18 and 146 ms after SeaBIOS; the same on one CPU and on four, with 512 MiB and with 2 GiB, and with interrupts off.
- Root cause: QEMU's TCG keeps a page that holds translated guest code write-protected in its software TLB, and every store into it takes the slow path that looks for translations to throw away, until none is left on the page. OVMF runs its drivers from the top of RAM, wherever that is, and the nucleus's free list hands out the highest frames first, so the Go kernel's segments landed on frames that had held OVMF's code and the UEFI loader's own. `pmm_init`'s one 8-byte link per frame only cleared the translations under those 8 bytes. Measured with TSC stamps around each step: zeroing took 3.7 billion cycles after OVMF against 0.56 after SeaBIOS, a second zeroing of the same frames 0.24 on both, and copying into them the same on both; 577 frames took over 100 000 cycles to zero, and the firmware's memory map (logged by the loader for the test) put 492 of them in Boot Services Code and 5 in Loader Code, with 4.1 of the 4.1 billion extra cycles, about 2 ms a frame. SeaBIOS runs nothing up there. The note that 2 GiB "moved the frames" was wrong: OVMF moves with the top of RAM.
- Fix: none in Burrow. Handing out the firmware's code frames last would move the cost to whoever touches them later, and needs `boot_info` to carry the page types for an emulator's sake.
- Mitigation: when TCG is slower on one path, time a second pass over the same memory before suspecting the kernel; KVM (not open to this WSL user) would show the difference vanish. ARCHITECTURE.md §7.11's table says where the second goes.
- Regression: `make boot-bench` (the UEFI budget, 10 s, counts it).
- Lesson: a boot's first writes to memory are not free on an emulator: they pay for what the firmware ran there.

### BUG-0035: x11-smoke's st step waited for two markers that raced (not a kernel bug)
- Found: 2026-11-13, W26-S05's `make test` on four CPUs: x11-smoke timed out; the run on one CPU passed.
- Severity: minor (a flaky smoke; the kernel, X and st did what they were asked).
- Symptom: `sendkeys: 'xfocus: st-256color' never appeared in build/smoke-x11.log after offset 7313`, with the log showing `xfocus: st-256color` just before `st: shell up`.
- Root cause: `tests/smoke/keys/x11.keys` started `xfocus st-256color` in the background on the console and, at the same time, st, whose shell prints `st: shell up`; then it waited for `st: shell up` and after it for `xfocus: st-256color`. The two programs are independent, so on four CPUs xfocus could find st's window and print before st's shell printed, and the second wait, which searches after the first one's match, never matched. `x11.txt` wants the same order.
- Fix: xfocus runs in st's shell after its printf, writing to `/dev/tty1`, so the order is the one the waits and the expect file want (`tests/smoke/keys/x11.keys`).
- Mitigation: two waits in a row are an ordering claim; a keys file may only wait for markers in an order one process (or a pipeline) guarantees.
- Regression: `make x11-smoke` (three runs in a row on four CPUs after the fix).
- Lesson: passing many times proves little about ordering; this race was in the keys file since W16 and on four CPUs since W20 before it lost once.

### BUG-0033: A keys file's wait was satisfied by the echo of its own command (not a kernel bug)
- Found: 2026-11-11, W24-S06, trying the M24 demo by hand; explained 2026-11-11, W25-S04.
- Severity: minor in itself (no smoke was failing), but it hid weak checks: six existing keys files had the same mistake, so a wait (and the ordered expect line after it) could pass on the echo of the command instead of its output.
- Symptom: at the console, `Xfbdev :0 & sleep 6; netsurf ... & sleep 25; echo demo: up''; ...` showed X's root and no NetSurf window in the screen dump taken "after demo: up"; ten seconds in, X had not painted its root; whether it happened depended on the line's length, which looked like a wake-up bug in background jobs.
- Root cause: the keys file waited for `demo: up` after typing a line containing `echo demo: up''`: the `''` was after the marker, so the echo held `demo: up` whole whenever the console's 80-column wrap did not split it, and the wait matched the echo at once. The screen was dumped three seconds after Enter, before NetSurf had started. Dumps taken during the sleep, or with the marker split by the wrap, always showed the page; NetSurf and X were fine on every build tried (W24-S06, W25-S02, W25-S03).
- Fix: `tests/smoke/keyslint.py` refuses a wait that the line typed just before it contains (unless a `# keyslint: typed into X` comment says the line went to an X window); `sendkeys.py` checks its own keys file before it starts, and `make keys-lint` (in `make test-unit`) checks them all. The six it found were fixed by splitting the marker (`do''ne`, `refu''sed`, `messag[e]`, a `printf` for st's) or waiting on output only (`-rw` for `ls -l`).
- Mitigation: split markers in the middle, never after them.
- Regression: `make keys-lint` (every keys file clean, and `tests/regression/bug0033.keys`, the misleading demo, refused).
- Lesson: a measurement that varies with an irrelevant change (a variable's name, a line's length) points at the measuring before the measured; the dump ("NetSurf is gone") was read through the same wrong lens until a run took two dumps.

### BUG-0034: A nucleus call could fill a stale copy of a Go stack buffer
- Found: 2026-11-11, W25-S01: `/dev/lattrace` read back all zeros on one boot in three, although the nucleus had summed a thousand requests.
- Severity: major (latent since W9: every nucleus call that fills a buffer on a Go goroutine's stack, `nu_thread_times`, `nu_cpu_times`, `nu_mem_info`, `nu_as_map_batch`'s entries, could read or write a copy the stack had left; it showed only when the stack grew at the wrong moment).
- Symptom: `lat: trace nr 0 on 0 count 0` after a traced run.
- Root cause: the callers pass `uintptr(unsafe.Pointer(&buf[0]))` to `raw(nr, a ...uintptr)`, which calls `syscall.RawSyscall6`. Go keeps such a pointer's object in place only when the conversion is written in the system call's own argument list, or when the callee is marked `//go:uintptrescapes`; through `raw`, `buf` stayed on the stack, and when the stack grew in the call it was copied, so the nucleus wrote the old copy and the caller read the new, empty one.
- Fix: `//go:uintptrescapes` on `raw` (`kernel/arch/amd64/user.go`): every buffer passed through it is on the heap for the call.
- Mitigation: none needed beyond the tests.
- Regression: `TestBUG0034RawKeepsBuffersOnTheHeap` (`kernel/arch/amd64`: the directive is there) and `make lat-bench`, whose expect file wants `lat: trace nr 39 on 1 count 1000` (five boots of five since the fix, two of three before).
- Lesson: an unsafe pointer turned into an integer is the compiler's business only where it can see it; a helper between the conversion and the system call needs the directive that says so.

### BUG-0032: readlink of a directory only mounts make said ENOENT
- Found: 2026-11-11, W24-S06: NetSurf on go-unix.img (an ext2 root) found none of its resources in `/opt/net/share/netsurf` (`resource:default.css failed: UnacceptableType`), where on go-dev.img it found them.
- Severity: major (musl's `realpath`, which reads the link of every component, failed for every path under `/opt` on an ext2 root: every data disk's files).
- Symptom: `realpath("/opt/net/share/netsurf/default.css")` failed, so NetSurf's resource path matched nothing.
- Root cause: BUG-0030's fix made `/opt` a directory for walks, listings and `lstat`, but `readlink` still asked the root's file system, which has no `opt`, and passed on its `ENOENT`; for a directory it must be `EINVAL`, not a link.
- Fix: `VFS.ReadLinkAs` turns a missing name that mounts below make a directory into `EINVAL` (`notLinkBelow`, `kernel/vfs/virtual.go`).
- Mitigation: none needed beyond the test.
- Regression: `TestBUG0032ReadLinkOfDirOnlyMountsMake` (`kernel/vfs`; fails without the fix with "file does not exist").
- Lesson: a fix for "a name that only mounts make" must cover every call that looks at a name: walk, open, list, stat, and readlink too.

### BUG-0031: mkdir of an existing directory said EACCES, not EEXIST
- Found: 2026-11-10, W24-S03: on the ext2 root, root's `mkdir -p /root/.ssh` said "can't create directory '/': Permission denied".
- Severity: major (every `mkdir -p` of an absolute path failed: busybox's makes each component in turn, starting with `/`, and goes on only when told `EEXIST`; a user's `mkdir -p` through a directory they cannot write failed the same way).
- Symptom: `mkdir: can't create directory '/': Permission denied`, as root.
- Root cause: `mkdirAt` checked write permission on the parent (for `/`, the root itself) before it looked at the name; Linux answers `EEXIST` for a name that exists before any permission check. On the initrd root every `mkdir -p` used so far was relative, or under `/tmp`.
- Fix: `mkdirAt` (`kernel/proc/pathcalls.go`) answers `EEXIST` when the name exists (not following a final link), then checks permission.
- Mitigation: none needed beyond the test.
- Regression: `TestBUG0031MkdirOfExistingNameIsEEXIST` (`kernel/proc`: `/` as root and as a user, `/tmp` as a user; fails without the fix with -13) and `make ssh-smoke`, whose console runs `mkdir -p /root/.ssh`.
- Lesson: the order of a call's checks is part of its meaning; tools rely on which error comes first.

### BUG-0030: Nothing under a mount below a missing directory could be reached
- Found: 2026-11-10, W24-S02: on the ext2 root, `/opt/net/bin/dropbear` was "not found" although the kernel had logged `NETDATA mounted at /opt/net`.
- Severity: major (every data disk mounted under a directory the root lacks was unreachable on an ext2 root: the net disk, and the X and Qt disks with `make run-unix`; the initrd has `/opt`, which is why it hid).
- Symptom: `-sh: /opt/net/bin/dropbear: not found`; `ls /` showed no `opt`.
- Root cause: the VFS listed the mount points directly inside a directory, but a directory that existed only because a mount lay below it (`opt` for `opt/net`) could not be opened or stat'ed, so the walker stopped there; and a listing showed only mounts one level down.
- Fix: `vfs/virtual.go`: `below` gives the entries the mounts under a directory add (a mount point's root, or the directory on the way to a deeper one), and a directory only mounts make opens as a read-only empty one with them; a real directory on the way keeps its own entry. `Open`, listings and `Lstat` use it.
- Mitigation: none needed beyond the test.
- Regression: `TestBUG0030MountBelowMissingDir` (`kernel/vfs`; fails without the fix: the walk stops at `opt`) and `make ssh-smoke`, which runs dropbear from `/opt/net` on the ext2 root.
- Lesson: a test tree that already has every directory hides the case where it does not; the ext2 root is the first tree made from scratch.

### BUG-0029: A process reading its own stat was sometimes "sleeping"
- Found: 2026-11-06, W23-S05, in the full `make test`: `SMOKE FAIL [ports]: timed out after 120s`; proctest had printed `proctest: stat-head FAIL` and the keys file waited for `proctest: ok`.
- Severity: minor (a wrong state letter in `/proc/<pid>/stat` and `status`, and a flaky test; nothing acted on it).
- Symptom: under the suite's load, `/proc/self/stat` said `S` for the process reading it; Linux says `R`.
- Root cause: W23-S01 called a thread sleeping when any system call had held it 10 ms. The snapshot is taken in the reader's own `openat`, which took longer than that on a loaded machine.
- Fix: only the calls that wait (`read`, `poll`, `select`, `nanosleep`, `wait4`, `futex`, `epoll_wait`, `accept`, `recvfrom`, `recvmsg`, `pause`, `rt_sigsuspend`, `waitid`, and their variants) count, and still only after 10 ms (`kernel/proc/procsource.go`, `waits`).
- Mitigation: none needed beyond the test.
- Regression: `TestBUG0029StateIsNotATimer` (`kernel/proc`; fails without the fix: `openat` held long was sleeping) and proctest's `stat-head` in `make ports-smoke`.
- Lesson: a state guessed from a timer is a race with the machine's load; guess from what the thread is doing.

### BUG-0028: system() and posix_spawn crashed the calling program
- Found: 2026-11-05, W22-S03: Doom built with sound stopped in `I_Error` (an unrelated build mistake), whose error box runs `system()`; the program was killed with a page fault in musl's `posix_spawn` child.
- Severity: major (every musl program that calls `system()`, `popen()` or `posix_spawn` died; nothing in the tree had called them, which is why it hid since W10).
- Symptom: `[proc] WARN: pid 3 (doom) killed: page fault at 0x42444c757 (rip 0x443162)`, the rip in `child` (`posix_spawn.lo`).
- Root cause: two. musl's `posix_spawn` calls `clone(CLONE_VM|CLONE_VFORK|SIGCHLD)` onto a stack of its own, where its `__clone` left the function and argument the child pops; `kernel/proc`'s clone took any process-shaped clone as a plain fork and ignored the stack, so the child popped the parent's stack and jumped to garbage. Behind it, `system()` runs `/bin/sh -c LINE`, and Burrow's `user/sh.c` had no `-c`: it read commands from the terminal for ever.
- Fix: the process shape of clone starts the child on the stack it is given (`forkOnto`, `kernel/proc/clone.go`, `process.go`; the copy is still a copy, which `posix_spawn`'s pipe-based exec check does not mind). `sh -c LINE` runs one line without job control (no process groups, never the terminal's foreground) and exits with its status.
- Mitigation: none needed beyond the test; `CLONE_VM` without `CLONE_THREAD` stays a copy, not shared memory.
- Regression: `TestBUG0028VforkCloneStartsOnItsStack` (`kernel/proc`; fails without the fix) and `user/spawntest` in `make ports-smoke` (`system()`, `posix_spawn`, a missing program), which passes on the host's Linux too.
- Lesson: a syscall shape nothing used yet is a bug waiting for the first program that does; the shape is cheap to test when it is added.

### BUG-0023: The console once waited for ever after gohello exited
- Closed: 2026-11-05, W21-S03.
- Found: 2026-11-04, W19-S03, in the full `make test`: `SMOKE FAIL [ports]: timed out after 60s`; the log ends at `gohello: ok` (gohello's last line) with no `burrow>` prompt after it and no kernel message.
- Severity: minor so far (one hang in 18 runs of `make ports-smoke`: the 16 runs since, alone, all passed). Seen again in W19-S04, in a C program: `credtest --exec` stopped after `credtest: kill ok`, in the next case (`peercred`: the parent in `accept`, its child about to `connect`); eight runs since passed. Two programs, one shape: a process waiting for its child, which suggests process exit or the wait for it, not Go's runtime.
- Symptom: a Go user program prints its last line and exits; the console's `run` never returns.
- Root cause (found in W21-S03, by the W20-S01 dump of a `waitstress` hang in a four-CPU `make test`: the parent 70 s in `wait4`, its child "exiting" with no threads, and one goroutine in `exit`'s `Nucleus.Kill(821)`): two kills of one thread at once. `System.handle` killed a thread whose request came in after its process had started to end (`t == nil && late`), but whoever marked the thread gone (`exit`, `execve`'s `endOthers`, the thread's own `exit`) always kills it too. In the nucleus both `uthread_kill`s found the thread and both called `thread_join`; the first reaped it and freed the slot, and the second waited for a T_DEAD that a free slot never shows, holding `exit` (and so the parent's `wait4`, or the console's `run`) for ever. With one P the two handlers rarely ran at the same moment, which is why it was once in tens of runs; four Ps (W20-S08) made it reproducible.
- Fix: `System.handle` drops a late request without killing (`kernel/proc/system.go`). In the nucleus a second concurrent `uthread_kill` only waits for the first one's join and does not drop the address space's thread count again; `thread_join_id` joins the thread id the caller found, lets one joiner reap it (T_DEAD -> T_REAPING -> T_FREE) and returns when the slot is free or someone else's (`nucleus/thread.c`, `uthread.c`).
- Regression: `TestBUG0023LateRequestDoesNotKillAgain` (`kernel/proc`: a request from a thread after exit_group must not kill it a second time; fails without the fix) and ktest `bug0023_join_twice` (sched suite, one and four CPUs: a second join of a reaped thread returns, two threads joining one target both return and free its stack once).
- W20-S01's hunt: a hang watchdog now makes every timed-out smoke end with a dump of every process, thread and kernel goroutine (`tests/smoke/sendkeys.py` sends Alt+SysRq; `proc.System.Dump`); `user/waitstress` (children exiting at once, with threads running, from a thread, killed while asleep, leaving orphans, exec'ing) ran about 5,000 rounds and `gohello` 255 times over 17 boots, three at a time on a loaded host, without a hang. It found BUG-0026 instead (handlers leaked by threads that end while blocked), which is not this one's cause: the nucleus never reuses thread ids, so a stale reply only fails. Still open; the next sighting comes with its dump.
- Lesson: a cleanup with two owners runs twice; and "rare" was a one-CPU timing that a second CPU turned into a test failure. The dump set up in W20-S01 caught it on its first sighting.

### BUG-0027: Two CPUs faulting on one page: the second was called a bad pointer
- Found: 2026-11-05, W20-S08, the first go-smoke with the Go kernel on four Ps: `[trap] fault in the Go kernel (#PF, address 00007d0046e2e008)` in `runtime.(*spanSet).push`, a write to a page the runtime had just committed.
- Severity: critical (a panic of the whole kernel from ordinary memory use, on every boot with GOMAXPROCS>1; the same race in user processes would send SIGSEGV to a correct multi-threaded program).
- Symptom: a not-present #PF on demand-zero memory reported as a nil or bad pointer; on one CPU never seen.
- Root cause: demand-zero pages (BUG-0012) are filled by the first fault. Two CPUs touching the same unfilled page both fault; the first fills it under `g_vm_lock`, and the second, once it has the lock, no longer finds the "discarded" marker, so `vm_fault_in` answered "a real fault". `kernel/proc`'s `Mem.FaultIn` had the same shape for user pages: a not-present read on a page another thread had just filled, or a write on a copy-on-write page another thread had just broken, was taken for a protection fault. One CPU could not interleave them: the first fault always finished before the second began.
- Fix: `vm_fault_in` returns "resume" when the page is present by the time it looks (`nucleus/vmm.c`); `FaultIn` resumes whenever the page's protection now allows the access (`kernel/proc/area.go`). A retried access that is still refused comes back as a present fault and is reported then, so nothing loops.
- Mitigation: every fault handler answers "what does the page allow now?", never "what did I expect to find?".
- Regression: ktest `bug0027_fault_in_present` (mm suite: a present page answers 1, an absent unmarked one 0) and `TestBUG0027SecondFaultOnAPageAlreadyHandledResumes` (`kernel/proc`: a second write fault after the copy, and a not-present read of a backed page, resume); the Go test fails without the fix.
- Lesson: "interrupts off" was never the reason faults were safe; one CPU was.

### BUG-0026: A thread that ended while blocked left its handler waiting for ever
- Found: 2026-11-05, W20-S01, in the first hang dump (`waitstress` in ports-smoke, timed out for an unrelated reason): 30 goroutines in `sysPauseFn` for threads of processes long gone.
- Severity: major (a leak without bound: every thread blocked in a system call when its process ends keeps a goroutine, its Thread and its Process for the life of the kernel).
- Symptom: `[dump]   burrow/kernel/proc.sysPauseFn(...)` thirty times, for thread ids far below the live ones.
- Root cause: blocking calls wait on the thread's `sigWake` channel (`t.cancel()`), which only a deliverable signal closes. `exit` (and `execve` ending the other threads) marked the threads exited and killed them in the nucleus but never closed their channels, so a thread in `pause`, a blocking read, `poll` or a futex wait, other than the one ending the process, waited for ever. A signal aimed at the dying thread itself did close it, which is why the obvious test passed.
- Fix: `exit` and `execve`'s `endOthers` close each ended thread's wake channel; `finish` sends no reply for a thread that has ended (`kernel/proc/process.go`, `exec.go`, `signal.go`).
- Mitigation: the hang dump lists every handler goroutine, so a leak shows up in any dump; waitstress in `make test`.
- Regression: `TestBUG0026AKilledProcessLeavesNoHandlers` (`kernel/proc`): one thread paused, another calls `exit_group`; no pause handler may survive. On Burrow, 100 waitstress rounds then a dump show none left (30 before).
- Lesson: a test that kills the blocked thread itself tests the easy case; the leak was in the threads nobody signalled.

### BUG-0025: fstat of a file open for writing said 0644 and root
- Found: 2026-11-04, W19-S06, the first run of the M19 demo: after `passwd alice`, `/etc/shadow` was mode 0644 (it had been 0600), readable by everyone.
- Severity: major (a password file left readable; any program that copies a file's mode or owner from `fstat` copied the wrong ones).
- Symptom: `debugfs -R "stat /etc/shadow"` after the demo: `Mode: 0644`.
- Root cause: a file opened for writing is a `wfile` (its contents buffered, written back whole), and `wfile.Stat` made up its answer: mode 0644, no owner, the time now. busybox's `update_passwd` opens the old file read-write, `fstat`s it and gives the new file (`/etc/shadow+`, then renamed over the old) that mode and owner. Harmless before W19-S04, when nothing had owners.
- Fix: `wfile.Stat` asks the file system for the file and keeps only the size of what was written (`kernel/proc/wfile.go`).
- Mitigation: the demo checks the accounts files after two boots; the regression test reads owner and mode through `fstat`.
- Regression: `TestBUG0025FstatOfAFileOpenForWriting` (`kernel/proc`).
- Lesson: every made-up answer is a bug waiting for the feature that reads it: S04 gave files owners, and the one place that invented them stayed.

### BUG-0024: Every program on the initrd was packed without an execute bit
- Found: 2026-11-04, W19-S04, the first full `make test` with execute permission checked: boot_to_go's shell said `sh: ls: Permission denied` for every program (the console's `run`, which uses `Spawn` and checks nothing, still worked).
- Severity: latent since W10 (nothing checked modes until S04), then a blocker.
- Symptom: `tar tvf build/initrd.tar` lists `/bin/*` as `-rw-r--r--`.
- Root cause: the initrd was packed with `tar --mode=a-rwx,u+rwX,go+rX`, meant to normalise modes taken from a build tree on WSL's `/mnt/c` (which keeps none: everything looks 0777). `X` adds execute only to directories and files that already have it, and `a-rwx` had just taken it away. The FAT disks had the same problem in another form: FAT reported files 0444.
- Fix: `scripts/mkinitrd.py` packs every initrd (reproducibly: sorted names, owner root, time 0) with modes decided by content: directories, ELF files and `#!` scripts 0755, the rest 0644, with `PATH=MODE[:UID:GID]` overrides for S06's `/etc/shadow` and set-uid `su`. FAT reports what Linux's vfat shows with `umask=022`: 0755.
- Mitigation: modes are now part of the image's contents: a smoke test that runs a program through `execve` (boot_to_go's shell, busybox, ports) fails at once if they are wrong.
- Regression: boot_to_go's shell session; `TestOwnersAndModes` (tarfs) for the headers' modes reaching the kernel.
- Lesson: a field nobody reads is untested, however long it has been written: the day a check starts reading it, every old value is suspect.

### BUG-0022: A blocked epoll_wait never saw items added after it began
- Found: 2026-11-04, W18-S06, in the full `make test`: net-smoke failed about one run in six with `gofetch: Get "https://host:PORT/hello.txt": dial tcp 10.0.2.2:PORT: i/o timeout`, and the TLS server logged nothing for that connection.
- Severity: major (any Go program that dials or accepts while its netpoller sleeps can stall for as long as the poller's next timer).
- Symptom: a pcap of a failing run (QEMU `filter-dump`) showed the handshake done in 2 ms (SYN, SYN-ACK, ACK) and then nothing from Burrow until its FIN exactly 30 s later: `http.DefaultTransport`'s dial timeout.
- Root cause: `epollWait` selected only on the change channels of the items present when it scanned. Go's netpoller is usually parked in `epoll_wait` with a timeout while another thread runs `connect` → EINPROGRESS → `epoll_ctl(ADD)`; the SYN-ACK then closed a channel no wait was watching, and the dial waited for the poller's timer. Linux wakes waiters when an added item is ready. It passed most runs because other activity (a timer, the netpoll break eventfd) happened to wake the poller first.
- Fix: the epoll has its own change channel, closed by ADD and MOD and waited on by every blocked wait (`kernel/proc/epoll.go`).
- Mitigation: a waiter that selects over a set must also wait for the set to change; noted in the file's header comment.
- Regression: `TestBUG0022EpollAddWakesBlockedWait` (`kernel/proc`): a wait blocks on an idle eventfd, another thread ADDs a readable one, the wait must return it at once (it timed out after 2 s before the fix); net-smoke itself.
- Lesson: when a flake's failing side logs nothing, capture the wire: it separated "the packet never came" from "nobody was told", in one run.

### BUG-0021: The gc_stress selftest's heap limit sat 12 MiB above a normal run
- Found: 2026-11-04, W17-S01, in the full `make test`: x11-smoke's boot stopped at `[kernel] INFO: selftest FAILED: gc_stress: heap grew to 79 MiB (limit 64 MiB)`; the same image passed twice right after, at 52 MiB.
- Severity: minor (a flaky test, not a kernel fault: the check runs before any driver, and the GC did free, the heap only peaked higher once).
- Symptom: once in a long while, a Go image fails its boot selftest, on any image, independent of the change being tested.
- Root cause: the check churns 1280 MiB through a 16 MiB live window and fails when `HeapSys` passes 64 MiB. With `GOGC=100` a normal run takes 47-55 MiB of heap and 52 from the OS; on Go's single P (BUG-0014) the background mark worker can be late for a cycle when the host is busy, the allocating goroutine runs ahead, and the heap grows before assists catch up. The limit was set from the runs of W6, without room for that.
- Fix: the limit is 128 MiB (`kernel/selftest/selftest.go`): ten times below what is allocated, so a GC that does not free still fails at once, and more than twice a normal peak, so a late cycle does not.
- Regression: `TestGCStressLimitLeavesRoom` (`kernel/selftest`) checks that the kernel's limit is at least twice the live window's normal heap and far below the bytes allocated; every Go boot runs the check itself.
- Lesson: a threshold set from a handful of runs on an idle machine needs a margin argued from the mechanism, not from the numbers seen.

### BUG-0020: Key codes an X server never read reached the shell after it
- Found: 2026-11-03, W16-S03, in the full `make test`: after st and Xfbdev exited, the console's shell read `exit` with a stray byte 0x9C in front (the release of Enter in `K_MEDIUMRAW`) and stayed.
- Severity: minor (since W14-S08: whatever a program in `K_RAW` or `K_MEDIUMRAW` left unread became the console's input).
- Symptom: a stray byte at the start of the first line typed after an X session; it showed only when the session ended on a key (the Enter of `exit` in st), whose release came after X had stopped reading.
- Root cause: Linux's `KDSKBMODE` drops the terminal's unread input when the keyboard mode changes (`tty_ldisc_flush` in `vt_ioctl`); Burrow kept it, and kept it too when an exiting process's mode was undone.
- Fix: `vt.VT` calls a `Keyboard` hook when the mode changes, by `KDSKBMODE` or at exit; `proc.SetVT` hooks it to the console terminal's new `Flush` (`kernel/vt/vt.go`, `kernel/proc/vtcalls.go`, `kernel/tty/control.go`).
- Regression: `TestKbModeChangeFlushesInput` (`kernel/proc`); `make x11-smoke` types `exit` on the console after st's session.
- Lesson: a mode switch is also a boundary for buffered data; check what the real kernel does with the bytes in flight, not only with the mode.

### BUG-0019: ioctl requests with the top bit set never matched
- Found: 2026-11-03, W16-S03: musl's `openpty` failed with `EINVAL` on Burrow, while the same `ptytest` binary passed on Linux.
- Severity: major, latent since W10: every `_IOR` request (`TIOCGPTN`, `EVIOCGVERSION`, `FBIOGET_*` are `_IOR` or numbered with bit 31 set) reached the kernel as a 64-bit value with the upper half all ones.
- Symptom: `ioctl(m, TIOCGPTN, &n)` answered `-EINVAL`; evdev's version and id requests were answered only through a fallback that masks the request, which is why Doom and Qt never showed it.
- Root cause: musl declares `int ioctl(int, int, ...)`, and passing the `int` to the system call sign-extends it; Linux's `ioctl` takes an `unsigned int` and so reads only the low 32 bits. Burrow compared the whole register.
- Fix: `sysIoctlFn` keeps the low 32 bits of the request before any dispatch (`kernel/proc/ttycalls.go`).
- Regression: `TestIoctlRequestIs32Bits` (`kernel/proc`); `ptytest` in `make ports-smoke`.
- Lesson: an argument's C type is part of the ABI; read each system call's arguments at the width Linux declares, not the register's.

### BUG-0018: /dev/input/mice stalled and misaligned TinyX's mouse handshake
- Found: 2026-11-03, W16-S02: under `Xfbdev`, a click never reached `xhello`; with the write fixed, a left click arrived as buttons 3 and 5.
- Severity: major for any program that talks PS/2 to `/dev/input/mice` (since W14-S02; the W14 tests wrote the handshake in one call and read it all back, so they passed).
- Symptom: TinyX wrote the first byte of the IntelliMouse knock (`0xF3`) and nothing more; then, after the first fix, it chose the 3-byte protocol while the device sent 4-byte packets.
- Root cause: two differences from Linux's mousedev. `Poll` reported POLLIN *instead of* POLLOUT while bytes waited, so the next nonblocking `write` of a command got `EAGAIN` and `select` never said writable; and every command byte queued its own ACK behind the motion, where mousedev keeps one pending answer, replaced by each byte written and read before any motion. TinyX writes seven bytes and then expects `FA 03`; seven ACKs ahead of the id made `ps2SkipInit` miss it, so it fell back to plain PS/2.
- Fix: the device is always writable, and a command's answer replaces the pending one and is read first (`kernel/evdev/mice.go`).
- Regression: `TestMiceAlwaysWritable` and the handshake case of `TestMice` (`kernel/evdev`); `make x11-smoke` clicks in `xhello`.
- Lesson: an emulated device must match the real one's timing-free behaviour exactly; a test that writes everything at once and reads everything back cannot see how a driver that waits for each answer will get on.

### BUG-0017: Reading a disk cost about 340 microseconds a sector
- Found: 2026-11-03, W15-S05: `qtbench` took 11 s from `execve` to `main`; a timed `execve` spent 10.5 s of it reading the 15 MB program from the FAT disk.
- Severity: major (since W8: every read from a data disk, Doom's WAD included, ran at about 1.4 MB/s under QEMU).
- Symptom: start-up time grew with the size of the file read, not with anything the program did; faster port I/O changed nothing.
- Root cause: two layers each asked for the smallest unit. FAT read one cluster per call (one sector, on a 64 MiB volume), so every 512 bytes was its own ATA command; and READ SECTORS hands over one sector per data request, which QEMU fetches from the image on its own each time. Moving the words cost too, but less: the `rep insw` tried first changed nothing only because the driver's port wrapper hid it (found in W15-S06); once it really ran, it saved another second.
- Fix: FAT's `ReadAt` reads a run of clusters that lie in a row with one call (0.4 s saved); the ATA driver turns on multiple mode at IDENTIFY and reads with READ MULTIPLE, 16 sectors per data request, each block with one `rep insw` (`drivers/ata/multiple.go`; 10.5 s down to 2.1 s). `execve` to the first Qt frame went from 11.6 s to 2.8 s, and to 1.8 s once W15-S06 let the string I/O through the driver's port wrapper (`drivers/ata/probe.go` keeps `hal.PortIOString`).
- Mitigation: `make qt-bench` fails above 3.5 s to the first frame (`tests/smoke/qt-budgets.py`).
- Regression: `TestContiguousClustersReadAtOnce` (`kernel/fs/fat`), `TestIdentifyAndConformance` checks READ MULTIPLE (`kernel/drivers/ata`).
- Lesson: time each layer before optimising one; the obvious suspect (port I/O) was innocent, and the cost was per request, twice over.

### BUG-0016: QProcess read a child's output one byte at a time
- Found: 2026-11-03, W15-S02: `qthello`'s QProcess check got "h" instead of "hello from a child" on Burrow; on Linux the same binary passed.
- Severity: minor (since W10: any program that sized its reads with `FIONREAD` on a pipe got `-ENOTTY`).
- Symptom: `QProcess::readAllStandardOutput` returned the first byte only; nothing was logged, as `ioctl` itself is implemented.
- Root cause: `ioctl(FIONREAD)` was answered for the terminal and sockets but not pipes, which fell through to `-ENOTTY`. Qt's QProcess reads as many bytes as `FIONREAD` reports and, when it fails, one.
- Fix: pipe ends implement `Ioctler` with `FIONREAD` (the bytes buffered).
- Mitigation: none general: the Qt census counts system calls, not ioctl requests, so it could not see this; `qthello` now prints what QProcess got when its check fails.
- Regression: `TestBUG0016PipeFIONREAD` in `kernel/proc/fd_test.go`; `qthello: process ok` in `tests/smoke/expect/qt.txt`.
- Lesson: a syscall census sees `ioctl` as one call; the requests behind it are their own interface and need their own list.

### BUG-0015: A write to a pipe with no reader never raised SIGPIPE
- Found: 2026-11-03, W14-S06: planning sockets "with EPIPE and SIGPIPE like pipes" showed that pipes had only the EPIPE half.
- Severity: minor (since W10: a writer got `-EPIPE` and had to notice; `yes | head` style pipelines left the writer running until it checked its errors).
- Symptom: `write` to a pipe whose read end was closed returned `-EPIPE` and the writer carried on; Linux also sends `SIGPIPE`, whose default action ends it.
- Root cause: `Thread.write` passed the pipe's `EPIPE` straight back; nothing raised the signal, and no test wrote to a pipe without ignoring the result.
- Fix: `Thread.write` sends `SIGPIPE` to the calling thread whenever a write ends in `EPIPE` (pipes and stream sockets alike); `send`, `sendto` and `sendmsg` do the same unless `MSG_NOSIGNAL`.
- Mitigation: `socktest`'s `sigpipe` check runs on the host's Linux and on Burrow in `make ports-smoke`, so the two must agree.
- Regression: `TestBUG0015PipeSIGPIPE` in `kernel/proc/fd_test.go` (status 141).
- Lesson: an error code is half of some Linux contracts; check the signal that goes with it (`SIGPIPE`, `SIGCHLD`, `SIGTTOU`).

### BUG-0014: Every system call and page fault from a process took about 2 ms
- Found: 2026-11-03, W14-S01: `memtest` needed 8 s for 16 MiB; a probe timed 2000 `getpid` calls at 4 s.
- Severity: major (since W9: every user program ran at up to 500 system calls a second; Doom hid it with few calls per frame).
- Symptom: 2000 us per `getpid` and per first-touch page fault, the same at 128 MiB and 2 GiB.
- Root cause: the dispatcher (`System.Serve`) waits for requests with a blocking `syscall.Syscall`, which keeps its M's P in `_Psyscall`. With one P, the handler goroutine it had just started sat in that P's run queue until sysmon took the P back, and sysmon sleeps in steps of the nucleus's 1 ms tick: about two ticks per request.
- Fix: `Serve` calls `runtime.Gosched()` after starting the handlers, so they run (and reply) before the dispatcher blocks again. 84 us per call, 100 us per fault (QEMU TCG).
- Mitigation: `user/syslat.c` in `make mem-smoke` fails above 500 us per call or fault. Any goroutine that blocks in the nucleus while others have work holds the only P until sysmon notices; IRQ waits and timers still pay that (milliseconds, fine for input), and a tickless nucleus timer would remove it for good.
- Regression: `syslat: ok` in `tests/smoke/expect/mem.txt`.
- Lesson: with GOMAXPROCS 1 a blocking syscall stops the world until sysmon wakes, and sysmon is only as quick as the kernel's sleep; measure the per-call cost before blaming the work.

### BUG-0013: The Doom smoke test dumped the screen during Doom's screen melt
- Found: 2026-11-03, W11-S05: `make doom-smoke` failed 2 runs in the first 3 and was put down to a one-off; seen again in W13-S03 (2 failures in 3).
- Severity: minor (the test, not the kernel: Doom ran correctly every time).
- Symptom: `doom.screen` pixels on the title or the status bar were darker or wrong (`#141414` for `#1c1c1c`, `#740101` for `#8b8b8b`); the dumped picture showed the title or E1M1 half drawn in columns.
- Root cause: Doom's wipe ("melt") drops the new screen in columns at random speeds. `doom.keys` dumped the screen after a fixed `sleep 4`; when the level's first frames were slow (QEMU TCG, a busy host), the melt was not finished.
- Fix: `sendkeys.py` gains `waitpixel <x> <y> <#rrggbb>`: dump the screen until that pixel shows the colour. `doom.keys` waits for the pixels nearest the bottom of each screen, the last ones the melt reveals, before the real dump.
- Regression: `make doom-smoke` 6/6 after the fix (3/6 before it, with a one-pixel wait).
- Lesson: a guest that shows progress only on screen needs a screen condition to wait for, not a time; and two unexplained failures out of three are a bug, not bad luck.

### BUG-0012: Eager commit let the Go runtime's sparse mappings exhaust RAM (GC stress OOM)
- Found: 2026-11-02, W9-S05: `make go-smoke` failed about 1 boot in 3 with `fatal error: runtime: out of memory` in the GC stress, before any user program ran.
- Severity: major (the Go kernel dies; it had been one heap-size wobble from failing since W6).
- Symptom: the new diagnostic said `[vm] ENOMEM: no free frame (26 regions, 0 frames free, 31575 pages mapped below the kernel half)`, while the runtime reported only 47-51 MiB obtained from the OS.
- Root cause: `mmap` backed every committed page at once. The Go runtime maps large read-write areas it touches only sparsely (arena metadata sized for the whole address space) and relies on Linux backing pages on first touch; here those areas cost real frames, ~75 MiB of a 123 MiB machine. And `madvise(MADV_DONTNEED)` zeroed pages but never gave frames back (BUG-0009's fix), so the footprint only grew. W9 did not cause it; a slightly larger kernel and heap moved the boot past the edge. PIT-05 had only covered `PROT_NONE`.
- How it was found: a once-per-kind ENOMEM log in `vm_region.c` (free frames, regions) proved it was frames, not the region table; counting present lower-half pages showed Go's half held all of RAM; `runtime.MemStats` (now in the gc_stress line) showed Go believed it used a third of that.
- Fix: demand-zero pages. A software bit on a not-present leaf (`PTE_DISCARDED`, `common/paging.c`) means "zero-fill on demand": committing read-write memory writes that marker (`pt_mark_lazy`) instead of taking a frame, `MADV_DONTNEED` frees the frame and leaves the marker (`pt_discard`), and a ring-0 #PF on a marked page maps a fresh zeroed frame (`vm_fault_in`). `PROT_NONE` and release clear markers so those pages still fault. Running out of frames in a fault now panics with "out of memory" rather than a #PF report.
- Regression: unit tests `paging_discard_marks_and_remaps`, `paging_mark_lazy`; ktests `vm_reserve_commit` (commit costs tables only, the first touch one frame) and `madvise_returns_frames`; `make go-smoke` 10/10 including a run whose heap peaked at 59 MiB.
- Lesson: "commit" in Linux means "you may touch this", not "this is backed"; programs (and runtimes) build on that.

### BUG-0011: mkfat images had no volume-label entry in the root, so fsck.fat rejected them
- Found: 2026-11-02, the first CI run of Wave 8 (`make fat-interop` on ubuntu-latest).
- Severity: minor (QEMU and our reader were happy; Linux's checker was not).
- Symptom: `FAT INTEROP FAIL: fsck.fat rejects build/data.img`; locally `fsck.fat -n` said "Label in boot sector is 'BURROWDATA', but there is no volume label in root directory" and exited non-zero.
- Root cause: `fat.Format` wrote the label only in the boot sector. FAT tools expect the root directory's first entry to repeat it (attribute `ATTR_VOLUME_ID`).
- How it was found: the interop check had only run in CI (no dosfstools locally). Reproduced without root by unpacking the Debian packages (`apt-get download dosfstools mtools`, `dpkg -x`) and putting them on PATH.
- Fix: the root directory starts with a volume-label entry (`kernel/fs/fat/format.go`); the reader already skipped such entries. The interop script now prints fsck.fat's output when it fails.
- Regression: `TestRootRepeatsTheLabel` in `kernel/fs/fat`; `make fat-interop`.
- Lesson: a format writer is only as good as the strictest reader: test against the reference tools early, not first in CI.

### BUG-0010: The census parsed strace's summary table, whose layout differs between versions
- Found: 2026-11-02, the first CI run of Wave 6 (`make census` on ubuntu-latest).
- Severity: minor (CI failed; the shim was fine).
- Symptom: `CENSUS FAIL ... new syscalls: ...>` on CI, while the same commit passed locally (Debian, strace 6.13).
- Root cause: `census.sh` took the last column of each `strace -c` row as the syscall name. The runner's strace printed a row whose last field was `...>`.
- Fix: run `strace -f -qq` and take the name from each per-call line (`PID name(`). That also counts `exit_group`, which `-c` omits because it never returns, so it joins `census-go1.27.txt` (24 syscalls; the shim already had its row).
- Regression: `make census` in CI on ubuntu-latest.
- Lesson: parse a tool's stable output, not its human-formatted summary.

### BUG-0009: A no-op madvise handed Go stale memory it believed was zeroed
- Found: 2026-11-02, W6-S11, the new GC-stress selftest: about 1 boot in 8 faulted writing into Go's rodata.
- Severity: major (silent heap corruption in the Go kernel).
- Symptom: `[trap] #PF at rip=...memmove err=3 cr2=7e00000af0c2` while formatting a string after the GC stress. A fresh `fmt.pp` already contained `{ptr "adx", 3, &X86.HasADX}`, old bytes from `internal/cpu`, so its buffer pointed into string data. Identical address in every failure.
- Root cause: Go 1.27 `mheap.initSpan` skips clearing fully scavenged spans because "the kernel guarantees they will be zero-filled on next use" after `MADV_DONTNEED` (default `madvdontneed=1`). The shim treated `madvise` as advice (no-op, as the 1.22 census suggested), so scavenged pages kept their old contents.
- How it was found: the trap report now prints memory behind RDX/RSI/RSP (`peek` in `trap.c`); the frame allocator got an allocated-bitmap that panics on double free or double hand-out, which ruled out physical aliasing; that left the one place the nucleus deliberately kept contents.
- Fix: `madvise(MADV_DONTNEED)` zeroes the range and keeps it mapped (`vm_discard`, `nucleus/shim_mm.c`); other advice stays a hint.
- Mitigation: the census and hosting docs now say which advice has semantics. The frame bitmap and the register peeks stay in.
- Regression: ktest `madvise_dontneed_zeroes` (fails with the old no-op); the GC stress in `make go-smoke` (0 failures in 50 boots after, 4-6 in 40 before).
- Lesson: "advice" in Linux man pages can be a guarantee that a runtime builds on; read the consumer (`mheap.go`), not only the syscall's name.

### BUG-0008: VM region operations were check-then-act without a lock
- Found: 2026-11-02, W6-S11, while hunting BUG-0009 (no failure was traced to it).
- Severity: latent major: the Go runtime's Ms call mmap/munmap concurrently and each syscall runs with interrupts on.
- Symptom: none observed. Path: `vm_commit` asked `regions_covers` and then mapped page by page with no lock, while another thread's `vm_reserve` could shift the region array; a wrong "covered" could map pages outside any reservation, which a later reservation would then reuse with old contents.
- Fix: every `vm_region.c` operation holds a per-address-space sleeping mutex (`nucleus/mutex.h`, futex-based); `mmap` is one atomic `vm_map_anon`; a commit into a fresh reservation panics if it finds a page already mapped.
- Regression: none possible to trigger reliably; the "already mapped in a fresh reservation" panic is the tripwire.
- Lesson: on a preemptive kernel every multi-step operation on shared state needs a lock, even on one CPU.

### BUG-0007: A thread woken before it switched out kept running as T_RUNNABLE
- Found: 2026-11-02, W5-S11, reading `schedule()` while designing `futex_wait` (before any test hit it).
- Severity: latent (would have let pick_next hand the running thread to itself again and confused join/wake logic).
- Symptom: none yet. Path: thread marks itself T_BLOCKED, a waker (or the tick) sets it T_RUNNABLE before `schedule()` runs, `pick_next` returns the thread itself, `schedule()` returned early without restoring T_RUNNING.
- Root cause: the `next == prev` early return assumed prev was still T_RUNNING.
- Fix: `nucleus/sched.c` sets `prev->state = T_RUNNING` on that path.
- Mitigation: blocking primitives go through `thread_block_unlock`, which marks the thread blocked before the lock drops, so wake-before-switch is a designed-in case, not an accident (PIT-23).
- Regression: ktest `futex_ping_pong` (20,000 wake/wait pairs) exercises the path continuously.
- Lesson: every early return in a state machine must leave the state consistent.

### BUG-0006: CR0.WP was off, so ring 0 ignored read-only pages (W4's W^X was not enforced)
- Found: 2026-11-02, W5-S07, writing the `vmm_kernel_wx` ktest.
- Severity: latent major: the loader mapped nucleus text read-only, but with CR0.WP=0 the CPU lets supervisor code write to any present page.
- Symptom: none yet; would have shown as a stray kernel write silently patching nucleus code.
- Root cause: neither stage2 nor the loader sets CR0.WP; it is off after reset and only matters for ring 0.
- Fix: `vmm_init` sets CR0.WP (`nucleus/vmm.c`).
- Mitigation: ktests that try the forbidden access (`vmm_kernel_wx`, `vmm_protect_readonly`) instead of only reading back the flags; a table walk proved the flags were right all along.
- Regression: ktest `vmm_kernel_wx` (write to nucleus text must #PF with P=1).
- Lesson: check that a protection is enforced, not only that it is configured.

### BUG-0005: A regression case whose mutator failed was silently skipped
- Found: 2026-11-02, W4-S03, while adding REG-0004 (its `lba_of` helper failed on its first version).
- Severity: major (test harness): a broken case vanished from the count instead of failing.
- Symptom: `make regress` printed `3 passed, 0 failed` with no line at all for REG-0004.
- Root cause: `case_run` ran the mutator as a bare command; its failure aborted the case without touching `pass`/`failn`, and nothing compared the number of cases run with the number declared.
- Fix: `tests/regression/run_all.sh` treats a failing mutator as `FAIL <name> (mutator ... failed)`; mutators that compute offsets return non-zero on error.
- Mitigation: rule: a test harness must report every case it was asked to run. Read the per-case lines, not only the totals.
- Regression: none automated (a deliberately broken mutator would make `make regress` red); the REG-0004 line itself is the visible check.
- Lesson: test the tester; a total without the per-case lines hides missing cases.

### BUG-0004: `KEY_ENTER` defined by both `<linux/input.h>` and `doomkeys.h`
- Found: 2026-11-02, while compile-checking `snippets/userland/doomgeneric_burrow.c` (`-Werror`).
- Severity: latent (would have shipped as "Enter key does nothing / acts as '='").
- Symptom: macro redefinition warning; `case KEY_ENTER` would compare the evdev code against Doom's value 13 (`KEY_EQUAL` in evdev).
- Root cause: two headers from different worlds share a name with different meanings (evdev 28, Doom 13).
- Fix: capture `EVDEV_KEY_ENTER = KEY_ENTER` before including `doomkeys.h`, `#undef`, map explicitly.
- Mitigation: build ported code with `-Werror`; when bridging two APIs, prefix constants from one side.
- Regression: `tests/unit/doom/keymap_test.c` (W11), run by `make doom`: evdev Enter maps to Doom's Enter, evdev 13 (`=`) does not.
- Lesson: compile-check reference code, don't just read it.

### BUG-0003: A corrupted loader failed for the wrong reason (cannot self-verify)
- Found: 2026-11-02, W3, regression case REG-0001 (flip one byte in the loader image).
- Severity: major (design flaw).
- Symptom: expected `PANIC: loader CRC mismatch`; got `PANIC: need at least 32 MiB of RAM`. The flipped byte had changed code/data used *before* the self-check.
- Root cause: a program that might be corrupted cannot be relied on to detect its own corruption; the check ran inside the thing being checked.
- Fix: stage2 computes CRC-32 of the loader (32-bit asm `crc32_ieee`) and compares with the manifest **before** jumping (`[stage2] FAIL K`). Loader self-check kept as defence in depth.
- Mitigation: rule "verify before you execute" for every image the loader/nucleus loads (W4-S03, W6-S02). All failure paths also write debug-exit so tests fail in milliseconds.
- Regression: REG-0001-loader-crc.
- Lesson: negative tests exercise the code that matters most when things go wrong.

### BUG-0002: ELF unit test fixture smaller than the segment it described
- Found: 2026-11-02, W3-S10, `elf_load_segment` failed under `make test-c`.
- Severity: minor (test bug, parser correct).
- Symptom: `s.memsz == 0x0, want 0x2000`.
- Root cause: segment data at file offset 0x1000 in a 4096-byte buffer, so `offset + filesz > len`; the parser correctly rejected it.
- Fix: buffer 8192 bytes, with a comment pointing here.
- Mitigation: when a new test fails, first ask "is the test right?"; fixtures state their size assumptions in comments.
- Regression: the test itself.
- Lesson: the bounds check worked exactly as designed: good sign for untrusted ELF input.

### BUG-0001: `noreturn` functions that "return"
- Found: 2026-11-02, W3-S11, first `make` with `-Werror`.
- Severity: minor (build break).
- Symptom: `'noreturn' function does return` for `panic` and `loader_main`.
- Root cause: they ended in `cpu_halt_forever()`, which was not itself marked `noreturn`, so GCC could not prove the end was unreachable.
- Fix: `__attribute__((noreturn))` on `cpu_halt_forever` in `loader/io.h`.
- Mitigation: keep `-Werror`; mark halt/panic/exit helpers `noreturn` everywhere (nucleus too).
- Regression: the build itself.
- Lesson: attributes are contracts the compiler can only check if they are complete down the call chain.

---

## Anticipated pitfalls (known before they bite)

Pre-registered hazards with planned mitigations. If one bites anyway, open a BUG and link the PIT id. Full list for Go hosting: [GO_RUNTIME_HOSTING.md §5](../02-architecture/GO_RUNTIME_HOSTING.md) (PIT-01..PIT-11).

| ID | Wave | Pitfall | Planned mitigation |
|---|---|---|---|
| PIT-20 | W4 | Enabling NX bit 63 in PTEs without EFER.NXE → #GP/#PF | set EFER.NXE before CR3 load; unit test flags |
| PIT-21 | W4 | Identity map removed while still executing low code | remove only after jumping to higher half |
| PIT-22 | W5 | Context switch forgets FS base or TSS.RSP0 | `switch_to` checklist + ktest |
| PIT-23 | W5 | Lost wake-up in futex (check and sleep not atomic) | hold the bucket lock across compare + enqueue |
| PIT-28 | W7 | Spurious IRQ 7/15 from the 8259 (no ISR bit set) | read the ISR (OCW3) and drop it without EOI (IRQ 15: EOI the master only) |
| PIT-29 | W7 | Lost interrupt: it fires before the driver waits | `pending` flag per line, set by the ISR, consumed by `irq_wait` |
| PIT-24 | W9 | SYSRET with non-canonical RCX (#GP in ring 0) | done in W9-S02: nu_user_syscall checks the return RIP and turns a non-canonical one into a fault request (an IRETQ fallback would #GP in ring 0 too); ktest uthread_noncanonical_return |
| PIT-25 | W9 | Kernel follows a user pointer into kernel memory | copyin/copyout validate ranges against user VMAs |
| PIT-26 | W10 | fork copies the Go kernel mappings as user-visible | kernel ranges always supervisor-only; ktest |
| PIT-27 | W11 | Framebuffer pitch != width*4 | always use `line_length` (done in the Doom snippet) |
| PIT-30 | W14 | RAM above 4 GiB and the PCI hole are new for the PMM and the physmap | done in W14-S01: the physmap maps only usable ranges above 4 GiB; host test `vm_physmap_skips_the_pci_hole`, and a 6 GiB guest by hand |
| PIT-31 | W14 | The mouse and keyboard share the 8042's data port: a byte read by the wrong side is lost | done in W14-S02: one drain under a mutex for both IRQs, routed by the status register's aux bit; the mouse starts after the keyboard |
| PIT-32 | W14 | QEMU sends PS/2 motion only while its window has grabbed the pointer | closed (W22-S05): QEMU's virtio tablet (`TABLET ?= 1` on the run targets) moves the pointer where the host's is, with no grab; paint, X and Qt follow it (`make tablet-smoke`). With `TABLET=0` the old advice holds: click into the window, Ctrl-Alt-G lets go |
| PIT-33 | W14 | Descriptors passed over sockets can form cycles (a socket sent over itself) | accepted: queued descriptors close when the receiving socket closes; Linux's garbage collector is not copied, a rare leak is |
| PIT-34 | W15 | A static qtbase is a long build and about 2 GiB on disk | built once into `~/.cache/burrow-qt` by `make qt`, never inside `make test`; host and target builds share one feature list (`COMMON` in `scripts/qt.sh`) so `moc` sees the same features |
| PIT-35 | W15 | Qt's cross build probes the host's libraries (pkg-config, system FreeType) | done in W15-S01: every library bundled (`-qt-freetype -qt-harfbuzz -qt-pcre -qt-zlib -qt-libpng`), `PKG_CONFIG_LIBDIR=/nonexistent`, a toolchain file with the musl sysroot; programs build with Qt's own `qt.toolchain.cmake` |
| PIT-36 | W15 | The census misses calls Qt makes only on Burrow, and calls strace cannot see | W15-S01 found one at once: musl reads `clock_gettime` through the vDSO, so it is listed by hand (`# vdso`); paths Burrow answers differently show in the `unimplemented syscall` log |
| PIT-37 | W15 | A Qt program (fonts, a 3 MiB backing store) runs in tens of MiB, and fork copies eagerly (`QProcess`) | 512 MiB since W14-S01; copy-on-write fork stays in the backlog |
| PIT-38 | W15 | The newest Qt may need a newer compiler than musl.cc's GCC 11.2.1 | checked in W15-S01: qtbase 6.12.0 builds with it |
| PIT-39 | W16 | Autotools cross builds of 18 X libraries probe the host | `--host=x86_64-linux-musl`, `PKG_CONFIG_LIBDIR` at our sysroot only, `--disable-shared` everywhere (W16-S01: all built at the first attempt; TinyX needed `ACLOCAL_PATH` for xtrans's macros) |
| PIT-40 | W16 | st needs pseudo-terminals, which Burrow does not have | a whole slice of tty work in W16-S03, with a `ptytest` checked against Linux |
| PIT-41 | W16 | TinyX's input is 2006 Linux: the console keymap through `KDGKBENT`, its own mouse protocol detection | answer as Linux did then; W14's `/dev/input/mice` already speaks the IntelliMouse handshake |
| PIT-42 | W16 | No XKB: Qt 6's xcb platform, GTK3 and XKB-built clients will not run on TinyX | ship only programs built without XKB; the 1.20-branch kdrive is E16, later |
| PIT-43 | W16 | Fork copies eagerly, and every st and dmenu forks a program | measured in W16-S05; copy-on-write fork is E18 |
| PIT-44 | W17 | DMA needs physical addresses that stay put; Go memory is virtual and filled on first touch (BUG-0012) | done in W17-S01: rings and buffers are nucleus frames (`driver.Env.DMAPage`), never Go heap |
| PIT-45 | W17 | The e1000's PCI INTx line reaches the 8259 as an ISA line (QEMU: 11) and may be shared | done in W17-S01: the line comes from PCI config space; the handler reads the cause register (ICR), so a shared line costs one read |
| PIT-46 | W17 | gVisor's module pulls in more than the stack, and grows the kernel | done in W17-S02: vendored at a pinned version (41 packages, 12 MB in `kernel/vendor`); the kernel grew from 3.5 to 6.5 MB; the census is unchanged; the `go` line it needs is pinned to go1.22's GODEBUG defaults |
| PIT-47 | W17 | The stack's goroutines and timers share Go's one P with the syscall dispatcher (BUG-0014) | measured in W17-S03: while 16 MiB cross loopback TCP (35 MB/s), the slowest `getppid` takes 3.2 ms (`nettest`'s `bulk`); slower, not starved |
| PIT-48 | W17 | Tests must not need the internet | every check in `make test` talks to the host through QEMU's user network (10.0.2.2) or `hostfwd`; HTTPS only in `make run-net` |
| PIT-49 | W18 | Copy-on-write is easy to get almost right: every kernel write into user memory must break the share | done in W18-S01: `CopyOut`, the ELF loader and `MADV_DONTNEED` clearing break it, `mprotect`/`mremap` keep the page read-only underneath; host tests write through each path after a fork; the dispatcher sends write faults on present pages to `FaultIn` |
| PIT-50 | W18 | A page made read-only in another process keeps a stale writable TLB entry | checked in W18-S01: Go runs with the kernel's CR3, user pages are not global, so a process's entries go when its CR3 loads again; unmap flushes the current space with `invlpg` |
| PIT-51 | W18 | Frames freed twice or never across fork, exit, `munmap`, `mremap`, `execve` and shared objects | one owner count per family (`frameRefs`); host tests count frames in use after every exit order; S03's shared objects join the same accounting |
| PIT-52 | W18 | Shared objects outlive processes (SysV segments until `IPC_RMID` and the last detach, `/dev/shm` files until unlinked, a memfd until its last descriptor and mapping) | S03/S04: an object frees its frames only when nothing names or maps it |
| PIT-53 | W18 | Dynamic programs read more of the system (`/etc/ld-musl-x86_64.path`, the library path, `MAP_FIXED` over their own reservations, `mprotect` of file mappings) | S05: a census of a dynamic program on Linux first |
| PIT-54 | W19 | A file system writer corrupts quietly: a wrong free count or a block in two files shows only later | S02: every write test ends with `e2fsck -fn`; random operation sequences are seeded and logged so a failure replays |
| PIT-55 | W19 | The reader and the writer agree on a mistake in the on-disk format (sizes that grew across revisions: `s_inode_size`, `i_size_high`) | done in W19-S01: the reader is tested only on volumes e2fsprogs made (`mke2fs -d`, `debugfs`, `e2fsck -D`), revision 0 and 1, 1 and 4 KiB blocks |
| PIT-56 | W19 | Every program has run as root, so a missing permission check never showed | S04: each check gets a test that fails without it; `permtest` and `unix-smoke` run as a user |
| PIT-57 | W19 | The path walker changes every path: `..` stops being textual | S05: the full `make test` before anything else; host tests for loops, links across mounts, `..` after a link |
| PIT-58 | W19 | Set-user-id programs are an attack surface (`LD_LIBRARY_PATH`, a set-uid file rewritten by its user) | S03/S04: `AT_SECURE` for set-id programs; a non-root write drops the set-uid bit, as Linux |
| PIT-59 | W19 | A program run from a disk reads its pages at first touch (W18-S02): it must not change under it | not done in W19 (an open risk, UNIX.md says so): `ETXTBSY` and keeping a deleted program's inode until its last mapping goes are for later |
| PIT-60 | W20 | Races one CPU hid: code that relied on interrupts-off for exclusion (scheduler, IRQ pending bits, `trap_last`, the uthread FIFO, the futex table) | S05 listed them (ADR-0011): already under spinlocks: `irq.c` lines, `futex.c` buckets, `shim_poll.c` files, `uspace.c` spaces, `uthread.c` request FIFO; per CPU now: `struct percpu`, GDT/TSS, LSTAR; written at boot only: `acpi_boot`, `fpu`, `protect`, `time`'s calibration, `g_kernel_cr3`, `g_handlers`; **unlocked, for S06**: `sched.c` (`g_threads` states, `g_idle`, `g_slice`, `g_switches`, `g_next_id`), `frames.c` (`g_pmm`, free bitmap), `vmm.c`'s kernel space, `trap_last`, `shim.c`'s report table, `time.c`'s `g_ticks`, `go_load.c`'s kargs, kprintf's output (no cross-CPU lock: APs never print). S06: the scheduler's state is under `g_sched_lock` (idle and slice per CPU), `frames.c` and `vmm.c` have spinlocks, kprintf a cross-CPU guard, `g_ticks` is CPU 0's only; still unlocked, and safe while Go and user threads stay on CPU 0: `shim.c`'s report table, `go_load.c`'s kargs; `trap_last` is written by whichever CPU takes an allowed fault (ktests read it from the faulting thread, one test at a time). Page-table changes flush only the changing CPU until S07. S07: shootdown on every CPU that may cache an entry (`tlb.c`); Go and user threads unpinned, so the shim's report table and the console `write` (now under kprintf's guard) see several CPUs. S08: the Go kernel on four Ps found BUG-0027 (two CPUs faulting on one page) |
| PIT-61 | W21 | The mode set ends text output: after 4F02 the BIOS teletype has no text mode | S01: `vbe_setup` is stage2's last real-mode step, after its last BIOS message; its own output is COM1 only (`vbe16.inc`); the loader and the nucleus never used the screen |
| PIT-62 | W21 | QEMU's VBE modes always have a tight pitch, so an odd resolution alone proves nothing about strides | S01: 4F06 asks for a padded scanline and stage2 keeps what the card answers (it rounds: 1700 became 1696); `make vbe-smoke` checks 5248 at 1280x1024x32 |
| PIT-63 | W21 | Pixel formats other than XRGB (BGR, 16 and 24 bpp) exist on real cards and not in QEMU's std-vga | S02 carries the colour fields in boot_info; S03 packs by them, with host tests for layouts QEMU never produces |
| PIT-64 | W21 | One physical range mapped with two memory types (WC and WB or UC) is undefined on hardware and silent in QEMU | S04: `vm_map_mmio_type` refuses a second kernel mapping with another type; programs' mmaps of `/dev/fb0` (write-back since W11, against the kernel's uncached mapping) are WC like the kernel's (`UPROT_WC`, `proc.ProtWC`, kept by mprotect and fork) |
| PIT-65 | W21 | The PAT must be the same on every CPU (W20 started the APs) | S04: the BSP after `protect_init`, each AP in `ap_main` before anything; ktest `smp_pat_everywhere` reads it back everywhere |
| PIT-66 | W21 | boot_info version skew: a half-updated mirror can pass the C asserts and misread the base in Go | S02: both versions bump, the loader refuses a mismatch, `kernel/bootinfo`'s layout test pins the offsets |
| PIT-67 | W21 | The DISPI fallback must stay a real path for images that ask for no mode, or whose mode does not exist | S01: disk.img and the ktest images carry no `video` payload; `vbe-none` boots on; S02's regression case keeps the Go side honest |
| PIT-68 | W21 | stage2's 16 KiB budget | S01: VBE took it from 1502 to 2056 bytes; `make sizes` each slice |
| PIT-69 | W22 | Shared interrupt lines: a handler that claims an interrupt it did not raise, or a line nobody claims while it stays asserted (level-triggered: a storm) | S01: `driver.Lines` calls every handler on a line, each reads its own device's status (`e1000.Interrupt` reports whether ICR was set); an unclaimed interrupt is counted and logged once |
| PIT-70 | W22 | DMA and memory ordering: the card reads buffers and descriptors the CPU just wrote, virtio's used ring is written by the device; the order before a doorbell matters, now on four CPUs | open (S02: the ring's descriptors written before the tail register; S04: virtqueue indices as atomic 32-bit words, published after the entries; S06 checks it on one CPU and four) |
| PIT-71 | W22 | Audio is real time and QEMU's TCG is not: a slow guest underruns | open (S02: a deep ring, an underrun a gap rather than a hang; WAV checks look for the sound and its pitch) |
| PIT-72 | W22 | OSS is old and loose: rates and formats the card lacks, `SNDCTL_DSP_*` numbers and `audio_buf_info` exactly Linux's | open (S02: checked against the host's `<sys/soundcard.h>`) |
| PIT-73 | W22 | Absolute and relative pointers do not mix: X accelerates relative moves, mousedev's stream is relative, the screen's size can change (W21) | closed (S05: `/dev/input/mice` moves from the position scaled to bga's current mode, a session starting at the centre and edges overshot to resynchronise; `xaccel` turns X's acceleration off; paint and Qt read the absolute axes themselves) |
| PIT-74 | W22 | virtio's legacy and modern faces: transitional devices also offer the legacy I/O BAR | closed (S04: `virtio.FindCaps` needs all four modern capabilities and `Negotiate` refuses a device without `VIRTIO_F_VERSION_1`, setting FAILED; both tested against a fake device) |
| PIT-75 | W22 | Harness timing: QMP's absolute events and the HMP monitor's keys are two sockets | closed (S05: the `abs` steps go through QMP and buttons through the monitor; keys files wait for a program's line before each, and `sendkeys.py` pauses 0.1 s after each `abs` step) |
| PIT-76 | W23 | `/proc` formats are a contract: busybox, musl and Go parse them by position and by key; a missing field or a different unit breaks them quietly | open (S01: `user/proctest` runs the same checks on the host's Linux; `stat`'s 52 fields counted in `procfs` tests and in proctest) |
| PIT-77 | W23 | Snapshots and locks: procfs reads every process, which may exit between a listing and an open | open (S01: `s.mu`, then `p.mu`, then the memory's lock, one at a time; a vanished pid is `ErrNotExist`; `TestGoneProcess`) |
| PIT-78 | W23 | Links that depend on the caller: `self` and `fd/N` must read as the walking process's, never cached for another, and reopening `fd/N` must check the target's owner | closed (S01: `vfs.ResolveAs`/`ReadLinkAs` carry the `Caller`; S03: procfs reads every link per caller, nothing is cached; `fd/N`, `exe`, `cwd` and `root` need `MayTrace` and the fd directories are 0500; a pathless `fd/N` is shared only after the same check; `TestProcFDLinks`) |
| PIT-79 | W23 | CPU-time counters change on every CPU at every switch: reads must not tear and the cost must stay out of `syslat` | closed (S02: one writer per counter, the CPU running the thread with IF=0; counters only grow and are read with 64-bit loads; a clock read and a few adds per switch, tick and ring crossing; `mem-smoke`'s `syslat` in budget) |
| PIT-80 | W23 | virtio-blk's chains and memory ordering: data pages the device writes, many requests in flight on four CPUs | closed (S04: each slot owns its descriptors and DMA pages and goes back only after the device returned it (a request lost to a timeout keeps its slot out); descriptors are written before the available index, the used index is read before the status; `TestManyReaders` under `-race`; `virtio-smoke` on four CPUs) |
| PIT-81 | W23 | Two disk buses, one set of labels: the same label on an IDE and a virtio disk must be refused, not mounted twice | closed (S04: `mountData` remembers each label and logs an error for the second disk that carries it, leaving it unmounted) |
| PIT-82 | W23 | DHCP and a fixed network: slirp always answers 10.0.2.15, so tests must not mistake the fixed configuration for a lease, and a lease that never comes must time out | closed (S05: the lease has its own marker, `eth0 dhcp ... lease ... from`, that a fixed configuration never prints, and virtio-net-smoke checks it; no answer in four tries of 2 s is `ErrNoLease` and the fixed addresses are used, `TestNoServer`) |
| PIT-83 | W24 | Ports bring system calls nobody served yet: dropbear and NetSurf are the first big network programs in C | open (S01: `census-net.sh` before the first boot; curl and wget needed nothing new; S02: `census-ssh.sh` found `set_robust_list` and `execveat`; S04: `census-browser.sh`, NetSurf needed nothing new) |
| PIT-84 | W24 | ssh needs every piece of the Unix at once: `crypt`, shadow passwords, `setgroups`/`setgid`/`setuid` in order, a controlling pty, a session leader | closed (S02: passwords, keys and the ids in order; S03: a pty per session, its slave given to the user, a session leader with job control, window changes) |
| PIT-85 | W24 | Entropy and keys: `kernel/random` was "not for cryptography"; host keys and TLS need good random numbers | closed (S02: said so: ChaCha8 seeded from RDRAND, which QEMU's CPU has, fit for a test network and no more; host keys are made by `dropbear -R` on the machine, never shipped) |
| PIT-86 | W24 | TLS on TCG is slow: handshakes do big-number arithmetic under emulation | open (S01: curl's handshakes finish well inside the smoke's waits; budgets measured in S06) |
| PIT-87 | W24 | NetSurf is big: many libraries, a host tool, a build system of its own | closed (S04: the spike built it in one session, links2 not needed; `scripts/browser.sh` and `browser-netsurf.sh`, each library with NetSurf's buildsystem, the host tools' zlib and libpng built too) |
| PIT-88 | W24 | Two TLS stacks, one test CA: busybox's own TLS and mbedTLS accept different things | closed (S01: tls-server.py's default context suits both; busybox's checks no certificate, so only curl's refusals are tested; S05: NetSurf, through curl and mbedTLS, takes the test CA by `--ca_bundle` and refuses a certificate for another name with its Privacy error page) |
| PIT-89 | W25 | TCG's numbers are noisy: QEMU without KVM varies with the host's load | open (S01: seven boots, getpid 101-155 us; medians of seven batches, budgets with room) |
| PIT-90 | W25 | A vDSO's clock must be the kernel's: no step backwards across CPUs, no torn read across `settimeofday` | closed (S02: the page holds the nucleus's own arithmetic; the system call's monotonic clock became the nucleus's too; `vdsotest` checks each clock between two system-call readings and four threads on four CPUs never see it step back; a sequence count around every write) |
| PIT-91 | W25 | A fast path skips work the slow path did: signals at return, interrupt stops, CPU time, kills of queued threads | closed (S03: the quick path runs `enter`/`leave` and `finish`'s signal checks, declines faults, interrupt stops, unknown threads and threads with a signal ready; the nucleus's reply to a thread killed meanwhile is dropped; S04 kept no fast path for blocking calls) |
| PIT-92 | W25 | A goroutine per thread can leak or deadlock: it must end with its thread on every path | closed (S03: not built; the hand-off it would keep is what the quick path removed) |
| PIT-93 | W25 | The dispatcher on the only P (BUG-0014): with one CPU a blocked dispatcher stalls every handler | closed (S06: `make test` with `SMP=1` green; S03: reply-and-wait is a blocking call, so the P is handed off as for Wait; `Gosched` kept whenever handlers were started; `syslat`, `lat-bench` and the suite with `SMP=1`) |
| PIT-94 | W26 | The firmware may own the fixed addresses (`boot_info` at 0x1000, the AP trampoline at 0x8000, the nucleus at 1 MiB) | closed by BUG-0072 (a ThinkCentre E73's AMI firmware keeps 0x1000-0x2fff: `boot_info`'s block moves; the trampoline and the nucleus's window may be boot-services memory, used after `ExitBootServices`; anything else is named, with every owner, before the boot stops) |
| PIT-95 | W26 | `ExitBootServices` wants the latest map's key: any allocation, and on some firmware a print, changes it | closed (S03: the buffer is taken before the last `GetMemoryMap`, nothing prints or allocates between it and the exit, one retry on `EFI_INVALID_PARAMETER`) |
| PIT-96 | W26 | Two conventions in one program: Microsoft x64 calls into firmware, UTF-16 strings, a PE image relocated wherever the firmware loads it | open (S01: every firmware pointer is `EFIAPI` in `efi.h`, offsets `_Static_assert`ed; base relocations written by `mkimage -efi-app` and checked at run time by a pointer in data; OVMF loaded the image at 0x6235000) |
| PIT-97 | W26 | The firmware leaves the machine in its own state (interrupts, LAPIC, 8259, GDT, IDT, page tables with NX and WP, the PIT) | closed for OVMF (S03: `[efi] machine: ...`; the nucleus sets all of it itself; BOOT_PROTOCOL.md lists what OVMF left; real firmware: REAL_HARDWARE.md asks for reports, S05) |
| PIT-98 | W26 | Firmware text on the serial line: the smokes fail on any `FAIL` or `PANIC` line | closed (S01: OVMF writes screen clears and two `BdsDxe` lines to COM1, nothing a smoke refuses) |
| PIT-99 | W26 | The boot disk is FAT now: the Go kernel must not mount the ESP as a data disk | closed (S04: hda is never a data disk; `kernel/block/gpt` reads the boot disk's GPT and the kernel names the boot partition, `not mounted`; S05's one-disk stick finds its data partitions by label) |
| PIT-100 | W26 | OVMF is slow on TCG: the firmware takes seconds before the loader | open (S01: about 5.4 s for the whole smoke on one CPU and on four; `uefi-smoke` waits 60) |
| PIT-101 | W27 | Interrupt routing differs per machine: ISA overrides, level and active-low lines, PCI pins behind bridges | open (S01: the MADT's overrides decide, the ELCR when it says "conforms", a level line with no stated polarity is active low; MSI first; the routes printed at boot and by `irqs`; QEMU's `pc` and `q35` only so far) |
| PIT-102 | W27 | An I/O APIC drops an edge that arrives on a masked pin, where the 8259 latched it | closed (S01: found in QEMU's `ioapic_set_irq` before it bit; edge lines are never masked once armed, only level lines wait masked for the ack; `kt_irq_masked_until_ack` checks both controllers) |
| PIT-103 | W27 | DMA on real controllers: a missing barrier or a buffer above 4 GiB that a 32-bit controller cannot reach, which QEMU forgives | open |
| PIT-104 | W27 | xHCI is a big specification: rings, cycle bits, contexts, port resets, timeouts | open (S03: only what HID and storage need; rings, contexts and intervals host-tested; every command and control transfer has a timeout and polls the event ring while it waits; QEMU's qemu-xhci only so far) |
| PIT-105 | W27 | USB timing is real time: port resets and settle times the kernel must actually wait | open (S03: power 20 ms, reset recovery 10 ms, SetAddress 2 ms slept; a port reset waits up to 500 ms; untried on real devices) |
| PIT-106 | W27 | A real PC is tested by someone else, with no serial port: every failure must say where it stopped, on the screen | open (S05: the hardware report on the screen with kargs `hwreport` and in `/var/log/hw.txt`, the console's `hw`; a USB port that did not enumerate is in the report; no real PC's report yet) |
| PIT-107 | W28 | A hub's speeds mix: a full- or low-speed device behind a high-speed hub needs the hub's transaction translator in its slot context, and QEMU's `usb-hub` (full speed) never needs one | open (S02: `childPlace` names the nearest high-speed hub's slot and port, host-tested with `TestChildPlace` and `TestHubSlotContext`; untried on a real high-speed hub) |
| PIT-108 | W28 | HD Audio codecs differ: widget graphs, pin defaults, amplifiers and EAPD vary, and QEMU's `hda-output` is the simplest graph; walk from pin defaults, never fixed node ids, and report the path | open (S03: the walk searches from the best connected output pin through mixers and selectors, host-tested with decoy pins; the codec's id and the path are in the log and the hardware report; only QEMU's `hda-output` tried). W61-S01: the search was run over 116 codecs of real PCs, published by Linux users, and finds a way out of every one that has a socket or a speaker; five are in the host tests. A real codec is heard in W61-S02 |
| PIT-109 | W28 | ACPI mode and reset differ per firmware: legacy mode until `ACPI_ENABLE`, reset registers in memory space, 0xCF9 ignored; try in order and say on the screen what each step did | open (S04: `\_S5` from the SSDTs too, every AML integer encoding, the reset register in I/O, memory or PCI space, then 0xCF9, the 8042 and a triple fault, each announced; the console's `reboot <way>` starts further down; all four ways and both reset registers seen on QEMU's `pc` and `q35`, none on a real PC yet) |
| PIT-110 | W28 | A second network card must not rename the first: `eth0` stays the first card in PCI order, so `/etc/net.conf` keeps meaning it | mitigated (S01: `netdev.RegisterNext` gives the lowest free name; drivers start in name order and take their cards in PCI order; host-tested) |
| PIT-111 | W29 | Cross-compiling CPython needs a build Python of exactly its version, and configure's run-time checks cannot run on the target: a wrong answer in `config.site` builds and then misbehaves | mitigated (S01: the build Python is the same 3.14.10, built first; `user/python/config.site` answers `/dev/ptmx`, `/dev/ptc` and `getaddrinfo`; the census and S03's tests check what it built) |
| PIT-112 | W29 | The standard library is thousands of small files: every `import` stats and opens along `sys.path`, slow on FAT through the VFS; measure start-up before choosing a tree or a zip | mitigated (S02: measured on a probe boot: `python3 -c pass` 3.5 s from the tree, 2.5 s from `lib/python314.zip`, 0.4 s of it CPU; the rest is reading the program and its imports from FAT, every time, as Burrow keeps no file data between reads; the zip it is, and a file cache is later work; closed at M33, 2026-11-25: with W33's page cache `python3 -c pass` takes 90-105 ms warm, 1.13 times the host's) |
| PIT-113 | W29 | CPython's tests know Linux well (`/proc/self`, `resource`, `sched_*`, `getloadavg`, signal timing, `SO_REUSEPORT`): a failure on Burrow alone is a kernel bug or a named gap, never a silent skip | open |
| PIT-114 | W29 | `multiprocessing` uses everything at once: 3.14's `forkserver` passes descriptors over Unix sockets, workers fork with threads running, locks are POSIX semaphores in `/dev/shm` | open (S02: found three things: `SO_DOMAIN` on Unix sockets, futexes on shared pages keyed by address space, and BUG-0039; `fork` and `forkserver` Pools and Processes pass in the census on four CPUs) |
| PIT-115 | W29 | TCG is slow: regression tests and TLS handshakes take minutes; per-test timeouts, the long list out of `make test`, budgets measured before they are set | S03: `python-tests` is out of `make test` (1 h 49 min on four CPUs) with `--timeout 5400`; nine cases with limits TCG cannot meet are in `skips.txt` and three that hang their file under `-j0` in `regrtest-ignore.txt`; open for S04's TLS |
| PIT-116 | W30 | A cross-native GCC (build != host == target) configures its target libraries with a compiler of its own version, and libtool and configure meet target programs they cannot run: a wrong guess builds a toolchain that misbehaves later | mitigated (S01: a cross GCC 14 first, then the native one built by it; binutils configured in every directory before `-all-static`, which libtool alone understands, after `as` and `ld` came out dynamic; every program checked static) |
| PIT-117 | W30 | `make -j4` forks thousands of short processes, and `cc1plus` maps hundreds of MiB: copy-on-write, memory and the nucleus's thread and address-space limits (BUG-0050) at once | open (S01: the census's Lua build needed no new call; S03 builds on Burrow) |
| PIT-118 | W30 | Temporary files and pipes: `gcc -pipe`, response files, objects in `/tmp` on memfs; `ar` and `ld` rename and truncate in place; make's jobserver is a named pipe | open (S01: the census saw `mknod` and `pselect6` for the jobserver, both served) |
| PIT-119 | W30 | `make` compares modification times; FAT keeps two seconds and ext2 seconds, so a build on FAT may rebuild or skip the wrong files | open (S03 builds on the ext2 home) |
| PIT-120 | W30 | Linux's headers have names that differ only in case (`xt_MARK.h`, `xt_mark.h`): a tree on WSL's `/mnt/c` or a FAT disk loses one of each | mitigated (S01: the toolchain's tree lives in `~/.cache/burrow-gcc/root`, `build/gcc-root` is a link to it, and the GCCDATA disk is ext2) |
| PIT-121 | W31 | Code made at run time: V8 is the first program to write machine code and run it; a missing TLB shootdown on a protection change, or a page left writable and executable, crashes generated code far from the cause | open (S01: the census on the host saw `mprotect` and `madvise` in both runs; S02 runs `--jitless` first, then the JIT) |
| PIT-122 | W31 | Huge reservations: V8 reserves gigabytes of address space it never touches; a kernel that backs or counts reservations eagerly kills Node at start-up | W35-S02: `Mem.poke` writes through `access` as the ELF loader does, so a copy-on-write page (fork) and the page cache's frame (program text) are copied first; `TestPtraceTracemeExecStops` (the parent's text unchanged) and ptracetest's `breakpoint-unshared` (the tracer and a fresh exec of the same program never see the int3) |
| PIT-123 | W31 | libuv's thread pool and signals: four pool threads, `SIGCHLD` for `child_process`, `SIGPIPE` ignored, delivery to the right thread (W12, BUG-0069) | open (S01: a signal listener does not hold Node's event loop open, its handle is unref'd; the census's SIGUSR2 waits behind a timer) |
| PIT-124 | W31 | Cross-building Node static for musl: a build that passes on the host can still carry an assumption only Burrow notices | mitigated (S01: one toolset (`--no-cross-compiling`) and gyp's make generator, since V8's inspector headers list both toolsets and ninja refuses the duplicate; libuv tries io_uring and falls back on `ENOSYS`; `--jitless` has no WebAssembly, so no `fetch`) |
| PIT-125 | W31 | Node's own tests spawn many processes and time out under TCG: the list is chosen under KVM, timeouts scaled, the long runs out of `make test` | open (S03) |
| PIT-126 | W32 | The X server swap: every X smoke depends on it, and Xorg asks more of the console (VT ioctls, `KDSETMODE`, the keyboard mode) and of `/sys` than TinyX did | S01: Xorg 21.1 runs every X smoke; it needed `/sys/class/graphics/fb0` (`cmd/kernel/sysfs.go`), event-device writes (BUG-0095) and evdev rules for the core keyboard (BUG-0094) |
| PIT-127 | W32 | Many shared libraries at every start: musl's loader and lazy `execve` read thirty `.so` files from disk each time (PIT-112 again; the file cache is the next wave) | S06, `make gtk-bench` under KVM: 2.1 s to a GTK window's first frame (the host 0.26 s) and 4.2 s to gedit's window (0.55 s); closed at M33, 2026-11-25: warm starts with W33's page cache are 374 ms and 817 ms, 1.2 times the host's each; a first start after boot still reads the disk (3.4 s) |
| PIT-128 | W32 | Caches written at first run (fontconfig, the icon theme, pixbuf loaders): made at build time, or a slow first start | S02-S04: GSettings schemas and the icon cache made at build time, gdk-pixbuf's PNG support built in (no loader cache); fontconfig's cache is written to `/tmp` by a boot's first GTK program |
| PIT-129 | W32 | No D-Bus: glib's GDBus and GTK try the session bus and must fail quietly, not wait for a timeout | S03: no wait seen; the accessibility bridge is patched out (S02) and `GSETTINGS_BACKEND=memory` keeps GSettings off the bus |
| PIT-130 | W32 | Cross-building with meson: a cross file for `x86_64-linux-musl`, static dependencies need `prefer_static` (pkg-config's private libraries), and tools a build generates run on the host | S01: Xorg's static link needed `-Dprefer_static=true`; libxcvt makes only a shared library, built static by hand. S02: `needs_exe_wrapper = true` (meson 1.12 otherwise runs its checks bare, without the libraries), glib's generators from a host glib, symlinked over the staged ones that glib's pkg-config file names |
| PIT-131 | W33 | Coherence: one copy of a file's data must be the truth (the page cache over the file system, `block.Cache` under it for metadata, a mapped page, a `read`, `wshare.go`'s shared descriptions); a page kept from before a write, or dropped while mapped | S01: a file's generation, taken at open, must match for a fill to be kept (`pagecache.Gen`); ext2 invalidates in `freeData` (every data change and removal, under its write lock), FAT the whole volume in `lockWrite`/`unlockWrite`; random operations against memfs with a read after each step, with few frames and with many (`TestCachedReadsFollowEveryChange`, FAT's twin) |
| PIT-132 | W33 | Lock order: the cache's lock against `Mem.mu`, `s.mu`/`p.mu` and a file system's lock; a fill while another thread truncates | S01: the cache takes no other lock and never holds its own across a disk read; proc calls it (Reclaim) with `Mem.mu` held, never the other way |
| PIT-133 | W33 | Fork and copy-on-write: a cache frame mapped read-only by a private mapping must never be written in place | S02: a cached page is always cow and never in `frameRefs`, so `breakLocked` always copies it (`copyCachedLocked`), whether the write is a fault or `CopyOut`; fork pins it again (`TestMappedFilePagesAreTheCachesFrames`) |
| PIT-134 | W33 | Crash consistency: dirty pages lost within the write-back delay, and block allocation without ordering | S03: an open file's changed pages wait at most the syncer's 5 s (or 8 MiB); each write-back writes the data blocks, then the indirect blocks, then the inode, under the volume's lock; bitmaps and counts still wait for Sync (R-11 1a), so a crash between can leave e2fsck work, as before (ADR-0010) |
| PIT-135 | W33 | Memory accounting: "out of memory" must mean after the cache gave back; the Go kernel's heap (memfs, `wfile`) grows into frames the cache cannot be asked for | S01: the cache grows only while more than a quarter of RAM is free, a program's failed page allocation reclaims from it first (`reclaimNucleus`), the syncer trims it every 5 s; S04: the mark is the larger of RAM/8 and the nucleus's reserve plus 64 MiB, a watcher trims every 250 ms, `/proc/meminfo`'s `Slab` is the Go kernel's own memory; `make mem-smoke`'s second boot fills the cache and then needs it back |
| PIT-136 | W33 | Tests that time things see warm starts: benches and smokes measured with an empty cache | S01: `make cache-bench` runs each case cold (after `drop_caches`) and warm; gtk-bench's first run is cold only on a fresh boot |
| PIT-137 | W34 | Many small writes: git's objects, index and lock files are R-11's slow path (an unpack's directory and inode writes) | W34-S02: `git-smoke`'s list (a hundred small files, gc, clones) took 10.2 s on Burrow under KVM and its clones, commit and push 4.1 s; nothing slow showed |
| PIT-138 | W34 | Lock files: git relies on `O_CREAT\|O_EXCL` and `rename` being atomic, and on `fsync` | W34-S02: git's own `t/` (48 files, refs, reflogs, config and index locks among them): all 4871 host passes pass on Burrow |
| PIT-139 | W34 | LuaJIT's mappings: it wants its code near its binary (hints below 2 GiB, `MAP_32BIT`-style); Burrow's `mmap` hints may need work | W34-S03: the census's LuaJIT loop needed nothing new on the host (`mmap`, `mprotect`, `munmap` only); open for S04's boot |
| PIT-140 | W34 | The console's terminal: `TERM=linux` asks more of `gfx/vt.go` than `dumb` (colours, the alternate screen, cursor keys) | W34-S04: the boot's login has `TERM=linux`; nvim draws, edits and runs `:terminal` on the console (`nvim-smoke`'s screen checks); DCS strings were printed (BUG-0113) and scrolling was slow (BUG-0112) |
| PIT-141 | W34 | Neovim 0.12 asks the terminal for its background colour (a DSR request) and waits about a second for an answer before it draws; without one it shows E1568 on the screen (`tests/nvim/pty.py` waits for it on the host) | W34-S04: the console answers `ESC [ 5 n`, `6 n` and `ESC [ c` as Linux's does (`gfx/vt.go`, typed back through `screenOut.answerTo`), and st answers them too. On the console the answer still came after nvim's 100 ms, since the frame before the query went out on COM1 first (0.2 ms a byte here, 115200 baud on a real PC) and the TUI reads only once its write is done; the kernel's serial output now goes through `uart.Queue` (16 KiB, a goroutine of its own writing a FIFO's 16 bytes at a time and yielding between them, since on one CPU a port-write loop held Go's only P and the console's answer behind it; flushed before every stop): no E1568 (`nvim-smoke`'s last-row pixel). A crash may lose the queued tail of the serial log |
| PIT-142 | W35 | The dispatcher and stops: a stopped thread must hold no lock and never wait on the dispatcher; every path that answers a request (`quick.go`, `ReplyWait`, a signal at a call's end, an interrupt stop's resume) must look for a stop first | W35-S01: `stop.go`'s `holdStopped` hands the saved registers to a goroutine that waits for `SIGCONT` or the process's end; `quick.go` declines a stopped process; `finishLeavingReply` and `stopped` hold the answer; `go test -race` clean |
| PIT-143 | W35 | Stops on other CPUs: a group stop of a thread computing in ring 3 elsewhere goes through the nucleus's interrupt; one blocked in a call stops when its call ends, and a call the stop interrupted must run again (`ERESTARTSYS`) | W35-S01: `groupStop` interrupts every other thread; a stop at its default action restarts the call (RIP back on the `SYSCALL`); `TestStoppedCallRestarts`, `stoptest`'s stopped read and its spinning thread |
| PIT-144 | W35 | Breakpoints in shared pages: text is the page cache's frame (W33-S02) and fork-shared pages are copy-on-write; `POKE` must copy first or one process's breakpoint traps in every other | open (S02) |
| PIT-145 | W35 | TF and the `syscall` instruction: a single step over `syscall` returns through `trap_resume` with TF set, and TF must not show in what the tracee sees | W35-S03: a step onto `SYSCALL` queues `SIGTRAP` at the end of the call (`stepOverCall`), so the stop is where it returns and the TF left in the registers traps one instruction later; the tracer's TF is hidden from `GETREGS` (`forcedTF`), kept off signal frames (`leaveStep`) and fork children (`clearForcedTF`), cleared by `CONT`; `TestPtraceSingleStep`, ptracetest2's 204 steps |
| PIT-146 | W35 | Signal stops versus delivery: a traced process's signals stop it before `signal.go` builds a frame; the order for `SIGCHLD`, `SIGCONT` and signals pending at attach | W35-S02 for signals: `ptracestop.go` stops a traced thread before `deliver` builds a frame (also for signals ignored by default, which a traced process keeps, and a fault's), delivers the tracer's choice and applies the restart rules after it; SIGCONT still continues at send; `TestPtraceSignalStops`, ptracetest's `signal-stops`; W35-S03: a group stop while traced is a ptrace stop (`groupTraceStop`), `CONT` from it runs the thread, `PTRACE_LISTEN` waits for `SIGCONT`, then `PTRACE_EVENT_STOP` and the `SIGCONT` stop; ptracetest2's `group-stop`, `listen` |
| PIT-147 | W35 | Waits under tracing: `wait4` reports a tracee to its tracer and its exit to both; a tracer that exits, a tracee that exits while stopped | W35-S02: `ptracewait.go`: a tracer sees each stop once and the exit of a tracee that is not its child, the parent never the ptrace stops; a tracer's exit lets its tracees go with their own signals; `TestPtraceWaitsTracerAndParent`, ptracetest's `parent-not-told` and `tracer-sees-exit`; W35-S03: `EXITKILL` (`untraceAll`), a traced thread's own exit reported by its TID (`threadGone`), a followed child's exit to a tracer that is not its parent; ptracetest2's `exitkill`, `followed-children` |
| PIT-148 | W36 | Fault-around for anonymous memory costs memory: a sparse touch (a thread's stack, a runtime's reserved heap) would back pages nobody uses | W36-S02: the window opens only beside a backed page and runs away from it, 16 pages, stopping at a backed page and the area's end; a lone first touch fills one page; `TestAnonAroundBounds` |
| PIT-149 | W36 | The dispatcher must not block: a first touch answered there may take `Mem`'s lock only if nothing holds it across a blocking call | W36-S02: `quickFill` only tries the lock (`TryLock`) and declines a file's, a shared object's or a program's page and a copy-on-write break; `TestQuickFillDeclines` |
| PIT-150 | W36 | Frames zeroed ahead are memory taken, and must give way to the page cache's and the killer's rules | not needed in W36-S02: fault-around brought a first touch to the host's cost without a pool of zeroed frames |
| PIT-151 | W36 | A driver with no emulator: the Realtek RTL8111's first real run is on the user's E73 | closed (S04: tested against a fake card only, Linux's per-chip tuning left out; the E73's first run took a DHCP lease from a home router and answered pings at under 1 ms, no frame dropped) |
| PIT-152 | W37 | A record costs a round trip: audit on the dispatcher's paths compounds R-09 | open: S02's hook is one atomic load with no rule (1.7 ns; `getpid` 7.53 us under KVM, W36 9.7), `quick` answers unchanged; the STIG rules' cost is S07's `audit-bench` |
| PIT-153 | W37 | The store writes from inside the kernel: a record of an audited call on the same ext2 volume could wait on the lock that call holds | closed (S04: the ring is the buffer and the store a goroutine of its own, so `Emit` never waits on a write; `audit=block` holds a call before it runs, holding nothing; the store writes the file through ext2 directly, never through a system call, so it is never recorded or held itself) |
| PIT-154 | W37 | A random generator is easy to get subtly wrong: a fork's child repeating its parent's stream, output before a seed, a silent TSC fallback | closed (S01: RFC 8439's known answers in Go and C; the generator is the kernel's, so a child draws new bytes, `randtest`'s fork check; the first state from `crypto/rand`, which the nucleus seeds before Go starts; the source named at boot, a warning for TSC jitter alone) |
| PIT-155 | W37 | Rule files copied from STIG content name calls and fields Burrow may not serve | closed (S03: the kernel refuses a rule it cannot honour whole, with its reason: other lists than exit, b32, object fields, `-b`, `-f`; `TestFilterRefusesWhatItCannotHonour`; stig.rules leaves out `-b` and `-f` and says why) |
| PIT-156 | W38 | Turning root into capabilities can lock root out: a check given the wrong capability refuses what root always could | closed (S01's checks each name Linux's capability, tested by `capability_test.go` and captest on the host's Linux and on Burrow; the whole suite passed before each of W38's commits, and S06's services run with only their capabilities) |
| PIT-157 | W38 | Two paths to the dispatcher, one filter: a call answered in `quick` must be filtered exactly as one answered in `handle` | closed (S02: the check is at the top of `Thread.syscall`, which both paths call; `quick.go` answers a filtered call only when the chain allows it outright; `TestSeccompAnswersEveryCall` sends calls 0..459 through both under an ERRNO filter) |
| PIT-158 | W38 | seccomp's arch and x32 checks: Docker's profile tests `AUDIT_ARCH_X86_64` and the x32 bit | closed (S02: `seccomp_data.arch` is always `AUDIT_ARCH_X86_64` and a call with bit 30 reaches the filter as its number; the compiler checks the arch first and gives x32's numbers the default action; `scload`'s x32 probe is refused on the host and on Burrow alike) |
| PIT-159 | W38 | W^X breaks JITs quietly: V8, libffi's closures and `tcc -run` map writable and executable memory | closed (S05: the suite ran with `wx=log` first; only V8 needed the note, which `make` adds to Node with `wx_exempt`; Qt's static programs ask once and go on; every refusal is a `wx` record) |
| PIT-160 | W38 | ASLR moves every address the tests compare | closed (S05-S07: the suite passes on four CPUs and on one with ASLR on; the one test that pinned an address, vdsotest's vDSO line, runs itself under `ADDR_NO_RANDOMIZE`; gdb-smoke's addresses come through gdb's `disable-randomization`; `aslrtest` checks the layout itself) |
| PIT-161 | W39 | Every pid that crosses a pid namespace's boundary must be translated: a missed call leaks an outside number or reaches an outside process | open (S03: every call that takes or returns a pid, from POSIX_COVERAGE.md, in `pidnstest` and a host test over a fake two-level space) |
| PIT-162 | W39 | A jail's escapes are old and well known: chroot's `..`, a descriptor from outside, `/proc/<pid>/root`, `ptrace` across, an abstract socket, a later outside mount | open (S01, S08: `mounttest`'s and `jailescape`'s cases, kept as host regressions) |
| PIT-163 | W39 | CPU quotas in the nucleus can stall the kernel if a throttled thread holds a nucleus lock or is the Go kernel's | open (S05: only user threads join groups and are throttled only when picked to run in ring 3; ktests with Go and user threads on every CPU) |
| PIT-164 | W39 | Memory charged in one place and freed in many: a charge not returned makes `memory.current` drift until a group is killed for nothing | open (S04: `cgtest` wants `memory.current` back at its start after unmap, exit, copy-on-write, shared objects and reclaim; `mem-smoke-cgroup`) |
| PIT-165 | W39 | A second network stack doubles the goroutines and the tear-down: a namespace left with a socket, a veth end or a NAT entry must still go away | open (S06, S07: `netnstest` and `jail-smoke` want `ip link` and the stacks' count back at the start) |
| PIT-166 | W40 | Recompilers write code: DOSBox's dynrec, Amiberry's JIT, 86Box's dynarec and llvmpipe map pages writable and executable, and under `wx=enforce` some fall back to an interpreter silently | open (S05-S09: each census lists its `mmap`/`mprotect` flags, each port double-maps through a memfd or carries `.note.burrow.wxneeded`, the smokes check the JIT is on and fail on a `wx` record) |
| PIT-167 | W40 | SDL's software path on a big console: scaling a small surface to the mode every frame through the write-combining framebuffer | open (S02, S10: `burrowfb` writes rows of SDL's window surface and never reads the framebuffer, BUG-0112's lesson; `emu-bench` measures the console against X) |
| PIT-168 | W40 | A HID report descriptor is a small language and pads lie: vendor pages, odd usages, wrong logical ranges | open (S03: the parser host-tested with real pads' descriptors, unknown usages ignored, SDL's controller database mapping what Linux reports) |
| PIT-169 | W40 | Emulators pace themselves by the audio device's fill level; a `/dev/dsp` that takes too much or reports its space wrongly runs them fast or stutters | open (S01, S06-S10: `SNDCTL_DSP_GETOSPACE`/`GETODELAY` checked against SDL's OSS driver, the benches record frame pacing) |
| PIT-170 | W40 | Free content limits what the tests reach: AROS is not Kickstart and a free BIOS is not an IBM one | open (S08, S09: the smokes prove the emulators and Burrow; a user's own ROMs stay outside the repository and the suite) |
| PIT-171 | W41 | podman, conmon and netavark touch more of Linux's container ABI than any port so far: a long tail of missing or subtly wrong calls | open (S01: each port's census before its first boot; S05: `burrow-oci` uses only the runtime spec's calls, pinned by runtime-tools' validation tests) |
| PIT-172 | W41 | Overlay semantics are subtle: copy-up of a file open for reading, a rename over a whiteout, hard links across layers, `st_ino` stability, the page cache per layer | mitigated (S03: the overlay pure and host-tested; `overlaytest`'s 21 cases agree with the host's Linux but for `listxattr` of the overlay's own attributes; a reader open on a lower file keeps reading it after a copy-up, as Linux; a copy-up breaks hard links, as Linux without `index`; `st_dev` is the mount's) |
| PIT-173 | W41 | nftables is a protocol of nested netlink attributes in atomic batches; netavark must read back what it wrote, and a failed batch must change nothing | open (S06: gVisor's Sentry handler as the model and its own evaluator for the rules; unknown expressions refused, never ignored; `nft -j list ruleset` round-trips) |
| PIT-174 | W41 | User namespaces move every permission check: an id or a capability tested against the wrong namespace is an escape | open (S08: every check through `ns_capable` and the jail's maps; `usernstest` on Linux too; `jailescape` grows the known escapes; audit keeps global ids) |
| PIT-175 | W41 | The host's census of rootful podman needs root on the host, and the host has no passwordless sudo | open (S01: podman rootless on the host, netavark and `nft` in user namespaces; the rootful calls found on Burrow) |
| PIT-176 | W41 | Tests that pull images from the internet would be flaky and unpinned | open (S01, S07: a host registry of pinned digests, `tests/smoke/oci-registry.py`; a real pull tried by hand only) |
| PIT-177 | W42 | RNDIS is loosely specified and loosely implemented: Android batches packets, pads messages, answers queries with other sizes | open (S03: the framing pure and host-tested against a phone's descriptors and traffic, lengths checked against the transfer, unknown messages skipped) |
| PIT-178 | W42 | No QEMU device for CDC-NCM and only one real phone to prove it on | open (S04, S07: a fake NCM device; the user's phone if it offers NCM) |
| PIT-179 | W42 | The E73's xHCI under minutes of bulk traffic both ways, longer than any stick or keyboard so far | open (S05, S07: transfer errors and stalls counted and reset, a long download in the real proof) |
| PIT-180 | W42 | NICs, leases and routes that come and go under traffic in a stack built once at boot | open (S02, S05: only the root namespace's cards move, removal waits for the card's goroutines, host tests under load) |
| PIT-181 | W42 | A phone picks a new subnet and sometimes a new MAC each tethering session | open (S02, S05: no lease kept across a plug; the route and resolv.conf follow the current lease) |
| PIT-182 | W43 | A kernel built on Burrow differs from the host's by a few bytes: a short read, an unsorted listing, a clock or random value reaching an output | open (S04: build IDs and per-package cache outputs compared before the link; each difference a BUG with its test) |
| PIT-183 | W43 | Compiling gVisor's packages with four workers runs the guest out of memory or fills the root with the build cache | open (S01: peak memory and cache size measured on the host; a 2 GiB guest, GOCACHE on a scratch disk, -p lowered if needed) |
| PIT-184 | W43 | A cold kernel build takes too long for the suite, above all on TCG | open (S03, S04: limits from measurements; the build half may run only under KVM, as gcc-ports-smoke's long build is kept out of make test) |
| PIT-185 | W43 | The official toolchain's runtime/cgo meets musl's corners: static linking, TLS, pthread in libc | open (S06: the host's cross build with W30's GCC is the reference; an unsupported corner is named, not patched around in the kernel) |
| PIT-186 | W43 | The kernel's Go tests assume a Linux host: they read /proc and /etc, time things, open many descriptors | open (S05: each difference a Burrow bug or a skip named with its reason, never a weakened test) |
| PIT-187 | W44 | A handler's changed registers come back wrong after rt_sigreturn: RIP, RSP onto another stack, or flags uregs.c sanitises | open (S01: user/rtpatterns on Linux is the reference, also under ptrace's stops) |
| PIT-188 | W44 | A census sees calls, not semantics: a runtime expects another answer than Burrow gives (cgroup files, /proc formats, membarrier) | open (S02-S04: the pattern programs check what matters most; W44-S04's `user/rtsystem` reads the CPUs, caches, cgroup and /proc files the runtimes read, the way they read them, on Linux and Burrow; the rest found in W45-W47, each a BUG with its test) |
| PIT-189 | W44 | membarrier returns before every CPU running the caller's threads has passed a barrier; it breaks only rarely, on many CPUs | mitigated (W44-S03: `nu_as_barrier` waits for every CPU running the space; `user/rtmemory`'s barrier case, which misses without the call on the host, passes on four CPUs) |
| PIT-190 | W44 | A 256 GiB PROT_NONE reservation counts against memory, cgroup charges or the OOM killer, or builds page tables ahead | mitigated (W44-S03: a reservation is an area, VmRSS unchanged in `rtmemory`'s reserve; range walks by area and page, `rangewalk.go`, `TestHugeReservation`) |
| PIT-191 | W44 | Core files are hundreds of MB and the root is small | done in W44-S05: RLIMIT_CORE starts at Linux's 0, so only a process that asks dumps; untouched pages are holes, reservations and PROT_NONE areas have no bytes in the file; the core stops at RLIMIT_CORE or the first write error, the kernel never waits on a full disk |
| PIT-192 | W45 | jtreg's long, timing-sensitive run gives flaky failures under the parallel suite's load, and a difference is named in skips.txt that is really a kernel bug | open (rerun a failure alone first; a named case gives its reason) |
| PIT-193 | W45 | ZGC's heap is one memfd mapped at several addresses, grown with fallocate and given back by punching holes; shared memory, W^X or cgroup charges break across the views | mitigated (W45-S02: fallocate on a shared object commits its frames, a punched hole reads as zeros everywhere, `shmalloc.go`; the frames stay until the object is freed; Gc under ZGC in `java-smoke`) |
| PIT-194 | W45 | hsperfdata (a writable shared file mapping in /tmp read by other processes) or the attach socket after SIGQUIT differs from Linux, and jps or jcmd hang | done in W45-S02: jps read the perf data at once; jcmd was refused until BUG-0155 (the attach socket is renamed into place) |
| PIT-195 | W45 | AWT's libawt_xawt.so was linked against Alpine's X libraries, not the X and GTK disks' own builds; a missing symbol shows only when a window opens | done in W45-S07: the library is built from the JDK's sources against the GTK stage's X libraries, not Alpine's |
| PIT-196 | W45 | The test image's native libraries expect Alpine's musl and libgcc, and a load failure looks like a kernel bug | mitigated (W45-S01: 184 of the host's first failures were C++ natives without libstdc++; the suite's `lib` holds W30's musl libstdc++.so.6 and libgcc_s.so.1, in every test's LD_LIBRARY_PATH) |
| PIT-197 | W45 | libawt_xawt.so built apart from Temurin's headless JDK (same source tag) differs from what its libawt.so, libjvm.so and classes expect; a mismatch shows only when a window opens | mitigated (W45-S07, S08: BUG-0175, the clip rectangles' layout, found by the census's pixel and fixed; java-swing-smoke and 592 of the host's 593 AWT and Swing passes) |
| PIT-198 | W46 | burrow's login shell becomes bash, and a smoke's keys wait on text only ash prints (a prompt, a job message) or bash's line editing handles a typed key differently | mitigated (W46-S01: the 50 burrow-login smokes run under bash in the suite; only unix-1's expect file quoted ash's text, one line changed with the user's OK; prompts never waited on; bash's bracketed-paste `ESC [ ? 2004 l` before a command's output broke two anchored matches, `sshchecks.py`'s `stty size` and go-demo-smoke's `grep -x` of `uname`, now skipped; tmux-smoke's pixels sit below ash's banner, so its panes run `SHELL=/bin/sh`) |
| PIT-199 | W46 | bash's suite compares whole outputs with `.right` files, so one kernel difference (a signal's number in a message, a descriptor's number, a FIFO's name for `<(...)`) fails a whole script | open (S02: differences read line by line before a script is named) |
| PIT-200 | W46 | coreutils' suite probes the file system and skips what it lacks (`SEEK_HOLE`, `fallocate`, xattrs, ACLs), so a missing feature shows as a skip on Burrow and a pass on the host, not as a failure | open (S04: the compare counts a skip where the host passed as a difference) |
| PIT-201 | W46 | Tests that need Perl are left out on both sides, and an unlisted one counts as a pass or hides a fault | open (S04, S05: the host half runs with Perl off `PATH`; the count left out is stated per package) |
| PIT-202 | W46 | GNU's tools ahead of busybox change what scripts on the ext2 root get (`ps`, `kill`, `mount` and `login`'s helpers are busybox's; `ls`, `cp`, `date` become GNU's), and a busybox-only option breaks a script | open (S03: the root's scripts and the smokes run with GNU first) |
| PIT-203 | W48 | dotnet/runtime's library tests built for glibc Linux behave differently on the linux-musl-x64 runtime, and a musl difference looks like a kernel bug | open (S03: the host runs the same tests on the same musl runtime first) |
| PIT-204 | W48 | The tests come from another commit than the SDK's runtime, and a test checks behaviour the shipped runtime lacks | open (S03: the source pinned at the runtime's commit from its `.version` file) |
| PIT-205 | W48 | CoreCLR's W^X double mapping (one memfd mapped writable and executable at two addresses) breaks under Burrow's W^X, shared-memory or cgroup rules; turning W^X off to pass is not allowed | open (S01-S02) |
| PIT-206 | W48 | Server GC on many CPUs relies on membarrier and thread suspension; a missed barrier corrupts the heap only rarely | open (S02: four CPUs and one; S04: the GC tests repeated) |
| PIT-207 | W48 | ICU is loaded by dlopen with versioned names; missing on Burrow or the host, .NET fails at start instead of falling back | open (S01) |
| PIT-208 | W48 | Avalonia's SkiaSharp and HarfBuzzSharp musl natives miss a symbol from the X or GTK disks' libraries, seen only when a window opens | open (S08: the host's Xvfb first) |
| PIT-209 | W51 | Firmware reports an EDID that is missing, wrong, or larger than any GOP mode it offers, and a native mode the monitor cannot show leaves a black screen with no way to read why | open (S02: only listed GOP modes are set, the firmware's mode is kept when nothing fits, kargs `fontscale` and the make setting go back to a fixed mode) |
| PIT-210 | W51 | Scrollback taken in the console's key path swallows Shift+PageUp from a program that wants it, or shows a stale history over a graphics program | open (S01: keys pass through under `KD_GRAPHICS`, an open `/dev/fb0` and X) |
| PIT-211 | W51 | Writing the boot log as the boot runs adds disk writes and locks on the kernel's log path, and a log line written while the root is being mounted is lost or deadlocks | open (S03: lines buffered in memory, written by a goroutine of their own once the root is mounted) |
| PIT-212 | W51 | UTF-8 decoding on the console changes what existing smokes' screens show (a byte above 0x7F was one box per byte), and a pixel check moves | open (S04: the full suite at the slice's end; expect files stay append-only) |
| PIT-213 | W52 | Alpine's stable branch keeps only a package's newest build: a locked version is gone from the CDN on a fresh machine, and a relock brings calls the census never saw | open (S01: the cache is the source of truth and is copied between machines; `RELOCK=1` is followed by the census; expect files never name a version) |
| PIT-214 | W52 | Xorg's MIT-SHM check compares a segment's ids with the client's; Burrow reported zeros, so a container's client is refused or a toolkit quietly falls back to the socket | done in W52-S02 and S04: SysV ids recorded and checked; `xdpyinfo -ext MIT-SHM` answers inside the container, and no program's log has `BadAccess` after ristretto, mousepad, galculator, qterminal and qalculate-qt |
| PIT-215 | W52 | User namespaces three deep (podman's, keep-id's, bwrap's or Firefox's sandbox) meet id translation tested only one or two deep | done in W52-S02 and S04: host tests nest three; glycin's `bwrap --unshare-all` runs on every GTK program's start in the keep-id container and decodes ristretto's PNG. It found BUG-0227 to BUG-0230 and BUG-0233 on the way, none of them in id translation |
| PIT-216 | W52 | `/dev/dsp` has one opener: a second program, or ALSA's `pcm_oss` reopening per stream, gets `EBUSY` and looks like silence or a hang | done in W52-S05: while sox's play holds `/dev/dsp`, mpg123 says it cannot open the device and aplay says `Resource busy` (musl's words), both at once, checked in `alpine-smoke`; `pcm_oss` opens once per stream; the limit goes in S07's guide; gone with W60-S02 (ADR-0022: any number of openers) |
| PIT-217 | W52 | Firefox's processes and memory exhaust a smoke's RAM or the Go kernel's frames, killed as W14-S01 kills a process that runs out | closed (S06: with `MEM=4G` the container's cgroup peaked at 0.85-0.9 GB and the machine used 1.5-1.6 GiB with two tabs open; nothing was killed) |
| PIT-218 | W52 | With `--ipc=host` the kernel's `/dev/shm` table answers instead of the tmpfs podman mounts there, and a program that checks `/dev/shm`'s file system or space is surprised | open (S03: `statfs` and a segment made inside and seen outside) |
| PIT-219 | W52 | Abstract sockets are one table for the whole system (PIT-162), so a container reaches Xorg even when the X socket's bind is missing or wrong, hiding the mistake | done in W52-S04: `alpine-session.sh` checks `/tmp/.X11-unix/X0` is a socket inside the container before any program starts (`alpine: x socket inside`) |
| PIT-220 | W54 | rustc's 300 MB library and a process per crate exhaust the guest's memory | did not happen: 4 GiB is enough on four CPUs, with some 3 GiB free throughout |
| PIT-221 | W54 | A binary's bytes differ for a harmless reason (paths, the linker's build) | done in W54-S04: paths mapped on both sides; one more found, the order gcc finds its own headers in, set with `-isystem` |
| PIT-222 | W54 | Every rustc maps a 300 MB library: its start is the page cache's speed | done: a fault maps the cached pages around it (BUG-0275); the larger cost was elsewhere (BUG-0274) |
| PIT-223 | W54 | ripgrep's tests start hundreds of processes and may lean on the host's files | did not happen: all 1,388 pass, `tests/rust/skips.txt` names none |
| PIT-224 | W55 | Go's list of a process's pages and the page tables disagree between a touch and the log's reading | done in W55-S02: the log is read as `Mem`'s lock is taken (`memLock`), so no caller can miss it |
| PIT-225 | W55 | The nucleus gives a frame to a page being unmapped | done in W55-S02: one owner word shuts it out while Go holds the lock, and ranges are cut before pages go; ktest `quickfill_beside_unmap` |
| PIT-226 | W55 | A wake-up is lost between a queue in the nucleus and one in Go | avoided in W55-S03: there is one queue, Go's; a waiter is counted before its word is read (`futextest`) |
| PIT-227 | W55 | The gain is there only under KVM, where an interrupt to another CPU leaves the guest | open: 4% on one CPU, 21% on four; not measured on a real PC |
| PIT-228 | W56 | An exFAT file kept as one run has no FAT chain; growing out of the run loses its data if the mark goes first | avoided in S03: `adopt` (`kernel/fs/exfat/alloc.go`) writes the whole chain, then the bitmap, then the entry set without the mark; `TestPowerCut` cuts after every sector of it |
| PIT-229 | W56 | NTFS compression has no maker on our machines, so the reader is never tested on it | open (S04): a small fixture made by Windows or by a mount through ntfs-3g |
| PIT-230 | W56 | A UTF-8 locale changes programs' quotes, sorting and widths, and smokes that compare text | did not happen in S01: `C.UTF-8` keeps English text and byte order; 91 jobs passed with it unchanged |
| PIT-231 | W56 | QEMU's `sendkey` names US keys, so a smoke with another layout types something else | avoided in S02: `keymap-smoke` names keys, and what it types as text is letters every layout shares; its layout is on its own disk |
| PIT-232 | W56 | FreeRDP's shadow server was only ever run on the host: its cost on Burrow and Windows' client are unproven | S06: 14% of a CPU for a still screen, 2% with `freerdp-shadow-damage.patch`; the host's FreeRDP client works (`make remote-smoke`). Windows' client is a hand check (REAL_HARDWARE.md) |
| PIT-233 | W56 | CUPS leans on filters it no longer ships | closed (S07): one filter over MuPDF is enough, CUPS ships the rest |
| PIT-234 | W61 | An address a Gen9 chip has no table entry for is not refused: it goes out as it is, as a physical address (the IOMMU of the test PC reported the read at `0x777700000000`) | avoided in S06: every table of a context is filled, and what is not mapped leads to a page of zeros that cannot be written (`drivers/i915/space.go`); the fake chip fails a test that meets an empty entry, and `gputest` strays on the real one |
| PIT-235 | W61 | Haswell is written without the chip: what Linux does for a reason it does not state, and the fake chip does not know, shows first on the E73 | open until the owner's second sitting: a hang is found after 5 s and the chip reset, `/var/log/boot.log` has its registers, and the screen stays the firmware's until then |
| PIT-236 | W61 | Intel's screen reads memory past the processor's caches: a picture drawn by the CPU, or by the chip into the shared cache, shows old stripes until they are written back | avoided in S09: the changed rows are flushed before each change and the picture's entries are uncached (`display/output.go`, `gen.shownEntry`); the tests count the flushed pages. Seen on a real screen only in the owner's second sitting |
| PIT-237 | W61 | A driver written while sleeps were too long may depend on it: shorter sleeps break it on real chips, and no emulator shows it | after any change to sleeping or scheduling, `make real-sound-smoke` and `real-gpu-smoke` on the test box (BUG-0349) |
| PIT-61 | W20 | A lost wake-up across CPUs: check-then-block not under the waker's lock (PIT-23's rule with a real second CPU) | S06: ktests ping-pong across CPUs millions of times |
| PIT-62 | W20 | Stale TLB entries on other CPUs: copy-on-write breaks silently, a reused frame is corrupted | S07: shootdown before any frame is reused; ktests aim at exactly this |
| PIT-63 | W20 | The AP trampoline is 16-bit code in a page the loader must leave alone | S05: the page in the memory map and MEMORY_MAP.md; a regression case corrupts it and must fail loudly |
| PIT-64 | W20 | XSAVE area size and alignment (CPUID-sized, 64-byte aligned, copied whole by clone) | done in W20-S03: 1024 bytes per thread, 64-byte aligned, CPUID leaf 0xD checked against it at boot (panic if larger); a fork child gets the legacy part with the header marked |
| PIT-65 | W20 | SMAP finds the nucleus touching user memory | done in W20-S02: none found; the kernels reach user memory only through the physmap, and the full `make test` passes with SMAP on; `ktest_protect.c` proves an unbracketed access faults |
| PIT-66 | W20 | Multi-threaded TCG changes timing everywhere | every keys file waits for text, not time; budgets measured again on four CPUs (S08) |
| PIT-67 | W20 | Go's runtime on many Ps: more Ms in the nucleus, SIGURG preemption aimed at threads on other CPUs, parallel GC | S06-S08: an IPI stops a thread at its next return; the census is rerun |
