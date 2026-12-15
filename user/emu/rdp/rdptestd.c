/* rdptestd.c - the host's RDP test server for rdp-smoke's channels (W49-S03):
 * listens on 127.0.0.1:<port> with TLS (the smoke's certificate), draws the
 * desktop as one colour with a band down its right edge (so a resize shows
 * by pixel), follows display control's layouts with a desktop resize, and
 * starts rdptestd-channels.c's clipboard, drive and sound. One client at a
 * time, each on a thread of its own. FreeRDP's own servers cannot do this
 * on X11 (the shadow server's X11 side has no clipboard and no resize, and
 * neither sends a drive request). Built for the host only by
 * scripts/rdp-build.sh; never shipped to Burrow, never a real desktop.
 * Since W49-S04 RDPTESTD_BENCH=<seconds> adds make rdp-bench's
 * measurements (rdptestd-bench.c), and since S05 a client asking for an
 * application gets RemoteApp's windows (rdptestd-rail.c), and typed
 * words are logged (rdptestd-keys.c).
 * Docs: docs/04-plan/waves/WAVE-49-rdp.md (S03, S04, S05).
 *
 * Usage: rdptestd <port> <cert.crt> <key.key> */
#include <stdarg.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include <freerdp/listener.h>
#include <freerdp/channels/wtsvc.h>
#include <freerdp/channels/channels.h>
#include <freerdp/channels/drdynvc.h>
#include <freerdp/crypto/certificate.h>
#include <freerdp/crypto/privatekey.h>
#include <freerdp/rail.h>
#include <freerdp/window.h>
#include <winpr/thread.h>
#include <winpr/winsock.h>

#include "rdptestd.h"

#define RT_BAND_PX 32
#define RT_DESK_RGB 0x308050 /* the desktop */
#define RT_BAND_RGB 0xd06020 /* the right edge's band */

static const char* g_cert;
static const char* g_key;

void rt_say(const char* fmt, ...)
{
	va_list ap;
	va_start(ap, fmt);
	printf("rdptestd: ");
	vprintf(fmt, ap);
	printf("\n");
	fflush(stdout);
	va_end(ap);
}

void rt_frame(RtPeer* p, UINT16 action)
{
	rdpUpdate* update = p->context.update;
	SURFACE_FRAME_MARKER fm = { .frameAction = action, .frameId = p->frame_id };
	if (!update->SurfaceFrameMarker(update->context, &fm))
		rt_say("frame marker refused");
	if (action == SURFACECMD_FRAMEACTION_END)
		p->frame_id++;
}

/* the desktop's colour at column x: the band down the right edge */
UINT32 rt_desk_rgb(const RtPeer* p, UINT32 x)
{
	const UINT32 w = freerdp_settings_get_uint32(p->context.settings, FreeRDP_DesktopWidth);
	return (x + RT_BAND_PX >= w) ? RT_BAND_RGB : RT_DESK_RGB;
}

/* the whole desktop, uncompressed (no codec to agree on) in strips small
 * enough for any client's fragment limit; BGRX and bottom-up, as RDP's
 * nocodec bits are (every row of a strip is the same here, as in
 * rdptestd-bench.c's bar; rdptestd-railwin.c's button is not) */
