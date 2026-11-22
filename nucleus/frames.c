/* frames.c - see frames.h. Each list operation holds g_frames_lock with
 * interrupts off, so an IRQ handler or another CPU may allocate too (W20-S06).
 * Never calls out while holding it. */
#include "frames.h"
#include "spinlock.h"
#include "pmm.h"
#include "boot.h"
#include "cpu.h"
#include "kprintf.h"
#include "lib_string.h"
#include "panic.h"

#define LOW_MEMORY_END 0x100000ull   /* firmware, boot_info, E820, manifest, loader */

static struct pmm g_pmm;
static struct spinlock g_frames_lock = SPINLOCK_INIT("frames");
static struct pmm_range g_reserved[BOOT_MODULES_MAX + 2];   /* low memory, the modules, the bitmap */
static uint32_t g_nreserved;
/* 1 = the frame is on the free list. Catches a double free or a frame handed
 * out twice the moment it happens, instead of as silent aliasing later. One
 * bit for every frame below the top of usable RAM, in frames taken from RAM
 * at boot (a fixed 4 GiB array in the image until W29: RAM above was never
 * checked). */
static uint8_t *g_on_free_list;
static uint64_t g_tracked_frames;

static void *physmap_ptr(void *env, uint64_t pa) { (void)env; return phys_to_virt(pa); }

/* Flips the frame's bit from `from` to !from, or panics with `what`. */
static void track(uint64_t pa, int from, const char *what) {
    uint64_t n = pa / PMM_FRAME;
    if (n >= g_tracked_frames) return;   /* not RAM: never on the list */
    uint8_t bit = (uint8_t)(1u << (n % 8));
    if (!!(g_on_free_list[n / 8] & bit) != from) panic("frames: %s %llx", what, (unsigned long long)pa);
    g_on_free_list[n / 8] ^= bit;
}

void frames_init(void) {
    g_reserved[g_nreserved++] = (struct pmm_range){ 0, LOW_MEMORY_END };
    uint32_t nmods;
    const struct boot_module *mods = boot_modules(&nmods);
    for (uint32_t i = 0; i < nmods; i++) {
        uint64_t start = mods[i].phys_start & ~(PMM_FRAME - 1);
        uint64_t end = (mods[i].phys_start + mods[i].size_bytes + PMM_FRAME - 1) & ~(PMM_FRAME - 1);
        g_reserved[g_nreserved++] = (struct pmm_range){ start, end - start };
    }
    uint32_t n;
    const struct e820_entry *map = boot_e820(&n);
    g_tracked_frames = pmm_usable_top(map, n) / PMM_FRAME;
    uint64_t bitmap_bytes = (g_tracked_frames + 7) / 8;
    uint64_t bitmap_pa = pmm_find_space(map, n, g_reserved, g_nreserved, bitmap_bytes);
    if (!bitmap_pa) panic("frames: no room for a %llu-byte bitmap", (unsigned long long)bitmap_bytes);
    g_reserved[g_nreserved++] = (struct pmm_range){ bitmap_pa, (bitmap_bytes + PMM_FRAME - 1) & ~(PMM_FRAME - 1) };
    g_on_free_list = phys_to_virt(bitmap_pa);
    memset(g_on_free_list, 0, bitmap_bytes);
    pmm_init(&g_pmm, physmap_ptr, 0);
    pmm_add_e820(&g_pmm, map, n, g_reserved, g_nreserved);
    if (g_pmm.free_frames == 0) panic("no free physical memory");
    for (uint64_t pa = g_pmm.free_head; pa; pa = *(uint64_t *)phys_to_virt(pa)) track(pa, 0, "listed twice");
    kprintf("[nucleus] pmm ok (%llu MiB free in %llu frames)\n",
            (unsigned long long)(g_pmm.free_frames * PMM_FRAME >> 20),
            (unsigned long long)g_pmm.free_frames);
}

uint64_t frame_alloc(void) {
    uint64_t f = spin_lock_irqsave(&g_frames_lock);
    uint64_t pa = pmm_alloc(&g_pmm);
    if (pa) track(pa, 1, "handed out but not free");
    spin_unlock_irqrestore(&g_frames_lock, f);
    return pa;
}

uint64_t frame_alloc_below_zeroed(uint64_t limit) {   /* BUG-0074 */
    uint64_t f = spin_lock_irqsave(&g_frames_lock);
    uint64_t pa = pmm_alloc_below(&g_pmm, limit);
    if (pa) track(pa, 1, "handed out but not free");
    spin_unlock_irqrestore(&g_frames_lock, f);
    if (pa) memset(phys_to_virt(pa), 0, PMM_FRAME);
    return pa;
}

uint64_t frame_alloc_zeroed(void) {
    uint64_t pa = frame_alloc();
    if (pa) memset(phys_to_virt(pa), 0, PMM_FRAME);
    return pa;
}

void frame_free(uint64_t pa) {
    if (pa & (PMM_FRAME - 1)) panic("frame_free: unaligned %llx", (unsigned long long)pa);
    if (frame_is_reserved(pa)) panic("frame_free: %llx is reserved", (unsigned long long)pa);
    uint64_t f = spin_lock_irqsave(&g_frames_lock);
    track(pa, 0, "double free of");
    pmm_free(&g_pmm, pa);
    spin_unlock_irqrestore(&g_frames_lock, f);
}

uint64_t frames_free_count(void)  { return g_pmm.free_frames; }
uint64_t frames_total_count(void) { return g_pmm.total_frames; }

int frame_is_reserved(uint64_t pa) {
    for (uint32_t i = 0; i < g_nreserved; i++)
        if (pa < g_reserved[i].base + g_reserved[i].size_bytes && g_reserved[i].base < pa + PMM_FRAME)
            return 1;
    return 0;
}
