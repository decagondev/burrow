/* gltest.c - OpenGL ES straight on a graphics card, without X (W61-S04):
 * a shaded, chequered ring behind a pane of coloured glass, drawn by Mesa
 * into buffers of the card's (GBM) and shown by page flips.
 *   gltest show [S]     one fixed picture, for S seconds (3)
 *   gltest spin N       N pictures of the ring turning, and how fast
 *   gltest file PATH    the fixed picture, 512 x 512, drawn on the render
 *                       node with no screen, as a PPM
 *   gltest rate S [W H] such pictures for S seconds, how many a second
 *   gltest same A B     how far two such files are apart
 * The first line says who draws. GBM_ALWAYS_SOFTWARE=1 has the CPU do it.
 * Built by scripts/mesa-gpu.sh; make gl-smoke. Docs: ADR-0023, dri(4). */
#include <EGL/egl.h>
#include <EGL/eglext.h>
#include <GLES2/gl2.h>
#include <errno.h>
#include <fcntl.h>
#include <gbm.h>
#include <math.h>
#include <stdint.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <time.h>
#include <unistd.h>
#include <xf86drm.h>
#include <xf86drmMode.h>

enum { FILE_SIDE = 512 };

static EGLDisplay display;
static EGLContext context;
static EGLConfig config;

static void die(const char *what) {
    printf("gltest: FAIL %s: %s (EGL %#x)\n", what, strerror(errno), eglGetError());
    exit(1);
}
static double now(void) {
    struct timespec t;
    clock_gettime(CLOCK_MONOTONIC, &t);
    return (double)t.tv_sec + (double)t.tv_nsec / 1e9;
}

#include "gltest-scene.h"

/* start makes a context on dev whose pictures look as the screen wants. */
static void start(struct gbm_device *dev, EGLint surfaces) {
    EGLint want[] = {EGL_SURFACE_TYPE, surfaces, EGL_RED_SIZE, 8, EGL_GREEN_SIZE, 8, EGL_BLUE_SIZE, 8, EGL_DEPTH_SIZE, 16,
        EGL_RENDERABLE_TYPE, EGL_OPENGL_ES2_BIT, EGL_NONE};
    EGLint version[] = {EGL_CONTEXT_CLIENT_VERSION, 2, EGL_NONE}, n, id;
    EGLConfig all[64];
    display = eglGetPlatformDisplay(EGL_PLATFORM_GBM_KHR, dev, NULL);
    if (!eglInitialize(display, NULL, NULL)) die("eglInitialize");
    eglBindAPI(EGL_OPENGL_ES_API);
    if (!eglChooseConfig(display, want, all, 64, &n) || n == 0) die("eglChooseConfig");
    config = all[0];
    for (int i = 0; i < n; i++)
        if (eglGetConfigAttrib(display, all[i], EGL_NATIVE_VISUAL_ID, &id) && id == GBM_FORMAT_XRGB8888) config = all[i];
    context = eglCreateContext(display, config, EGL_NO_CONTEXT, version);
    if (context == EGL_NO_CONTEXT) die("eglCreateContext");
}
static void who(void) {
    printf("gltest: %s, %s\n", (const char *)glGetString(GL_RENDERER), (const char *)glGetString(GL_VERSION));
    fflush(stdout);
}

/* The screen: a mode, and the framebuffer of each buffer once it is made. */
static int fd;
static uint32_t crtc, connector;
static drmModeModeInfo mode;
static struct gbm_surface *surface;
static struct gbm_bo *shown;

