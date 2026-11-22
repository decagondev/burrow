/* screen.c - see screen.h. Only a GOP framebuffer is drawn on: on the BIOS
 * path stage2's VBE mode stays the Go kernel's alone, as before W26. The
 * framebuffer is mapped write-combining, as the Go kernel maps it later
 * (vm_map_mmio_type refuses a second cache type for a page, PIT-64). */
#include "screen.h"
#include "boot.h"
#include "fbcon.h"
#include "fbdesc.h"
#include "golog.h"
#include "kprintf.h"
#include "pat.h"
#include "vmm.h"

static struct fbcon_tee g_tee;
static struct fbcon g_con;
static int g_have;   /* g_con draws on a mapped framebuffer */
static int g_released;           /* the Go kernel has the screen */
static struct golog g_golog;     /* what it wrote to fds 1 and 2 (BUG-0073) */

struct char_sink screen_sink(struct char_sink serial) {
    fbcon_tee_init(&g_tee, serial);
    return fbcon_tee_sink(&g_tee);
}

void screen_init(void) {
    const struct boot_info *bi = boot_info();
    struct fb_desc d;
    if (bi->fb_source != FB_SOURCE_GOP || fb_desc_from_bootinfo(bi, &d) != FB_OK) return;
    void *va;
    if (vm_map_mmio_type(d.phys, (uint64_t)d.pitch_bytes * d.height, pat_wc_flags(), &va) != 0) {
        kprintf("[nucleus] screen: framebuffer already mapped another way: serial only\n");
        return;
    }
    struct fbcon_screen s = { va, d.width, d.height, d.pitch_bytes, d.bpp, d.red.size, d.red.pos,
                              d.green.size, d.green.pos, d.blue.size, d.blue.pos };
    if (!fbcon_init(&g_con, &s)) {
        kprintf("[nucleus] screen: %ux%ux%u cannot hold a console: serial only\n", d.width, d.height, d.bpp);
        return;
    }
    g_have = 1;
    fbcon_tee_attach(&g_tee, &g_con);
    kprintf("[nucleus] screen: text on the gop framebuffer (%ux%u cells)\n", g_con.grid.cols, g_con.grid.rows);
}

void screen_draw(int on) {
    if (!g_have) return;
    if (on) fbcon_tee_attach(&g_tee, &g_con);
    else fbcon_tee_detach(&g_tee);
}

void screen_release(void) {
    if (!g_have) return;
    kprintf("[nucleus] screen: handed to the Go kernel\n");
    screen_draw(0);
    g_released = 1;
}

void screen_go_output(const char *buf, uint64_t n) {
    for (uint64_t i = 0; i < n; i++) golog_put(&g_golog, buf[i]);
}

static void fb_putc(void *ctx, char c) { fbcon_putc(ctx, (unsigned char)c); }

static void fb_puts(const char *s) {
    while (*s) fbcon_putc(&g_con, (unsigned char)*s++);
}

/* BUG-0073: after the hand-over, the Go kernel's own words come first: its
 * panic went to COM1 alone, and a PC without a serial port showed only the
 * nucleus's line. Drawn on the screen only; COM1 has had all of it. */
void screen_panic(void) {
    screen_draw(1);
    if (!g_have || !g_released || !g_golog.total_bytes) return;
    struct fbcon_screen s = g_con.s;   /* a clean screen: the grid wraps, and the old lines would mix */
    if (!fbcon_init(&g_con, &s)) return;
    fb_puts("--- the Go kernel's last output (COM1 has all of it) ---\n");
    golog_replay(&g_golog, fb_putc, &g_con);
    fb_puts("\n--- end of the Go kernel's output ---\n");
}

const struct fbcon *screen_console(void) { return g_have ? &g_con : 0; }
