# ADR-0021: ext3 and ext4 as additions to ext2's package, with Linux's journal

- **Status:** Accepted
- **Date:** 2026-12-29
- **Wave:** W57

## Context
ADR-0010 chose ext2 and left ext3 and ext4 for later, because a journal needs an order of writes the block layer did not offer. Since then every disk driver has `Flush`, metadata waits in a write-back cache (W47), and the owner's PCs have ext4 on their own disks. The owner asked for ext4 on 2026-12-29: Linux's volumes read and written, and a root that survives a power cut.

## Options
1. **A new package `fs/ext4`.** ext2 stays untouched. About 3,000 lines (directories, inodes, attributes, links, renames, allocation) would exist twice, and every bug fixed twice.
2. **Extend `fs/ext2`.** Extents are a second way to find a file's blocks, checksums a step at each metadata write, the journal a layer under them. A mistake can reach ext2 volumes, Burrow's own roots among them.
3. **A journal of our own design**, simpler than jbd2. Linux could not replay it, and nothing on the host could judge it.
4. **Copy-on-write or soft updates in place of a journal.** Linux could not mount the result safely, or it would not survive without `e2fsck`.

## Decision
Option 2, with jbd2's on-disk format in a package of its own (`fs/jbd2`). Linux did the same: its ext4 driver serves ext2 and ext3.

- A volume's features decide: written, read only, or refused with the feature's name. The default for an unknown one is as ADR-0010 has it.
- Metadata only is journalled, and data is written before the commit that refers to it (`data=ordered`). A commit is two flushes: one for the data and the log's blocks together, one for the commit block (W57-S05).
- Volumes stay below 2^32 blocks (16 TiB with 4 KiB blocks), so block numbers stay 32 bits in memory.
- ext2 remains what Burrow makes until W57-S07 has numbers for both.

## Consequences
- ext2's tests run unchanged in every slice; the same tests run again on ext3's and ext4's volumes.
- A volume with a journal has to be replayed before anything else reads it, also for a read-only mount.
- `Flush` becomes something correctness depends on. A disk that ignores it is named in the log.
- ADR-0010's "no journal" stays true for ext2 volumes.
