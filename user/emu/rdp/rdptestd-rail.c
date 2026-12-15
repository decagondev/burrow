/* rdptestd-rail.c - RemoteApp (RAIL) for rdptestd (W49-S05): when the client
 * asks for an application (xfreerdp /app:program:<name>), the server
 * answers the channel's handshake, says the desktop is ready (the monitored
 * desktop's ARC_COMPLETED, after which the client sends its system
 * parameters and the program), and shows two windows drawn on its desktop:
 * the app, a blue window with a light "button", and a dialog (WS_POPUP with
 * a caption: xfreerdp makes it a _NET_WM_WINDOW_TYPE_DIALOG, which dwm
 * floats) that a click on the button opens and Return closes (the words
 * typed are rdptestd-keys.c's). A move or
 * resize the client reports (dwm tiling the app) moves the window and draws
 * it again; closing the app ends the session. The channel's callbacks run
 * on its own thread and only record what was asked (under p->lock); the
 * peer's loop sends every order and draws (rdptestd-railwin.c's
 * rt_rail_poll). Host-only, like
 * all of rdptestd; never a real application.
 * Docs: docs/04-plan/waves/WAVE-49-rdp.md (S05). */
#include <stdlib.h>
#include <string.h>

#include <freerdp/rail.h>
#include <freerdp/window.h>
#include <winpr/string.h>

#include "rdptestd.h"


static UINT rt_rail_handshake(RailServerContext* c, const RAIL_HANDSHAKE_ORDER* h)
{
	(void)c;
	(void)h;
	rt_say("rail: handshake");
	return CHANNEL_RC_OK;
}

static UINT rt_rail_status(RailServerContext* c, const RAIL_CLIENT_STATUS_ORDER* s)
{
	(void)s;
	RtPeer* p = c->custom;
	EnterCriticalSection(&p->lock);
	if (p->rail_step == RT_RAIL_HANDSHAKE_SENT)
		p->rail_step = RT_RAIL_WANT_DESKTOP;
	LeaveCriticalSection(&p->lock);
	return CHANNEL_RC_OK;
}

static UINT rt_rail_sysparam(RailServerContext* c, const RAIL_SYSPARAM_ORDER* s)
{
	(void)c;
	if (s->param == SPI_SET_WORK_AREA)
		rt_say("rail: work area %dx%d", s->workArea.right - s->workArea.left,
		       s->workArea.bottom - s->workArea.top);
	return CHANNEL_RC_OK;
}

static UINT rt_rail_exec(RailServerContext* c, const RAIL_EXEC_ORDER* e)
{
	RtPeer* p = c->custom;
	rt_say("rail: exec %s", e->RemoteApplicationProgram ? e->RemoteApplicationProgram : "(none)");
	EnterCriticalSection(&p->lock);
	p->rail_want_exec = TRUE;
	(void)_snprintf(p->rail_program, sizeof(p->rail_program), "%s",
	                e->RemoteApplicationProgram ? e->RemoteApplicationProgram : "?");
	LeaveCriticalSection(&p->lock);
	return CHANNEL_RC_OK;
}

static UINT rt_rail_move(RailServerContext* c, const RAIL_WINDOW_MOVE_ORDER* m)
{
	RtPeer* p = c->custom;
	if (m->windowId != RT_APP_ID || m->right <= m->left || m->bottom <= m->top)
		return CHANNEL_RC_OK;
	EnterCriticalSection(&p->lock);
	p->rail_move = TRUE;
	p->rail_move_x = m->left;
	p->rail_move_y = m->top;
	p->rail_move_w = (UINT32)(m->right - m->left);
	p->rail_move_h = (UINT32)(m->bottom - m->top);
	LeaveCriticalSection(&p->lock);
	return CHANNEL_RC_OK;
}

static UINT rt_rail_syscommand(RailServerContext* c, const RAIL_SYSCOMMAND_ORDER* s)
{
	RtPeer* p = c->custom;
	if (s->command != SC_CLOSE)
		return CHANNEL_RC_OK;
	EnterCriticalSection(&p->lock);
	if (s->windowId == RT_APP_ID)
		p->rail_close_app = TRUE;
	else if (s->windowId == RT_DLG_ID)
		p->rail_close_dlg = TRUE;
	LeaveCriticalSection(&p->lock);
	return CHANNEL_RC_OK;
}

static BOOL rt_rail_mouse(rdpInput* input, UINT16 flags, UINT16 x, UINT16 y)
{
	RtPeer* p = (RtPeer*)input->context;
	if ((flags & PTR_FLAGS_DOWN) && (flags & PTR_FLAGS_BUTTON1) && p->rail_app_shown &&
	    x >= p->rail_x + RT_BUTTON_X && x < p->rail_x + RT_BUTTON_X + RT_BUTTON_W &&
	    y >= p->rail_y + RT_BUTTON_Y && y < p->rail_y + RT_BUTTON_Y + RT_BUTTON_H)
		p->rail_click = TRUE; /* the peer's thread, as rt_rail_poll */
	return TRUE;
}

BOOL rt_rail_start(RtPeer* p)
{
	rdpSettings* settings = p->context.settings;
	if (!freerdp_settings_get_bool(settings, FreeRDP_RemoteApplicationMode) ||
	    !WTSVirtualChannelManagerIsChannelJoined(p->vcm, RAIL_SVC_CHANNEL_NAME))
		return TRUE;
	RailServerContext* c = p->rail = rail_server_context_new(p->vcm);
	if (!c)
		return FALSE;
	c->custom = p;
	c->rdpcontext = &p->context;
	c->ClientHandshake = rt_rail_handshake;
	c->ClientClientStatus = rt_rail_status;
	c->ClientSysparam = rt_rail_sysparam;
	c->ClientExec = rt_rail_exec;
	c->ClientWindowMove = rt_rail_move;
	c->ClientSyscommand = rt_rail_syscommand;
	p->context.input->MouseEvent = rt_rail_mouse;
	rt_say("rail: remoteapp mode");
	return c->Start(c) == CHANNEL_RC_OK;
}

void rt_rail_stop(RtPeer* p)
{
	if (!p->rail)
		return;
	p->rail->Stop(p->rail);
	rail_server_context_free(p->rail);
	p->rail = nullptr;
}
