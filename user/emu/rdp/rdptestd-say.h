/* rdptestd-say.h - rdptestd's log line, one whole line per call from any
 * thread (rdptestd-say.c, BUG-0241). Host-only. Docs: docs/04-plan/waves/WAVE-49-rdp.md. */
#ifndef RDPTESTD_SAY_H
#define RDPTESTD_SAY_H

void rt_say(const char* fmt, ...);

#endif
