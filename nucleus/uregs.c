/* uregs.c - a waiting user thread's registers for Go (W10; NUCLEUS_ABI
 * 0x1025-0x1027): read and write them (signals), start a thread from an
 * image (fork), move a thread to another address space (execve), and since
 * W35-S02 its AVX state for ptrace (0x1031). Every
 * value Go writes is checked
 * here: the frame goes back to ring 3 through IRETQ, and the FXSAVE image
 * through FXRSTOR, both of which #GP in ring 0 on bad input. */
#include "fpu.h"
#include "uthread.h"
#include "uspace.h"
#include "vmm.h"
#include "sched.h"
#include "trap.h"
#include "gdt.h"
#include "errno.h"
#include "lib_string.h"

#define RFLAGS_USER   0x00240DD5ull   /* CF PF AF ZF SF TF DF OF AC ID */
#define RFLAGS_IF_ON  (1ull << 9)
#define RFLAGS_FIXED  (1ull << 1)
#define FX_MXCSR      24              /* offset in the FXSAVE area */
#define MXCSR_VALID   0x0000FFBFu     /* the bits FXRSTOR accepts (MXCSR_MASK default) */
_Static_assert(FPU_HEADER_BYTES + FPU_AVX_BYTES == UXSTATE_BYTES, "NUCLEUS_ABI nu_uthread_xstate");

static int user_addr(uint64_t a) { return a < USER_VA_TOP; }

static int valid(const struct uregs *r) {
    return user_addr(r->rip) && user_addr(r->rsp) && user_addr(r->fs_base) && user_addr(r->gs_base);
}

static uint64_t clean_rflags(uint64_t v) { return (v & RFLAGS_USER) | RFLAGS_IF_ON | RFLAGS_FIXED; }

static void clean_fx(uint8_t *fx, const uint8_t *src) {
    memcpy(fx, src, 512);
    uint32_t mxcsr;
    memcpy(&mxcsr, fx + FX_MXCSR, 4);
    mxcsr &= MXCSR_VALID;
    memcpy(fx + FX_MXCSR, &mxcsr, 4);
}

static void to_frame(struct trap_frame *f, const struct uregs *r) {
    f->r15 = r->r15; f->r14 = r->r14; f->r13 = r->r13; f->r12 = r->r12;
    f->r11 = r->r11; f->r10 = r->r10; f->r9 = r->r9; f->r8 = r->r8;
    f->rbp = r->rbp; f->rdi = r->rdi; f->rsi = r->rsi; f->rdx = r->rdx;
    f->rcx = r->rcx; f->rbx = r->rbx; f->rax = r->rax;
    f->rip = r->rip; f->rflags = clean_rflags(r->rflags); f->rsp = r->rsp;
    f->cs = SEL_UCODE; f->ss = SEL_UDATA;
}

static void from_frame(struct uregs *r, const struct trap_frame *f) {
    r->r15 = f->r15; r->r14 = f->r14; r->r13 = f->r13; r->r12 = f->r12;
    r->r11 = f->r11; r->r10 = f->r10; r->r9 = f->r9; r->r8 = f->r8;
    r->rbp = f->rbp; r->rdi = f->rdi; r->rsi = f->rsi; r->rdx = f->rdx;
    r->rcx = f->rcx; r->rbx = f->rbx; r->rax = f->rax;
    r->rip = f->rip; r->rflags = f->rflags; r->rsp = f->rsp; r->pad = 0;
}

long uthread_regs(uint64_t tid, struct uregs *buf, int write) {
    uint64_t fl;
    struct thread *t = uthread_held(tid, &fl);
    long rc = 0;
    if (!t) rc = -EBUSY;
    else if (write && !valid(buf)) rc = -EINVAL;
    else if (write) {
        to_frame(t->uframe, buf);
        uint8_t legacy[FPU_LEGACY_BYTES];
        clean_fx(legacy, buf->fx);
        fpu_set_legacy(t->fx, legacy);   /* XRSTOR loads it (W20-S03) */
        thread_set_fs_base(t, buf->fs_base);
        thread_set_gs_base(t, buf->gs_base);
    } else {
        from_frame(buf, t->uframe);
        buf->fs_base = t->fs_base;
        buf->gs_base = t->gs_base;
        memcpy(buf->fx, t->fx, sizeof buf->fx);   /* the legacy part, saved when it was switched out */
    }
    uthread_unlock(fl);
    return rc;
}

/* uthread_xstate (W35-S02, NUCLEUS_ABI 0x1031): a held thread's XSAVE
 * header and AVX component, UXSTATE_BYTES at buf, for ptrace's
 * NT_X86_XSTATE. Read: the header with XCOMP_BV zero (the standard form)
 * and the AVX part, zeros when the header calls it unused (XSAVE did not
 * write it). Write: the AVX part and its XSTATE_BV bit from buf; the rest
 * of the header stays. The legacy part goes through uthread_regs. Returns
 * the XCR0 components kept; -ENODEV without AVX, -EBUSY unless Go holds
 * the thread. */
long uthread_xstate(uint64_t tid, uint8_t *buf, int write) {
    if (!g_fpu_xsave || !fpu_has_avx()) return -ENODEV;
    uint64_t fl;
    struct thread *t = uthread_held(tid, &fl);
    if (!t) { uthread_unlock(fl); return -EBUSY; }
    uint8_t *hdr = t->fx + FPU_LEGACY_BYTES, *avx = t->fx + FPU_AVX_OFFSET;
    uint64_t bv;
    memcpy(&bv, hdr, 8);
    if (write) {
        uint64_t want;
        memcpy(&want, buf, 8);
        bv = (bv & ~XSTATE_AVX) | (want & XSTATE_AVX) | XSTATE_X87_SSE;
        memcpy(hdr, &bv, 8);
        memcpy(avx, buf + FPU_HEADER_BYTES, FPU_AVX_BYTES);
    } else {
        memset(buf, 0, UXSTATE_BYTES);
        memcpy(buf, &bv, 8);
        if (bv & XSTATE_AVX) memcpy(buf + FPU_HEADER_BYTES, avx, FPU_AVX_BYTES);
    }
    uthread_unlock(fl);
    return (long)g_fpu_mask;
}

long uthread_create_from(uint64_t as, const struct uregs *buf) {
    struct addr_space *space = uspace_get(as);
    if (!space) return -EBADF;
    if (!valid(buf) || (buf->pad & ~UREGS_START_HELD)) return -EINVAL;
    struct trap_frame f;
    memset(&f, 0, sizeof f);
    to_frame(&f, buf);
    static uint8_t fx[512] __attribute__((aligned(16)));   /* serialised by the caller (Go's dispatcher) */
    clean_fx(fx, buf->fx);
    uspace_thread_ref(as, +1);
    struct thread *t = thread_create_user("user", &f, buf->fs_base, buf->gs_base, space->pt.root, as, fx,
                                          (buf->pad & UREGS_START_HELD) != 0);
    if (!t) {
        uspace_thread_ref(as, -1);
        return -EAGAIN;
    }
    return (long)thread_id(t);
}

long uthread_set_space(uint64_t tid, uint64_t as) {
    struct addr_space *space = uspace_get(as);
    if (!space) return -EBADF;
    uint64_t fl;
    struct thread *t = uthread_held(tid, &fl);
    if (!t) { uthread_unlock(fl); return -EBUSY; }
    uint64_t old = t->uspace;
    t->uspace = as;
    t->cr3 = space->pt.root;              /* loaded when it is scheduled next */
    uthread_unlock(fl);
    uspace_thread_ref(as, +1);
    uspace_thread_ref(old, -1);
    return 0;
}
