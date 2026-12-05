package proc

// corememory.go - a core file's view of memory (W44-S05): the PT_LOAD
// segments, which of their bytes go in the file as coredump_filter says,
// the NT_FILE list, and a page's bytes without touching the mapping.
// coredump_filter's bits are Linux's: 0 anonymous private, 1 anonymous
// shared, 2 file private, 3 file shared, 4 a file mapping's first page
// when it holds an ELF header; the default 0x33 dumps anonymous memory and
// ELF headers, so gdb reads code from the program itself. A PROT_NONE or
// MADV_DONTDUMP area, the framebuffer and [vvar] get a segment with no
// bytes; [vdso] is always dumped, as on Linux. Never fills a page: one
// never touched is a hole in the file (zeros), a file page is read from
// the file. Docs: docs/04-plan/waves/WAVE-44-runtime-groundwork.md (S05).

import (
	"bytes"
	"sort"
	"strings"
)

const (
	filterAnonPrivate = 1 << 0
	filterAnonShared  = 1 << 1
	filterFilePrivate = 1 << 2
	filterFileShared  = 1 << 3
	filterELFHeaders  = 1 << 4
	defaultCoreFilter = 0x33 // Linux's MMF_DUMP_FILTER_DEFAULT
)

// coreSegments lists the address space's segments for a core under filter,
// and the mappings of named files; exe names the program's segments.
func (m *Mem) coreSegments(filter uint32, exe string, brkStart uint64) ([]coreSeg, []coreFileMap) {
	m.mu.Lock()
	defer m.mu.Unlock()
	var segs []coreSeg
	var files []coreFileMap
	for _, a := range m.areas {
		s := coreSeg{start: a.start, end: a.end, flags: segFlags(a.prot, a.none)}
		name := a.name
		if a.program {
			name = exe
		}
		switch {
		case a.none || a.noDump:
		case a.shm != nil && filter&(filterAnonShared|filterFileShared) != 0:
			s.fileBytes = a.end - a.start
		case a.shm != nil:
		case a.file == nil:
			if filter&filterAnonPrivate != 0 {
				s.fileBytes = a.end - a.start
			}
		case filter&filterFilePrivate != 0:
			s.fileBytes = a.end - a.start
		case filter&filterELFHeaders != 0 && a.off == 0 && isELF(a):
			s.fileBytes = PageSize
		}
		if a.file != nil && name != "" {
			files = append(files, coreFileMap{start: a.start, end: a.end, off: uint64(a.off), name: name})
		}
		segs = append(segs, s)
	}
	for _, r := range m.pageRuns(exe, brkStart) { // pages outside areas
		s := coreSeg{start: r.Start, end: r.End, flags: permFlags(r.Perms)}
		if !strings.HasPrefix(r.Name, "/dev/") && r.Name != "[vvar]" && filter&filterAnonPrivate != 0 || r.Name == "[vdso]" {
			s.fileBytes = r.End - r.Start
		}
		segs = append(segs, s)
	}
	sort.Slice(segs, func(i, j int) bool { return segs[i].start < segs[j].start })
	return segs, files
}

// isELF: a's file starts with an ELF header.
func isELF(a area) bool {
	var b [4]byte
	n, _ := a.file.ReadAt(b[:], 0)
	return n == 4 && bytes.Equal(b[:], []byte("\x7fELF"))
}

// permFlags is p_flags from a maps line's permissions ("r-xp").
func permFlags(perms string) uint32 {
	var f uint32
	for i, c := range []byte(perms[:3]) {
		if c != '-' {
			f |= []uint32{pfR, pfW, pfX}[i]
		}
	}
	return f
}

// corePage copies the page at va into buf (PageSize bytes): its frame,
// else its file's bytes; false for a page that has neither (a hole).
func (m *Mem) corePage(va uint64, buf []byte) bool {
	m.mu.Lock()
	defer m.mu.Unlock()
	if pg, ok := m.pages[va]; ok {
		if pg.device && m.Layout.vdsoName(va) != "[vdso]" { // device memory is not RAM
			return false
		}
		copy(buf, m.nu.Frame(pg.pa))
		return true
	}
	a, in := m.areaAt(va)
	if !in || a.file == nil {
		return false
	}
	clear(buf)
	n, _ := a.file.ReadAt(buf, a.off+int64(va-a.start))
	return n > 0
}
