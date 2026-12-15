/* SDL_burrowfb.c - SDL2's video driver for Burrow's console (W40-S02):
 * windows drawn on /dev/fb0, input from /dev/input/event* through SDL's own
 * evdev code. scripts/sdl.sh copies it to src/video/burrowfb/ and
 * user/emu/sdl/burrowfb.patch registers it after X11, so it is used when
 * there is no X display (or SDL_VIDEODRIVER=burrowfb).
 *
 * One display, the framebuffer's mode, 32 bits a pixel. A window sits at
 * the screen's top-left corner, unscaled and clipped, so window and screen
 * coordinates are the same (SDL's evdev maps an absolute pointer, the
 * tablet, to the display's size); a fullscreen window is the display's
 * size. Opening /dev/fb0 is what keeps Burrow's console text off the
 * screen until the last close (W11). Frames are SDL's window surface,
 * written to the framebuffer row by row for each changed rectangle: the
 * framebuffer is write-combining and must never be read (BUG-0112, PIT-167).
 * Docs: docs/04-plan/waves/WAVE-40-sdl-emulators.md (S02), PORTING.md. */
#include "../../SDL_internal.h"

#ifdef SDL_VIDEO_DRIVER_BURROWFB

#include <fcntl.h>
#include <linux/fb.h>
#include <sys/ioctl.h>
#include <sys/mman.h>
#include <unistd.h>

#include "SDL_video.h"
#include "../SDL_sysvideo.h"
#include "../../events/SDL_events_c.h"
#include "../../events/SDL_keyboard_c.h"
#include "../../events/SDL_mouse_c.h"
#include "../../core/linux/SDL_evdev.h"

#define BURROWFB_NAME    "burrowfb"
#define BURROWFB_DEVICE  "/dev/fb0"
#define BURROWFB_SURFACE "_SDL_BurrowfbSurface"

typedef struct
{
    int fd;
    Uint8 *mem;
    size_t size_bytes;
    int w, h, pitch_bytes;
    Uint32 w_mm, h_mm; /* the screen's size if the framebuffer knows it, else 0 */
} BurrowFB;

static BurrowFB fb = { -1, NULL, 0, 0, 0, 0, 0, 0 };

/* A screen of unknown size is SDL's usual 96 dots an inch. */
#define BURROWFB_DEFAULT_DPI 96.0f

/* The framebuffer's pixel format from its colour offsets. */
static Uint32 BURROWFB_Format(const struct fb_var_screeninfo *v)
{
    if (v->bits_per_pixel != 32) {
        return SDL_PIXELFORMAT_UNKNOWN;
    }
    if (v->red.offset == 16 && v->green.offset == 8 && v->blue.offset == 0) {
        return SDL_PIXELFORMAT_RGB888;
    }
    if (v->red.offset == 0 && v->green.offset == 8 && v->blue.offset == 16) {
        return SDL_PIXELFORMAT_BGR888;
    }
    return SDL_PIXELFORMAT_UNKNOWN;
}

/* Relative mouse mode (W40-S08: Amiberry captures the mouse with it): a
 * mouse's evdev events are relative already and nothing on the console
 * needs hiding or warping, so there is nothing to switch. */
static int BURROWFB_SetRelativeMouseMode(SDL_bool enabled)
{
    (void)enabled;
    return 0;
}

