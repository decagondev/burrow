/* rdptestd-bench.c - make rdp-bench's measurements in the host's RDP test
 * server (W49-S04). With RDPTESTD_BENCH=<seconds> set, once a client is
 * active rdptestd moves a bar across its desktop for that long, sending a
 * frame whenever fewer than RT_BENCH_INFLIGHT are unacknowledged, and logs
 * how many frames a second the client acknowledged. Then each key the
 * client sends repaints a square, and the time from the key's arrival to
 * the client's acknowledgement of that frame is logged; after
 * RT_BENCH_KEYS keys, their median. Both are timed by the server alone,
 * so the same numbers come from a client on Burrow and on the host.
 * Host only, a test server: never shipped to Burrow.
 * Docs: docs/04-plan/waves/WAVE-49-rdp.md (S04). */
#include <stdlib.h>

#include <freerdp/freerdp.h>
#include <freerdp/input.h>
#include <winpr/sysinfo.h>

#include "rdptestd.h"

#define RT_BENCH_INFLIGHT 2
#define RT_BENCH_BAR_PX 32
#define RT_BENCH_STEP_PX 8
#define RT_BENCH_SQUARE_PX 64
#define RT_BENCH_RGB_BAR 0xf0f0f0
#define RT_BENCH_RGB_KEY_A 0x2040e0
#define RT_BENCH_RGB_KEY_B 0xe0e020

static double rt_now_ms(void)
{
	return (double)winpr_GetTickCount64NS() / 1e6;
}

/* a rectangle of the desktop, the bar (at bar_x) in it, in strips */
#define RT_BENCH_STRIP_ROWS 16
static BOOL rt_bench_rect(RtPeer* p, UINT32 x, UINT32 y, UINT32 w, UINT32 h, UINT32 rgb_square)
{
	UINT32* bits = malloc(4ull * w * RT_BENCH_STRIP_ROWS);
	if (!bits)
		return FALSE;
	BOOL ok = TRUE;
	rt_frame(p, SURFACECMD_FRAMEACTION_BEGIN);
	for (UINT32 row = 0; ok && row < h; row += RT_BENCH_STRIP_ROWS)
	{
		const UINT32 rows = (h - row < RT_BENCH_STRIP_ROWS) ? h - row : RT_BENCH_STRIP_ROWS;
		for (UINT32 i = 0; i < w * rows; i++)
		{
			const UINT32 px = x + i % w;
			bits[i] = rgb_square ? rgb_square
			          : (px >= p->bench_bar_x && px < p->bench_bar_x + RT_BENCH_BAR_PX) ? RT_BENCH_RGB_BAR
			                                                                             : rt_desk_rgb(p, px);
		}
		SURFACE_BITS_COMMAND cmd = { 0 };
		cmd.cmdType = CMDTYPE_SET_SURFACE_BITS;
		cmd.destLeft = (UINT16)x;
		cmd.destTop = (UINT16)(y + row);
		cmd.destRight = (UINT16)(x + w);
		cmd.destBottom = (UINT16)(y + row + rows);
		cmd.bmp.bpp = 32;
		cmd.bmp.codecID = RDP_CODEC_ID_NONE;
		cmd.bmp.width = (UINT16)w;
		cmd.bmp.height = (UINT16)rows;
		cmd.bmp.bitmapDataLength = 4 * w * rows;
		cmd.bmp.bitmapData = (BYTE*)bits;
		ok = p->context.update->SurfaceBits(p->context.update->context, &cmd);
	}
	rt_frame(p, SURFACECMD_FRAMEACTION_END);
	p->bench_sent++;
	free(bits);
	return ok;
}

/* the bar one step on: the strip it leaves and the one it covers */
static BOOL rt_bench_step(RtPeer* p, UINT32 desk_w, UINT32 desk_h)
{
	const UINT32 old_x = p->bench_bar_x;
	UINT32 new_x = old_x + RT_BENCH_STEP_PX;
	if (new_x + RT_BENCH_BAR_PX > desk_w)
		new_x = 0;
	p->bench_bar_x = new_x;
	if (new_x > old_x)
		return rt_bench_rect(p, old_x, 0, new_x + RT_BENCH_BAR_PX - old_x, desk_h, 0);
	return rt_bench_rect(p, old_x, 0, RT_BENCH_BAR_PX, desk_h, 0) &&
	       rt_bench_rect(p, new_x, 0, RT_BENCH_BAR_PX, desk_h, 0);
}

