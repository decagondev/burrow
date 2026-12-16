/* xshot.c - screenshots for Burrow's desktop (W50-S03): the whole screen,
 * the focused window (-w) or a region dragged with the pointer (-s; Esc
 * cancels), written as an RGB PNG to a file or stdout, or (-c) put on the
 * CLIPBOARD as image/png, served by a child in the background until
 * another program takes the selection, as xclip does. dwm runs it on Print
 * and Shift+Print (user/x11/dwm-config.h). The PNG is encoded here with
 * zlib (filter 0 rows, one IDAT), so it needs nothing but Xlib and zlib.
 * Never writes anywhere but the named file or stdout.
 * Docs: docs/04-plan/waves/WAVE-50-everyday-basics.md (S03), DESKTOP.md.
 *
 * Usage: xshot [-w | -s] [-c | file.png]   (no file: stdout) */
#include <X11/Xlib.h>
#include <X11/Xatom.h>
#include <X11/Xutil.h>
#include <X11/keysym.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <unistd.h>
#include <zlib.h>

static void die(const char *m) { fprintf(stderr, "xshot: %s\n", m); exit(1); }

static void put32(unsigned char *p, uint32_t v) {
	p[0] = v >> 24; p[1] = v >> 16; p[2] = v >> 8; p[3] = v;
}

/* chunk appends one PNG chunk to buf (grown as needed). */
static void chunk(unsigned char **buf, size_t *len, const char *type, const unsigned char *data, uint32_t n) {
	*buf = realloc(*buf, *len + n + 12);
	if (!*buf) die("out of memory");
	unsigned char *p = *buf + *len;
	put32(p, n);
	memcpy(p + 4, type, 4);
	if (n) memcpy(p + 8, data, n);
	put32(p + 8 + n, crc32(crc32(0, NULL, 0), p + 4, n + 4));
	*len += n + 12;
}

static int shift_of(unsigned long mask) {
	int s = 0;
	while (mask && !(mask & 1)) { mask >>= 1; s++; }
	return s;
}

/* png encodes the image as an 8-bit RGB PNG in a new buffer. */
static unsigned char *png(XImage *im, size_t *len) {
	int w = im->width, h = im->height;
	size_t raw_len = (size_t)(w * 3 + 1) * h;
	unsigned char *raw = malloc(raw_len), *p = raw;
	if (!raw) die("out of memory");
	int rs = shift_of(im->red_mask), gs = shift_of(im->green_mask), bs = shift_of(im->blue_mask);
	unsigned long rm = im->red_mask >> rs, gm = im->green_mask >> gs, bm = im->blue_mask >> bs;
	for (int y = 0; y < h; y++) {
		*p++ = 0; /* filter: none */
		for (int x = 0; x < w; x++) {
			unsigned long px = XGetPixel(im, x, y);
			*p++ = ((px >> rs) & rm) * 255 / rm;
			*p++ = ((px >> gs) & gm) * 255 / gm;
			*p++ = ((px >> bs) & bm) * 255 / bm;
		}
	}
	uLongf zlen = compressBound(raw_len);
	unsigned char *z = malloc(zlen);
	if (!z || compress2(z, &zlen, raw, raw_len, 6) != Z_OK) die("compress failed");
	free(raw);
	unsigned char *buf = malloc(8), ihdr[13];
	memcpy(buf, "\x89PNG\r\n\x1a\n", 8);
	*len = 8;
	put32(ihdr, w); put32(ihdr + 4, h);
	ihdr[8] = 8; ihdr[9] = 2; ihdr[10] = ihdr[11] = ihdr[12] = 0; /* 8-bit RGB */
	chunk(&buf, len, "IHDR", ihdr, 13);
	chunk(&buf, len, "IDAT", z, zlen);
	chunk(&buf, len, "IEND", NULL, 0);
	free(z);
	return buf;
}

/* focused is the top-level window holding the input focus, as on screen. */
static void focused(Display *d, Window root, int *x, int *y, int *w, int *h) {
	Window f, r, parent, *kids;
	unsigned int n, bw, depth;
	int rev;
	XGetInputFocus(d, &f, &rev);
	if (f == None || f == PointerRoot) die("no window has the focus");
	for (;;) { /* climb to the root's child */
		if (!XQueryTree(d, f, &r, &parent, &kids, &n)) die("the focused window went away");
		if (kids) XFree(kids);
		if (parent == root || parent == None) break;
		f = parent;
	}
	unsigned int uw, uh;
	XGetGeometry(d, f, &r, x, y, &uw, &uh, &bw, &depth);
	*w = uw + 2 * bw; *h = uh + 2 * bw;
}

