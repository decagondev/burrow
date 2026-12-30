/* burrow-pledge.h - pledge(2) for mandoc (W58-S01), put before each of its
 * files by scripts/man.sh, so that man, apropos and makewhatis give up what
 * they do not need, as on OpenBSD where they come from. The same static
 * makewhatis runs on the build host, whose kernel has no such call: ENOSYS
 * is success there. Must include nothing: mandoc's files choose their
 * feature macros first. OpenBSD's "tmppath" is not a promise here;
 * man.sh writes rpath, wpath and cpath in its place.
 * Docs: docs/04-plan/waves/WAVE-58-manual.md (S01), pledge(2). */
#ifndef MANDOC_BURROW_PLEDGE_H
#define MANDOC_BURROW_PLEDGE_H

long syscall(long, ...);
int *__errno_location(void);

static inline int burrow_pledge(const char *promises, const char *execpromises) {
    long r = syscall(0x4010, promises, execpromises);
    return r == -1 && *__errno_location() == 38 /* ENOSYS */ ? 0 : (int)r;
}
#define pledge burrow_pledge

#endif
