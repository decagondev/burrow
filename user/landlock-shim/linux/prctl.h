/* landlock-shim/linux/prctl.h - empty on purpose (W38-S03): Linux's
 * samples/landlock/sandboxer.c includes <linux/prctl.h> and <sys/prctl.h>,
 * and musl's sys/prctl.h defines the same PR_* names, so the two clash.
 * Only user/sandboxer.c is built with this directory first on its path.
 * Docs: docs/04-plan/waves/WAVE-38-sandboxing.md (S03). */
