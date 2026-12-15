/* rdptestd-sound.c - the host's RDP test server's sound (W49-S03): offers
 * one format (16-bit stereo PCM at RT_SOUND_RATE_HZ), takes the first the
 * client agrees to, and sends user/tone.c's two tones once per session for
 * checkwav.py tone, from a thread rt_channels_stop waits for. Host only, a
 * test server: never shipped to Burrow.
 * Docs: docs/04-plan/waves/WAVE-49-rdp.md (S03). */
#include <math.h>
#include <stdlib.h>

#include <freerdp/codec/audio.h>
#include <winpr/sysinfo.h>
#include <winpr/thread.h>

#include "rdptestd.h"

/* sound: the two tones, 16-bit stereo, sent in 100 ms pieces as they would
 * play, four ahead (the client, given latency:1000, keeps up to 1.2 s;
 * all at once, it would keep only the first
 * quarter second) from
 * a thread of their own, once the client has said its formats */
#define RT_PIECE_MS 100
#define RT_AHEAD 4

static DWORD WINAPI rt_snd_thread(LPVOID arg)
{
	RdpsndServerContext* s = arg;
	const size_t n1 = RT_SOUND_RATE_HZ * RT_TONE1_MS / 1000, n2 = RT_SOUND_RATE_HZ * RT_TONE2_MS / 1000;
	const size_t piece = RT_SOUND_RATE_HZ * RT_PIECE_MS / 1000;
	INT16* buf = calloc(2 * piece, sizeof(INT16));
	UINT rc = buf ? CHANNEL_RC_OK : CHANNEL_RC_NO_MEMORY;
	const UINT64 t0 = GetTickCount64();
	UINT64 k = 0;
	for (size_t at = 0; rc == CHANNEL_RC_OK && at < n1 + n2; at += piece)
	{
		for (size_t i = 0; i < piece; i++)
		{
			const double hz = at + i < n1 ? RT_TONE1_HZ : RT_TONE2_HZ;
			const double v = (at + i < n1 + n2) ? 12000.0 * sin(2.0 * M_PI * hz * (double)(at + i) / RT_SOUND_RATE_HZ) : 0.0;
			buf[2 * i] = buf[2 * i + 1] = (INT16)v;
		}
		/* on an absolute schedule, RT_AHEAD pieces ahead of playing: queued
		 * past twice a piece and 200 ms (or its latency option) the client drops
		 * audio as an overrun,
		 * and with nothing queued Burrow's card runs dry between pieces */
		const UINT64 due = t0 + RT_PIECE_MS * ((k > RT_AHEAD) ? k - RT_AHEAD : 0);
		const UINT64 now = GetTickCount64();
		if (due > now)
			Sleep((DWORD)(due - now));
		rc = s->SendSamples(s, buf, piece, (UINT16)GetTickCount());
		k++;
	}
	rt_say("sound: %d Hz then %d Hz sent (%s)", RT_TONE1_HZ, RT_TONE2_HZ,
	       rc == CHANNEL_RC_OK ? "ok" : "refused");
	free(buf);
	return 0;
}

static void rt_snd_activated(RdpsndServerContext* s)
{
	UINT16 pick = 0;
	for (size_t i = 0; i < s->num_client_formats; i++)
	{
		if (audio_format_compatible(s->src_format, &s->client_formats[i]))
		{
			pick = (UINT16)i;
			break;
		}
	}
	if (s->num_client_formats == 0 || s->SelectFormat(s, pick) != CHANNEL_RC_OK)
	{
		rt_say("sound: no format agreed");
		return;
	}
	rt_say("sound: format %u of %zu", pick, s->num_client_formats);
	RtPeer* p = s->data;
	if (!p->snd_thread)
		p->snd_thread = CreateThread(nullptr, 0, rt_snd_thread, s, 0, nullptr);
}

BOOL rt_sound_start(RtPeer* p)
{
	RdpsndServerContext* s = p->rdpsnd = rdpsnd_server_context_new(p->vcm);
	if (!s || !(s->server_formats = audio_formats_new(1)))
		return FALSE;
	AUDIO_FORMAT* f = &s->server_formats[0];
	f->wFormatTag = WAVE_FORMAT_PCM;
	f->nChannels = 2;
	f->nSamplesPerSec = RT_SOUND_RATE_HZ;
	f->wBitsPerSample = 16;
	f->nBlockAlign = 4;
	f->nAvgBytesPerSec = 4 * RT_SOUND_RATE_HZ;
	s->num_server_formats = 1;
	s->src_format = f;
	s->data = p;
	s->Activated = rt_snd_activated;
	return s->Initialize(s, TRUE) == CHANNEL_RC_OK;
}

