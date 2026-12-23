/* uspace.h - user address spaces, the MECHANISM half (W9; NUCLEUS_ABI
 * 0x1010-0x1018). The Go kernel decides what a process's memory holds and
 * asks for it here by handle; the nucleus only builds the page tables.
 * Frames come from nu_page_alloc and stay the caller's: unmap and destroy
 * never free them. Handles are 1..USPACE_MAX; errors are -errno. */
#ifndef NUCLEUS_USPACE_H
#define NUCLEUS_USPACE_H
#include <stdint.h>

#define USPACE_MAX   1024u  /* processes alive at once (32 until BUG-0050, 256 until BUG-0156) */
#define USER_VA_TOP  (1ull << 47)    /* user addresses are below this */
#define UPROT_WRITE  1u
#define UPROT_EXEC   2u
#define UPROT_WC     4u              /* write-combining device memory (W21-S04, pat.h) */
/* nu_page_alloc leaves frames for the kernel (W14-S01): a process that asks
 * for the last of RAM gets -ENOMEM, not the Go kernel's next page. The Go
 * kernel's heap grows with the pages processes hold (a map entry each, doubled
 * by its collector), so the reserve is a sixteenth of RAM, at least 32 MiB; a
 * fixed 32 MiB ran out with 8 GiB (BUG-0061). */
#define USER_RESERVE_MIN_FRAMES ((32ull << 20) / 4096)
#define USER_RESERVE_SHIFT      4u   /* a sixteenth of RAM */
static inline uint64_t user_reserve_frames(uint64_t total_frames) {
    uint64_t share = total_frames >> USER_RESERVE_SHIFT;
    return share > USER_RESERVE_MIN_FRAMES ? share : USER_RESERVE_MIN_FRAMES;
}

long uspace_create(void);
long uspace_map(uint64_t h, uint64_t va, uint64_t pa, uint64_t len, uint64_t prot);
long uspace_unmap(uint64_t h, uint64_t va, uint64_t len);
/* W18-S06, for fork: a whole range made read-only (or not) in one call, and
 * many single pages mapped from an array in another. */
long uspace_protect(uint64_t h, uint64_t va, uint64_t len, uint64_t prot);
struct uspace_map_entry { uint64_t va, pa, prot; };
#define USPACE_BATCH_MAX 4096u
long uspace_map_batch(uint64_t h, const struct uspace_map_entry *e, uint64_t n);
long uspace_translate(uint64_t h, uint64_t va);   /* pa, or -EFAULT */
/* W44-S03, for membarrier: returns once every CPU running space h (h 0:
 * every other online CPU) has taken an interrupt, a full barrier. */
long uspace_barrier(uint64_t h);
long uspace_destroy(uint64_t h);                  /* -EBUSY while threads use it */
long uspace_page_alloc(uint64_t count, uint64_t limit); /* count must be 1; limit 0, or the frame ends at or below it (BUG-0243) */
long uspace_page_free(uint64_t pa, uint64_t count);
uint64_t uspace_pte_flags(uint64_t prot);         /* UPROT_* as a page-table entry's bits */
/* W55-S02 (quickfill.c): the two frames Go shares, and a ring-3 #PF tried
 * against them: 1 = the page is there now, 0 = ask Go. */
long uspace_quickfill(uint64_t h, uint64_t share_pa, uint64_t log_pa);
int  uspace_quick_fault(uint64_t h, uint64_t va, uint64_t error);
struct futex_args;
int  uspace_quick_futex(uint64_t h, const struct futex_args *a, long *result);   /* W55-S03, quickfutex.c */

struct addr_space;
/* For uthread.c: the address space behind a handle (0 if none) and its
 * thread count, which keeps uspace_destroy away from a live CR3. */
struct addr_space *uspace_get(uint64_t h);
void uspace_thread_ref(uint64_t h, int delta);
#endif
