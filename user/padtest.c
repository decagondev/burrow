/* padtest.c - gamepads through /dev/uinput, evdev and joydev (W40-S03).
 *
 *   padtest            make "Burrow test pad" (Xbox 360 ids, eleven
 *                      buttons, two sticks, two triggers, a hat), find its
 *                      event device and js device by name, check what
 *                      they report, send a button and a stick through
 *                      uinput and read them back from both, destroy it and
 *                      check both nodes are gone; prints "padtest: ok"
 *   padtest play [hold [delay [step...]]]
 *                      make the pad, wait delay seconds (default 3) for a
 *                      program to find it, take each step 0.6 s apart
 *                      (a b start back: a button pressed and released;
 *                      x+ x- x0 y+ y- y0: the left stick; hat+ hat0: the
 *                      hat right and back; wait: a second; by default A,
 *                      the stick right and back, the hat right and back),
 *                      print each, and keep the pad hold seconds (default
 *                      5) before destroying it (W40-S04: steps)
 *
 * Runs the same on the host's Linux as root (with the uinput module;
 * PADTEST_NO_JS=1 where the kernel has no joydev, as WSL's has none).
 * Must never leave a device behind: the last close destroys it too.
 * Docs: docs/04-plan/waves/WAVE-40-sdl-emulators.md (S03). */
#include <dirent.h>
#include <errno.h>
#include <fcntl.h>
#include <linux/input.h>
#include <linux/joystick.h>
#include <linux/uinput.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/ioctl.h>
#include <unistd.h>

#define NAME "Burrow test pad"

static const int buttons[] = { BTN_SOUTH, BTN_EAST, BTN_NORTH, BTN_WEST, BTN_TL, BTN_TR,
                               BTN_SELECT, BTN_START, BTN_MODE, BTN_THUMBL, BTN_THUMBR };
static const int sticks[] = { ABS_X, ABS_Y, ABS_RX, ABS_RY };

static void fail(const char *what)
{
    printf("padtest: FAIL %s (%s)\n", what, strerror(errno));
    exit(1);
}

static void axis(int fd, int code, int lo, int hi)
{
    struct uinput_abs_setup a;
    memset(&a, 0, sizeof a);
    a.code = code;
    a.absinfo.minimum = lo;
    a.absinfo.maximum = hi;
    if (ioctl(fd, UI_SET_ABSBIT, code) < 0 || ioctl(fd, UI_ABS_SETUP, &a) < 0)
        fail("UI_ABS_SETUP");
}

static int make_pad(void)
{
    int fd = open("/dev/uinput", O_WRONLY | O_NONBLOCK);
    if (fd < 0)
        fail("open /dev/uinput");
    ioctl(fd, UI_SET_EVBIT, EV_KEY);
    ioctl(fd, UI_SET_EVBIT, EV_ABS);
    for (size_t i = 0; i < sizeof buttons / sizeof buttons[0]; i++)
        if (ioctl(fd, UI_SET_KEYBIT, buttons[i]) < 0)
            fail("UI_SET_KEYBIT");
    for (size_t i = 0; i < 4; i++)
        axis(fd, sticks[i], -32768, 32767);
    axis(fd, ABS_Z, 0, 255);
    axis(fd, ABS_RZ, 0, 255);
    axis(fd, ABS_HAT0X, -1, 1);
    axis(fd, ABS_HAT0Y, -1, 1);
    struct uinput_setup s;
    memset(&s, 0, sizeof s);
    s.id.bustype = BUS_USB;
    s.id.vendor = 0x045e;
    s.id.product = 0x028e;
    s.id.version = 0x110;
    strcpy(s.name, NAME);
    if (ioctl(fd, UI_DEV_SETUP, &s) < 0 || ioctl(fd, UI_DEV_CREATE) < 0)
        fail("UI_DEV_CREATE");
    return fd;
}

static void emit(int fd, int type, int code, int value)
{
    struct input_event e;
    memset(&e, 0, sizeof e);
    e.type = type;
    e.code = code;
    e.value = value;
    if (write(fd, &e, sizeof e) != sizeof e)
        fail("write to uinput");
}

/* find opens the node in /dev/input starting with prefix whose name is NAME. */
static int find(const char *prefix, unsigned long name_req, char *path)
{
    DIR *d = opendir("/dev/input");
    struct dirent *e;
    int found = -1;
    while (d && (e = readdir(d)) && found < 0) {
        if (strncmp(e->d_name, prefix, strlen(prefix)) != 0)
            continue;
        snprintf(path, 300, "/dev/input/%s", e->d_name);
        int fd = open(path, O_RDONLY | O_NONBLOCK);
        char name[64] = "";
        if (fd >= 0 && ioctl(fd, name_req, name) >= 0 && strcmp(name, NAME) == 0)
            found = fd;
        else if (fd >= 0)
            close(fd);
    }
    if (d)
        closedir(d);
    return found;
}

static void check_evdev(int ev, int ui)
{
    struct input_id id;
    struct input_absinfo abs;
    unsigned long keys[KEY_MAX / (8 * sizeof(long)) + 1] = { 0 };
    if (ioctl(ev, EVIOCGID, &id) < 0 || id.vendor != 0x045e || id.product != 0x028e || id.bustype != BUS_USB)
        fail("EVIOCGID");
    if (ioctl(ev, EVIOCGBIT(EV_KEY, sizeof keys), keys) < 0 || !(keys[BTN_SOUTH / (8 * sizeof(long))] >> (BTN_SOUTH % (8 * sizeof(long))) & 1))
        fail("EVIOCGBIT has no BTN_SOUTH");
    if (ioctl(ev, EVIOCGABS(ABS_X), &abs) < 0 || abs.minimum != -32768 || abs.maximum != 32767)
        fail("EVIOCGABS(ABS_X)");
    emit(ui, EV_KEY, BTN_SOUTH, 1);
    emit(ui, EV_ABS, ABS_X, 32767);
    emit(ui, EV_SYN, SYN_REPORT, 0);
    struct input_event e[3];
    usleep(50000);
    if (read(ev, e, sizeof e) != sizeof e || e[0].code != BTN_SOUTH || e[0].value != 1 || e[1].code != ABS_X ||
        e[1].value != 32767 || e[2].type != EV_SYN)
        fail("events read back from evdev");
    printf("padtest: evdev ok\n");
}