#define RT_STRIP_ROWS 16
static BOOL rt_draw(RtPeer* p)
{
	rdpSettings* settings = p->context.settings;
	const UINT32 w = freerdp_settings_get_uint32(settings, FreeRDP_DesktopWidth);
	const UINT32 h = freerdp_settings_get_uint32(settings, FreeRDP_DesktopHeight);
	UINT32* bits = malloc(4ull * w * RT_STRIP_ROWS);
	if (!bits)
		return FALSE;
	for (UINT32 i = 0; i < w * RT_STRIP_ROWS; i++)
		bits[i] = rt_desk_rgb(p, i % w);
	BOOL ok = TRUE;
	rt_frame(p, SURFACECMD_FRAMEACTION_BEGIN);
	for (UINT32 y = 0; ok && y < h; y += RT_STRIP_ROWS)
	{
		const UINT32 rows = (h - y < RT_STRIP_ROWS) ? h - y : RT_STRIP_ROWS;
		SURFACE_BITS_COMMAND cmd = { 0 };
		cmd.cmdType = CMDTYPE_SET_SURFACE_BITS;
		cmd.destTop = (UINT16)y;
		cmd.destRight = (UINT16)w;
		cmd.destBottom = (UINT16)(y + rows);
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

static BOOL rt_post_connect(freerdp_peer* client)
{
	RtPeer* p = (RtPeer*)client->context;
	rdpSettings* settings = client->context->settings;
	rt_say("client connected at %" PRIu32 "x%" PRIu32,
	       freerdp_settings_get_uint32(settings, FreeRDP_DesktopWidth),
	       freerdp_settings_get_uint32(settings, FreeRDP_DesktopHeight));
	rt_keys_start(p);
	return rt_channels_start(p) && rt_rail_start(p);
}

static BOOL rt_activate(freerdp_peer* client)
{
	RtPeer* p = (RtPeer*)client->context;
	rdpSettings* settings = client->context->settings;
	p->activated = TRUE;
	if (p->bench_phase == RT_BENCH_IDLE)
		rt_bench_start(p);
	rt_say("desktop %" PRIu32 "x%" PRIu32 " drawn",
	       freerdp_settings_get_uint32(settings, FreeRDP_DesktopWidth),
	       freerdp_settings_get_uint32(settings, FreeRDP_DesktopHeight));
	return rt_draw(p);
}

static BOOL rt_refresh(rdpContext* context, BYTE count, const RECTANGLE_16* areas)
{
	(void)count;
	(void)areas;
	RtPeer* p = (RtPeer*)context;
	return p->activated ? rt_draw(p) : TRUE;
}

/* the newest layout, if any: the desktop resized to it (the client then
 * reactivates, and rt_activate draws the new size) */
static BOOL rt_apply_layout(RtPeer* p)
{
	EnterCriticalSection(&p->lock);
	const BOOL pending = p->layout_pending && p->activated;
	const UINT32 w = p->layout_width, h = p->layout_height;
	if (pending)
		p->layout_pending = FALSE;
	LeaveCriticalSection(&p->lock);
	if (!pending)
		return TRUE;
	rdpSettings* settings = p->context.settings;
	if (freerdp_settings_get_uint32(settings, FreeRDP_DesktopWidth) == w &&
	    freerdp_settings_get_uint32(settings, FreeRDP_DesktopHeight) == h)
		return TRUE;
	if (!freerdp_settings_set_uint32(settings, FreeRDP_DesktopWidth, w) ||
	    !freerdp_settings_set_uint32(settings, FreeRDP_DesktopHeight, h))
		return FALSE;
	p->activated = FALSE;
	rt_say("resizing the desktop to %" PRIu32 "x%" PRIu32, w, h);
	return p->context.update->DesktopResize(p->context.update->context);
}

static BOOL rt_context_new(freerdp_peer* client, rdpContext* ctx)
{
	RtPeer* p = (RtPeer*)ctx;
	(void)client;
	InitializeCriticalSection(&p->lock);
	p->dvc_state = -1;
	p->vcm = WTSOpenServerA((LPSTR)ctx);
	return p->vcm && p->vcm != INVALID_HANDLE_VALUE;
}

static void rt_context_free(freerdp_peer* client, rdpContext* ctx)
{
	RtPeer* p = (RtPeer*)ctx;
	(void)client;
	rt_rail_stop(p);
	rt_channels_stop(p);
	if (p->vcm && p->vcm != INVALID_HANDLE_VALUE)
		WTSCloseServer(p->vcm);
	DeleteCriticalSection(&p->lock);
}

/* the server's settings: TLS with the smoke's certificate, surface bits, display
 * control's resizes, RemoteApp */
static BOOL rt_settings(rdpSettings* settings)
{
	rdpPrivateKey* key = freerdp_key_new_from_file_enc(g_key, nullptr);
	rdpCertificate* cert = freerdp_certificate_new_from_file(g_cert);
	return key && cert && freerdp_settings_set_pointer_len(settings, FreeRDP_RdpServerRsaKey, key, 1) &&
	       freerdp_settings_set_pointer_len(settings, FreeRDP_RdpServerCertificate, cert, 1) &&
	       freerdp_settings_set_bool(settings, FreeRDP_RdpSecurity, FALSE) &&
	       freerdp_settings_set_bool(settings, FreeRDP_TlsSecurity, TRUE) &&
	       freerdp_settings_set_bool(settings, FreeRDP_NlaSecurity, FALSE) &&
	       freerdp_settings_set_bool(settings, FreeRDP_SurfaceCommandsEnabled, TRUE) &&
	       freerdp_settings_set_uint32(settings, FreeRDP_ColorDepth, 32) &&
	       freerdp_settings_set_bool(settings, FreeRDP_RefreshRect, TRUE) &&
	       freerdp_settings_set_bool(settings, FreeRDP_SupportDisplayControl, TRUE) &&
	       freerdp_settings_set_uint32(settings, FreeRDP_RemoteApplicationSupportLevel,
	                                   RAIL_LEVEL_SUPPORTED) &&
	       /* one level, as Windows announces: the default's two bits together are
	        * a level the client does not know, and it refuses every window order */
	       freerdp_settings_set_uint32(settings, FreeRDP_RemoteWndSupportLevel,
	                                   RT_WINDOW_LEVEL_SUPPORTED_EX) &&
	       freerdp_settings_set_uint32(settings, FreeRDP_MultifragMaxRequestSize, 0xFFFFFF);
}

static DWORD WINAPI rt_peer_main(LPVOID arg)
{
	freerdp_peer* client = arg;
	client->ContextSize = sizeof(RtPeer);
	client->ContextNew = rt_context_new;
	client->ContextFree = rt_context_free;
	if (!freerdp_peer_context_new(client))
	{
		freerdp_peer_free(client);
		return 0;
	}
	RtPeer* p = (RtPeer*)client->context;
	if (!rt_settings(client->context->settings))
		goto out;
	client->PostConnect = rt_post_connect;
	client->Activate = rt_activate;
	client->context->update->RefreshRect = rt_refresh;
	if (!client->Initialize(client))
		goto out;
	for (;;)
	{
		HANDLE handles[MAXIMUM_WAIT_OBJECTS] = { 0 };
		DWORD count = client->GetEventHandles(client, handles, 32);
		if (count == 0)
			break;
		handles[count++] = WTSVirtualChannelManagerGetEventHandle(p->vcm);
		if (WaitForMultipleObjects(count, handles, FALSE, rt_bench_poll(p)) == WAIT_FAILED)
			break;
		if (!client->CheckFileDescriptor(client))
			break;
		/* drdynvc opens once the client is active, as FreeRDP's shadow server does */
		if (!WTSVirtualChannelManagerCheckFileDescriptorEx(p->vcm, p->activated))
			break;
		rt_channels_poll(p);
		if (!rt_rail_poll(p) || !rt_apply_layout(p))
			break;
		if (p->logoff)
		{
			rt_say("logged off");
			break;
		}
	}
	rt_say("client gone");
	client->Disconnect(client);
out:
	freerdp_peer_context_free(client);
	freerdp_peer_free(client);
	return 0;
}

static BOOL rt_accepted(freerdp_listener* listener, freerdp_peer* client)
{
	(void)listener;
	HANDLE t = CreateThread(nullptr, 0, rt_peer_main, client, 0, nullptr);
	if (!t)
		return FALSE;
	(void)CloseHandle(t);
	return TRUE;
}

int main(int argc, char* argv[])
{
	if (argc != 4)
	{
		fprintf(stderr, "usage: rdptestd <port> <cert.crt> <key.key>\n");
		return 2;
	}
	const long port = strtol(argv[1], nullptr, 10);
	g_cert = argv[2];
	g_key = argv[3];
	WTSRegisterWtsApiFunctionTable(FreeRDP_InitWtsApi());
	WSADATA wsa;
	if (WSAStartup(MAKEWORD(2, 2), &wsa) != 0)
		return 1;
	freerdp_listener* listener = freerdp_listener_new();
	if (!listener)
		return 1;
	listener->PeerAccepted = rt_accepted;
	if (!listener->Open(listener, "127.0.0.1", (UINT16)port))
	{
		rt_say("cannot listen on %ld", port);
		return 1;
	}
	rt_say("listening on %ld", port);
	for (;;)
	{
		HANDLE handles[32];
		DWORD count = listener->GetEventHandles(listener, handles, 32);
		if (count == 0 || WaitForMultipleObjects(count, handles, FALSE, INFINITE) == WAIT_FAILED)
			break;
		if (!listener->CheckFileDescriptor(listener))
			break;
	}
	listener->Close(listener);
	freerdp_listener_free(listener);
	WSACleanup();
	return 0;
}
