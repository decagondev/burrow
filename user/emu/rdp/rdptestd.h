/* rdptestd.h - the host's RDP test server for rdp-smoke's channels (W49-S03):
 * one peer's state, shared by rdptestd.c (the connection, the screen) and
 * rdptestd-channels.c (clipboard, drive, display control) and
 * rdptestd-sound.c, and make rdp-bench's rdptestd-bench.c. Built on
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

#endif
