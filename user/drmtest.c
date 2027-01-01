/* drmtest.c - /dev/dri from a program's side (W61-S03, ADR-0023), with the
 * kernel's own <drm/drm.h> and no library:
 *   drmtest            what each card is, and its screens
 *   drmtest flip N     N pictures, red and blue in turn, each shown whole
 *   drmtest share      two processes, one buffer: the second draws in it
 *                      through the render node, a fence says when
 *   drmtest hold       a green screen until it is killed
 *   drmtest resize     waits for the window to change, and fills it
 *   drmtest refuse     what a program that is not the master may not do
 * Every line begins "drmtest: "; a failure's has FAIL. Linux runs it too
 * (from a text console). Docs: docs/man/man4/dri.4. make drm-smoke. */
#include <drm/drm.h>
#include <drm/drm_fourcc.h>
#include <errno.h>
#include <fcntl.h>
#include <poll.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/ioctl.h>
#include <sys/mman.h>
#include <sys/socket.h>
#include <sys/wait.h>
#include <time.h>
#include <unistd.h>

enum { MODES_MAX = 64, RED = 0xC02020, BLUE = 0x2020C0, GREEN = 0x20A040, GOLD = 0xE0B020 };

struct screen {
    int fd;
    uint32_t connector, crtc;
    struct drm_mode_modeinfo mode;
};
struct picture {
    uint32_t fb, handle, width, height, pitch;
    uint64_t bytes;
    uint32_t *px;
};

static void die(const char *what) {
    printf("drmtest: FAIL %s: %s\n", what, strerror(errno));
    exit(1);
}
static void ask(int fd, unsigned long req, void *arg, const char *what) {
    if (ioctl(fd, req, arg) < 0) die(what);
}
static int card(void) {
    int fd = open("/dev/dri/card0", O_RDWR | O_CLOEXEC);
    if (fd < 0) die("/dev/dri/card0");
    return fd;
}
static int64_t now_ms(void) {
    struct timespec t;
    clock_gettime(CLOCK_MONOTONIC, &t);
    return t.tv_sec * 1000 + t.tv_nsec / 1000000;
}

/* find reads connector number i and its first mode; 0: there is none. */
static int find(int fd, unsigned i, struct screen *s, struct drm_mode_get_connector *c) {
    static struct drm_mode_modeinfo modes[MODES_MAX];
    uint32_t crtcs[16], connectors[16], encoders[16];
    struct drm_mode_card_res r = {.crtc_id_ptr = (uintptr_t)crtcs, .connector_id_ptr = (uintptr_t)connectors,
        .encoder_id_ptr = (uintptr_t)encoders, .count_crtcs = 16, .count_connectors = 16, .count_encoders = 16};
    ask(fd, DRM_IOCTL_MODE_GETRESOURCES, &r, "GETRESOURCES");
    if (i >= r.count_connectors) return 0;
    memset(c, 0, sizeof *c);
    c->connector_id = connectors[i];
    c->modes_ptr = (uintptr_t)modes;
    c->count_modes = MODES_MAX;
    ask(fd, DRM_IOCTL_MODE_GETCONNECTOR, c, "GETCONNECTOR");
    *s = (struct screen){fd, c->connector_id, crtcs[i], modes[0]};
    return 1;
}
static struct screen screen(int fd) {
    struct screen s;
    struct drm_mode_get_connector c;
    if (!find(fd, 0, &s, &c) || c.connection != 1 || c.count_modes == 0) die("no screen");
    return s;
}

static void fill(struct picture *p, uint32_t colour) {
    for (uint32_t y = 0; y < p->height; y++)
        for (uint32_t x = 0; x < p->width; x++) p->px[y * p->pitch / 4 + x] = colour;
}
static uint32_t *map(int fd, uint32_t handle, uint64_t bytes) {
    struct drm_mode_map_dumb m = {.handle = handle};
    ask(fd, DRM_IOCTL_MODE_MAP_DUMB, &m, "MAP_DUMB");
    void *px = mmap(0, bytes, PROT_READ | PROT_WRITE, MAP_SHARED, fd, (off_t)m.offset);
    if (px == MAP_FAILED) die("mmap");
    return px;
}
static struct picture picture(struct screen *s, uint32_t colour) {
    struct drm_mode_create_dumb d = {.width = s->mode.hdisplay, .height = s->mode.vdisplay, .bpp = 32};
    ask(s->fd, DRM_IOCTL_MODE_CREATE_DUMB, &d, "CREATE_DUMB");
    struct drm_mode_fb_cmd2 f = {.width = d.width, .height = d.height, .pixel_format = DRM_FORMAT_XRGB8888,
        .handles = {d.handle}, .pitches = {d.pitch}};
    ask(s->fd, DRM_IOCTL_MODE_ADDFB2, &f, "ADDFB2");
    struct picture p = {f.fb_id, d.handle, d.width, d.height, d.pitch, d.size, map(s->fd, d.handle, d.size)};
    fill(&p, colour);
    return p;
}
static void show(struct screen *s, struct picture *p) {
    struct drm_mode_crtc c = {.crtc_id = s->crtc, .fb_id = p->fb, .mode_valid = 1, .mode = s->mode,
        .set_connectors_ptr = (uintptr_t)&s->connector, .count_connectors = 1};
    ask(s->fd, DRM_IOCTL_MODE_SETCRTC, &c, "SETCRTC");
}

