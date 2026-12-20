/* rdptestd-say.c - rdptestd's log line (W49-S03): "rdptestd: " and the
 * message on one line of stdout, which the smokes read. Every client and
 * channel thread says things, so a line is written whole under stdout's
 * lock: written in three calls, a line from another thread could land
 * between its prefix and its message (BUG-0241: "rdptestd: rdptestd: rail:
 * app window ..." and the drive's message alone after it). Needs nothing
 * but stdio, so tests/regression/bug0241.c builds it on its own.
 * Host-only, like all of rdptestd.
 * Docs: docs/04-plan/waves/WAVE-49-rdp.md (S03), BUGS_AND_MITIGATIONS.md. */
#include <stdarg.h>
#include <stdio.h>

#include "rdptestd-say.h"

void rt_say(const char* fmt, ...)
{
	va_list ap;
	va_start(ap, fmt);
	flockfile(stdout);
	fputs("rdptestd: ", stdout);
	vfprintf(stdout, fmt, ap);
	fputc('\n', stdout);
	fflush(stdout);
	funlockfile(stdout);
	va_end(ap);
}
