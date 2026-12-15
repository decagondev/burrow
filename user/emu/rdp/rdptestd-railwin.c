/* rdptestd-railwin.c - RemoteApp's windows for rdptestd (W49-S05): the
 * window orders (create, move, delete) and the monitored desktop, and the
 * windows' pixels drawn where they are on the server's desktop, from which
 * the client cuts each window. Runs on the peer's thread only
 * (rt_rail_poll, called by rdptestd.c's loop); rdptestd-rail.c's callbacks
 * only record what the client asked for. Host-only, like all of rdptestd.
 * Docs: docs/04-plan/waves/WAVE-49-rdp.md (S05). */
#include <stdlib.h>
#include <string.h>

#include <freerdp/rail.h>
#include <freerdp/window.h>
#include <winpr/string.h>

#include "rdptestd.h"

#define RT_RAIL_STRIP_ROWS 16
#define RT_RAIL_BUILD 0x1DB0 /* the build number the handshake gives */
#define RT_SW_SHOW 5

/* one window's pixels, clipped to the desktop; the app's button is the only
 * thing drawn on a plain ground, so the only place a strip upside down shows */
static BOOL rt_rail_paint(RtPeer* p, BOOL app)
{
	rdpSettings* settings = p->context.settings;
	const INT32 dw = (INT32)freerdp_settings_get_uint32(settings, FreeRDP_DesktopWidth);
	const INT32 dh = (INT32)freerdp_settings_get_uint32(settings, FreeRDP_DesktopHeight);
	const INT32 wx = app ? p->rail_x : p->rail_dlg_x, wy = app ? p->rail_y : p->rail_dlg_y;
	const INT32 x0 = wx < 0 ? 0 : wx, y0 = wy < 0 ? 0 : wy;
	INT32 x1 = wx + (INT32)(app ? p->rail_w : RT_DLG_W), y1 = wy + (INT32)(app ? p->rail_h : RT_DLG_H);
	x1 = x1 > dw ? dw : x1;
	y1 = y1 > dh ? dh : y1;
	if (x1 <= x0 || y1 <= y0)
		return TRUE;
	const UINT32 w = (UINT32)(x1 - x0);
	UINT32* bits = malloc(4ull * w * RT_RAIL_STRIP_ROWS);
	if (!bits)
		return FALSE;
	BOOL ok = TRUE;
	rt_frame(p, SURFACECMD_FRAMEACTION_BEGIN);
	for (INT32 y = y0; ok && y < y1; y += RT_RAIL_STRIP_ROWS)
	{
		const UINT32 rows = (UINT32)((y1 - y < RT_RAIL_STRIP_ROWS) ? y1 - y : RT_RAIL_STRIP_ROWS);
		for (UINT32 i = 0; i < w * rows; i++)
		{
			/* RDP's uncompressed bitmaps are bottom-up: the strip's last row first */
			const INT32 lx = x0 + (INT32)(i % w) - wx;
			const INT32 ly = y + (INT32)(rows - 1 - i / w) - wy;
			const BOOL button = lx >= RT_BUTTON_X && lx < RT_BUTTON_X + RT_BUTTON_W &&
			                    ly >= RT_BUTTON_Y && ly < RT_BUTTON_Y + RT_BUTTON_H;
			bits[i] = !app ? RT_DLG_RGB : button ? RT_BUTTON_RGB : RT_APP_RGB;
		}
		SURFACE_BITS_COMMAND cmd = { 0 };
		cmd.cmdType = CMDTYPE_SET_SURFACE_BITS;
		cmd.destLeft = (UINT16)x0;
		cmd.destTop = (UINT16)y;
		cmd.destRight = (UINT16)x1;
		cmd.destBottom = (UINT16)(y + (INT32)rows);
		cmd.bmp.bpp = 32;
		cmd.bmp.codecID = RDP_CODEC_ID_NONE;
		cmd.bmp.width = (UINT16)w;
		cmd.bmp.height = (UINT16)rows;
		cmd.bmp.bitmapDataLength = 4 * w * rows;
		cmd.bmp.bitmapData = (BYTE*)bits;
		ok = p->context.update->SurfaceBits(p->context.update->context, &cmd);
	}
	rt_frame(p, SURFACECMD_FRAMEACTION_END);
	free(bits);
	return ok;
}

