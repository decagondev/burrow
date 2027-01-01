/* gltest.c - OpenGL ES straight on a graphics card, without X (W61-S04):
 * a shaded, chequered ring behind a pane of coloured glass, drawn by Mesa
 * into buffers of the card's (GBM) and shown by page flips.
 *   gltest show [S]     one fixed picture, for S seconds (3)
 *   gltest spin N       N pictures of the ring turning, and how fast
 *   gltest file PATH    the fixed picture, 512 x 512, drawn on the render
 *                       node with no screen, as a PPM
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

enum { AROUND = 96, ACROSS = 48, FILE_SIDE = 512 };

static EGLDisplay display;
static EGLContext context;
static EGLConfig config;
static GLuint program, mesh, pane;
static GLint uTurn, uGlass, uAspect;

static void die(const char *what) {
    printf("gltest: FAIL %s: %s (EGL %#x)\n", what, strerror(errno), eglGetError());
    exit(1);
}
static double now(void) {
    struct timespec t;
    clock_gettime(CLOCK_MONOTONIC, &t);
    return (double)t.tv_sec + (double)t.tv_nsec / 1e9;
}

static const char *VERTEX =
    "attribute vec3 at; attribute vec3 out_; attribute vec2 uv; uniform float turn; uniform float aspect; uniform mediump float glass;\n"
    "varying vec3 n; varying vec2 t;\n"
    "void main() {\n"
    "  float c = cos(turn), s = sin(turn), d = 0.8, e = 0.6;\n"
    "  mat3 y = mat3(c, 0., -s, 0., 1., 0., s, 0., c), x = mat3(1., 0., 0., 0., d, e, 0., -e, d);\n"
    "  vec3 p = glass > 0.5 ? at : x * (y * at);\n"
    "  n = x * (y * out_); t = uv;\n"
    "  gl_Position = vec4(p.x * aspect, p.y, p.z * 0.4, 1.0 - p.z * 0.25);\n"
    "}\n";
static const char *FRAGMENT =
    "precision mediump float; varying vec3 n; varying vec2 t; uniform float glass;\n"
    "void main() {\n"
    "  if (glass > 0.5) { gl_FragColor = vec4(0.1, 0.5, 0.9, 0.45); return; }\n"
    "  float light = 0.25 + 0.75 * max(0.0, dot(normalize(n), vec3(0.4, 0.6, -0.69)));\n"
    "  float odd = mod(floor(t.x) + floor(t.y), 2.0);\n"
    "  gl_FragColor = vec4(mix(vec3(0.95, 0.75, 0.2), vec3(0.6, 0.15, 0.1), odd) * light, 1.0);\n"
    "}\n";

static GLuint shader(GLenum kind, const char *text) {
    GLuint s = glCreateShader(kind);
    GLint ok;
    glShaderSource(s, 1, &text, NULL);
    glCompileShader(s);
    glGetShaderiv(s, GL_COMPILE_STATUS, &ok);
    if (!ok) {
        char log[500] = "";
        glGetShaderInfoLog(s, sizeof log, NULL, log);
        printf("gltest: %s\n", log);
        die("a shader");
    }
    return s;
}

/* ring fills v with a torus of triangles: place, normal, chequer. */
static int ring(float *v) {
    static const int corner[6][2] = {{0, 0}, {1, 0}, {1, 1}, {0, 0}, {1, 1}, {0, 1}};
    int n = 0;
    for (int i = 0; i < AROUND; i++)
        for (int j = 0; j < ACROSS; j++)
            for (int k = 0; k < 6; k++) {
                float u = (float)(i + corner[k][0]) / AROUND, w = (float)(j + corner[k][1]) / ACROSS;
                float a = u * 6.2831853f, b = w * 6.2831853f, r = 0.55f + 0.22f * cosf(b);
                float p[8] = {r * cosf(a), 0.22f * sinf(b), r * sinf(a), cosf(b) * cosf(a), sinf(b), cosf(b) * sinf(a), u * 24, w * 12};
                memcpy(v + 8 * n++, p, sizeof p);
            }
    return n;
}
static GLuint buffer(const void *data, size_t bytes) {
    GLuint b;
    glGenBuffers(1, &b);
    glBindBuffer(GL_ARRAY_BUFFER, b);
    glBufferData(GL_ARRAY_BUFFER, (GLsizeiptr)bytes, data, GL_STATIC_DRAW);
    return b;
}
static void scene(void) {
    static float v[AROUND * ACROSS * 6 * 8];
    static const float glass[4][8] = {{-0.2f, -0.9f, -0.95f}, {0.9f, -0.9f, -0.95f}, {-0.2f, 0.5f, -0.95f}, {0.9f, 0.5f, -0.95f}};
    program = glCreateProgram();
    glAttachShader(program, shader(GL_VERTEX_SHADER, VERTEX));
    glAttachShader(program, shader(GL_FRAGMENT_SHADER, FRAGMENT));
    glBindAttribLocation(program, 0, "at");
    glBindAttribLocation(program, 1, "out_");
    glBindAttribLocation(program, 2, "uv");
    glLinkProgram(program);
    GLint ok;
    glGetProgramiv(program, GL_LINK_STATUS, &ok);
    if (!ok) die("linking the shaders");
    uTurn = glGetUniformLocation(program, "turn");
    uGlass = glGetUniformLocation(program, "glass");
    uAspect = glGetUniformLocation(program, "aspect");
    ring(v);
    mesh = buffer(v, sizeof v);
    pane = buffer(glass, sizeof glass);
}
static void part(GLuint b, GLenum kind, int n) {
    glBindBuffer(GL_ARRAY_BUFFER, b);
    for (GLuint i = 0; i < 3; i++) {
        glEnableVertexAttribArray(i);
        glVertexAttribPointer(i, i == 2 ? 2 : 3, GL_FLOAT, GL_FALSE, 32, (void *)(uintptr_t)(i * 12));
    }
    glDrawArrays(kind, 0, n);
}
static void draw(int w, int h, float turn) {
    glViewport(0, 0, w, h);
    glClearColor(0.08f, 0.1f, 0.14f, 1);
    glClear(GL_COLOR_BUFFER_BIT | GL_DEPTH_BUFFER_BIT);
    glUseProgram(program);
    glUniform1f(uTurn, turn);
    glUniform1f(uAspect, (float)h / (float)w);
    glUniform1f(uGlass, 0);
    glEnable(GL_DEPTH_TEST);
    part(mesh, GL_TRIANGLES, AROUND * ACROSS * 6);
    glEnable(GL_BLEND);
    glBlendFunc(GL_SRC_ALPHA, GL_ONE_MINUS_SRC_ALPHA);
    glUniform1f(uGlass, 1);
    part(pane, GL_TRIANGLE_STRIP, 4);
    glDisable(GL_BLEND);
    if (glGetError() != GL_NO_ERROR) die("drawing");
}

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
static void file(const char *path) {
    static unsigned char px[FILE_SIDE * FILE_SIDE * 4];
    GLuint f, b[2];
    fd = open("/dev/dri/renderD128", O_RDWR | O_CLOEXEC);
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
    glRenderbufferStorage(GL_RENDERBUFFER, 0x8058 /* GL_RGBA8_OES */, FILE_SIDE, FILE_SIDE);
    glFramebufferRenderbuffer(GL_FRAMEBUFFER, GL_COLOR_ATTACHMENT0, GL_RENDERBUFFER, b[0]);
    glBindRenderbuffer(GL_RENDERBUFFER, b[1]);
    glRenderbufferStorage(GL_RENDERBUFFER, GL_DEPTH_COMPONENT16, FILE_SIDE, FILE_SIDE);
    glFramebufferRenderbuffer(GL_FRAMEBUFFER, GL_DEPTH_ATTACHMENT, GL_RENDERBUFFER, b[1]);
    if (glCheckFramebufferStatus(GL_FRAMEBUFFER) != GL_FRAMEBUFFER_COMPLETE) die("the framebuffer");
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
    else if (!strcmp(what, "file") && argc > 2) file(argv[2]);
    else if (!strcmp(what, "same") && argc > 3) same(argv[2], argv[3]);
    else show(argc > 2 ? atoi(argv[2]) : 3);
    return 0;
}
