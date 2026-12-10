# W47 Fast small files on ext2  (M47)  — status: in progress
Goal: creating, changing and removing small files on ext2 costs about what it costs in Burrow's memory file system, not a few synchronous disk commands each. Inode and directory blocks wait in memory for the sync, as the bitmaps already do, and reach the disk in sorted runs. Demo: `make fs-bench` puts creates, writes, chmods, unlinks and an unpacked tarball on ext2 within a small multiple of `/tmp`'s times, and `make bash-bench`'s `tar xzf` within a third of its W46 time.

Where we start (after W46): W19-S02 and R-11's first step made the bitmaps, group descriptors and superblock wait for `Sync` (`fs/ext2/sync.go`), and W33-S03 writes file contents in place, in runs, from the page cache (`proc/wblocks.go`). Every other metadata change is still written at once: `putInode` (`fs/ext2/iwrite.go`), directory blocks (`dirwrite.go`), indirect blocks, through `block.Cache` (`kernel/block/cache.go`, BUG-0065), which caches small reads and writes through. A measurement on 2026-12-10 under KVM (a temporary counter in `block.Cache`; 500 files per step on a virtio-blk ext2 home, the same steps in `/tmp`):

| step | ext2 | waiting on the disk | disk writes | `/tmp` (memfs) | host ext4 |
|---|---|---|---|---|---|
| create 500 empty files | 3,991 ms | 3,500 ms | 1,504 | 430 ms | 8 ms |
| write 500 files of 4 KiB | 6,737 ms | 6,032 ms | 2,508 | 1,037 ms | 56 ms |
| chmod 500 | 1,598 ms | 1,429 ms | 500 | 524 ms | 17 ms |
| unlink 500 files and 200 directories | 9,418 ms | 8,773 ms | 3,724 | 1,418 ms | 40 ms |
| `tar xzf` Lua (78 entries) | 1,343 ms | 1,133 ms | 522 | 128 ms | 39 ms |

About 90% of ext2's time is waiting on synchronous writes, three to five per file at about 2.3 ms each; reads cost the same per command. What is left (the `/tmp` column) is Burrow's system-call path, which this wave does not change.

Design (decided 2026-12-10 with the user: this wave before .NET, which becomes W48, and Rust W49; the rest is proposed):
- **Write-back metadata.** `block.Cache` gains a write-back mode for a writable ext2 mount: a write lands in the cache's chunks (a partial chunk read first) and marks them dirty; a dirty chunk is never evicted; `Flush` writes the dirty chunks in disk order, merging neighbours into one command, then flushes the disk. ext2's `Sync` (sync, syncfs, fsync, fdatasync, the 5 s syncer, restart and power-off) already ends in `Flush`, so everything an operation changed reaches the disk at the same moments the bitmaps do. Large writes (file data in runs) bypass it as now, after any dirty chunks they overlap are written or updated.
- **A cap.** More than 8 MiB dirty (a `rm -rf` of a big tree, an unpack) writes back at once, from the writer's call, so memory stays bounded and the syncer's work stays short.
- **Crash behaviour stays ext2's.** Without a journal a crash already needs `e2fsck` (the bitmaps wait); now inodes and directories can be up to 5 s old too. `fsync` keeps its meaning: it writes everything before it returns. A journal is E31.F03, later.
- **Counters as Linux has them.** Each disk counts its reads, writes, sectors, merges, flushes and time in `/sys/block/<dev>/stat` and `/proc/diskstats` in Linux's format, so the bench (and `iostat`-style tools) see the disk commands.
- **The cost of one command.** 2.3 ms for a 512-byte virtio write under KVM is far above the host's; S03 finds where that goes (the driver's completion, the interrupt wake-up, QEMU) with a time box.

### [x] W47-S01 Disk counters and `make fs-bench` (E46.F01)
`/sys/block/<dev>/stat` and `/proc/diskstats` from counters each registered disk keeps (`kernel/block`, `kernel/sysblock`, procfs). `tests/fsbench/fsbench.sh` (the measurement's steps, each with its disk commands from `/sys/block`), `make fs-bench` (the host's ext4 and tmpfs, Burrow's ext2 home and `/tmp`, under `tests/smoke/fs-budgets.py`, budgets per ACCEL, today's numbers as the baseline). Proof: the bench reproduces the table above; `cat /sys/block/vda/stat` counts as Linux's does.

Done: `block.Register` wraps every disk in counters (`kernel/block/stats.go`: commands, sectors and time for reads, writes and flushes, in flight, busy and queue time) that keep `Writer`, `Removable` and `Modeled`; `kernel/sysblock` serves `/sys/block/<disk>/stat` (read at open, Linux's 17 columns) and `/proc/diskstats` (disks, not partitions; procfs `Static.Diskstats`). `tests/fsbench/fsbench.sh` prints each step's time and its disk reads, writes, flushes and milliseconds; `make fs-bench` (the FSBENCH disk) runs it on the host's ext4 and tmpfs and as burrow in the ext2 home and `/tmp`. The host is shared and busy: the same run's ext2 steps were three times faster than the morning's, and `/tmp`'s smallest steps took 7 ms, so `tests/smoke/fs-budgets.py` holds each step to a budget of disk writes, which are exact (create 1,504 both times, three per file; write4k 2,500; unlink 3,662; untar 522), and the judged steps' time to 8 times `/tmp`'s (2.2x and 5.6x measured). Proof: `make ACCEL=kvm fs-bench` passes; `make test-go`, disk-, util-linux-, dev- and storage-smoke pass.

### [ ] W47-S02 Write-back metadata (E46.F02)
`block.Cache`'s write-back mode, the dirty cap, ordered flushing; ext2 mounts it writable; `putInode` and the directory writes unchanged above it. Tests: the cache against a fake disk (dirty chunks never evicted, runs merged, a failed write kept dirty), ext2's random operations against memfs with `e2fsck` after each `Sync`, a power cut by QEMU's `quit` before a sync leaving a volume `e2fsck -p` repairs, `dev-smoke`'s and `gtk-editor-smoke`'s reboots. Proof: `make fs-bench`'s ext2 steps within twice `/tmp`'s.

### [ ] W47-S03 The cost of one disk command (E46.F03)
Time each virtio-blk command's steps (queue, notify, interrupt, wake-up, answer) through `/dev/lattrace`-style stamps; fix what is Burrow's, name what is QEMU's or nested KVM's. Time-boxed to the slice: what is not found is written down in RISKS. Proof: `make disk-bench` and `fs-bench`'s reads before and after.

### [ ] W47-S04 M47
`make fs-bench` in the docs, `bash-bench`, `gcc-bench` and `cache-bench` re-run and their KVM budgets tightened, RISKS R-11 re-scored, ARCHITECTURE.md §7.32, the full suite on four CPUs and on one.

Exit: **M47 demo — small files at memory speed.** `make fs-bench`'s ext2 steps within twice Burrow's `/tmp`, `bash-bench`'s `tar xzf` within a third of W46's 9.3 s, every ext2 test and smoke passing with `e2fsck` clean, and the suite green.

Not in this wave: a journal, ext3 and ext4 (E31); FAT's metadata (E33's Later); Burrow's system-call path (the `/tmp` column; RISKS R-09); `O_DIRECT`; delayed allocation of file blocks.

Risks: a dirty block lost by a bug is silent until `e2fsck` or a reboot (the random-operation tests compare with memfs after every `Sync`, and the reboot smokes run `e2fsck`); a cache bug touches every ext2 mount at once; the 2.3 ms may be QEMU's alone, so S03 may only name it.
