/* xi2test.c - the X extensions toolkits expect, seen from a client
 * (W32-S01): XKB (its version and the keymap's symbols, which name the
 * layout), XInput 2 (its version and the devices Xorg made from xorg.conf),
 * then a window that takes key presses through XInput 2 and turns each into
 * a keysym through XKB, until q. Prints "xi2test: ..." lines for the smoke
 * (tests/smoke/keys/xi2.keys). Never grabs anything; it works on any X
 * server with both extensions (Xvfb on Linux, Xorg on Burrow).
 * Docs: docs/04-plan/waves/WAVE-32-gtk.md. */
#include <X11/XKBlib.h>
#include <X11/Xlib.h>
#include <X11/extensions/XInput2.h>
#include <X11/keysym.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

static Display *dpy;

static int check_xkb(void)
{
	int op, ev, err, major = XkbMajorVersion, minor = XkbMinorVersion;
	if (!XkbQueryExtension(dpy, &op, &ev, &err, &major, &minor)) {
		printf("xi2test: no XKB\n");
		return 0;
	}
	XkbDescPtr kb = XkbAllocKeyboard();
	char *symbols = NULL;
	if (kb && XkbGetNames(dpy, XkbSymbolsNameMask, kb) == Success && kb->names->symbols)
		symbols = XGetAtomName(dpy, kb->names->symbols);
	printf("xi2test: XKB %d.%d, symbols %s\n", major, minor, symbols ? symbols : "(none)");
	if (symbols)
		XFree(symbols);
	XkbFreeKeyboard(kb, 0, True);
	return 1;
}

static int check_xi2(int *opcode)
{
	int ev, err, major = 2, minor = 2;
	if (!XQueryExtension(dpy, "XInputExtension", opcode, &ev, &err) || XIQueryVersion(dpy, &major, &minor) != Success) {
		printf("xi2test: no XInput 2\n");
		return 0;
	}
	int n = 0;
	XIDeviceInfo *devs = XIQueryDevice(dpy, XIAllDevices, &n);
	printf("xi2test: XInput %d.%d, %d devices\n", major, minor, n);
	for (int i = 0; i < n; i++)
		if (devs[i].use == XISlaveKeyboard || devs[i].use == XISlavePointer)
			printf("xi2test: device %s\n", devs[i].name);
	XIFreeDeviceInfo(devs);
	return 1;
}

static Window open_window(void)
{
	int s = DefaultScreen(dpy);
	Window w = XCreateSimpleWindow(dpy, RootWindow(dpy, s), 40, 40, 300, 200, 1, BlackPixel(dpy, s), WhitePixel(dpy, s));
	unsigned char bits[XIMaskLen(XI_LASTEVENT)] = {0};
	XIEventMask mask = {XIAllMasterDevices, sizeof bits, bits};
	XISetMask(bits, XI_KeyPress);
	XISetMask(bits, XI_ButtonPress);
	XISetMask(bits, XI_ButtonRelease);
	XISelectEvents(dpy, w, &mask, 1);
	XSelectInput(dpy, w, ExposureMask);
	XMapWindow(dpy, w);
	return w;
}

int main(void)
{
	int opcode;
	if (!(dpy = XOpenDisplay(NULL))) {
		fprintf(stderr, "xi2test: cannot open display\n");
		return 1;
	}
	if (!check_xkb() | !check_xi2(&opcode))
		return 1;
	Window w = open_window();
	for (;;) {
		XEvent e;
		XNextEvent(dpy, &e);
		if (e.type == Expose && e.xexpose.count == 0) {
			XSetInputFocus(dpy, w, RevertToParent, CurrentTime);
			XWarpPointer(dpy, None, w, 0, 0, 0, 0, 150, 100); /* the smoke's click lands here */
			int lo, hi, per = 0; /* the core map before any key, as NetSurf reads it at start */
			XDisplayKeycodes(dpy, &lo, &hi);
			KeySym *core = XGetKeyboardMapping(dpy, (KeyCode)lo, hi - lo + 1, &per);
			if (core && per > 0 && 117 <= hi) {
				const char *s = XKeysymToString(core[(117 - lo) * per]);
				printf("xi2test: before keys, core %d..%d x%d, 117 %s\n", lo, hi, per, s ? s : "none");
			}
			if (core)
				XFree(core);
			printf("xi2test: window up\n");
			fflush(stdout);
			continue;
		}
		if (e.xcookie.type != GenericEvent || e.xcookie.extension != opcode || !XGetEventData(dpy, &e.xcookie))
			continue;
		XIDeviceEvent *d = e.xcookie.data;
		if (d->evtype == XI_ButtonPress)
			printf("xi2test: XI button %d\n", d->detail);
		if (d->evtype == XI_ButtonRelease)
			printf("xi2test: XI release %d\n", d->detail);
		if (d->evtype == XI_KeyPress) {
			KeySym k = XkbKeycodeToKeysym(dpy, (KeyCode)d->detail, 0, 0);
			const char *name = XKeysymToString(k);
			/* the core mapping too, all of it at once as xcb-keysyms (NetSurf's libnsfb) asks */
			int lo, hi, per = 0;
			XDisplayKeycodes(dpy, &lo, &hi);
			KeySym *core = XGetKeyboardMapping(dpy, (KeyCode)lo, hi - lo + 1, &per);
			const char *cname = core && per > 0 ? XKeysymToString(core[(d->detail - lo) * per]) : NULL;
			printf("xi2test: XI key %s (keycode %d, core %s)\n", name ? name : "?", d->detail, cname ? cname : "none");
			if (core)
				XFree(core);
			if (k == XK_q) {
				XFreeEventData(dpy, &e.xcookie);
				break;
			}
		}
		fflush(stdout);
		XFreeEventData(dpy, &e.xcookie);
	}
	printf("xi2test: ok\n");
	XCloseDisplay(dpy);
	return 0;
}
