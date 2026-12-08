# The parallel suite (E32.F01)

This note is the design for running `make test`'s boots at the same time. It covers what they share today, how each boot gets its own copies, how jobs are scheduled, and how we know it works. The backlog item is [E32.F01](../04-plan/BACKLOG.md). The serial suite stays as it is and remains the reference. [TEST_STRATEGY.md](TEST_STRATEGY.md) has the rules every smoke follows.

## Why

One serial run of `make test` takes about 112 minutes under KVM on the 16-thread host. A slice needs that run twice, once with 4 CPUs and once with `SMP=1`, so nearly four hours of each slice is waiting. Most of that time one QEMU uses a few of the host's threads and the rest sit idle. The goal is both runs in about an hour.

## What the boots share today

A survey of every target `make test` names (2026-11-22) found these collisions.

- **Host ports:** no fixed ports are shared. The `RUN_*_FWD` ports belong to the run targets only. But every server and `hostfwd` port is picked by binding to port 0, reading the number and closing the socket, before QEMU or the server binds it. Two boots at once can pick the same port.
- **Files under `build/`:** these are the real problem.
  - **Logs:** `smoke-disk.log`, `smoke-dev-*.log`, `smoke-unix-*.log`, `smoke-net*.log` and the ktest suites' logs are each written by several targets. For example, disk-smoke, virtio-smoke, storage-smoke and usb-smoke-storage all write `smoke-disk.log`.
  - **Scratch disks:** `scratch.img`, `ext2.img` (changed in place, never remade), `home-test.img`, `home-ext2.img`, `unix-test.img`, `home-net.img`, `usb-stick.img` and `gcc-test-root.img`.
  - **Generated files:** recordings (`doom-smoke.wav`), screendumps (fixed `build/screen-*.ppm` paths in keys files that several targets share), and net-smoke.sh's `net-www/`, keys and TLS files.
  - **Python files:** `py-wheels/`.
- **Shared folders under `~/.cache/burrow-net`:** the ssh scripts make their key and `known_hosts` there. The `unix-desktop` folder is shared by three targets.
- **Disk images attached read-write:** every image is attached read-write, so QEMU's image locking refuses a second process on the same file. The boot images and the read-only data disks (`go*.img`, `data.img`, `x11-data.img`, `net-data.img`, `python-data.img`, `gcc-data.img`, ...) are shared this way.
- **Order inside a target:** dev-1 then dev-2, unix-1 then unix-2, desktop-1 then desktop-2, and gcc then gcc-cxx: each second boot needs the disk the first boot wrote. Several targets also read their own logs after the run (`checkhw.py`, `compare.py`, the `virtio-expect` greps). All of these orderings are inside one top-level target.

## Design

**One job is one top-level target.** A job is `disk-smoke`, `gcc-smoke`, `ktest` and so on. Every ordering the survey found is inside one target, so each target stays serial inside itself and the targets run beside each other. Nothing in a target's recipe changes order.

**Each job has its own output folder.** `OUT ?= $(BUILD)` is a new variable. The scheduler sets it to `build/par/<cpus>/<target>/` for each job. Everything a smoke writes goes under `$(OUT)`:

- **smoke.sh:** the log, `.clean`, `.vars` and the probe PPM. Today these go next to the image, so smoke.sh gets `SMOKE_OUT`.
- **Scratch and test disks:** these are copied into `$(OUT)` from a pristine image the build makes once. `ext2.img` gets a pristine copy and is never changed in `build/`.
- **Wrapper scripts' files:** `$B/...` becomes `$OUT/...` for keys, `www/`, TLS files, host logs and wheels, and the ssh work folders become one per job under `~/.cache/burrow-net/par/` (they hold keys, which must stay on Linux's file system).
- **Recordings and screendumps:** a keys file still says `build/screen-x.ppm`. sendkeys.py and checkscreen.py map a leading `build/` to `$SMOKE_OUT/` when it is set, so the keys and `.screen` files stay as they are.

With `OUT` unset, every path is what it is today. The serial `make test` doesn't change and is still the reference.

**Shared images are attached read-only to the guest.** The boot images and the data disks a smoke doesn't write are attached with `snapshot=on`. The guest can still write to its disk, but its writes go to a temporary overlay and the file itself is never opened for writing, so any number of QEMUs can share it. Disks a smoke does write are its own copies in `$(OUT)` and stay read-write. Data disks a smoke writes today (the homes, the roots, the scratch disks) are copied already or become copies. smoke.sh makes the choice by path: a `-drive file=` outside `$SMOKE_OUT`, in `QEMU_EXTRA` or the boot drive, gets `snapshot=on` unless it says `readonly=on`.

**Ports come from a range per job.** The scheduler gives each job a block of 100 ports (`PORT_BASE`, from 20000 up). net-smoke.sh, net-serve.sh, the ssh scripts, python-net.sh, python-demo.sh and browser-smoke.sh take their ports from `PORT_BASE` when it is set and fall back to bind-to-zero when it isn't. Two jobs can't pick the same port.

**The scheduler.** `tests/parallel.py` is run by `make test-par`.

1. It builds every prerequisite first: the files the targets need, read from `make -pq`'s database through the prerequisites and the `$(MAKE)` calls in recipes (with the variables those calls set, such as `DISK_IF=virtio`). That way no two jobs build the same image.
2. It runs the jobs from both CPU counts together: each job once with `SMP=4` and once with `SMP=1`, the backlog's "side by side".
3. It runs `PAR_JOBS ?= 4` jobs at once, longest first. Durations come from `build/par/times.json`, written by the last run; the first run starts from the timeout sums.
4. Each job's output goes to `build/par/<cpus>/<target>/make.log`. The scheduler prints one line per job as it ends (`PASS`/`FAIL`, minutes) and a summary at the end: `N jobs, F failed`, then the wall time.
5. It exits non-zero if any job failed and lists the failures with their log paths.