static void screen(void) {
    drmModeRes *r = drmModeGetResources(fd);
    drmModeConnector *c = r && r->count_connectors ? drmModeGetConnector(fd, r->connectors[0]) : NULL;
    if (!c || c->connection != DRM_MODE_CONNECTED || !c->count_modes) die("no screen");
    mode = c->modes[0], crtc = r->crtcs[0], connector = c->connector_id;
}
static uint32_t framebuffer(struct gbm_bo *bo) {
    uint32_t id = (uint32_t)(uintptr_t)gbm_bo_get_user_data(bo);
    uint32_t handles[4] = {gbm_bo_get_handle(bo).u32}, strides[4] = {gbm_bo_get_stride(bo)}, offsets[4] = {0};
    if (id) return id;
    if (drmModeAddFB2(fd, gbm_bo_get_width(bo), gbm_bo_get_height(bo), gbm_bo_get_format(bo), handles, strides, offsets, &id, 0)) die("AddFB2");
    gbm_bo_set_user_data(bo, (void *)(uintptr_t)id, NULL);
    return id;
}
static void flipped(int f, unsigned seq, unsigned s, unsigned us, void *data) {
    (void)f, (void)seq, (void)s, (void)us;
    *(int *)data = 0;
}
static void present(EGLSurface s) {
    if (!eglSwapBuffers(display, s)) die("eglSwapBuffers");
    struct gbm_bo *bo = gbm_surface_lock_front_buffer(surface);
    if (!bo) die("lock_front_buffer");
    if (!shown) {
        if (drmModeSetCrtc(fd, crtc, framebuffer(bo), 0, 0, &connector, 1, &mode)) die("SetCrtc");
    } else {
        int waiting = 1;
        drmEventContext e = {.version = 2, .page_flip_handler = flipped};
        if (drmModePageFlip(fd, crtc, framebuffer(bo), DRM_MODE_PAGE_FLIP_EVENT, &waiting)) die("PageFlip");
        while (waiting)
            if (drmHandleEvent(fd, &e)) die("the event");
        gbm_surface_release_buffer(surface, shown);
    }
    shown = bo;
}
static EGLSurface window(void) {
    fd = open("/dev/dri/card0", O_RDWR | O_CLOEXEC);
    if (fd < 0) die("/dev/dri/card0");
    screen();
    struct gbm_device *dev = gbm_create_device(fd);
    if (!dev) die("gbm_create_device");
    start(dev, EGL_WINDOW_BIT);
    surface = gbm_surface_create(dev, mode.hdisplay, mode.vdisplay, GBM_FORMAT_XRGB8888, GBM_BO_USE_SCANOUT | GBM_BO_USE_RENDERING);
    EGLSurface s = surface ? eglCreatePlatformWindowSurface(display, config, surface, NULL) : EGL_NO_SURFACE;
    if (s == EGL_NO_SURFACE) die("a window surface");
    eglMakeCurrent(display, s, s, context);
    who();
    scene();
    return s;
}

static void spin(int n) {
    EGLSurface s = window();
    present(s);
    double start = now();
    for (int i = 0; i < n; i++) {
        draw(mode.hdisplay, mode.vdisplay, (float)i * 0.03f);
        present(s);
    }
    double took = now() - start;
    printf("gltest: %d pictures of %dx%d in %.2f s, %.0f a second: ok\n", n, mode.hdisplay, mode.vdisplay, took, n / took);
}
static void show(int seconds) {
    EGLSurface s = window();
    draw(mode.hdisplay, mode.vdisplay, 0.6f);
    present(s);
    printf("gltest: shown: ok\n");
    fflush(stdout);
    sleep((unsigned)seconds);
}
/* offscreen: a picture of w x h to draw in, on the first card that draws. */
static void offscreen(int w, int h) {
    GLuint f, b[2];
    char node[32];
    for (int i = fd = -1; fd < 0 && ++i < 8;) {
        snprintf(node, sizeof node, "/dev/dri/renderD%d", 128 + i);
        fd = open(node, O_RDWR | O_CLOEXEC);
    }
    if (fd < 0) fd = open("/dev/dri/card0", O_RDWR | O_CLOEXEC);
    struct gbm_device *dev = fd < 0 ? NULL : gbm_create_device(fd);
    if (!dev) die("no card");
    start(dev, EGL_WINDOW_BIT);
    if (!eglMakeCurrent(display, EGL_NO_SURFACE, EGL_NO_SURFACE, context)) die("eglMakeCurrent");
    who();
    scene();
    glGenFramebuffers(1, &f);
    glBindFramebuffer(GL_FRAMEBUFFER, f);
    glGenRenderbuffers(2, b);
    glBindRenderbuffer(GL_RENDERBUFFER, b[0]);
    glRenderbufferStorage(GL_RENDERBUFFER, 0x8058 /* GL_RGBA8_OES */, w, h);
    glFramebufferRenderbuffer(GL_FRAMEBUFFER, GL_COLOR_ATTACHMENT0, GL_RENDERBUFFER, b[0]);
    glBindRenderbuffer(GL_RENDERBUFFER, b[1]);
    glRenderbufferStorage(GL_RENDERBUFFER, GL_DEPTH_COMPONENT16, w, h);
    glFramebufferRenderbuffer(GL_FRAMEBUFFER, GL_DEPTH_ATTACHMENT, GL_RENDERBUFFER, b[1]);
    if (glCheckFramebufferStatus(GL_FRAMEBUFFER) != GL_FRAMEBUFFER_COMPLETE) die("the framebuffer");
}

