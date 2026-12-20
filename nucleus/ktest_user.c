/* ktest_user.c - user address spaces and ring 3 (W9), driven the way the
 * Go kernel will drive them: through the nucleus calls. */
#include "ktest.h"
#include "uspace.h"
#include "vmm.h"
#include "frames.h"
#include "boot.h"
#include "errno.h"
#include "ktest_nu.h"
#include "sched.h"
#include "smp.h"

#define CODE_VA 0x400000ull

/* Map, translate, refuse bad requests, unmap, destroy: every frame comes back. */
int kt_uspace_map_translate(void) {
    uint64_t free0 = frames_free_count();
    long as = nu(0x1010, 0, 0, 0, 0, 0);
    KT_CHECK(as >= 1);
    long pa = nu(0x1014, 1, 0, 0, 0, 0);
    KT_CHECK(pa > 0 && (pa & 0xFFF) == 0);
    KT_CHECK(*(volatile uint64_t *)phys_to_virt((uint64_t)pa) == 0);          /* zeroed */
    KT_CHECK(nu(0x1011, as, CODE_VA, pa, 4096, UPROT_WRITE) == 0);
    KT_CHECK(nu(0x1013, as, CODE_VA + 0x123, 0, 0, 0) == pa + 0x123);
    KT_CHECK(nu(0x1011, as, CODE_VA, pa, 4096, 0) == -EEXIST);
    KT_CHECK(nu(0x1011, as, CODE_VA + 1, pa, 4096, 0) == -EINVAL);           /* unaligned */
    KT_CHECK(nu(0x1011, as, USER_VA_TOP, pa, 4096, 0) == -EINVAL);           /* kernel half */
    KT_CHECK(nu(0x1011, as, CODE_VA, pa, 4096, 8) == -EINVAL);               /* unknown prot */
    KT_CHECK(nu(0x1011, 99, CODE_VA, pa, 4096, 0) == -EBADF);
    KT_CHECK(nu(0x1013, as, 0xFFFFFFFF80100000ll, 0, 0, 0) == -EFAULT);      /* not user */
    KT_CHECK(nu(0x1012, as, CODE_VA, 4096, 0, 0) == 0);
    KT_CHECK(nu(0x1013, as, CODE_VA, 0, 0, 0) == -EFAULT);
    KT_CHECK(nu(0x1016, as, 0, 0, 0, 0) == 0);
    KT_CHECK(nu(0x1016, as, 0, 0, 0, 0) == -EBADF);
    KT_CHECK(nu(0x1015, pa, 1, 0, 0, 0) == 0);
    KT_CHECK(nu(0x1014, 2, 0, 0, 0, 0) == -EINVAL);
    KT_CHECK(frames_free_count() == free0);
    return 0;
}

/* W18-S06: map two pages in one batch, make the range read-only and
 * writable again in one call each, refuse bad entries; every frame back. */
int kt_uspace_protect_batch(void) {
    uint64_t free0 = frames_free_count();
    long as = nu(0x1010, 0, 0, 0, 0, 0);
    long pa0 = nu(0x1014, 1, 0, 0, 0, 0), pa1 = nu(0x1014, 1, 0, 0, 0, 0);
    KT_CHECK(as >= 1 && pa0 > 0 && pa1 > 0);
    struct uspace_map_entry e[2] = {{CODE_VA, (uint64_t)pa0, UPROT_WRITE}, {CODE_VA + 0x3000, (uint64_t)pa1, 0}};
    KT_CHECK(nu(0x1018, as, (uint64_t)e, 2, 0, 0) == 0);
    KT_CHECK(nu(0x1013, as, CODE_VA + 0x3010, 0, 0, 0) == pa1 + 0x10);
    uint64_t pa, flags;
    struct addr_space *s = uspace_get((uint64_t)as);
    KT_CHECK(vm_translate(s, CODE_VA, &pa, &flags) == PT_OK && (flags & PTE_W));
    KT_CHECK(nu(0x1017, as, CODE_VA, 0x4000, 0, 0) == 0);                  /* read-only, holes skipped */
    KT_CHECK(vm_translate(s, CODE_VA, &pa, &flags) == PT_OK && !(flags & PTE_W) && (pa & ~0xFFFull) == (uint64_t)pa0);
    KT_CHECK(nu(0x1017, as, CODE_VA, 0x1000, UPROT_WRITE, 0) == 0);
    KT_CHECK(vm_translate(s, CODE_VA, &pa, &flags) == PT_OK && (flags & PTE_W));
    KT_CHECK(nu(0x1018, as, (uint64_t)e, 1, 0, 0) == -EEXIST);           /* already mapped */
    e[0].pa = 0x123;
    KT_CHECK(nu(0x1018, as, (uint64_t)e, 1, 0, 0) == -EINVAL);           /* unaligned frame */
    KT_CHECK(nu(0x1018, as, (uint64_t)e, USPACE_BATCH_MAX + 1, 0, 0) == -EINVAL);
    KT_CHECK(nu(0x1017, as, CODE_VA, 0x1000, 8, 0) == -EINVAL);          /* unknown prot */
    KT_CHECK(nu(0x1016, as, 0, 0, 0, 0) == 0);
    nu(0x1015, (uint64_t)pa0, 1, 0, 0, 0);
    nu(0x1015, (uint64_t)pa1, 1, 0, 0, 0);
    KT_CHECK(frames_free_count() == free0);
    return 0;
}