static void list(void) {
    for (int n = 0; n < 4; n++) {
        char path[32], name[32] = "";
        snprintf(path, sizeof path, "/dev/dri/card%d", n);
        int fd = open(path, O_RDWR);
        if (fd < 0) break;
        struct drm_version v = {.name = name, .name_len = sizeof name - 1};
        ask(fd, DRM_IOCTL_VERSION, &v, "VERSION");
        struct screen s;
        struct drm_mode_get_connector c;
        for (unsigned i = 0; find(fd, i, &s, &c); i++)
            printf("drmtest: card%d %s, connector %u %s, %u modes, %s\n", n, name, s.connector,
                   c.connection == 1 ? "connected" : "empty", c.count_modes, c.count_modes ? s.mode.name : "none");
        close(fd);
    }
}

/* flipped waits for the picture's event; its number. */
static uint32_t flipped(int fd, uint64_t want) {
    struct pollfd p = {.fd = fd, .events = POLLIN};
    if (poll(&p, 1, 5000) != 1) die("no event in 5 s");
    struct drm_event_vblank e;
    if (read(fd, &e, sizeof e) != sizeof e || e.base.type != DRM_EVENT_FLIP_COMPLETE || e.user_data != want) die("the event");
    return e.sequence;
}
static void flip(int count) {
    struct screen s = screen(card());
    struct picture p[2] = {picture(&s, RED), picture(&s, BLUE)};
    show(&s, &p[0]);
    printf("drmtest: flipping\n");
    fflush(stdout);
    uint32_t last = 0, late = 0;
    int64_t start = now_ms();
    for (int i = 1; i <= count; i++) {
        struct drm_mode_crtc_page_flip f = {.crtc_id = s.crtc, .fb_id = p[i & 1].fb, .flags = DRM_MODE_PAGE_FLIP_EVENT, .user_data = (uint64_t)i};
        ask(s.fd, DRM_IOCTL_MODE_PAGE_FLIP, &f, "PAGE_FLIP");
        uint32_t seq = flipped(s.fd, (uint64_t)i);
        if (i > 1 && seq <= last) { errno = ERANGE; die("the picture's number"); }
        if (i > 1) late += seq - last - 1;
        last = seq;
    }
    int64_t took = now_ms() - start;
    printf("drmtest: %d pictures in %lld ms, %u missed: ok\n", count, (long long)took, late);
}

static void send_fds(int sock, int *fds, int n) {
    char b = 0, c[CMSG_SPACE(2 * sizeof(int))] = {0};
    struct iovec v = {&b, 1};
    struct msghdr m = {.msg_iov = &v, .msg_iovlen = 1, .msg_control = c, .msg_controllen = CMSG_SPACE((size_t)n * sizeof(int))};
    struct cmsghdr *h = CMSG_FIRSTHDR(&m);
    h->cmsg_level = SOL_SOCKET, h->cmsg_type = SCM_RIGHTS, h->cmsg_len = CMSG_LEN((size_t)n * sizeof(int));
    memcpy(CMSG_DATA(h), fds, (size_t)n * sizeof(int));
    if (sendmsg(sock, &m, 0) != 1) die("sendmsg");
}
static void get_fds(int sock, int *fds, int n) {
    char b, c[CMSG_SPACE(2 * sizeof(int))];
    struct iovec v = {&b, 1};
    struct msghdr m = {.msg_iov = &v, .msg_iovlen = 1, .msg_control = c, .msg_controllen = sizeof c};
    if (recvmsg(sock, &m, 0) != 1 || !CMSG_FIRSTHDR(&m)) die("recvmsg");
    memcpy(fds, CMSG_DATA(CMSG_FIRSTHDR(&m)), (size_t)n * sizeof(int));
}

