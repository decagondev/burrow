/* xclipt.c - the X clipboard from a shell, for rdp-smoke (W49-S03):
 *   xclipt get [seconds]  print CLIPBOARD as UTF-8, asking again each half
 *                         second until something answers (default 20 s;
 *                         exit 1 if nothing did)
 *   xclipt set <text>     own CLIPBOARD with <text>, serve it from a child in
 *                         the background until another client takes it
 * Only text (UTF8_STRING, STRING, TEXT, and TARGETS). Never touches PRIMARY.
 * Built by scripts/rdp-build.sh into /opt/emu/bin against EMUDATA's Xlib.
 * Docs: docs/04-plan/waves/WAVE-49-rdp.md (S03). */
#include <X11/Xatom.h>
#include <X11/Xlib.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/select.h>
#include <unistd.h>

static Display* dpy;
static Window win;
static Atom clipboard, utf8, targets, text_atom, prop;

/* the next event of a type, or 0 after timeout_ms */
static int wait_event(int type, XEvent* ev, int timeout_ms)
{
	for (int waited = 0; waited < timeout_ms; waited += 50)
	{
		while (XPending(dpy))
		{
			XNextEvent(dpy, ev);
			if (ev->type == type)
				return 1;
		}
		struct timeval tv = { 0, 50000 };
		fd_set fds;
		FD_ZERO(&fds);
		FD_SET(ConnectionNumber(dpy), &fds);
		select(ConnectionNumber(dpy) + 1, &fds, NULL, NULL, &tv);
	}
	return 0;
}

static int get(int seconds)
{
	for (int tries = 0; tries < 2 * seconds; tries++)
	{
		XEvent ev;
		XConvertSelection(dpy, clipboard, utf8, prop, win, CurrentTime);
		XFlush(dpy);
		if (wait_event(SelectionNotify, &ev, 2000) && ev.xselection.property != None)
		{
			Atom type;
			int format;
			unsigned long n, left;
			unsigned char* data = NULL;
			XGetWindowProperty(dpy, win, prop, 0, 65536, True, AnyPropertyType, &type, &format, &n,
			                   &left, &data);
			if (data && n > 0)
			{
				printf("%.*s\n", (int)n, data);
				XFree(data);
				return 0;
			}
		}
		usleep(500000);
	}
	fprintf(stderr, "xclipt: nothing answered for CLIPBOARD\n");
	return 1;
}

static void answer(XSelectionRequestEvent* r, const char* s)
{
	XSelectionEvent e = { .type = SelectionNotify, .requestor = r->requestor,
		                  .selection = r->selection, .target = r->target,
		                  .property = r->property ? r->property : r->target, .time = r->time };
	if (r->target == targets)
	{
		Atom list[] = { targets, utf8, XA_STRING, text_atom };
		XChangeProperty(dpy, r->requestor, e.property, XA_ATOM, 32, PropModeReplace,
		                (unsigned char*)list, 4);
	}
	else if (r->target == utf8 || r->target == XA_STRING || r->target == text_atom)
		XChangeProperty(dpy, r->requestor, e.property, r->target, 8, PropModeReplace,
		                (const unsigned char*)s, (int)strlen(s));
	else
		e.property = None;
	XSendEvent(dpy, r->requestor, False, 0, (XEvent*)&e);
	XFlush(dpy);
}

static int set(const char* s)
{
	XSetSelectionOwner(dpy, clipboard, win, CurrentTime);
	XSync(dpy, False);
	if (XGetSelectionOwner(dpy, clipboard) != win)
	{
		fprintf(stderr, "xclipt: could not own CLIPBOARD\n");
		return 1;
	}
	if (fork() != 0)
		_exit(0); /* the shell goes on; the child serves */
	for (;;)
	{
		XEvent ev;
		XNextEvent(dpy, &ev);
		if (ev.type == SelectionRequest)
			answer(&ev.xselectionrequest, s);
		else if (ev.type == SelectionClear)
			return 0;
	}
}

int main(int argc, char** argv)
{
	if (argc < 2 || (strcmp(argv[1], "get") && (strcmp(argv[1], "set") || argc != 3)))
	{
		fprintf(stderr, "usage: xclipt get [seconds] | xclipt set <text>\n");
		return 2;
	}
	if (!(dpy = XOpenDisplay(NULL)))
	{
		fprintf(stderr, "xclipt: no display\n");
		return 1;
	}
	win = XCreateSimpleWindow(dpy, DefaultRootWindow(dpy), 0, 0, 1, 1, 0, 0, 0);
	clipboard = XInternAtom(dpy, "CLIPBOARD", False);
	utf8 = XInternAtom(dpy, "UTF8_STRING", False);
	targets = XInternAtom(dpy, "TARGETS", False);
	text_atom = XInternAtom(dpy, "TEXT", False);
	prop = XInternAtom(dpy, "XCLIPT", False);
	if (!strcmp(argv[1], "set"))
		return set(argv[2]);
	return get(argc > 2 ? atoi(argv[2]) : 20);
}
