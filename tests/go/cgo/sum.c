/* sum.c - a C library for tests/go/cgo (W43-S06), built into lib/libsum.a by
 * cgo.sh and linked statically into every build of the program. Must never
 * depend on anything but itself.
 * Docs: docs/04-plan/waves/WAVE-43-go-toolchain.md (S06). */
#include "sum.h"

long sum_to(long n) {
	long s = 0;
	for (long i = 1; i <= n; i++) s += i;
	return s;
}
