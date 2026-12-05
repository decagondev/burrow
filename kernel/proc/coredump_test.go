// coredump_test.go - W44-S05: a core file as Linux's binfmt_elf writes
// one, read back with debug/elf: the segments coredump_filter picks, the
// notes in Linux's order, a dumped page's bytes, RLIMIT_CORE's cut, and
// core_pattern's expansion.
package proc_test

import (
	"bytes"
	"debug/elf"
	"encoding/binary"
	"testing"

	"burrow/kernel/proc"
	"burrow/kernel/proc/proctest"
)

const (
	coreAnon   = 0x600000
	coreNone   = 0x610000
	coreNoDump = 0x620000
	coreELF    = 0x630000
	corePlain  = 0x640000
)

func coreMem(t *testing.T) *proc.Mem {
	t.Helper()
	m, err := proc.NewMem(proctest.New())
	if err != nil {
		t.Fatal(err)
	}
	m.Reserve(coreAnon, 4*proc.PageSize, proc.ProtWrite, false)
	m.Reserve(coreNone, proc.PageSize, 0, true)
	m.Reserve(coreNoDump, proc.PageSize, proc.ProtWrite, false)
	elfFile := append([]byte("\x7fELF"), make([]byte, 2*proc.PageSize)...)
	m.ReserveFile(coreELF, 2*proc.PageSize, proc.ProtExec, false, bytes.NewReader(elfFile), 0)
	m.ReserveFile(corePlain, proc.PageSize, 0, false, bytes.NewReader([]byte("plain data")), 0)
	if err := m.CopyOut(coreAnon+8, []byte("hello core")); err != nil {
		t.Fatal(err)
	}
	if err := m.CopyOut(coreNoDump, []byte("secret")); err != nil {
		t.Fatal(err)
	}
	proc.SetNoDump(m, coreNoDump, proc.PageSize)
	return m
}

// fileBytes is the p_filesz of the PT_LOAD at va.
func fileBytes(t *testing.T, f *elf.File, va uint64) uint64 {
	t.Helper()
	for _, p := range f.Progs {
		if p.Type == elf.PT_LOAD && p.Vaddr == va {
			return p.Filesz
		}
	}
	t.Fatalf("no segment at %#x", va)
	return 0
}

func TestCoreSegments(t *testing.T) {
	img := proc.CoreImage(coreMem(t), 0x33, []int{5, 7}, []uint64{0x401000, 0x402000}, ^uint64(0))
	f, err := elf.NewFile(bytes.NewReader(img))
	if err != nil {
		t.Fatal(err)
	}
	if f.Type != elf.ET_CORE || f.Machine != elf.EM_X86_64 || f.Progs[0].Type != elf.PT_NOTE {
		t.Fatalf("type %v machine %v first %v", f.Type, f.Machine, f.Progs[0].Type)
	}
	for _, c := range []struct {
		va, want uint64
	}{{coreAnon, 4 * proc.PageSize}, {coreNone, 0}, {coreNoDump, 0}, {coreELF, proc.PageSize}, {corePlain, 0}} {
		if got := fileBytes(t, f, c.va); got != c.want {
			t.Errorf("segment %#x: %d bytes in the file, want %d", c.va, got, c.want)
		}
	}
	got := make([]byte, 10)
	for _, p := range f.Progs {
		if p.Vaddr == coreAnon {
			p.ReadAt(got, 8)
		}
	}
	if string(got) != "hello core" {
		t.Errorf("anonymous page reads %q", got)
	}
	if bytes.Contains(img, []byte("secret")) {
		t.Error("an MADV_DONTDUMP page is in the core")
	}
	img = proc.CoreImage(coreMem(t), 0x37, []int{5}, []uint64{0x401000}, ^uint64(0)) // + file private
	f, _ = elf.NewFile(bytes.NewReader(img))
	if got := fileBytes(t, f, corePlain); got != proc.PageSize || !bytes.Contains(img, []byte("plain data")) {
		t.Errorf("filter 0x37: the file mapping has %d bytes", got)
	}
}

func TestCoreNotes(t *testing.T) {
	img := proc.CoreImage(coreMem(t), 0x33, []int{5, 7}, []uint64{0x401000, 0x402000}, ^uint64(0))
	f, _ := elf.NewFile(bytes.NewReader(img))
	b := make([]byte, f.Progs[0].Filesz)
	f.Progs[0].ReadAt(b, 0)
	var types []uint32
	var pids, rips []uint64
	le := binary.LittleEndian
	for len(b) >= 12 {
		namesz, descsz, typ := le.Uint32(b), le.Uint32(b[4:]), le.Uint32(b[8:])
		name := string(b[12 : 12+namesz-1])
		desc := b[12+(namesz+3)&^3:]
		desc = desc[:descsz]
		if name != "CORE" {
			t.Errorf("note %#x named %q", typ, name)
		}
		if typ == 1 {
			pids = append(pids, uint64(le.Uint32(desc[32:])))
			rips = append(rips, le.Uint64(desc[112+16*8:]))
		}
		types = append(types, typ)
		b = b[12+(namesz+3)&^3+(descsz+3)&^3:]
	}
	want := []uint32{1, 3, 0x53494749, 6, 0x46494c45, 2, 1, 2}
	if !slicesEqual(types, want) {
		t.Errorf("notes %#x, want %#x", types, want)
	}
	if !slicesEqual(pids, []uint64{5, 7}) || !slicesEqual(rips, []uint64{0x401000, 0x402000}) {
		t.Errorf("threads %v at %#x", pids, rips)
	}
}

func slicesEqual[T comparable](a, b []T) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func TestCoreLimit(t *testing.T) {
	img := proc.CoreImage(coreMem(t), 0x33, []int{5}, []uint64{0x401000}, 2*proc.PageSize)
	if len(img) != 2*proc.PageSize {
		t.Errorf("a core cut at two pages is %d bytes", len(img))
	}
}

func TestCorePattern(t *testing.T) {
	vals := map[byte]string{'e': "a/b", 'p': "42", 's': "11", 'u': "1000"}
	for _, c := range []struct{ in, want string }{
		{"core", "core"},
		{"/tmp/core.%e.%p.%s.%%", "/tmp/core.a!b.42.11.%"},
		{"core.%u%z.%", "core.1000.%"},
	} {
		if got := proc.ExpandCore(c.in, vals); got != c.want {
			t.Errorf("%q expands to %q, want %q", c.in, got, c.want)
		}
	}
	if got := proc.CoreFilterText(0x33); got != "00000033\n" {
		t.Errorf("coredump_filter reads %q", got)
	}
}