static int BURROWFB_VideoInit(_THIS)
{
    struct fb_var_screeninfo v;
    struct fb_fix_screeninfo f;
    SDL_DisplayMode mode;

    (void)_this;
    fb.fd = open(BURROWFB_DEVICE, O_RDWR | O_CLOEXEC);
    if (fb.fd < 0) {
        return SDL_SetError("burrowfb: cannot open " BURROWFB_DEVICE);
    }
    if (ioctl(fb.fd, FBIOGET_VSCREENINFO, &v) < 0 || ioctl(fb.fd, FBIOGET_FSCREENINFO, &f) < 0) {
        close(fb.fd);
        fb.fd = -1;
        return SDL_SetError("burrowfb: " BURROWFB_DEVICE " answers no screen information");
    }
    SDL_zero(mode);
    mode.format = BURROWFB_Format(&v);
    if (mode.format == SDL_PIXELFORMAT_UNKNOWN) {
        close(fb.fd);
        fb.fd = -1;
        return SDL_SetError("burrowfb: %u bits a pixel is not a format it draws", v.bits_per_pixel);
    }
    fb.w = (int)v.xres;
    fb.h = (int)v.yres;
    fb.pitch_bytes = (int)f.line_length;
    fb.w_mm = (v.width != 0 && v.width != (Uint32)-1) ? v.width : 0;
    fb.h_mm = (v.height != 0 && v.height != (Uint32)-1) ? v.height : 0;
    fb.size_bytes = (size_t)fb.pitch_bytes * (size_t)fb.h;
    fb.mem = mmap(NULL, fb.size_bytes, PROT_READ | PROT_WRITE, MAP_SHARED, fb.fd, 0);
    if (fb.mem == MAP_FAILED) {
        fb.mem = NULL;
        close(fb.fd);
        fb.fd = -1;
        return SDL_SetError("burrowfb: cannot map " BURROWFB_DEVICE);
    }
    mode.w = fb.w;
    mode.h = fb.h;
    mode.refresh_rate = 60;
    if (SDL_AddBasicVideoDisplay(&mode) < 0) {
        return -1;
    }
    SDL_AddDisplayMode(&_this->displays[0], &mode);
    SDL_EVDEV_Init();
    SDL_GetMouse()->SetRelativeMouseMode = BURROWFB_SetRelativeMouseMode;
    return 0;
}

/* The display's DPI (W49-S04): from the framebuffer's size in millimetres
 * when it has one, else 96, as SDL's KMSDRM driver answers; programs such
 * as FreeRDP's SDL client refuse a display with no DPI. */
static int BURROWFB_GetDisplayDPI(_THIS, SDL_VideoDisplay *display, float *ddpi, float *hdpi, float *vdpi)
{
    const float mm_per_inch = 25.4f;
    const float h = fb.w_mm ? (float)fb.w * mm_per_inch / (float)fb.w_mm : BURROWFB_DEFAULT_DPI;
    const float v = fb.h_mm ? (float)fb.h * mm_per_inch / (float)fb.h_mm : BURROWFB_DEFAULT_DPI;

    (void)_this;
    (void)display;
    if (hdpi) {
        *hdpi = h;
    }
    if (vdpi) {
        *vdpi = v;
    }
    if (ddpi) {
        *ddpi = SDL_ComputeDiagonalDPI(fb.w, fb.h, (float)fb.w / h, (float)fb.h / v);
    }
    return 0;
}

static void BURROWFB_VideoQuit(_THIS)
{
    (void)_this;
    SDL_EVDEV_Quit();
    if (fb.mem) {
        munmap(fb.mem, fb.size_bytes);
        fb.mem = NULL;
    }
    if (fb.fd >= 0) {
        close(fb.fd); /* the console repaints at the last close */
        fb.fd = -1;
    }
}

static void BURROWFB_PumpEvents(_THIS)
{
    (void)_this;
    SDL_EVDEV_Poll();
}

static int BURROWFB_CreateWindow(_THIS, SDL_Window *window)
{
    (void)_this;
    window->x = 0;
    window->y = 0;
    SDL_SetMouseFocus(window);
    SDL_SetKeyboardFocus(window);
    return 0;
}

/* The window's area of the screen, black, when it goes or shrinks. */
static void BURROWFB_Clear(int w, int h)
{
    int y;
    if (!fb.mem) {
        return;
    }
    w = SDL_min(w, fb.w);
    h = SDL_min(h, fb.h);
    for (y = 0; y < h; y++) {
        SDL_memset(fb.mem + (size_t)y * fb.pitch_bytes, 0, (size_t)w * 4);
    }
}

