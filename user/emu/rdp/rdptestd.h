/* rdptestd.h - the host's RDP test server for rdp-smoke's channels (W49-S03):
 * one peer's state, shared by rdptestd.c (the connection, the screen) and
 * rdptestd-channels.c (clipboard, drive, display control) and
 * rdptestd-sound.c, make rdp-bench's rdptestd-bench.c and RemoteApp's
 * rdptestd-rail.c and rdptestd-railwin.c, and the typed words of
 * rdptestd-keys.c (W49-S05). Built on
 * FreeRDP's server library by scripts/rdp-build.sh for the host only; never
 * shipped to Burrow, never a real desktop. Every line it prints starts
 * "rdptestd: " and is what tests/smoke/rdp-smoke.sh checks.
 * Docs: docs/04-plan/waves/WAVE-49-rdp.md (S03). */
#ifndef RDPTESTD_H
#define RDPTESTD_H

#include <freerdp/freerdp.h>
#include <freerdp/peer.h>
#include <freerdp/server/cliprdr.h>
#include <freerdp/server/disp.h>
#include <freerdp/server/rdpdr.h>
#include <freerdp/server/rail.h>
#include <freerdp/server/rdpsnd.h>
#include <winpr/synch.h>

/* what the host offers and wants: the smoke's words, nothing else */
#define RT_HOST_TEXT "host-to-burrow"
#define RT_DRIVE_IN "\\to-host.txt"
#define RT_DRIVE_OUT "\\from-host.txt"
#define RT_DRIVE_OUT_TEXT "host-file\n"

/* the tone: user/tone.c's, which checkwav.py tone wants */
#define RT_SOUND_RATE_HZ 44100
#define RT_TONE1_HZ 440
#define RT_TONE1_MS 1200
#define RT_TONE2_HZ 880
#define RT_TONE2_MS 600

#define RT_BENCH_KEYS 10
enum { RT_BENCH_IDLE, RT_BENCH_FRAMES_PHASE, RT_BENCH_KEYS_PHASE };

/* RemoteApp's two windows and the button that opens the dialog */
#define RT_APP_ID 1
#define RT_DLG_ID 2
#define RT_APP_RGB 0x3050a0    /* the app's ground */
#define RT_BUTTON_RGB 0xf0f0f0 /* its button */
#define RT_DLG_RGB 0xe0c030    /* the dialog */
#define RT_BUTTON_X 24         /* the button, from the app's corner */
#define RT_BUTTON_Y 24
#define RT_BUTTON_W 96
#define RT_BUTTON_H 48
#define RT_DLG_W 240
#define RT_DLG_H 120
#define RT_WS_APP 0x10CF0000u   /* WS_VISIBLE | WS_OVERLAPPEDWINDOW */
#define RT_WSX_APP 0x00040000u  /* WS_EX_APPWINDOW */
#define RT_WS_DLG 0x90C80000u   /* WS_POPUP | WS_VISIBLE | WS_CAPTION | WS_SYSMENU */
#define RT_WSX_DLG 0x00000001u  /* WS_EX_DLGMODALFRAME */
#define RT_APP_X 64 /* where the app starts, on the desktop */
#define RT_APP_Y 48
#define RT_APP_W 480
#define RT_APP_H 320
#define RT_DLG_DX 80 /* the dialog, from the app's corner */
#define RT_DLG_DY 120
/* [MS-RDPERP] 2.2.1.1.2: windows with their extended fields (FreeRDP keeps
 * the name in its core's private capabilities.h) */
#define RT_WINDOW_LEVEL_SUPPORTED_EX 0x00000002
enum { RT_RAIL_IDLE, RT_RAIL_HANDSHAKE_SENT, RT_RAIL_WANT_DESKTOP, RT_RAIL_DESKTOP_SENT };

typedef struct
{
	rdpContext context; /* first: FreeRDP's context is this struct */
	HANDLE vcm;
	BOOL activated;
	UINT32 frame_id;
	/* display control: the newest layout not yet applied (under lock) */
	CRITICAL_SECTION lock;
	BOOL layout_pending;
	UINT32 layout_width, layout_height;
	BOOL disp_opened;
	int dvc_state; /* the last drdynvc state logged, -1 not joined */
	/* the channels */
	CliprdrServerContext* cliprdr;
	RdpdrServerContext* rdpdr;
	RdpsndServerContext* rdpsnd;
	DispServerContext* disp;
	BOOL clip_announced;
	HANDLE snd_thread; /* sends the tone; waited for before rdpsnd is freed */
	/* the drive's steps (one drive, one file at a time) */
	UINT32 drive_id, file_id;
	int drive_step;
	/* make rdp-bench (rdptestd-bench.c), with RDPTESTD_BENCH set */
	int bench_secs, bench_phase;
	UINT32 bench_bar_x, bench_sent, bench_acked;
	double bench_t0_ms;
	BOOL bench_key_pending;
	UINT32 bench_key_frame;
	double bench_key_t0_ms;
	unsigned bench_keys;
	double bench_key_ms[RT_BENCH_KEYS];
	/* RemoteApp (rdptestd-rail.c): asked for on the channel's thread under
	 * lock, done by rt_rail_poll on the peer's */
	RailServerContext* rail;
	int rail_step;
	BOOL rail_want_exec, rail_move, rail_close_app, rail_close_dlg;
	char rail_program[128]; /* what the client asked to run, for the exec result */
	INT32 rail_move_x, rail_move_y;
	UINT32 rail_move_w, rail_move_h;
	/* the peer's thread only */
	BOOL rail_click, rail_close_dlg_key, rail_app_shown, rail_dlg_shown;
	INT32 rail_x, rail_y, rail_dlg_x, rail_dlg_y;
	UINT32 rail_w, rail_h;
	/* the line being typed (rdptestd-keys.c), and "logoff" typed */
	char typed[64];
	size_t typed_len;
	BOOL logoff;
} RtPeer;

void rt_say(const char* fmt, ...);
void rt_frame(RtPeer* p, UINT16 action);
UINT32 rt_desk_rgb(const RtPeer* p, UINT32 x);
void rt_bench_start(RtPeer* p);
DWORD rt_bench_poll(RtPeer* p);
BOOL rt_sound_start(RtPeer* p);
BOOL rt_channels_start(RtPeer* p);
void rt_channels_poll(RtPeer* p);
void rt_channels_stop(RtPeer* p);
void rt_keys_start(RtPeer* p);
BOOL rt_rail_start(RtPeer* p);
BOOL rt_rail_poll(RtPeer* p);
void rt_rail_stop(RtPeer* p);

#endif
