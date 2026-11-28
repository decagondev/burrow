/* burrow/pledge.h - OpenBSD's pledge(2) and unveil(2) on Burrow (W38-S04):
 * Burrow's calls 0x4010 and 0x4011, which Linux does not have (ENOSYS
 * there). pledge(promises, execpromises): space-separated promises
 * (stdio rpath wpath cpath dpath inet unix dns fattr chown flock getpw
 * sendfd recvfd tty proc exec id prot_exec settime ps vminfo error audio
 * video unveil), either NULL to leave it; they only shrink, and a call
 * outside them kills with SIGABRT (ENOSYS under "error"). unveil(path,
 * "rwxc"): once called, only unveiled paths may be used, with those
 * rights; unveil(NULL, NULL) locks it; execve drops it. Never more than
 * syscall(2) wrappers. Docs: docs/04-plan/waves/WAVE-38-sandboxing.md (S04). */
#ifndef BURROW_PLEDGE_H
#define BURROW_PLEDGE_H

#define BURROW_SYS_pledge 0x4010
#define BURROW_SYS_unveil 0x4011

long syscall(long, ...);

static inline int pledge(const char *promises, const char *execpromises) {
    return (int)syscall(BURROW_SYS_pledge, promises, execpromises);
}

static inline int unveil(const char *path, const char *permissions) {
    return (int)syscall(BURROW_SYS_unveil, path, permissions);
}

#endif