/* painter is the second process: it has only what the socket brings. */
static int painter(int sock, struct picture p) {
    int fds[2], fd = open("/dev/dri/renderD128", O_RDWR | O_CLOEXEC);
    if (fd < 0) fd = card(); /* a card with nothing to draw with has no render node */
    get_fds(sock, fds, 2);
    off_t bytes = lseek(fds[0], 0, SEEK_END);
    if (bytes != (off_t)p.bytes) die("the buffer's size");
    p.px = mmap(0, p.bytes, PROT_READ | PROT_WRITE, MAP_SHARED, fds[0], 0);
    if (p.px == MAP_FAILED) die("mmap of the descriptor");
    struct drm_syncobj_handle h = {.fd = fds[1]};
    ask(fd, DRM_IOCTL_SYNCOBJ_FD_TO_HANDLE, &h, "FD_TO_HANDLE");
    usleep(100000); /* the other waits for a fence that is not there yet */
    fill(&p, GOLD);
    struct drm_syncobj_array a = {.handles = (uintptr_t)&h.handle, .count_handles = 1};
    ask(fd, DRM_IOCTL_SYNCOBJ_SIGNAL, &a, "SIGNAL");
    return 0;
}
static void share(void) {
    int pair[2], fds[2], status;
    struct screen s = screen(card());
    struct picture p = picture(&s, RED);
    if (socketpair(AF_UNIX, SOCK_STREAM, 0, pair)) die("socketpair");
    pid_t pid = fork();
    if (pid == 0) {
        munmap(p.px, p.bytes);
        close(s.fd);
        _exit(painter(pair[1], p));
    }
    struct drm_prime_handle b = {.handle = p.handle, .flags = DRM_CLOEXEC | DRM_RDWR};
    ask(s.fd, DRM_IOCTL_PRIME_HANDLE_TO_FD, &b, "HANDLE_TO_FD");
    struct drm_syncobj_create c = {0};
    ask(s.fd, DRM_IOCTL_SYNCOBJ_CREATE, &c, "SYNCOBJ_CREATE");
    struct drm_syncobj_handle h = {.handle = c.handle};
    ask(s.fd, DRM_IOCTL_SYNCOBJ_HANDLE_TO_FD, &h, "SYNCOBJ_HANDLE_TO_FD");
    fds[0] = b.fd, fds[1] = h.fd;
    send_fds(pair[0], fds, 2);
    struct drm_syncobj_wait w = {.handles = (uintptr_t)&c.handle, .count_handles = 1, .timeout_nsec = (now_ms() + 5000) * 1000000,
        .flags = DRM_SYNCOBJ_WAIT_FLAGS_WAIT_FOR_SUBMIT};
    ask(s.fd, DRM_IOCTL_SYNCOBJ_WAIT, &w, "SYNCOBJ_WAIT");
    if (p.px[0] != GOLD || p.px[(p.height - 1) * p.pitch / 4 + p.width - 1] != GOLD) { errno = EIO; die("what the other drew"); }
    if (waitpid(pid, &status, 0) != pid || status) die("the other process");
    show(&s, &p);
    printf("drmtest: shared %llu bytes between two processes: ok\n", (unsigned long long)p.bytes);
    fflush(stdout);
    sleep(3);
}

static void hold(void) {
    struct screen s = screen(card());
    struct picture p = picture(&s, GREEN);
    show(&s, &p);
    printf("drmtest: holding\n");
    fflush(stdout);
    for (;;) pause();
}

static void resize(void) {
    struct screen was = screen(card()), s = was;
    printf("drmtest: %s, waiting\n", was.mode.name);
    fflush(stdout);
    for (int i = 0; !strcmp(s.mode.name, was.mode.name); i++) {
        if (i == 300) { errno = ETIMEDOUT; die("the window stays"); }
        usleep(100000);
        s = screen(was.fd);
    }
    struct picture p = picture(&s, GOLD);
    show(&s, &p);
    printf("drmtest: now %s: ok\n", s.mode.name);
    fflush(stdout);
    sleep(3);
}

/* no expects request req to fail with want. */
static void no(int fd, unsigned long req, void *arg, int want, const char *what) {
    errno = 0;
    if (ioctl(fd, req, arg) != -1 || errno != want) die(what);
}
static void refuse(void) {
    struct screen s = screen(card()); /* the master */
    struct picture p = picture(&s, RED);
    int other = card();
    struct drm_mode_crtc c = {.crtc_id = s.crtc};
    no(other, DRM_IOCTL_MODE_SETCRTC, &c, EACCES, "SETCRTC by another");
    struct drm_gem_open g = {.name = 1};
    no(other, DRM_IOCTL_GEM_OPEN, &g, EACCES, "GEM_OPEN by a stranger");
    struct drm_mode_map_dumb m = {.handle = p.handle};
    no(other, DRM_IOCTL_MODE_MAP_DUMB, &m, ENOENT, "another's buffer");
    ask(s.fd, DRM_IOCTL_MODE_MAP_DUMB, &m, "MAP_DUMB");
    if (mmap(0, 4096, PROT_READ, MAP_SHARED, other, (off_t)m.offset) != MAP_FAILED || errno != EACCES) die("another's mapping");
    struct drm_mode_fb_cmd2 f = {.width = p.width, .height = p.height + 1, .pixel_format = DRM_FORMAT_XRGB8888,
        .handles = {p.handle}, .pitches = {p.pitch * 2}};
    no(s.fd, DRM_IOCTL_MODE_ADDFB2, &f, EINVAL, "a picture past its buffer");
    no(s.fd, DRM_IOCTL_VERSION, (void *)8, EFAULT, "a bad address");
    printf("drmtest: refused: ok\n");
}

int main(int argc, char **argv) {
    const char *what = argc > 1 ? argv[1] : "list";
    if (!strcmp(what, "flip")) flip(argc > 2 ? atoi(argv[2]) : 60);
    else if (!strcmp(what, "share")) share();
    else if (!strcmp(what, "hold")) hold();
    else if (!strcmp(what, "resize")) resize();
    else if (!strcmp(what, "refuse")) refuse();
    else list();
    return 0;
}