/* a window order: created with its owner, style and title, or moved */
static BOOL rt_rail_window(RtPeer* p, BOOL app, BOOL create)
{
	rdpUpdate* update = p->context.update;
	const UINT32 w = app ? p->rail_w : RT_DLG_W, h = app ? p->rail_h : RT_DLG_H;
	const INT32 x = app ? p->rail_x : p->rail_dlg_x, y = app ? p->rail_y : p->rail_dlg_y;
	RECTANGLE_16 r = { 0, 0, (UINT16)w, (UINT16)h };
	WINDOW_ORDER_INFO oi = { .windowId = app ? RT_APP_ID : RT_DLG_ID };
	oi.fieldFlags = WINDOW_ORDER_TYPE_WINDOW | WINDOW_ORDER_FIELD_CLIENT_AREA_OFFSET |
	                WINDOW_ORDER_FIELD_CLIENT_AREA_SIZE | WINDOW_ORDER_FIELD_WND_OFFSET |
	                WINDOW_ORDER_FIELD_WND_SIZE | WINDOW_ORDER_FIELD_WND_RECTS |
	                WINDOW_ORDER_FIELD_VIS_OFFSET | WINDOW_ORDER_FIELD_VISIBILITY;
	WINDOW_STATE_ORDER ws = { 0 };
	ws.clientOffsetX = ws.windowOffsetX = ws.visibleOffsetX = x;
	ws.clientOffsetY = ws.windowOffsetY = ws.visibleOffsetY = y;
	ws.clientAreaWidth = ws.windowWidth = w;
	ws.clientAreaHeight = ws.windowHeight = h;
	ws.numWindowRects = ws.numVisibilityRects = 1;
	ws.windowRects = ws.visibilityRects = &r;
	size_t chars = 0;
	WCHAR* title = nullptr;
	if (create)
	{
		oi.fieldFlags |= WINDOW_ORDER_STATE_NEW | WINDOW_ORDER_FIELD_OWNER |
		                 WINDOW_ORDER_FIELD_STYLE | WINDOW_ORDER_FIELD_SHOW | WINDOW_ORDER_FIELD_TITLE;
		ws.ownerWindowId = app ? 0 : RT_APP_ID;
		ws.style = app ? RT_WS_APP : RT_WS_DLG;
		ws.extendedStyle = app ? RT_WSX_APP : RT_WSX_DLG;
		ws.showState = RT_SW_SHOW;
		title = ConvertUtf8ToWCharAlloc(app ? "rdptestd app" : "rdptestd dialog", &chars);
		if (!title)
			return FALSE;
		ws.titleInfo.string = title;
		ws.titleInfo.length = (UINT16)(chars * sizeof(WCHAR));
	}
	BOOL ok = update->BeginPaint(update->context);
	ok = ok && (create ? update->window->WindowCreate(update->context, &oi, &ws)
	                   : update->window->WindowUpdate(update->context, &oi, &ws));
	ok = update->EndPaint(update->context) && ok;
	free(title);
	if (!ok)
		rt_say("rail: window %u order refused", oi.windowId);
	return ok && rt_rail_paint(p, app);
}

static BOOL rt_rail_delete(RtPeer* p, UINT32 id)
{
	rdpUpdate* update = p->context.update;
	WINDOW_ORDER_INFO oi = { .windowId = id,
		                     .fieldFlags = WINDOW_ORDER_TYPE_WINDOW | WINDOW_ORDER_STATE_DELETED };
	BOOL ok = update->BeginPaint(update->context);
	ok = ok && update->window->WindowDelete(update->context, &oi);
	return update->EndPaint(update->context) && ok;
}

/* the desktop is ready: the client then sends its system parameters and
 * the program it wants */
static BOOL rt_rail_desktop(RtPeer* p)
{
	rdpUpdate* update = p->context.update;
	WINDOW_ORDER_INFO oi = { .fieldFlags = WINDOW_ORDER_TYPE_DESKTOP |
		                                   WINDOW_ORDER_FIELD_DESKTOP_ARC_COMPLETED };
	MONITORED_DESKTOP_ORDER md = { 0 };
	BOOL ok = update->BeginPaint(update->context);
	ok = ok && update->window->MonitoredDesktop(update->context, &oi, &md);
	return update->EndPaint(update->context) && ok;
}

