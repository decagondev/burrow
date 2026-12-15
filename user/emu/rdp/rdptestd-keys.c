/* rdptestd-keys.c - words typed into rdptestd (W49-S05): the client's
 * scancodes (set 1, as RDP sends them) for a-z read into a line that
 * Return ends, logged as rdptestd: typed "<line>". In RemoteApp, Return
 * also closes the dialog; the line "logoff" ends the session, as a user
 * logging off a Windows session would. Every key arrives on the peer's
 * thread. make rdp-bench's handler, which times keys itself, replaces this
 * one at activation.
 * Host-only, like all of rdptestd.
 * Docs: docs/04-plan/waves/WAVE-49-rdp.md (S05). */
#include <string.h>

#include <freerdp/input.h>

#include "rdptestd.h"

#define RT_SC_RETURN 0x1C

/* set 1's letters by scancode, 0x10 to 0x32 */
static const char rt_letters[] = "qwertyuiop\0\0\0\0asdfghjkl\0\0\0\0\0zxcvbnm";

static char rt_letter(UINT8 code)
{
	if (code < 0x10 || code - 0x10 >= sizeof(rt_letters) - 1)
		return 0;
	return rt_letters[code - 0x10];
}

static BOOL rt_key(rdpInput* input, UINT16 flags, UINT8 code)
{
	RtPeer* p = (RtPeer*)input->context;
	if (flags & KBD_FLAGS_RELEASE)
		return TRUE;
	const char c = rt_letter(code);
	if (c && p->typed_len + 1 < sizeof(p->typed))
		p->typed[p->typed_len++] = c;
	if (code != RT_SC_RETURN)
		return TRUE;
	p->typed[p->typed_len] = '\0';
	rt_say("typed \"%s\"", p->typed);
	if (p->rail_dlg_shown)
		p->rail_close_dlg_key = TRUE;
	if (strcmp(p->typed, "logoff") == 0)
		p->logoff = TRUE;
	p->typed_len = 0;
	return TRUE;
}

void rt_keys_start(RtPeer* p)
{
	p->context.input->KeyboardEvent = rt_key;
}