static void check_js(int js, int ui)
{
    unsigned char axes = 0, nbuttons = 0;
    if (ioctl(js, JSIOCGAXES, &axes) < 0 || ioctl(js, JSIOCGBUTTONS, &nbuttons) < 0 || axes != 8 || nbuttons != 11)
        fail("JSIOCGAXES/JSIOCGBUTTONS");
    struct js_event j;
    int init = 0, south = -1;
    while (read(js, &j, sizeof j) == sizeof j) {
        if (j.type & JS_EVENT_INIT)
            init++;
        if (j.type == (JS_EVENT_BUTTON | JS_EVENT_INIT) && j.number == 0)
            south = j.value;
    }
    if (init != 19 || south != 1)
        fail("the INIT events (19, with A held)");
    emit(ui, EV_KEY, BTN_SOUTH, 0);
    emit(ui, EV_SYN, SYN_REPORT, 0);
    usleep(50000);
    if (read(js, &j, sizeof j) != sizeof j || j.type != JS_EVENT_BUTTON || j.number != 0 || j.value != 0)
        fail("a button read back from js");
    printf("padtest: js ok (%d axes, %d buttons)\n", axes, nbuttons);
}

/* One step of play: a button pressed and released, a stick or hat moved. */
struct step {
    const char *name;
    int type, code, value; /* value -1: a button pressed and released */
};

static const struct step steps[] = {
    { "a", EV_KEY, BTN_SOUTH, -1 },  { "b", EV_KEY, BTN_EAST, -1 },     { "start", EV_KEY, BTN_START, -1 },
    { "back", EV_KEY, BTN_SELECT, -1 }, { "x+", EV_ABS, ABS_X, 32767 }, { "x-", EV_ABS, ABS_X, -32768 },
    { "x0", EV_ABS, ABS_X, 0 },     { "y+", EV_ABS, ABS_Y, 32767 },     { "y-", EV_ABS, ABS_Y, -32768 },
    { "y0", EV_ABS, ABS_Y, 0 },     { "hat+", EV_ABS, ABS_HAT0X, 1 },   { "hat0", EV_ABS, ABS_HAT0X, 0 },
};

static void step(int ui, const char *name)
{
    for (size_t i = 0; i < sizeof steps / sizeof steps[0]; i++) {
        const struct step *s = &steps[i];
        if (strcmp(s->name, name) != 0)
            continue;
        emit(ui, s->type, s->code, s->value < 0 ? 1 : s->value);
        emit(ui, EV_SYN, SYN_REPORT, 0);
        if (s->value < 0) {
            usleep(150000);
            emit(ui, s->type, s->code, 0);
            emit(ui, EV_SYN, SYN_REPORT, 0);
        }
        printf("padtest: %s\n", name);
        return;
    }
    if (strcmp(name, "wait") == 0) {
        sleep(1);
        return;
    }
    printf("padtest: FAIL unknown step %s\n", name);
    exit(1);
}

/* play waits delay seconds, takes each step 0.6 s apart, then keeps the pad
 * hold seconds more. */
static void play(int ui, int hold, int delay, char **names, int n)
{
    static char *dflt[] = { "a", "x+", "x0", "hat+", "hat0" };
    if (n == 0) {
        names = dflt;
        n = 5;
    }
    printf("padtest: playing\n");
    sleep(delay);
    for (int i = 0; i < n; i++) {
        step(ui, names[i]);
        usleep(600000);
    }
    printf("padtest: played\n");
    sleep(hold);
}

int main(int argc, char **argv)
{
    setvbuf(stdout, NULL, _IONBF, 0);
    int ui = make_pad();
    if (argc > 1 && strcmp(argv[1], "play") == 0) {
        play(ui, argc > 2 ? atoi(argv[2]) : 5, argc > 3 ? atoi(argv[3]) : 3, argv + 4, argc > 4 ? argc - 4 : 0);
        ioctl(ui, UI_DEV_DESTROY);
        printf("padtest: gone\n");
        return 0;
    }
    usleep(200000); /* Linux makes the nodes asynchronously (udev) */
    char evpath[300], jspath[300];
    int ev = find("event", EVIOCGNAME(64), evpath), js = find("js", JSIOCGNAME(64), jspath);
    int no_js = getenv("PADTEST_NO_JS") != NULL; /* a host kernel without joydev (WSL's) */
    if (ev < 0 || (js < 0 && !no_js))
        fail("no event or js device named " NAME);
    printf("padtest: %s and %s\n", evpath, js < 0 ? "no js" : jspath);
    check_evdev(ev, ui);
    if (js >= 0)
        check_js(js, ui);
    ioctl(ui, UI_DEV_DESTROY);
    usleep(200000);
    if (access(evpath, F_OK) == 0 || (js >= 0 && access(jspath, F_OK) == 0))
        fail("a node stayed after UI_DEV_DESTROY");
    struct input_event e;
    if (read(ev, &e, sizeof e) >= 0 || errno != ENODEV)
        fail("a read of the destroyed device (want ENODEV)");
    printf("padtest: ok\n");
    return 0;
}
