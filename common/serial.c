/*
 * serial.c - the 16550 UART on COM1, polled, as a char_sink (the loaders'
 * and the nucleus's markers; tests/smoke reads them).
 *
 * BUG-0071: most PCs have no serial port, and a port that does not answer
 * must not stop the boot. serial_init checks the UART is there (its scratch
 * register keeps a byte, as Linux's 8250 probe checks), and a write waits a
 * bounded time for the transmitter; a missing or stuck UART is marked dead
 * and its output dropped, so the screen (fbcon, nucleus/screen.c) and the
 * firmware's console (loader/efi/say.c) carry on alone.
 *
 * RULE: never wait unbounded on hardware; never an initialised mutable
 * global (the BIOS loader is CRC-verified, BUG-0003): g_dead is .bss.
 * Docs: docs/02-architecture/ARCHITECTURE.md, docs/living/BUGS_AND_MITIGATIONS.md (BUG-0071).
 */
#include "serial.h"
#include "io.h"

enum { UART_DATA = 0, UART_IER = 1, UART_FCR = 2, UART_LCR = 3, UART_MCR = 4, UART_LSR = 5, UART_SCR = 7 };
#define LSR_THR_EMPTY   0x20
#define SCRATCH_PROBE   0xA5
#define SPIN_LIMIT      1000000u   /* ~1 s of port reads; a byte at 115200 baud takes ~87 us */

static uint8_t g_dead;             /* .bss: 0 until a probe or a timeout says otherwise */

void serial_init(uint16_t base) {
    outb(base + UART_SCR, SCRATCH_PROBE);
    if (inb(base + UART_SCR) != SCRATCH_PROBE || inb(base + UART_LSR) == 0xFF) {
        g_dead = 1;                /* nothing answers at base: COM1 is not there */
        return;
    }
    g_dead = 0;
    outb(base + UART_IER, 0x00);   /* no interrupts                */
    outb(base + UART_LCR, 0x80);   /* DLAB on                      */
    outb(base + UART_DATA, 0x01);  /* divisor 1 = 115200 baud      */
    outb(base + UART_IER, 0x00);
    outb(base + UART_LCR, 0x03);   /* 8N1, DLAB off                */
    outb(base + UART_FCR, 0xC7);   /* FIFO on, cleared             */
    outb(base + UART_MCR, 0x03);   /* DTR + RTS                    */
}

int serial_present(void) { return !g_dead; }

void serial_putc(uint16_t base, char c) {
    if (g_dead) return;
    if (c == '\n') serial_putc(base, '\r');        /* terminals want CRLF */
    uint32_t spins = 0;
    while (!(inb(base + UART_LSR) & LSR_THR_EMPTY))
        if (++spins == SPIN_LIMIT) {
            g_dead = 1;            /* a stuck transmitter: stop waiting on it at all */
            return;
        }
    outb(base + UART_DATA, (uint8_t)c);
}

static void sink_putc(void *ctx, char c) { serial_putc(*(uint16_t *)ctx, c); }

struct char_sink serial_sink(uint16_t *base) {
    struct char_sink s = { sink_putc, base };
    return s;
}
