# W57 ext3 and ext4  (M57)  — status: done (2026-12-29)

Goal: Burrow reads and writes the disks Linux makes, and a Burrow root on ext4 survives a power cut without `e2fsck`. It takes E31 from the backlog.

Why now (the owner, 2026-12-29): agreed as the wave after W56, with Burrow's manual (E47) as W58. The ThinkCentre E73s have ext4 on their own disks, and a root on an internal disk needs a journal before anyone should trust it.

Where we start (the code, read 2026-12-29):
- **`kernel/fs/ext2`** (3,900 lines without its tests) reads and writes ext2. `parseSuper` refuses every incompatible feature but `filetype`. Block numbers and pointers are `uint32`, group descriptors 32 bytes, and a file's blocks are the indirect tree only: `blocks.go` to read, `iwrite.go`, `trunc.go` and `blockfile.go` to write.
- **Volumes tested** are all `mke2fs`'s and judged by `e2fsck -fn`; random operations run beside memfs. That harness carries over with other `mke2fs` options.
- **What a new ext4 volume has** (`mke2fs` 1.47.2, as Debian 13 ships it): a journal, extents, 64-bit descriptors, flexible groups, huge files, `dir_nlink`, extra inode size, checksums on all metadata with their own seed, and an orphan file. Older ones have `gdt_csum` in the checksums' place. An indexed directory can already be read: its index looks like empty entries.
- **Writes wait** in `block.Cache`'s write-back half (W47) until `Sync`, at most 5 s, but it writes early past 4 MiB, in disk order, and does not know data from metadata. A journal cannot work above that as it is.
- **`Flush` reaches the disk** on every driver (ATA, AHCI, NVMe, virtio, USB), which ADR-0010 still names as missing. Two exceptions are taken as success: a virtio disk without the flush feature, and a USB stick that refuses SYNCHRONIZE CACHE.

