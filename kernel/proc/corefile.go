package proc

// corefile.go - the bytes of an ELF core file (W44-S05), as Linux's
// binfmt_elf writes one: the ELF header, a PT_NOTE program header and one
// PT_LOAD per mapping, then the notes, then each mapping's bytes at a page
// boundary. The notes are the dying thread's NT_PRSTATUS, the process's
// NT_PRPSINFO, NT_SIGINFO, NT_AUXV and NT_FILE, the thread's NT_FPREGSET,
// then each other thread's NT_PRSTATUS and NT_FPREGSET, in Linux's order,
// which is what gdb's "info threads" walks. Pure: coredump.go gathers the
// threads and memory and writes the file. Never writes a mapping's bytes
// itself, never a note gdb cannot read (struct sizes as x86-64 Linux's).
// Docs: docs/04-plan/waves/WAVE-44-runtime-groundwork.md (S05).

import (
	"encoding/binary"
	"strings"
	"time"
)

const (
	etCore        = 4
	emX86_64      = 62
	ptLoad        = 1
	ptNote        = 4
	elfHdrBytes   = 64
	phdrBytes     = 56
	ntPrpsinfo    = 3
	ntAuxv        = 6
	ntSiginfo     = 0x53494749
	ntFile        = 0x46494c45
	prstatusSize  = 336
	prpsinfoSize  = 136
	pfX, pfW, pfR = 1, 2, 4
)

// coreThread is one thread as its NT_PRSTATUS and NT_FPREGSET give it.
type coreThread struct {
	tid              int
	regs             Regs
	orig             int64 // orig_rax: the call it was in, else -1
	sigPend, sigHold uint64
	utime, stime     time.Duration
}

// coreFileMap is one NT_FILE entry: a mapping of a named file.
type coreFileMap struct {
	start, end, off uint64
	name            string
}

// coreProc is what the process-wide notes say.
type coreProc struct {
	pid, ppid, pgrp, sid int
	uid, gid             uint32
	comm, args           string
	sig                  int
	info                 sigInfo
	auxv                 []uint64
	files                []coreFileMap
}

// coreSeg is one PT_LOAD: [start, end) with fileBytes of it in the file.
type coreSeg struct {
	start, end uint64
	flags      uint32
	fileBytes  uint64
}

// userRegsOf is r as struct user_regs_struct, orig as orig_rax.
func userRegsOf(r *Regs, orig int64) [27]uint64 {
	return [27]uint64{r.R15, r.R14, r.R13, r.R12, r.RBP, r.RBX, r.R11, r.R10, r.R9, r.R8,
		r.RAX, r.RCX, r.RDX, r.RSI, r.RDI, uint64(orig), r.RIP, userCS, r.RFLAGS, r.RSP, userSS,
		r.FSBase, r.GSBase, 0, 0, 0, 0}
}

// note appends one ELF note named "CORE".
func note(b []byte, typ uint32, desc []byte) []byte {
	le := binary.LittleEndian
	b = le.AppendUint32(b, 5)
	b = le.AppendUint32(b, uint32(len(desc)))
	b = le.AppendUint32(b, typ)
	b = append(b, "CORE\x00\x00\x00\x00"...)
	b = append(b, desc...)
	for len(b)%4 != 0 {
		b = append(b, 0)
	}
	return b
}

// prstatus is t's struct elf_prstatus.
func prstatus(p *coreProc, t *coreThread) []byte {
	le := binary.LittleEndian
	b := make([]byte, prstatusSize)
	le.PutUint32(b[0:], uint32(p.sig))
	le.PutUint16(b[12:], uint16(p.sig))
	le.PutUint64(b[16:], t.sigPend)
	le.PutUint64(b[24:], t.sigHold)
	le.PutUint32(b[32:], uint32(t.tid))
	le.PutUint32(b[36:], uint32(p.ppid))
	le.PutUint32(b[40:], uint32(p.pgrp))
	le.PutUint32(b[44:], uint32(p.sid))
	putTimeval(b[48:], t.utime)
	putTimeval(b[64:], t.stime)
	for i, v := range userRegsOf(&t.regs, t.orig) {
		le.PutUint64(b[112+i*8:], v)
	}
	le.PutUint32(b[328:], 1) // pr_fpvalid: NT_FPREGSET follows
	return b
}

