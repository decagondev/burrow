//go:build burrow

// cache_amd64.s - writing a page's lines back to memory and out of every
// processor's caches (cache.go says when). Both order themselves: MFENCE
// before and after. Clobber AX, CX.

#include "textflag.h"

#define LINE 64
#define LINES 64

// func flushPage(page uintptr)
TEXT ·flushPage(SB), NOSPLIT, $0-8
	MOVQ page+0(FP), AX
	MOVL $LINES, CX
	MFENCE
flush:
	CLFLUSH (AX)
	ADDQ $LINE, AX
	DECL CX
	JNZ flush
	MFENCE
	RET

// func flushPageOpt(page uintptr)
// CLFLUSHOPT's do not wait for each other.
TEXT ·flushPageOpt(SB), NOSPLIT, $0-8
	MOVQ page+0(FP), AX
	MOVL $LINES, CX
	MFENCE
flushopt:
	CLFLUSHOPT (AX)
	ADDQ $LINE, AX
	DECL CX
	JNZ flushopt
	MFENCE
	RET