static void BURROWFB_DestroyWindow(_THIS, SDL_Window *window)
{
    (void)_this;
    BURROWFB_Clear(window->w, window->h);
}

static void BURROWFB_DestroyWindowFramebuffer(_THIS, SDL_Window *window)
{
    SDL_Surface *surface = (SDL_Surface *)SDL_SetWindowData(window, BURROWFB_SURFACE, NULL);
    (void)_this;
    if (surface) {
        BURROWFB_Clear(surface->w, surface->h);
    }
    SDL_FreeSurface(surface);
}

static int BURROWFB_CreateWindowFramebuffer(_THIS, SDL_Window *window, Uint32 *format, void **pixels, int *pitch)
{
    SDL_Surface *surface;
    const Uint32 surface_format = _this->displays[0].current_mode.format;
    int w, h;

    BURROWFB_DestroyWindowFramebuffer(_this, window);
    SDL_GetWindowSizeInPixels(window, &w, &h);
    surface = SDL_CreateRGBSurfaceWithFormat(0, w, h, 0, surface_format);
    if (!surface) {
        return -1;
    }
    SDL_SetWindowData(window, BURROWFB_SURFACE, surface);
    *format = surface_format;
    *pixels = surface->pixels;
    *pitch = surface->pitch;
    return 0;
}

static int BURROWFB_UpdateWindowFramebuffer(_THIS, SDL_Window *window, const SDL_Rect *rects, int numrects)
{
    SDL_Surface *surface = (SDL_Surface *)SDL_GetWindowData(window, BURROWFB_SURFACE);
    SDL_Rect screen = { 0, 0, 0, 0 };
    int i, y;

    (void)_this;
    if (!surface || !fb.mem) {
        return SDL_SetError("burrowfb: no surface for the window");
    }
    screen.w = SDL_min(surface->w, fb.w);
    screen.h = SDL_min(surface->h, fb.h);
    for (i = 0; i < numrects; i++) {
        SDL_Rect r;
        if (!SDL_IntersectRect(&rects[i], &screen, &r)) {
            continue;
        }
        for (y = r.y; y < r.y + r.h; y++) {
            const Uint8 *src = (const Uint8 *)surface->pixels + (size_t)y * surface->pitch + (size_t)r.x * 4;
            SDL_memcpy(fb.mem + (size_t)y * fb.pitch_bytes + (size_t)r.x * 4, src, (size_t)r.w * 4);
        }
    }
    return 0;
}

static void BURROWFB_DeleteDevice(SDL_VideoDevice *device)
{
    SDL_free(device);
}

static SDL_VideoDevice *BURROWFB_CreateDevice(void)
{
    SDL_VideoDevice *device;

    if (access(BURROWFB_DEVICE, R_OK | W_OK) != 0) {
        return NULL;
    }
    device = (SDL_VideoDevice *)SDL_calloc(1, sizeof(SDL_VideoDevice));
    if (!device) {
        SDL_OutOfMemory();
        return NULL;
    }
    device->VideoInit = BURROWFB_VideoInit;
    device->VideoQuit = BURROWFB_VideoQuit;
    device->GetDisplayDPI = BURROWFB_GetDisplayDPI;
    device->PumpEvents = BURROWFB_PumpEvents;
    device->CreateSDLWindow = BURROWFB_CreateWindow;
    device->DestroyWindow = BURROWFB_DestroyWindow;
    device->CreateWindowFramebuffer = BURROWFB_CreateWindowFramebuffer;
    device->UpdateWindowFramebuffer = BURROWFB_UpdateWindowFramebuffer;
    device->DestroyWindowFramebuffer = BURROWFB_DestroyWindowFramebuffer;
    device->free = BURROWFB_DeleteDevice;
    return device;
}

VideoBootStrap BURROWFB_bootstrap = {
    BURROWFB_NAME, "SDL video on Burrow's /dev/fb0 and evdev",
    BURROWFB_CreateDevice,
    NULL /* no ShowMessageBox implementation */
};

#endif /* SDL_VIDEO_DRIVER_BURROWFB */
