/* xfocus.c - wait for a window and give it the keyboard (W16-S03): waits
 * for a mapped top-level window whose WM_NAME or WM_CLASS is the argument,
 * then XSetInputFocus on it, as `xdotool search --sync ... windowfocus`
 * does on the host. Without a window manager TinyX's focus is PointerRoot,
 * so keys go to whatever is under the pointer: typed before a slow client
 * has mapped its window, they reach the root and are lost; xfocus's line
 * says when typing is safe. Under dwm (S04), which focuses windows itself,
 * -w only waits; -n N waits for the Nth such window, -t S for S seconds
 * (30). The name may also be the window's _NET_WM_NAME (W52-S06).
 * Prints "xfocus: <name>" ("xfocus: <name> #N" for N > 1), or
 * "xfocus: no window named <name>" and the windows there are (exit 1).
 * The time limit covers waiting for the server too, so a waiter may start
 * before startx (S06). -e (W32-S06, make gtk-bench) also prints
 * "xfocus: <name> up-ms N", the time from QTBENCH_T0 (stopwatch's exec,
 * CLOCK_MONOTONIC ns) to finding the window: a program's start-up.
 * Docs: docs/04-plan/waves/WAVE-16-x11-desktop.md. */
#include <X11/Xlib.h>
#include <X11/Xutil.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <unistd.h>
#include <time.h>

enum { TRY_NS = 100000000, TRIES_PER_S = 10, DEFAULT_S = 30 }; /* a look every 0.1 s */

/* named: w's WM_NAME (its raw bytes, whatever the encoding) or either half
 * of its WM_CLASS is name. The class needs no locale data: st's title goes
 * through Xutf8TextListToTextProperty, which fails without it on Burrow. */
/* net_named: w's _NET_WM_NAME (UTF-8) is name. W52-S06: Firefox writes a
 * title with an em dash into WM_NAME as COMPOUND_TEXT, escape sequences
 * around it, and the plain UTF-8 only here, as most toolkits now do. */
static int net_named(Display *d, Window w, const char *name) {
    Atom type, prop = XInternAtom(d, "_NET_WM_NAME", False);
    int format, match = 0;
    unsigned long n, left;
    unsigned char *v = NULL;
    if (XGetWindowProperty(d, w, prop, 0, 1024, False, AnyPropertyType, &type, &format, &n, &left, &v) == Success && v)
        match = format == 8 && n == strlen(name) && memcmp(v, name, n) == 0;
    if (v)
        XFree(v);
    return match;
}

static int named(Display *d, Window w, const char *name) {
    int match = 0;
    XTextProperty title = {0};
    if (XGetWMName(d, w, &title) && title.value)
        match = title.nitems == strlen(name) && memcmp(title.value, name, title.nitems) == 0;
    if (title.value)
        XFree(title.value);
    if (!match)
        match = net_named(d, w, name);
    XClassHint class = {0};
    if (!match && XGetClassHint(d, w, &class))
        match = (class.res_name && strcmp(class.res_name, name) == 0) ||
                (class.res_class && strcmp(class.res_class, name) == 0);
    if (class.res_name)
        XFree(class.res_name);
    if (class.res_class)
        XFree(class.res_class);
    return match;
}

/* gone: a window can be destroyed between XQueryTree and the questions about
 * it (W16-S05: a dmenu closing), and Xlib's default handler would exit on
 * that BadWindow. Such a window is simply not the one wanted. */
static int gone(Display *d, XErrorEvent *e) {
    (void)d;
    (void)e;
    return 0;
}

/* find returns the newest of the mapped windows named name once there are
 * at least count of them (stacking order: the last child is the newest). */
static Window find(Display *d, const char *name, int count) {
    Window root, parent, *kids = NULL, found = 0;
    unsigned int n = 0;
    int seen = 0;
    if (!XQueryTree(d, DefaultRootWindow(d), &root, &parent, &kids, &n))
        return 0;
    for (unsigned int i = 0; i < n; i++) {
        XWindowAttributes a;
        if (named(d, kids[i], name) && XGetWindowAttributes(d, kids[i], &a) && a.map_state == IsViewable) {
            found = kids[i];
            seen++;
        }
    }
    if (seen < count)
        found = 0;
    if (kids)
        XFree(kids);
    return found;
}

/* list prints the top-level windows there are, to show what was not matched. */
static void list(Display *d) {
    Window root, parent, *kids = NULL;
    unsigned int n = 0;
    XQueryTree(d, DefaultRootWindow(d), &root, &parent, &kids, &n);
    for (unsigned int i = 0; i < n; i++) {
        XTextProperty title = {0};
        XClassHint class = {0};
        XWindowAttributes a = {0};
        XGetWMName(d, kids[i], &title);
        XGetClassHint(d, kids[i], &class);
        XGetWindowAttributes(d, kids[i], &a);
        printf("xfocus: window 0x%lx map %d name \"%.*s\" class \"%s\" \"%s\"\n", kids[i], a.map_state,
               title.value ? (int)title.nitems : 0, title.value ? (char *)title.value : "",
               class.res_name ? class.res_name : "", class.res_class ? class.res_class : "");
    }
}

/* up_ms: milliseconds since QTBENCH_T0, or -1 without it. */
static double up_ms(void) {
    const char *t0 = getenv("QTBENCH_T0");
    struct timespec now;
    if (!t0)
        return -1;
    clock_gettime(CLOCK_MONOTONIC, &now);
    return ((double)now.tv_sec * 1e9 + now.tv_nsec - strtod(t0, NULL)) / 1e6;
}

int main(int argc, char **argv) {
    int wait_only = 0, count = 1, seconds = DEFAULT_S, elapsed = 0, opt;
    while ((opt = getopt(argc, argv, "wen:t:")) != -1) {
        if (opt == 'w')
            wait_only = 1;
        else if (opt == 'e')
            elapsed = 1;
        else if (opt == 'n')
            count = atoi(optarg);
        else if (opt == 't')
            seconds = atoi(optarg);
        else
            optind = argc + 1;
    }
    if (optind != argc - 1 || count < 1 || seconds < 1) {
        fprintf(stderr, "usage: xfocus [-w] [-e] [-n count] [-t seconds] <window name or class>\n");
        return 2;
    }
    const char *name = argv[optind];
    struct timespec pause = {0, TRY_NS};
    int i = 0;
    Display *d = NULL;
    for (; i < seconds * TRIES_PER_S && !(d = XOpenDisplay(NULL)); i++) /* the server may be starting (S06) */
        nanosleep(&pause, NULL);
    if (!d) {
        printf("xfocus: cannot open display\n");
        return 1;
    }
    XSetErrorHandler(gone);
    for (; i < seconds * TRIES_PER_S; i++) {
        Window w = find(d, name, count);
        if (w) {
            if (elapsed)
                printf("xfocus: %s up-ms %.0f\n", name, up_ms());
            if (!wait_only) {
                XSetInputFocus(d, w, RevertToPointerRoot, CurrentTime);
                XSync(d, False);
            }
            if (count > 1)
                printf("xfocus: %s #%d\n", name, count);
            else
                printf("xfocus: %s\n", name);
            return 0;
        }
        nanosleep(&pause, NULL);
    }
    printf("xfocus: no window named %s\n", name);
    list(d);
    return 1;
}