/* region lets the user drag a rectangle with button 1; Esc cancels. */
static void region(Display *d, Window root, int *x, int *y, int *w, int *h) {
	Cursor c = XCreateFontCursor(d, 34 /* XC_crosshair */);
	if (XGrabPointer(d, root, False, ButtonPressMask | ButtonReleaseMask | PointerMotionMask,
	                 GrabModeAsync, GrabModeAsync, None, c, CurrentTime) != GrabSuccess)
		die("cannot grab the pointer");
	XGrabKeyboard(d, root, False, GrabModeAsync, GrabModeAsync, CurrentTime);
	XGCValues v = { .function = GXxor, .foreground = 0xFFFFFF, .subwindow_mode = IncludeInferiors, .line_width = 1 };
	GC gc = XCreateGC(d, root, GCFunction | GCForeground | GCSubwindowMode | GCLineWidth, &v);
	int down = 0, x0 = 0, y0 = 0, x1 = 0, y1 = 0, drawn = 0;
	for (;;) {
		XEvent e;
		XNextEvent(d, &e);
		if (e.type == KeyPress && XLookupKeysym(&e.xkey, 0) == XK_Escape) die("cancelled");
		if (e.type == ButtonPress && e.xbutton.button == 1) {
			down = 1; x0 = x1 = e.xbutton.x_root; y0 = y1 = e.xbutton.y_root;
		} else if (down && (e.type == MotionNotify || e.type == ButtonRelease)) {
			int nx = e.type == MotionNotify ? e.xmotion.x_root : e.xbutton.x_root;
			int ny = e.type == MotionNotify ? e.xmotion.y_root : e.xbutton.y_root;
			#define BOX() XDrawRectangle(d, root, gc, x0 < x1 ? x0 : x1, y0 < y1 ? y0 : y1, abs(x1 - x0), abs(y1 - y0))
			if (drawn) BOX(); /* xor: erase the old box */
			x1 = nx; y1 = ny;
			if (e.type == ButtonRelease) break;
			BOX(); drawn = 1;
			XFlush(d);
		}
	}
	XUngrabPointer(d, CurrentTime);
	XUngrabKeyboard(d, CurrentTime);
	XFreeGC(d, gc);
	XSync(d, False);
	*x = x0 < x1 ? x0 : x1; *y = y0 < y1 ? y0 : y1;
	*w = abs(x1 - x0) + 1; *h = abs(y1 - y0) + 1;
}

/* serve owns CLIPBOARD and answers TARGETS and image/png until another
 * program takes it. Runs in a child; the parent returns at once. */
static void serve(Display *d, Window root, const unsigned char *data, size_t len) {
	if (fork()) exit(0);
	setsid();
	Window w = XCreateSimpleWindow(d, root, 0, 0, 1, 1, 0, 0, 0);
	Atom clip = XInternAtom(d, "CLIPBOARD", False), targets = XInternAtom(d, "TARGETS", False);
	Atom pngt = XInternAtom(d, "image/png", False);
	XSetSelectionOwner(d, clip, w, CurrentTime);
	if (XGetSelectionOwner(d, clip) != w) die("cannot own the clipboard");
	for (;;) {
		XEvent e;
		XNextEvent(d, &e);
		if (e.type == SelectionClear) exit(0);
		if (e.type != SelectionRequest) continue;
		XSelectionRequestEvent *r = &e.xselectionrequest;
		XSelectionEvent ev = { .type = SelectionNotify, .requestor = r->requestor, .selection = r->selection,
		                       .target = r->target, .property = r->property, .time = r->time };
		if (r->property == None) ev.property = r->target;
		if (r->target == targets) {
			Atom list[] = { targets, pngt };
			XChangeProperty(d, r->requestor, ev.property, XA_ATOM, 32, PropModeReplace, (unsigned char *)list, 2);
		} else if (r->target == pngt) {
			XChangeProperty(d, r->requestor, ev.property, pngt, 8, PropModeReplace, data, (int)len);
		} else {
			ev.property = None;
		}
		XSendEvent(d, r->requestor, False, 0, (XEvent *)&ev);
		XFlush(d);
	}
}

int main(int argc, char **argv) {
	int mode = 0, clip = 0, opt; /* mode: 0 screen, 'w' window, 's' region */
	while ((opt = getopt(argc, argv, "wsc")) != -1) {
		if (opt == 'c') clip = 1;
		else if (opt == 'w' || opt == 's') mode = opt;
		else die("usage: xshot [-w | -s] [-c | file.png]");
	}
	const char *file = optind < argc ? argv[optind] : NULL;
	Display *d = XOpenDisplay(NULL);
	if (!d) die("cannot open the display");
	Window root = DefaultRootWindow(d);
	XWindowAttributes ra;
	XGetWindowAttributes(d, root, &ra);
	int x = 0, y = 0, w = ra.width, h = ra.height;
	if (mode == 'w') focused(d, root, &x, &y, &w, &h);
	if (mode == 's') region(d, root, &x, &y, &w, &h);
	if (x < 0) { w += x; x = 0; }
	if (y < 0) { h += y; y = 0; }
	if (x + w > ra.width) w = ra.width - x;
	if (y + h > ra.height) h = ra.height - y;
	if (w <= 0 || h <= 0) die("nothing to take");
	XImage *im = XGetImage(d, root, x, y, w, h, AllPlanes, ZPixmap);
	if (!im) die("cannot read the screen");
	size_t len;
	unsigned char *buf = png(im, &len);
	XDestroyImage(im);
	if (clip) serve(d, root, buf, len);
	FILE *f = file ? fopen(file, "wb") : stdout;
	if (!f || fwrite(buf, 1, len, f) != len || (file && fclose(f) != 0)) die("cannot write the PNG");
	if (file) fprintf(stderr, "xshot: %dx%d to %s\n", w, h, file);
	return 0;
}