// prpsinfo is the process's struct elf_prpsinfo.
func prpsinfo(p *coreProc) []byte {
	le := binary.LittleEndian
	b := make([]byte, prpsinfoSize)
	b[1] = 'R'
	le.PutUint32(b[16:], p.uid)
	le.PutUint32(b[20:], p.gid)
	le.PutUint32(b[24:], uint32(p.pid))
	le.PutUint32(b[28:], uint32(p.ppid))
	le.PutUint32(b[32:], uint32(p.pgrp))
	le.PutUint32(b[36:], uint32(p.sid))
	copy(b[40:55], p.comm)
	copy(b[56:135], p.args)
	return b
}

// fileNote is NT_FILE: the count, the page size, each entry's range and
// offset in pages, then the names.
func fileNote(files []coreFileMap) []byte {
	le := binary.LittleEndian
	b := le.AppendUint64(nil, uint64(len(files)))
	b = le.AppendUint64(b, PageSize)
	for _, f := range files {
		b = le.AppendUint64(le.AppendUint64(le.AppendUint64(b, f.start), f.end), f.off/PageSize)
	}
	for _, f := range files {
		b = append(append(b, f.name...), 0)
	}
	return b
}

// coreNotes is the PT_NOTE segment's bytes; threads[0] is the dying one.
func coreNotes(p *coreProc, threads []coreThread) []byte {
	var b []byte
	for i := range threads {
		t := &threads[i]
		b = note(b, ntPrstatus, prstatus(p, t))
		if i == 0 {
			si := make([]byte, 128)
			putSiginfo(si, p.info)
			aux := make([]byte, 8*len(p.auxv))
			for j, w := range p.auxv {
				binary.LittleEndian.PutUint64(aux[j*8:], w)
			}
			b = note(b, ntPrpsinfo, prpsinfo(p))
			b = note(b, ntSiginfo, si)
			b = note(b, ntAuxv, aux)
			b = note(b, ntFile, fileNote(p.files))
		}
		b = note(b, ntPrfpreg, t.regs.FX[:])
	}
	return b
}

// coreHeader is the ELF header and program headers for notes of nNote
// bytes and segs, and the file offset of each segment's bytes; the notes
// follow the header at once, the segments start at the next page.
func coreHeader(nNote int, segs []coreSeg) (head []byte, offs []uint64) {
	le := binary.LittleEndian
	n := 1 + len(segs)
	h := make([]byte, elfHdrBytes+phdrBytes*n)
	copy(h, "\x7fELF\x02\x01\x01")
	le.PutUint16(h[16:], etCore)
	le.PutUint16(h[18:], emX86_64)
	le.PutUint32(h[20:], 1)
	le.PutUint64(h[32:], elfHdrBytes)
	le.PutUint16(h[52:], elfHdrBytes)
	le.PutUint16(h[54:], phdrBytes)
	le.PutUint16(h[56:], uint16(n))
	ph := h[elfHdrBytes:]
	le.PutUint32(ph[0:], ptNote)
	le.PutUint64(ph[8:], uint64(len(h)))
	le.PutUint64(ph[32:], uint64(nNote))
	off := pageUp(uint64(len(h) + nNote))
	for i, s := range segs {
		q := ph[phdrBytes*(i+1):]
		le.PutUint32(q[0:], ptLoad)
		le.PutUint32(q[4:], s.flags)
		le.PutUint64(q[8:], off)
		le.PutUint64(q[16:], s.start)
		le.PutUint64(q[32:], s.fileBytes)
		le.PutUint64(q[40:], s.end-s.start)
		le.PutUint64(q[48:], PageSize)
		offs = append(offs, off)
		off += s.fileBytes
	}
	return h, offs
}

// psargs is argv as elf_prpsinfo's pr_psargs: joined by spaces.
func psargs(argv []string) string { return strings.Join(argv, " ") }

// segFlags is a mapping's p_flags: every page Burrow maps is readable.
func segFlags(prot Prot, none bool) uint32 {
	if none {
		return 0
	}
	f := uint32(pfR)
	if prot&ProtWrite != 0 {
		f |= pfW
	}
	if prot&ProtExec != 0 {
		f |= pfX
	}
	return f
}
