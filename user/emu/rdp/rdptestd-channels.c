/* rdptestd-channels.c - the channels of the host's RDP test server (W49-S03):
 * the clipboard (the host offers RT_HOST_TEXT unless the client offers text
 * first, and logs any text the client offers), the drive (the first drive a
 * client shares: RT_DRIVE_IN read and logged, RT_DRIVE_OUT written) and
 * display control (each layout logged and handed to rdptestd.c, which
 * resizes the desktop); sound is rdptestd-sound.c's. Host only, a test server: never shipped to Burrow.
 * Docs: docs/04-plan/waves/WAVE-49-rdp.md (S03). */
#include <stdlib.h>
#include <string.h>

#include <freerdp/channels/cliprdr.h>
#include <freerdp/channels/drdynvc.h>
#include <freerdp/channels/rdpdr.h>
#include <freerdp/channels/rdpsnd.h>
#include <freerdp/channels/wtsvc.h>
#include <winpr/file.h>
#include <winpr/string.h>
#include <winpr/sysinfo.h>

#include "rdptestd.h"

/* the clipboard */

static UINT rt_clip_announce(CliprdrServerContext* c)
{
	RtPeer* p = c->custom;
	if (p->clip_announced)
		return CHANNEL_RC_OK;
	p->clip_announced = TRUE;
	CLIPRDR_FORMAT format = { .formatId = CF_UNICODETEXT };
	CLIPRDR_FORMAT_LIST list = { 0 };
	list.common.msgType = CB_FORMAT_LIST;
	list.numFormats = 1;
	list.formats = &format;
	rt_say("clipboard: offering the host's text");
	return c->ServerFormatList(c, &list);
}

static UINT rt_clip_list(CliprdrServerContext* c, const CLIPRDR_FORMAT_LIST* list)
{
	CLIPRDR_FORMAT_LIST_RESPONSE ok = { 0 };
	ok.common.msgType = CB_FORMAT_LIST_RESPONSE;
	ok.common.msgFlags = CB_RESPONSE_OK;
	UINT rc = c->ServerFormatListResponse(c, &ok);
	if (rc != CHANNEL_RC_OK)
		return rc;
	for (UINT32 i = 0; i < list->numFormats; i++)
	{
		if (list->formats[i].formatId != CF_UNICODETEXT)
			continue;
		CLIPRDR_FORMAT_DATA_REQUEST req = { 0 };
		req.common.msgType = CB_FORMAT_DATA_REQUEST;
		req.common.dataLen = 4;
		req.requestedFormatId = CF_UNICODETEXT;
		return c->ServerFormatDataRequest(c, &req);
	}
	return rt_clip_announce(c);
}

static UINT rt_clip_data(CliprdrServerContext* c, const CLIPRDR_FORMAT_DATA_RESPONSE* r)
{
	if (!(r->common.msgFlags & CB_RESPONSE_OK) || !r->requestedFormatData)
	{
		rt_say("clipboard: the client's data request failed");
		return CHANNEL_RC_OK;
	}
	char* text = ConvertWCharNToUtf8Alloc((const WCHAR*)r->requestedFormatData,
	                                      r->common.dataLen / sizeof(WCHAR), nullptr);
	rt_say("clipboard: the client offered \"%s\"", text ? text : "(not text)");
	free(text);
	return rt_clip_announce(c);
}

static UINT rt_clip_request(CliprdrServerContext* c, const CLIPRDR_FORMAT_DATA_REQUEST* r)
{
	CLIPRDR_FORMAT_DATA_RESPONSE resp = { 0 };
	resp.common.msgType = CB_FORMAT_DATA_RESPONSE;
	size_t chars = 0;
	WCHAR* w = (r->requestedFormatId == CF_UNICODETEXT)
	               ? ConvertUtf8NToWCharAlloc(RT_HOST_TEXT, sizeof(RT_HOST_TEXT), &chars)
	               : nullptr;
	resp.common.msgFlags = w ? CB_RESPONSE_OK : CB_RESPONSE_FAIL;
	resp.common.dataLen = w ? (UINT32)((chars + 1) * sizeof(WCHAR)) : 0;
	resp.requestedFormatData = (const BYTE*)w;
	rt_say("clipboard: the client pasted the host's text");
	const UINT rc = c->ServerFormatDataResponse(c, &resp);
	free(w);
	return rc;
}

