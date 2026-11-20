package proc

import (
	"encoding/binary"
	"errors"
)

// The user stack: StackSize bytes ending at StackTop, a demand-zero area
// (pages get frames when touched), so it costs only what a program uses.
// 8 MiB is Linux's RLIMIT_STACK default, which programs assume (BUG-0043:
// CPython on musl takes 4 MB of C stack for granted, and the 256 KiB
// Burrow mapped up front until W29 ran out in deep recursion: SIGSEGV).
const (
	StackTop  = 0x7FFF_FFFF_0000
	StackSize = 8 << 20
)

// auxv types (Linux include/uapi/linux/auxvec.h)
const (
	atNull        = 0
	atPhdr        = 3
	atPhent       = 4
	atPhnum       = 5
	atPagesz      = 6
	atBase        = 7 // the interpreter's load address (W18-S05; 0 for a static program)
	atEntry       = 9
	atUID         = 11
	atEUID        = 12
	atGID         = 13
	atEGID        = 14
	atSecure      = 23
	atRandom      = 25
	atExecfn      = 31
	atSysinfoEhdr = 33 // the vDSO (W25-S02)
)

// BuildStack writes the Linux entry stack below StackTop into m and returns
// the entry RSP (16-byte aligned, at argc): the Go twin of nucleus/go_stack.c.
//
//	[rsp] argc, argv..., NULL, envp..., NULL, auxv (type, value)..., AT_NULL
//	higher: the strings and 16 AT_RANDOM bytes
//
// AuxIDs are the ids the auxiliary vector reports, and AT_SECURE (W19-S03:
// set when the effective ids differ from the real ones, so musl ignores
// LD_LIBRARY_PATH and friends).
type AuxIDs struct {
	UID, EUID, GID, EGID uint32
	Secure               bool
	Sysinfo              uint64 // the vDSO's address (AT_SYSINFO_EHDR, W25-S02); 0 = none
}

func BuildStack(m *Mem, img Image, argv, envp []string, random [16]byte, id AuxIDs) (uint64, error) {
	if len(argv) == 0 {
		return 0, errors.New("proc: argv needs at least the program name")
	}
	sp := uint64(StackTop)
	push := func(b []byte) (uint64, error) {
		sp -= uint64(len(b))
		return sp, m.CopyOut(sp, b)
	}
	str := func(s string) (uint64, error) { return push(append([]byte(s), 0)) }

	rnd, err := push(random[:])
	if err != nil {
		return 0, err
	}
	addrs := func(list []string) ([]uint64, error) {
		out := make([]uint64, len(list))
		for i, s := range list {
			var err error
			if out[i], err = str(s); err != nil {
				return nil, err
			}
		}
		return out, nil
	}
	av, err := addrs(argv)
	if err != nil {
		return 0, err
	}
	ev, err := addrs(envp)
	if err != nil {
		return 0, err
	}
	secure := uint64(0)
	if id.Secure {
		secure = 1
	}
	aux := []uint64{
		atPhdr, img.Phdr, atPhent, img.Phent, atPhnum, img.Phnum, atPagesz, PageSize,
		atBase, img.Base, atEntry, img.Entry, atRandom, rnd, atExecfn, av[0],
		atUID, uint64(id.UID), atEUID, uint64(id.EUID), atGID, uint64(id.GID), atEGID, uint64(id.EGID),
		atSecure, secure,
	}
	if id.Sysinfo != 0 {
		aux = append(aux, atSysinfoEhdr, id.Sysinfo)
	}
	aux = append(aux, atNull, 0)
	words := []uint64{uint64(len(av))}
	words = append(append(words, av...), 0)
	words = append(append(words, ev...), 0)
	words = append(words, aux...)
	sp = (sp - uint64(len(words))*8) &^ 15
	b := make([]byte, len(words)*8)
	for i, w := range words {
		binary.LittleEndian.PutUint64(b[i*8:], w)
	}
	return sp, m.CopyOut(sp, b)
}