static BOOL rt_rail_exec_done(RtPeer* p)
{
	RAIL_EXEC_RESULT_ORDER r = { 0 }; /* execResult 0: RAIL_EXEC_S_OK */
	char program[sizeof(p->rail_program)];
	EnterCriticalSection(&p->lock);
	memcpy(program, p->rail_program, sizeof(program));
	LeaveCriticalSection(&p->lock);
	size_t chars = 0;
	WCHAR* name = ConvertUtf8ToWCharAlloc(program, &chars);
	if (!name)
		return FALSE;
	r.exeOrFile.string = name;
	r.exeOrFile.length = (UINT16)(chars * sizeof(WCHAR));
	const UINT sent = p->rail->ServerExecResult(p->rail, &r);
	free(name);
	if (sent != CHANNEL_RC_OK)
	{
		rt_say("rail: exec result refused");
		return FALSE;
	}
	p->rail_x = RT_APP_X;
	p->rail_y = RT_APP_Y;
	p->rail_w = RT_APP_W;
	p->rail_h = RT_APP_H;
	p->rail_app_shown = TRUE;
	rt_say("rail: app window %dx%d at %d,%d", RT_APP_W, RT_APP_H, RT_APP_X, RT_APP_Y);
	return rt_rail_window(p, TRUE, TRUE);
}

/* the dialog opened by the button, or closed by a key or its close */
static BOOL rt_rail_dialog(RtPeer* p, BOOL open)
{
	if (open == p->rail_dlg_shown)
		return TRUE;
	p->rail_dlg_shown = open;
	if (open)
	{
		p->rail_dlg_x = p->rail_x + RT_DLG_DX;
		p->rail_dlg_y = p->rail_y + RT_DLG_DY;
		rt_say("rail: button clicked, dialog open at %d,%d", p->rail_dlg_x, p->rail_dlg_y);
		return rt_rail_window(p, FALSE, TRUE);
	}
	rt_say("rail: dialog closed");
	return rt_rail_delete(p, RT_DLG_ID) && rt_rail_paint(p, TRUE);
}

/* everything the channel's thread recorded; FALSE ends the session (the
 * app was closed) */
BOOL rt_rail_poll(RtPeer* p)
{
	if (!p->rail || !p->activated)
		return TRUE;
	EnterCriticalSection(&p->lock);
	const BOOL handshake = p->rail_step == RT_RAIL_IDLE;
	const BOOL desktop = p->rail_step == RT_RAIL_WANT_DESKTOP;
	if (handshake)
		p->rail_step = RT_RAIL_HANDSHAKE_SENT;
	if (desktop)
		p->rail_step = RT_RAIL_DESKTOP_SENT;
	const BOOL exec = p->rail_want_exec, move = p->rail_move;
	const BOOL close_app = p->rail_close_app, close_dlg = p->rail_close_dlg;
	const INT32 mx = p->rail_move_x, my = p->rail_move_y;
	const UINT32 mw = p->rail_move_w, mh = p->rail_move_h;
	p->rail_want_exec = p->rail_move = p->rail_close_app = p->rail_close_dlg = FALSE;
	LeaveCriticalSection(&p->lock);
	const RAIL_HANDSHAKE_ORDER hs = { RT_RAIL_BUILD };
	if (handshake && p->rail->ServerHandshake(p->rail, &hs) != CHANNEL_RC_OK)
		return FALSE;
	if (desktop && (rt_say("rail: desktop ready"), !rt_rail_desktop(p)))
		return FALSE;
	if (exec && !p->rail_app_shown && !rt_rail_exec_done(p))
		return FALSE;
	if (move && p->rail_app_shown &&
	    (mx != p->rail_x || my != p->rail_y || mw != p->rail_w || mh != p->rail_h))
	{
		p->rail_x = mx;
		p->rail_y = my;
		p->rail_w = mw;
		p->rail_h = mh;
		rt_say("rail: app moved to %" PRIu32 "x%" PRIu32 " at %d,%d", mw, mh, mx, my);
		if (!rt_rail_window(p, TRUE, FALSE) || (p->rail_dlg_shown && !rt_rail_paint(p, FALSE)))
			return FALSE;
	}
	const BOOL click = p->rail_click, key = p->rail_close_dlg_key;
	p->rail_click = p->rail_close_dlg_key = FALSE;
	if (click && !rt_rail_dialog(p, TRUE))
		return FALSE;
	if ((key || close_dlg) && !rt_rail_dialog(p, FALSE))
		return FALSE;
	if (!close_app || !p->rail_app_shown)
		return TRUE;
	if (!rt_rail_dialog(p, FALSE) || !rt_rail_delete(p, RT_APP_ID))
		return FALSE;
	p->rail_app_shown = FALSE;
	rt_say("rail: app closed");
	return FALSE;
}