/* rate: how many pictures a second, for so many seconds. Each
   is waited for, as a program that shows them would. */
static void rate(int seconds, int w, int h) {
    int n = 0;
    offscreen(w, h);
    draw(w, h, 0);
    glFinish();
    double begin = now(), took;
    do {
        draw(w, h, (float)++n * 0.03f);
        glFinish();
    } while ((took = now() - begin) < seconds);
    if (glGetError() != GL_NO_ERROR) die("drawing");
    printf("gltest: %d pictures of %dx%d in %.1f s, %.0f a second: ok\n", n, w, h, took, n / took);
}

static void file(const char *path) {
    static unsigned char px[FILE_SIDE * FILE_SIDE * 4];
    offscreen(FILE_SIDE, FILE_SIDE);
    draw(FILE_SIDE, FILE_SIDE, 0.6f);
    glReadPixels(0, 0, FILE_SIDE, FILE_SIDE, GL_RGBA, GL_UNSIGNED_BYTE, px);
    FILE *out = fopen(path, "w");
    if (!out) die(path);
    fprintf(out, "P6\n%d %d\n255\n", FILE_SIDE, FILE_SIDE);
    for (int y = FILE_SIDE - 1; y >= 0; y--)
        for (int x = 0; x < FILE_SIDE; x++) fwrite(px + (y * FILE_SIDE + x) * 4, 1, 3, out);
    if (fclose(out)) die(path);
    printf("gltest: %s: ok\n", path);
}

/* same: two renderers round differently, and place an edge a pixel apart. */
static void same(const char *a, const char *b) {
    FILE *f[2] = {fopen(a, "r"), fopen(b, "r")};
    long sum = 0, far = 0, n = 0;
    int p, q;
    if (!f[0] || !f[1]) die("the files");
    while ((p = fgetc(f[0])) != EOF && (q = fgetc(f[1])) != EOF) sum += abs(p - q), far += abs(p - q) > 24, n++;
    printf("gltest: %.2f apart on average, %.2f %% far: %s\n", (double)sum / (double)n, 100.0 * (double)far / (double)n,
           n > FILE_SIDE * FILE_SIDE * 3 && sum < n && far < n / 50 ? "ok" : "FAIL");
}

int main(int argc, char **argv) {
    const char *what = argc > 1 ? argv[1] : "show";
    if (!strcmp(what, "spin")) spin(argc > 2 ? atoi(argv[2]) : 300);
    else if (!strcmp(what, "rate")) rate(argc > 2 ? atoi(argv[2]) : 5, argc > 4 ? atoi(argv[3]) : 1920, argc > 4 ? atoi(argv[4]) : 1080);
    else if (!strcmp(what, "file") && argc > 2) file(argv[2]);
    else if (!strcmp(what, "same") && argc > 3) same(argv[2], argv[3]);
    else show(argc > 2 ? atoi(argv[2]) : 3);
    return 0;
}
