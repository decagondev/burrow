package fsattr

// blocks.go - files written in place (W33-S03): a file system that can
// change a file's blocks without rewriting it whole (ext2) opens it as a
// BlockFile; the kernel's open files then keep only their changed pages
// and write those back in runs, so writing a big file needs neither the
// whole file in memory nor its rewrite. File systems without it (FAT,
// memfs) keep whole-file writes. Docs: docs/04-plan/waves/WAVE-33-file-cache.md.

// BlockFile is a regular file, by identity (it follows the file through a
// rename), read and written at offsets. Errors are the file system's;
// syscall.ESTALE once the file is gone.
type BlockFile interface {
	Size() (int64, error)
	ReadAt(p []byte, off int64) (int, error) // short with io.EOF at the end
	WriteAt(p []byte, off int64) (int, error)
	Truncate(size int64) error
}

// BlockOpener is a file system that opens its regular files in place.
type BlockOpener interface {
	OpenBlocks(name string) (BlockFile, error)
}