**Load and dropped keys.** Typed smokes depend on QEMU taking keys in time. S03's dropped keys came from an extra QEMU beside the suite.

- **Cap the number of guest CPUs.** `PAR_JOBS` times the guest's CPUs must leave the host room. Four jobs of 4 vCPUs plus 1-vCPU jobs fit in 16 threads. The scheduler counts vCPUs, not jobs: `PAR_VCPUS ?= 12`.
- **Fix flaky smokes; don't retry them.** A smoke that fails only under load has a wait that depends on speed. Today's `usb-unplug` failure is one: it slept 2 s, then typed into a prompt the kernel was still printing on. Each one gets fixed to wait for a marker. Retrying a failed job would hide the very bugs the suite is there to find, so the scheduler never retries.
- **Every wait has a hard limit.** The existing smoke timeouts already apply. The scheduler also stops a job that runs past three times its recorded time and reports it as a hang.

**What stays serial.** `test-unit` (it is quick, and `go test` already runs in parallel), `census`, the interop checks and `docs-check` run first, before the jobs fan out. `regress` and `ktest` are jobs like any other, with their own output folders (`run_all.sh` works in `$SMOKE_OUT/regression`).

## How we know it works

1. `make test-par` passes on the 16-thread host under KVM with `PAR_JOBS=4`.
2. Every job's `SMOKE PASS` lines are the serial run's lines with the same names. `tests/parcompare.py` compares the lists, and a smoke that ran serially but not in parallel is a failure.
3. Three runs in a row pass, to catch smokes that fail only under load.
4. Both CPU counts finish in about an hour of wall time, recorded in the DEVLOG.
5. The serial `make test` still passes, unchanged in behaviour, because `OUT` is unset there.

## Slices

- **S01, own files:** `OUT`/`SMOKE_OUT`, smoke.sh's `snapshot=on` for shared disks, the pristine scratch disks, the wrapper scripts under `$OUT` (the ssh key folders under `~/.cache/burrow-net/par/`, one per job: a key on the Windows drive is mode 0777 and OpenSSH ignores it), sendkeys' and checkscreen's `build/` mapping, `PORT_BASE`. Proof: two different smokes that share files today (for example disk-smoke and storage-smoke) run at the same time from the shell and both pass, and the serial suite passes.
- **S02, the scheduler:** `tests/parallel.py`, `make test-par`, `times.json`, `parcompare.py`, and the flaky smokes it finds fixed. Proof: the acceptance list above.

## Hazards found since

- **A script that boots QEMU itself must attach shared images `snapshot=on` too.** `tests/smoke/poweroff.py` attached `go.img` writable, and with the job order `times.json` gave after `d44c780` it booted at the same moment as `sound-smoke` on the same image: QEMU's image locking failed both (W31-S04). It attaches `snapshot=on` now, as smoke.sh's `shared` does.
- **Keys can be lost under load.** QEMU's PS/2 keyboard queue holds 16 bytes (about 8 keys), and the guest takes one byte per interrupt. If the host stalls the guest for longer than the queue lasts at `sendkeys.py`'s 20 ms a key, keys are dropped: in W31-S04's first suite node-net-smoke's console got `run /bin/busysh` and waited out its timeout. Seen once, in a run of 91 jobs. The cure would be for `sendkeys.py` to type console lines in short chunks and wait for each chunk's echo; until then a lost key shows as a timeout whose serial log has the mangled line.

## Skipping unchanged jobs

Decided 2026-12-08, after W46-S01: a slice that touches only bash's port should not wait two and a half hours for Doom and podman to pass again. `make test-par` skips a job whose inputs are byte for byte what they were when it last passed, and says so: `SKIP 4/doom-smoke: unchanged since ee3a0fa`. `make test-par FULL=1` runs every job. It is run at every wave's end and at checkpoints, so a missing input is caught there at the latest.

**A job's inputs** are worked out by `tests/parskip.py` after the prerequisites are built:

- **Recipes:** the recipes of the target and of every target reached through its prerequisites and the `$(MAKE)` calls in recipes. They are expanded with the Makefile's variables, so a changed `GO_MEM` or keys file name counts.
- **Sources:** the files at the leaves of that graph, the ones no rule makes. A file under `build/` that no rule makes (a port's tree built by a script) counts by its size and date, a directory by its listing.
- **Named repository files:** every repository file a recipe names, and the files the named scripts name in turn. A file under `tests/<dir>/` brings the whole directory, because those scripts call each other. A smoke's keys and expect files count only where named.
- **The smoke helpers:** every file directly in `tests/smoke/` (`smoke.sh`, `sendkeys.py`, `echocheck.py`, ...).
- **The machine:** the CPU count, `ACCEL`, `QEMU_CPU` and QEMU's version.

Build outputs are never hashed. The kernel names the commit (`uname -v`), so every image changes with every commit. The commit is replaced by a placeholder in the recipes for the same reason.

**What a run keeps.** `build/par/passes.json` keeps each passing job's hash and the commit it passed at (`+` when the tree had changes). A failed or hung job loses its entry, so it runs next time even if nothing changed. `build/par/inputs/<target>.txt` lists what went into each target's hash, to see why a job ran. `--only` runs the named jobs whatever their hashes.

**When a wave-end run fails a job a slice skipped,** the job had an input the list above misses. That input is added to `parskip.py` in the same fix.

## What this must never do

- Skip a job that failed or never passed, or skip anything under `FULL=1`.
- Retry a failed smoke.
- Weaken an expect file.
- Change what the serial `make test` checks.