Design (ADR-0021):
- **One package.** ext3 and ext4 are additions to ext2, so `kernel/fs/ext2` learns them and an ext2 volume goes on working as it does. `mount -t ext2`, `ext3` and `ext4` all lead there; `/proc/mounts` says which it is by the volume's features, as Linux's one driver does.
- **Never write what we cannot keep whole.** Each feature is in one of three lists: written, read only, refused. A volume moves from "read only" to "written" in the slice that can keep all of its features true.
- **Up to 16 TiB.** 64-bit descriptors are read and kept, but a volume with 2^32 blocks or more is refused, so a block number stays 32 bits.
- **The journal is jbd2's**, so Linux can replay ours and we can replay Linux's. Metadata only, data written before the commit that points to it (Linux's default, `data=ordered`).
- **Judged by others:** `e2fsck -fn` after everything, `debugfs`'s journal dump, and Linux's own driver in a VM both ways, as W56 did for exFAT.

### [x] W57-S01 Read ext4 (E31.F01)
- **What:** extents (the tree, unwritten extents as zeros), 64-byte descriptors, flexible groups and `meta_bg`, groups whose bitmaps or inodes were never set up, huge files' block counts, checksums verified where the volume has them. A volume whose journal needs replaying is refused with an error that says so, until S02. Mounted read only, by label, by hand and with `mount -t ext4`.
- **Refused by name:** encrypted, case-folded, `bigalloc`, inline data, large extended attributes, an external journal, multi-mount protection.
- **Proof:** the package's reading tests on volumes of `mke2fs -t ext3` and `-t ext4` in three block sizes; a deep extent tree (a file in thousands of pieces); volumes Linux's driver filled; 600 damaged copies, an error each time and never a panic; `make ext4-smoke`.

Done (2026-12-29):
- `features.go` says what each feature word allows, `extent.go` reads the trees, `groups.go` the descriptors (32 or 64 bytes, in a row or with `meta_bg`), `csum.go` checks what it reads: superblock, descriptors, inodes, directory blocks, extent nodes, attribute blocks. A sum that does not match is an error for that file, or for the mount.
- **An ext3 volume that was unmounted cleanly is written**, as before this wave: its journal is empty, and without one it is ext2. Everything with an ext4 feature is read only.
- A volume is called what its features make it: `ext4 volume "..."` in the log, `ext4` in `/proc/mounts`; `mount` takes any of the three names.
- Dates run to 2446 where the inode has room, on ext2 too.
- Bitmaps are not checked yet: reading never looks at them (S03).
- Tests: ten kinds of volume from `mke2fs`, a tree three levels deep, blocks set aside and not written, a flipped bit in six kinds of metadata, 600 damaged volumes (544 mounted, 33,000 files read, no panic). `make ext4-interop`: 41,375 names on four volumes that Linux 6.12 filled, each with its mode, owner, time, links, attributes and content as Linux shows them; right at the first run. `make ext4-smoke`: three disks on USB, no byte changed on them.
- BUG-0291: a read-only volume said "Permission denied".

### [x] W57-S02 Read a journal (E31.F01)
- **What:** `kernel/fs/jbd2`: the journal's superblock, descriptor, revoke and commit blocks, checksums (v2 and v3), 64-bit tags, escaped blocks. A read-only mount replays into memory and leaves the disk alone; a disk that can be written has it replayed there, then the journal is marked empty. The orphan list and the orphan file are worked off after that.
- **Proof:** volumes cut off while Linux was writing (a VM killed at many moments), replayed by us and by `e2fsck -fy`, compared file by file; a journal cut inside a transaction; damaged journals.

Done (2026-12-29):
- `kernel/fs/jbd2` finds the newest committed version of each block; `fs/ext2/journal.go` lays them over the disk in memory, or writes them out: the blocks, a flush, the journal marked empty, a flush, the volume marked whole.
- **On the disk only where the volume is then written**, so ext3 today. An ext4 volume, read only until S04, has its journal read in memory even on a disk that could be written.
- **Free counts are added up again after a replay**: Linux keeps the superblock's out of its journal, and `e2fsck -fn` objected to nothing after ours.
- **The orphan list** is worked off on a writable mount (`orphanlist.go`). **The orphan file is left for S04**: only ext4 volumes have one, and nothing is written there before.
- Refused with the reason: a damaged journal, one on another disk, fast commits, asynchronous commits without checksums.
- Tests: transactions written by debugfs in eight formats (ext3, no sums, v2 and v3, 32 and 64 bits) with a revoked block, an escaped one and a last transaction without its commit, compared with `e2fsck`'s replay; our replay cut off at each of its writes; 400 flipped bits; `make ext4-interop`: Linux's driver stopped 48 times while three threads wrote (its shutdown call, which drops what is not on the disk yet, in place of killing the VM: more cuts in less time), 5,022 names as after `e2fsck -fy`. `make ext4-smoke`'s third disk has its newest file only in the journal.

### [x] W57-S03 Checksums and descriptors, written (E31.F02)
- **What:** every checksum kept as metadata changes: superblock, descriptors (`crc16` and `crc32c`), bitmaps, inodes, directory blocks with their tail, extent and attribute blocks. Free counts of 32 bits, groups set up at their first use, `dir_nlink`, huge files. After this an ext3 volume and an ext4 one without extents can be written, still without a journal.
- **A directory's index:** dropped at a change, as today, which ext4 allows; its blocks must then carry a leaf's tail.
- **Proof:** the writing tests and the random operations on those volumes, `e2fsck -fn` after each.

Done (2026-12-29):
- Each kind of metadata is written in one place, which adds its sum: `putRawInode`, `putDirBlock` (`dirtail.go`), `putXattrBlock`, `writeGroups` (`groupwrite.go`: bitmaps and descriptors), `sealSuper`.
- **A group never used** gets its bitmaps made at first use, and their count must agree with the descriptor's. **A bitmap whose sum is wrong is never used**: the write fails, reading goes on.
- Only descriptors that changed are written now, each block to its place, with `meta_bg` too; before, the whole table went out at every sync.
- A dropped index's blocks get a tail each. Directories count past 65,000 with `dir_nlink`; an inode's names stop there with `EMLINK` (before, the count could wrap).
- **64-bit volumes are left for S04:** `mke2fs` makes none without extents. The code for them is here and tested then.
- Tests: ten of ext2's writing tests on seven kinds of volume; four layouts filled until groups never used are; `e2fsck -fn` after each.

### [x] W57-S04 Extents, written (E31.F02)
- **What:** new files and directories get extents: added, joined with their neighbour, split, trimmed, the tree made deeper and shallower. Files with the old block map keep it. Allocation asks for runs instead of single blocks. `fallocate` gets real unwritten extents if it falls out cheaply; if not, it is written down for later.
- **Proof:** random writes and truncations inside files beside memfs, until trees are three levels deep; `e2fsck -fn`; Linux's driver reads what we wrote and we read what it changed; `make fs-bench` no slower than ext2.

Done (2026-12-29):
- `extentwrite.go`: a block joins the extent beside it or becomes an entry; a full node is split, and at the end of a file only its last entry moves, so files written in order fill their nodes. `extentcut.go`: a file cut from the right, the tree made shallower while it fits a level up.
- **Allocation asks for a place, not for runs:** the block where the extent before it would go on, which for files written in order gives runs. Looking for a longer free run waits until a number asks for it.
- **`fallocate` keeps what it did.** Blocks Linux set aside are written into in place.
- **The orphan file**, left from S02, is worked off as the orphan list is.
- 64-bit volumes are written too (S03's code, tested here).
- BUG-0292: a write to a volume with one block left could lose it, on ext2 too.
- Tests: ten writing tests on nine kinds of volume; 8,000 separate blocks written forwards, backwards and at random to a tree of three levels, holes filled, cut to nothing; `make ext4-interop`: our writer, Linux's, then ours again on four volumes, each reading what the other wrote; `make ext4-smoke` writes to the disk of a Linux made by `mke2fs`.
- **Not measured here:** `make fs-bench` against ext2. It needs an ext4 home, so it waits for S07.

### [x] W57-S05 Our journal (E31.F03)
- **What:** between two syncs all changed metadata blocks belong to one transaction in memory. At `Sync`: the data to its place, a flush, the blocks to the journal, a flush, the commit block, a flush. They go to their own places later. The cache keeps data and metadata apart and never sends metadata early; a transaction that grows past a quarter of the journal is committed.
- **The two traps:** a freed block must not be given out again before its freeing is committed, or old metadata could point at new data; and a freed metadata block needs a revoke record, or a replay writes over whatever lives there now.
- **Proof:** a disk that loses, at every flush, any subset of the writes since the last one: at each cut the volume replays (ours and `e2fsck`'s replay agree), `e2fsck -fn` is clean, and everything synced before is there.

Done (2026-12-29):
- `kernel/fs/jbd2/write.go` writes the log in the six formats `mke2fs` and Linux's driver choose among; `kernel/fs/ext2/txn.go` holds the running transaction, shown over the disk to whoever reads.
- **Two flushes a commit, not three.** The files' data and the log's blocks may reach the disk in any order between them, as long as both are there before the commit block; one flush does for both.
- **Home places:** committed blocks go to the write-back cache at once and to the disk when it likes. Room in the log is taken again only when it is full: a flush, the new start, a flush.
- **No room:** blocks freed since the last commit are not given out, so a nearly full volume commits early and tries once more before it says `ENOSPC`.
- **An unmount, a restart and a power-off empty the journal** (`Quiesce`), so Linux finds a clean volume.
- A journal with fast or asynchronous commits, or of version 1, is replayed but not written: the volume stays read only and the log says why.
- **Not mended by any journal:** a superblock of which one sector was written and the other not. It is written in place, by Linux too; `e2fsck` takes a copy of it.
- Tests: `TestPowerCutAtAnyWrite`, on ext3, ext4 and ext4 with crc16: 80 syncs a run, about 600 cuts with writes lost whole, in sectors or from some point on, each replayed (a quarter of them by `e2fsck` first), clean, and equal to the last sync or the one under way. Taking out either flush, the revokes, the held blocks, the flag or the first flush of a full log makes it fail; the flush after a full log's new start is missed at that length, and was caught in 1 of 32 runs of 500 syncs. `ext4-interop`: volumes our writer was stopped on, replayed by `e2fsck` and by Linux's driver.

### [x] W57-S06 Orphans, `fsync` and real power cuts (E31.F03)
- **What:** a file removed while open, and a long truncation, are recorded so that the next mount finishes them. `fsync` on one file costs one commit, and several callers share it. A write error stops the journal and makes the volume read only, as Linux's `errors=remount-ro`.
- **The disk that lies:** a virtio disk without flush or a stick that refuses it is named in the log at mount, since no journal helps there.
- **Proof:** `make powercut-smoke`: QEMU killed at random moments while Burrow unpacks, builds and deletes, on virtio, NVMe and USB; then a boot, `e2fsck -fn` clean, and every file synced before the cut whole.

Done (2026-12-29):
- **Removed while open:** such a file stands in Linux's list of orphans until its last close (`orphan.go`); after a cut the next mount frees it, Burrow's or Linux's.
- **A long truncation needs no entry there.** Linux splits one over several transactions; here an operation is always one, so it is done or not done.
- **`fsync` syncs one file system, the file's own** (`VFS.SyncAt`), where it synced every one. It costs one commit, and callers that wait for the same one share it. A file in an overlay still syncs all.
- **A commit that fails** stops the volume: changes are `EROFS`, reading goes on, and every sync says `EIO`, not the first alone. The kernel's 5-second sync logs it once.
- **A disk that takes no flush** is named in the log when its volume has a journal: a virtio disk that offers none, a USB stick that refuses it. Most such disks have no cache to lose, and the message says "if".
- **`make powercut-smoke`:** QEMU killed over an image file loses nothing the guest had sent, so the disks are an NBD server that keeps unflushed writes to itself and at the cut lets a random part of them through (`tests/powercut/lossynbd.py`). Twelve cuts on virtio, NVMe and USB while Burrow unpacks, builds, renames and deletes. After each, `e2fsck` replays a copy and finds nothing more to mend, and Burrow replays the volume and finds all it had synced.
- **The cut must come from the disk.** Cuts at random moments found it idle: a kernel that wrote metadata before its commit passed 30 of them. Now the disk dies at one of the next 40 writes and flushes. That kernel fails, and so do one without flushes and one that gives out freed blocks at once; the right one passed 60 cuts.

### [x] W57-S07 Burrow on ext4 (E31.F03)
- **What:** `mkroot.py` and `mkext2.py` can make ext4 (`ROOT_FS=ext4`), and `BURROWROOT`, `BURROWHOME` and the data disks mount as either. The unix, dev, podman and GCC smokes run on an ext4 root. **To decide with the numbers:** whether ext4 becomes the default for the USB sticks and `make run-unix`.
- **Proof:** those smokes; `make fs-bench` and `bash-bench` for ext2 and ext4 side by side, their difference written down.

Done (2026-12-29):
- **`ROOT_FS=ext4`** for the roots and homes, `DATA_FS=ext4` for the data disks (`scripts/mkroot.py`, `mkext2.py`); `make ext4-root-smoke`, in `make test`, runs the unix, dev, GCC and podman smokes on an ext4 root.
- **The numbers** (KVM, virtio-blk): `fs-bench`'s small-file steps took 573 ms on ext4 and 577 ms on ext2, since both work in memory between syncs. A sync writes fewer, longer runs (18 writes, not 69), with a second flush. **`fsync` costs twice as much:** 100 files written with one each took 1,463 ms against 774 ms, two flushes a file against one. `bash-bench` shows no difference (`tar xzf` 871 and 885 ms).
- **Decided: ext4 for the roots people keep**, `make run-unix`'s and the USB sticks', whose plug may be pulled; `ROOT_FS=ext2` asks for the old kind, and a root already made stays as it is. The tests' roots stay ext2, so both are tested.
- `bash-bench`'s budgets for `bash-start` and `fork-wait` were ratios to a WSL host and failed on a bare-metal one. W47's kernel was run there too and is no faster than today's, so the budgets were raised, not the kernel blamed.

### [x] W57-S08 M57
- **What:** the demo; ARCHITECTURE.md §7.42, UNIX.md and REAL_HARDWARE.md (an E73's own disk, read first, for the owner to try); the full suite; the wave's docs.

Done (2026-12-29):
- **`make ext4-demo-smoke`** (`tests/ext4demo`), in `make test`: the exit below, with one cut more. Burrow is cut off twice, so that Linux too has a journal of ours to replay; Linux checks burrow's 224 files by their sums and runs the Lua that Burrow's own gcc built. Each of the three replays is checked to have had something to replay.
- The guide for a PC's own Linux disk is in REAL_HARDWARE.md, read first; the owner's to try.
- **The full suite** (266 jobs) failed three. Two were the tests' own (BUG-0294, BUG-0295). The third was a real one, older than this wave: a connection refused now and then, because a local port was used again too soon (BUG-0296).

Exit: **M57 demo — a Linux disk, and a pulled plug.** `make ext4-demo-smoke`: Burrow boots from an ext4 root and builds a program; the power is cut in the middle; it boots again without `e2fsck`, and everything synced is there. The disk then goes to Linux, which mounts it, adds files, and is cut off too; Burrow replays Linux's journal and reads them.

Not in this wave: an installer onto an internal disk (its own ADR), `mkfs.ext4` and `e2fsck` on Burrow (Alpine's `e2fsprogs` may do), delayed allocation, indexed directories written, quotas, `data=journal`, fast commits, online resizing.

Risks:
- **Losing a user's files.** This is the first time Burrow writes to disks other systems own. Hence read only first, refusal by default, and three judges (`e2fsck`, Linux's driver, the cut-off disk). The guide says to back up first.
- **Every root uses this package.** A mistake for ext4 can break ext2; ext2's own tests stay as they are and run in every slice.
- **Speed.** A commit costs three flushes where ext2's sync has one, felt most by programs that `fsync` often.
- **It can stop early.** After S02 Burrow reads any ordinary Linux disk; after S04 it writes them. Both are clean ends.