/* The upper half is the kernel's own (same PDPTs), so kernel stacks and
 * MMIO mapped later are visible from every process; the lower half is empty. */
int kt_uspace_kernel_half_shared(void) {
    long as = nu(0x1010, 0, 0, 0, 0, 0);
    KT_CHECK(as >= 1);
    const uint64_t *user = phys_to_virt(uspace_get((uint64_t)as)->pt.root);
    const uint64_t *kern = phys_to_virt(vmm_kernel()->pt.root);
    for (int i = 0; i < 512; i++)
        KT_CHECK(i < PML4_KERNEL_FIRST ? user[i] == 0 : user[i] == kern[i]);
    uint64_t pa_user, pa_kern, fl;
    uint64_t va = (uint64_t)(uintptr_t)kt_uspace_kernel_half_shared;
    KT_CHECK(vm_translate(uspace_get((uint64_t)as), va, &pa_user, &fl) == PT_OK);
    KT_CHECK(vm_translate(vmm_kernel(), va, &pa_kern, &fl) == PT_OK && pa_user == pa_kern && !(fl & PTE_U));
    KT_CHECK(nu(0x1016, as, 0, 0, 0, 0) == 0);
    return 0;
}

/* W44-S03: nu_as_barrier returns for a space no CPU runs, for every CPU
 * (0) and refuses a handle that names nothing. Whether it is a barrier is
 * proved from ring 3 by user/rtpatterns' doublemap on four CPUs. */
int kt_uspace_barrier(void) {
    long as = nu(0x1010, 0, 0, 0, 0, 0);
    KT_CHECK(as >= 1);
    KT_CHECK(nu(0x1037, as, 0, 0, 0, 0) == 0);
    KT_CHECK(nu(0x1037, 0, 0, 0, 0, 0) == 0);
    KT_CHECK(nu(0x1016, as, 0, 0, 0, 0) == 0);
    KT_CHECK(nu(0x1037, as, 0, 0, 0, 0) == -EBADF);
    KT_CHECK(nu(0x1037, 999, 0, 0, 0, 0) == -EBADF);
    return 0;
}

/* W44-S04: nu_uthread_cpu answers the CPU a thread last ran on (getcpu):
 * for the calling thread an online CPU, and -ESRCH for a thread that does
 * not exist. That it names the right CPU is proved from ring 3 by
 * user/rtsystem pinning a thread to each CPU in turn. */
int kt_uthread_cpu(void) {
    long cpu = nu(0x1038, thread_current()->id, 0, 0, 0, 0);
    KT_CHECK(cpu >= 0 && (uint32_t)cpu < smp_cpu_count());
    KT_CHECK(nu(0x1038, 0xFFFFFF, 0, 0, 0, 0) == -ESRCH);
    return 0;
}

/* BUG-0243: nu_page_alloc's second argument keeps the frame at or below a
 * limit (an AC'97 holds 32-bit addresses; a big boot's first free frames
 * are above 4 GiB). Below 1 MiB nothing is free, so a 4 KiB limit finds
 * none; 0 still means anywhere. */
int kt_bug0243_page_below_limit(void) {
    uint64_t free0 = frames_free_count(), limit = 16ull << 20;
    long pa = nu(0x1014, 1, limit, 0, 0, 0);
    KT_CHECK(pa > 0 && (pa & 0xFFF) == 0 && (uint64_t)pa + 4096 <= limit);
    KT_CHECK(*(volatile uint64_t *)phys_to_virt((uint64_t)pa) == 0);       /* zeroed */
    KT_CHECK(nu(0x1015, pa, 1, 0, 0, 0) == 0);
    KT_CHECK(nu(0x1014, 1, 0x1000, 0, 0, 0) == -ENOMEM);
    KT_CHECK(nu(0x1014, 1, limit + 1, 0, 0, 0) == -EINVAL);                 /* unaligned */
    pa = nu(0x1014, 1, 0, 0, 0, 0);
    KT_CHECK(pa > 0 && nu(0x1015, pa, 1, 0, 0, 0) == 0);
    KT_CHECK(frames_free_count() == free0);
    return 0;
}