static BOOL rt_bench_ack(rdpContext* ctx, UINT32 frame_id)
{
	RtPeer* p = (RtPeer*)ctx;
	p->bench_acked++;
	if (p->bench_key_pending && frame_id == p->bench_key_frame)
	{
		const double ms = rt_now_ms() - p->bench_key_t0_ms;
		p->bench_key_pending = FALSE;
		if (p->bench_keys < RT_BENCH_KEYS)
			p->bench_key_ms[p->bench_keys++] = ms;
		rt_say("bench: key %u: %.1f ms", p->bench_keys, ms);
		if (p->bench_keys == RT_BENCH_KEYS)
		{
			double* v = p->bench_key_ms;
			for (unsigned i = 1; i < RT_BENCH_KEYS; i++) /* insertion sort, ten values */
				for (unsigned j = i; j > 0 && v[j - 1] > v[j]; j--)
				{
					const double t = v[j];
					v[j] = v[j - 1];
					v[j - 1] = t;
				}
			rt_say("bench: key latency median %.1f ms", (v[RT_BENCH_KEYS / 2 - 1] + v[RT_BENCH_KEYS / 2]) / 2);
		}
	}
	return TRUE;
}

static BOOL rt_bench_key(rdpInput* input, UINT16 flags, UINT8 code)
{
	(void)code;
	RtPeer* p = (RtPeer*)input->context;
	if (p->bench_phase != RT_BENCH_KEYS_PHASE || (flags & KBD_FLAGS_RELEASE) || p->bench_key_pending)
		return TRUE;
	p->bench_key_t0_ms = rt_now_ms();
	p->bench_key_frame = p->frame_id;
	p->bench_key_pending = TRUE;
	return rt_bench_rect(p, RT_BENCH_SQUARE_PX / 2, RT_BENCH_SQUARE_PX / 2, RT_BENCH_SQUARE_PX, RT_BENCH_SQUARE_PX,
	                     (p->bench_keys % 2) ? RT_BENCH_RGB_KEY_B : RT_BENCH_RGB_KEY_A);
}

void rt_bench_start(RtPeer* p)
{
	const char* secs = getenv("RDPTESTD_BENCH");
	p->bench_secs = secs ? atoi(secs) : 0;
	if (p->bench_secs <= 0)
		return;
	p->context.update->SurfaceFrameAcknowledge = rt_bench_ack;
	p->context.input->KeyboardEvent = rt_bench_key;
	rt_say("bench: %d s of frames, then %d keys", p->bench_secs, RT_BENCH_KEYS);
}

/* called from the peer's loop: frames while animating; the wait it wants */
DWORD rt_bench_poll(RtPeer* p)
{
	if (p->bench_secs <= 0 || !p->activated || p->bench_phase == RT_BENCH_KEYS_PHASE)
		return 100;
	rdpSettings* s = p->context.settings;
	const UINT32 w = freerdp_settings_get_uint32(s, FreeRDP_DesktopWidth);
	const UINT32 h = freerdp_settings_get_uint32(s, FreeRDP_DesktopHeight);
	if (p->bench_phase == RT_BENCH_IDLE)
	{
		p->bench_phase = RT_BENCH_FRAMES_PHASE;
		p->bench_t0_ms = rt_now_ms();
		p->bench_acked = 0;
		p->bench_sent = 0;
	}
	const double ms = rt_now_ms() - p->bench_t0_ms;
	if (ms >= 1000.0 * p->bench_secs)
	{
		rt_say("bench: %u frames acknowledged in %.2f s: %.1f a second", p->bench_acked, ms / 1000,
		       1000.0 * p->bench_acked / ms);
		p->bench_phase = RT_BENCH_KEYS_PHASE;
		p->bench_bar_x = w; /* no bar */
		(void)rt_bench_rect(p, 0, 0, w, h, 0);
		/* the square in the second colour says ready; the first key makes it
		 * the first colour, and each key after flips it */
		(void)rt_bench_rect(p, RT_BENCH_SQUARE_PX / 2, RT_BENCH_SQUARE_PX / 2, RT_BENCH_SQUARE_PX,
		                    RT_BENCH_SQUARE_PX, RT_BENCH_RGB_KEY_B);
		rt_say("bench: keys ready");
		return 100;
	}
	while (p->bench_sent - p->bench_acked < RT_BENCH_INFLIGHT)
		if (!rt_bench_step(p, w, h))
			break;
	return 1;
}