/* the drive's steps: 0 opening in, 1 reading, 2 in closed (opening out), 3 writing, 4 done */

static void rt_drive_open(RdpdrServerContext* d, RtPeer* p, const char* path, UINT32 access,
                          UINT32 disposition)
{
	if (d->DriveOpenFile(d, p, p->drive_id, path, access, disposition) != CHANNEL_RC_OK)
		rt_say("drive: cannot ask to open %s", path);
}

static UINT rt_drive_create(RdpdrServerContext* d, const RdpdrDevice* dev)
{
	RtPeer* p = d->data;
	char name[sizeof(dev->PreferredDosName) + 1] = { 0 };
	memcpy(name, dev->PreferredDosName, sizeof(dev->PreferredDosName));
	rt_say("drive: the client shares \"%s\"", name);
	if (p->drive_step != 0)
		return CHANNEL_RC_OK;
	p->drive_id = dev->DeviceId;
	rt_drive_open(d, p, RT_DRIVE_IN, GENERIC_READ, FILE_OPEN);
	return CHANNEL_RC_OK;
}

static void rt_drive_opened(RdpdrServerContext* d, void* cb, UINT32 status, UINT32 dev, UINT32 file)
{
	RtPeer* p = cb;
	(void)dev;
	if (status != 0)
	{
		rt_say("drive: open failed, status 0x%08" PRIx32, status);
		return;
	}
	p->file_id = file;
	p->drive_step++;
	UINT rc = (p->drive_step == 1)
	              ? d->DriveReadFile(d, p, p->drive_id, file, 4096, 0)
	              : d->DriveWriteFile(d, p, p->drive_id, file, RT_DRIVE_OUT_TEXT,
	                                  (UINT32)strlen(RT_DRIVE_OUT_TEXT), 0);
	if (rc != CHANNEL_RC_OK)
		rt_say("drive: cannot ask for the next step");
}

static void rt_drive_close(RdpdrServerContext* d, RtPeer* p)
{
	p->drive_step++;
	if (d->DriveCloseFile(d, p, p->drive_id, p->file_id) != CHANNEL_RC_OK)
		rt_say("drive: cannot ask to close");
}

static void rt_drive_read(RdpdrServerContext* d, void* cb, UINT32 status, const char* buf, UINT32 len)
{
	RtPeer* p = cb;
	char text[256] = { 0 };
	const UINT32 n = len < sizeof(text) - 1 ? len : sizeof(text) - 1;
	if (buf)
		memcpy(text, buf, n);
	text[strcspn(text, "\r\n")] = '\0';
	rt_say("drive: read %s: \"%s\" (status 0x%08" PRIx32 ")", RT_DRIVE_IN + 1, text, status);
	rt_drive_close(d, p);
}

static void rt_drive_written(RdpdrServerContext* d, void* cb, UINT32 status, UINT32 written)
{
	RtPeer* p = cb;
	rt_say("drive: wrote %s, %" PRIu32 " bytes (status 0x%08" PRIx32 ")", RT_DRIVE_OUT + 1,
	       written, status);
	rt_drive_close(d, p);
}

static void rt_drive_closed(RdpdrServerContext* d, void* cb, UINT32 status)
{
	RtPeer* p = cb;
	(void)status;
	if (p->drive_step == 2)
		rt_drive_open(d, p, RT_DRIVE_OUT, GENERIC_WRITE, FILE_OVERWRITE_IF);
	else
		rt_say("drive: done");
}

/* display control */

static UINT rt_layout(DispServerContext* d, const DISPLAY_CONTROL_MONITOR_LAYOUT_PDU* pdu)
{
	RtPeer* p = d->custom;
	if (pdu->NumMonitors == 0)
		return CHANNEL_RC_OK;
	rt_say("display: the client asks for %" PRIu32 "x%" PRIu32, pdu->Monitors[0].Width,
	       pdu->Monitors[0].Height);
	EnterCriticalSection(&p->lock);
	p->layout_pending = TRUE;
	p->layout_width = pdu->Monitors[0].Width;
	p->layout_height = pdu->Monitors[0].Height;
	LeaveCriticalSection(&p->lock);
	return CHANNEL_RC_OK;
}

