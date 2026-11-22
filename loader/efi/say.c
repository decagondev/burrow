/*
 * say.c - the UEFI loader on the firmware's console until its own screen
 * console starts (BUG-0071). Every line kprintf writes goes to COM1 and into
 * a textlog; efi_sayf puts a short progress line on the firmware's console
 * (reading each file can take a while from a USB stick); and if the loader
 * stops before its screen console starts, efi_say_show_log replays its last
 * lines there, so a PC without a serial port shows why.
 *
 * RULE: the firmware's console is used only while boot services last and
 * before fbcon takes the screen: efi_say_close() comes before
 * ExitBootServices (a firmware call between GetMemoryMap and it would change
 * the map's key) and when fbcon attaches.
 * Docs: docs/living/BUGS_AND_MITIGATIONS.md (BUG-0071), docs/06-guides/REAL_HARDWARE.md.
 */
#include <stdarg.h>
#include "efi_loader.h"
#include "kprintf.h"
#include "serial.h"
#include "textlog.h"

#define SAY_CHARS 120u

static struct textlog g_log;
static struct char_sink g_serial;
static int g_closed;

static void log_putc(void *ctx, char c) {
    (void)ctx;
    textlog_put(&g_log, c);
    g_serial.putc(g_serial.ctx, c);
}

struct char_sink efi_say_sink(uint16_t *com1) {
    g_serial = serial_sink(com1);
    textlog_init(&g_log);
    g_closed = 0;
    return (struct char_sink){ log_putc, 0 };
}

void efi_say_close(void) { g_closed = 1; }

static int console_open(void) { return g_st && g_st->con_out && !g_closed; }

static void emit(void *ctx, const uint16_t *line) {
    (void)ctx;
    g_st->con_out->output_string(g_st->con_out, (const char16 *)line);
}

struct say_buf { char16 s[SAY_CHARS + 3]; uint32_t n; };

static void say_putc(void *ctx, char c) {
    struct say_buf *b = ctx;
    if (b->n < SAY_CHARS && (unsigned char)c >= 0x20 && (unsigned char)c < 0x80) b->s[b->n++] = (char16)c;
}

void efi_sayf(const char *fmt, ...) {
    if (!console_open()) return;
    struct say_buf b;
    b.n = 0;
    va_list ap;
    va_start(ap, fmt);
    kvprintf_to((struct char_sink){ say_putc, &b }, fmt, ap);
    va_end(ap);
    b.s[b.n++] = '\r';
    b.s[b.n++] = '\n';
    b.s[b.n] = 0;
    g_st->con_out->output_string(g_st->con_out, b.s);
}

void efi_say_show_log(void) {
    if (!console_open()) return;
    g_st->con_out->output_string(g_st->con_out, u"\r\nBurrow's loader stopped. Its last lines:\r\n");
    textlog_replay(&g_log, emit, 0);
    g_st->con_out->output_string(g_st->con_out,
        u"A photo of this screen helps: docs/06-guides/REAL_HARDWARE.md says where to send it.\r\n");
}
