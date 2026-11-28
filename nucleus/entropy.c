/* entropy.c - gathers the CPU's entropy into chacha.c's generator and
 * serves it to the Go kernel's getrandom (W37-S01; crypto/rand, so the
 * runtime's own seeds and the kernel/random generator's first state).
 * Seeds: RDSEED when CPUID has it, else RDRAND, and TSC jitter always;
 * every read mixes in one more RDRAND word when there is one. It never
 * writes caller memory under its lock (the Go kernel's pages may fault in,
 * BUG-0012): bytes are made on the stack and copied after.
 * Docs: docs/04-plan/waves/WAVE-37-audit.md. */
#include "entropy.h"
#include "chacha.h"
#include "cpu.h"
#include "spinlock.h"
#include "kprintf.h"
#include "lib_string.h"

#define HW_WORDS       8u      /* 512 bits from the CPU at boot */
#define HW_TRIES       64u     /* RDSEED may say "not yet" for a while */
#define JITTER_SAMPLES 256u
#define PIECE_BYTES    256u    /* made under the lock, copied out after */
#define CPUID_RDRAND   (1u << 30)   /* leaf 1 ECX */
#define CPUID_RDSEED   (1u << 18)   /* leaf 7 EBX */

static struct chacha_drbg g_drbg;
static struct spinlock g_lock = SPINLOCK_INIT("entropy");
static int g_has_rdrand;

static int hw_word(int (*f)(uint64_t *), uint64_t *v) {
    for (uint32_t i = 0; i < HW_TRIES; i++)
        if (f(v)) return 1;
    return 0;
}

static int gather(int (*f)(uint64_t *)) {
    for (uint32_t i = 0; i < HW_WORDS; i++) {
        uint64_t v;
        if (!hw_word(f, &v)) return 0;
        chacha_drbg_mix(&g_drbg, (const uint8_t *)&v, sizeof v);
    }
    return 1;
}

static void jitter(void) {
    uint64_t prev = rdtsc(), x = prev;
    for (uint32_t i = 0; i < JITTER_SAMPLES; i++) {
        for (int j = 0; j < 16; j++) x = x * 6364136223846793005ull + 1442695040888963407ull;
        uint64_t now = rdtsc(), w = (now - prev) ^ x;
        chacha_drbg_mix(&g_drbg, (const uint8_t *)&w, sizeof w);
        prev = now;
    }
}

void entropy_init(void) {
    uint32_t a, b, c, d, max;
    cpuid(0, &max, &b, &c, &d);
    cpuid(1, &a, &b, &c, &d);
    g_has_rdrand = (c & CPUID_RDRAND) != 0;
    uint32_t ebx7 = 0;
    if (max >= 7) cpuid(7, &a, &ebx7, &c, &d);
    const char *source = "TSC jitter alone (no RDSEED or RDRAND): not fit for keys";
    if ((ebx7 & CPUID_RDSEED) && gather(rdseed64)) source = "RDSEED";
    else if (g_has_rdrand && gather(rdrand64)) source = "RDRAND";
    jitter();
    kprintf("[nucleus] random: seeded from %s\n", source);
}

void entropy_read(uint8_t *out, size_t n) {
    uint8_t piece[PIECE_BYTES];
    while (n > 0) {
        size_t take = n < PIECE_BYTES ? n : PIECE_BYTES;
        uint64_t v, f = spin_lock_irqsave(&g_lock);
        if (g_has_rdrand && rdrand64(&v)) chacha_drbg_mix(&g_drbg, (const uint8_t *)&v, sizeof v);
        chacha_drbg_read(&g_drbg, piece, take);
        spin_unlock_irqrestore(&g_lock, f);
        memcpy(out, piece, take);
        out += take;
        n -= take;
    }
    memset(piece, 0, sizeof piece);
}