BOOL rt_channels_start(RtPeer* p)
{
	if (p->disp)
		return TRUE; /* a resize's reactivation: already started */
	if (WTSVirtualChannelManagerIsChannelJoined(p->vcm, CLIPRDR_SVC_CHANNEL_NAME))
	{
		CliprdrServerContext* c = p->cliprdr = cliprdr_server_context_new(p->vcm);
		if (!c)
			return FALSE;
		c->custom = p;
		c->rdpcontext = &p->context;
		c->autoInitializationSequence = TRUE;
		c->useLongFormatNames = TRUE;
		c->ClientFormatList = rt_clip_list;
		c->ClientFormatDataRequest = rt_clip_request;
		c->ClientFormatDataResponse = rt_clip_data;
		if (c->Start(c) != CHANNEL_RC_OK)
			return FALSE;
	}
	if (WTSVirtualChannelManagerIsChannelJoined(p->vcm, RDPDR_SVC_CHANNEL_NAME))
	{
		RdpdrServerContext* d = p->rdpdr = rdpdr_server_context_new(p->vcm);
		if (!d)
			return FALSE;
		d->data = p;
		d->rdpcontext = &p->context;
		d->supported = RDPDR_DTYP_FILESYSTEM;
		d->OnDriveCreate = rt_drive_create;
		d->OnDriveOpenFileComplete = rt_drive_opened;
		d->OnDriveReadFileComplete = rt_drive_read;
		d->OnDriveWriteFileComplete = rt_drive_written;
		d->OnDriveCloseFileComplete = rt_drive_closed;
		if (d->Start(d) != CHANNEL_RC_OK)
			return FALSE;
	}
	if (WTSVirtualChannelManagerIsChannelJoined(p->vcm, RDPSND_CHANNEL_NAME) && !rt_sound_start(p))
		return FALSE;
	DispServerContext* d = p->disp = disp_server_context_new(p->vcm);
	if (!d)
		return FALSE;
	d->custom = p;
	d->rdpcontext = &p->context;
	d->MaxNumMonitors = 1;
	d->MaxMonitorAreaFactorA = 8192;
	d->MaxMonitorAreaFactorB = 8192;
	d->DispMonitorLayout = rt_layout;
	return TRUE;
}

/* display control is a dynamic channel: opened once drdynvc is ready */
void rt_channels_poll(RtPeer* p)
{
	const int state = WTSVirtualChannelManagerIsChannelJoined(p->vcm, DRDYNVC_SVC_CHANNEL_NAME)
	                      ? (int)WTSVirtualChannelManagerGetDrdynvcState(p->vcm)
	                      : -1;
	if (state != p->dvc_state)
		rt_say("dynamic channels: state %d", state);
	p->dvc_state = state;
	if (!p->disp || p->disp_opened || !p->activated ||
	    !WTSVirtualChannelManagerIsChannelJoined(p->vcm, DRDYNVC_SVC_CHANNEL_NAME) ||
	    WTSVirtualChannelManagerGetDrdynvcState(p->vcm) != DRDYNVC_STATE_READY)
		return;
	p->disp_opened = TRUE;
	rt_say("display: control %s", p->disp->Open(p->disp) == CHANNEL_RC_OK ? "open" : "refused");
}

void rt_channels_stop(RtPeer* p)
{
	if (p->disp)
		disp_server_context_free(p->disp);
	if (p->cliprdr)
	{
		(void)p->cliprdr->Stop(p->cliprdr);
		cliprdr_server_context_free(p->cliprdr);
	}
	if (p->rdpdr)
	{
		p->rdpdr->Stop(p->rdpdr);
		rdpdr_server_context_free(p->rdpdr);
	}
	if (p->snd_thread)
	{
		(void)WaitForSingleObject(p->snd_thread, INFINITE); /* it sends on rdpsnd */
		(void)CloseHandle(p->snd_thread);
		p->snd_thread = nullptr;
	}
	if (p->rdpsnd)
	{
		(void)p->rdpsnd->Stop(p->rdpsnd);
		rdpsnd_server_context_free(p->rdpsnd);
	}
	p->disp = nullptr;
	p->cliprdr = nullptr;
	p->rdpdr = nullptr;
	p->rdpsnd = nullptr;
}
