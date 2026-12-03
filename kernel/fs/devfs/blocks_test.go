package devfs

import (
	"encoding/binary"
	"io"
	"io/fs"
	"syscall"
	"testing"

	"burrow/kernel/block"
	"burrow/kernel/fsattr"
)

func TestBlockNode(t *testing.T) {
	img := make([]byte, 8*512)
	copy(img[1000:], "label")
	f := New()
	if err := f.RegisterBlock("hda", block.NewRAM(img, 512), fsattr.Mkdev(3, 0)); err != nil {
		t.Fatal(err)
	}
	st, err := fs.Stat(f, "hda")
	if err != nil || st.Mode().Type() != fs.ModeDevice || st.Mode().Perm() != 0o660 {
		t.Fatalf("stat = %v, %v", st, err)
	}
	if a, ok := st.Sys().(fsattr.Attr); !ok || a.GID != DiskGID || a.Rdev != fsattr.Mkdev(3, 0) {
		t.Errorf("attr = %+v", st.Sys())
	}
	file, err := f.Open("hda")
	if err != nil {
		t.Fatal(err)
	}
	h := file.(*devFile).Device().(*BlockHandle)
	if end, _ := h.Seek(0, io.SeekEnd); end != int64(len(img)) {
		t.Errorf("SEEK_END = %d", end)
	}
	h.Seek(1000, io.SeekStart)
	buf := make([]byte, 5)
	if n, err := h.Read(buf); n != 5 || err != nil || string(buf) != "label" {
		t.Errorf("read = %d %v %q", n, err, buf)
	}
	if n, err := h.ReadAt(buf, int64(len(img))-2); n != 2 || err != io.EOF {
		t.Errorf("read past the end = %d %v", n, err)
	}
	if _, err := h.Write(buf); err != syscall.EROFS {
		t.Errorf("write = %v", err)
	}
	var got []byte
	out := func(_ uint64, b []byte) error { got = append([]byte(nil), b...); return nil }
	if _, err := h.Ioctl(blkGetSize64, 0, nil, out); err != nil || binary.LittleEndian.Uint64(got) != uint64(len(img)) {
		t.Errorf("BLKGETSIZE64 = %v %v", got, err)
	}
	if _, err := h.Ioctl(blkSSZGet, 0, nil, out); err != nil || binary.LittleEndian.Uint32(got) != 512 {
		t.Errorf("BLKSSZGET = %v %v", got, err)
	}
	if _, err := h.Ioctl(0x5401, 0, nil, out); err != syscall.ENOTTY {
		t.Errorf("TCGETS = %v", err)
	}
	if err := f.Unregister("hda"); err != nil {
		t.Errorf("unregister: %v", err)
	}
}
