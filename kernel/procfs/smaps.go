package procfs

// smaps.go - /proc/<pid>/smaps (W45-S03): each mapping of maps with its
// sizes, in Linux's lines and order. HotSpot's System.map and
// System.dump_map diagnostic commands and NMT's map printing read it
// (os/linux/procMapsParser.cpp: KernelPageSize, Rss, Swap, the huge-page
// lines, VmFlags). Burrow has 4 KiB pages only, no swap, no huge pages and
// no page sharing it counts here: Rss is the pages the mapping has, all
// private, Pss the same. Never reads an address space itself: Source's
// Maps carry the counts.
// Docs: docs/04-plan/waves/WAVE-45-java.md (S03); POSIX_COVERAGE.md.

import (
	"fmt"
	"strings"
)

// smaps renders p's mappings with their sizes.
func smaps(p *Proc) string {
	var b strings.Builder
	for _, m := range p.Maps {
		b.WriteString(mapLine(m) + "\n")
		size, rss := (m.End-m.Start)/1024, m.Rss/1024
		dirty, anon := rss, uint64(0)
		if m.Name == "" || strings.HasPrefix(m.Name, "[") {
			anon = rss
		}
		for _, f := range []struct {
			name string
			kb   uint64
		}{
			{"Size", size}, {"KernelPageSize", 4}, {"MMUPageSize", 4}, {"Rss", rss}, {"Pss", rss},
			{"Pss_Dirty", dirty}, {"Shared_Clean", 0}, {"Shared_Dirty", 0}, {"Private_Clean", 0},
			{"Private_Dirty", dirty}, {"Referenced", rss}, {"Anonymous", anon}, {"KSM", 0}, {"LazyFree", 0},
			{"AnonHugePages", 0}, {"ShmemPmdMapped", 0}, {"FilePmdMapped", 0}, {"Shared_Hugetlb", 0},
			{"Private_Hugetlb", 0}, {"Swap", 0}, {"SwapPss", 0}, {"Locked", 0},
		} {
			fmt.Fprintf(&b, "%-16s%8d kB\n", f.name+":", f.kb)
		}
		b.WriteString("THPeligible:    0\n")
		b.WriteString("VmFlags:" + vmFlags(m.Perms) + "\n")
	}
	return b.String()
}

// vmFlags are the VmFlags letters Burrow can say from a mapping's perms:
// rd wr ex for its protection, sh for a shared one, mr mw me (it may be
// made readable, writable, executable) for every one.
func vmFlags(perms string) string {
	var f []string
	for i, flag := range []string{"rd", "wr", "ex"} {
		if len(perms) > i && perms[i] != '-' {
			f = append(f, flag)
		}
	}
	if len(perms) > 3 && perms[3] == 's' {
		f = append(f, "sh")
	}
	f = append(f, "mr", "mw", "me")
	return " " + strings.Join(f, " ")
}
