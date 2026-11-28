/* wxtest.c - W^X for programs (W38-S05): writable and executable memory
 * at once refused by mmap and mprotect (EACCES), a JIT's write-then-protect
 * allowed and its code run, a program with a .note.burrow.wxneeded section
 * (wxtest-needed, the same program with the note) exempt, and PROT_NONE
 * making a touched page fault. On a kernel without W^X (the host's Linux:
 * /proc/sys/kernel/ostype says Linux) the refusals are skipped. Prints
 * "wxtest: <case> ok|FAIL|skipped" lines, then "wxtest: ok" or "FAIL".
 * Docs: docs/04-plan/waves/WAVE-38-sandboxing.md (S05). */
#define _GNU_SOURCE
#include <errno.h>
#include <fcntl.h>
#include <setjmp.h>
#include <signal.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/mman.h>
#include <sys/wait.h>
#include <unistd.h>

static int failures;
static sigjmp_buf back;
static void segv(int sig) { siglongjmp(back, sig); }

static void say(const char *name, int ok) {
    printf("wxtest: %s %s\n", name, ok ? "ok" : "FAIL");
    failures += !ok;
}

/* rwx is a mapping both writable and executable: 0 if granted */
static int rwx(void) {
    void *m = mmap(0, 4096, PROT_READ | PROT_WRITE | PROT_EXEC, MAP_PRIVATE | MAP_ANONYMOUS, -1, 0);
    return m == MAP_FAILED ? errno : 0;
}

/* run runs prog --rwx and returns its exit status */
static int run(const char *prog) {
    pid_t pid = fork();
    if (pid == 0) {
        execl(prog, prog, "--rwx", (char *)0);
        _exit(127);
    }
    int st;
    waitpid(pid, &st, 0);
    return WIFEXITED(st) ? WEXITSTATUS(st) : 128 + WTERMSIG(st);
}

int main(int argc, char **argv) {
    if (argc > 1 && strcmp(argv[1], "--rwx") == 0)
        return rwx() == 0 ? 0 : 1;
    setvbuf(stdout, NULL, _IONBF, 0);
    char os[32] = "";
    int fd = open("/proc/sys/kernel/ostype", O_RDONLY);
    if (fd >= 0) {
        ssize_t n = read(fd, os, sizeof os - 1);
        os[n > 0 ? n : 0] = 0;
        close(fd);
    }
    int wx = strncmp(os, "Linux", 5) != 0; /* Burrow enforces W^X */
    if (wx) {
        say("mmap-rwx", rwx() == EACCES);
        void *m = mmap(0, 4096, PROT_READ | PROT_WRITE, MAP_PRIVATE | MAP_ANONYMOUS, -1, 0);
        say("mprotect-rwx", m != MAP_FAILED && mprotect(m, 4096, PROT_READ | PROT_WRITE | PROT_EXEC) == -1 &&
                                errno == EACCES);
        say("note", argc > 1 && run(argv[1]) == 0 && run("/proc/self/exe") == 1);
    } else {
        printf("wxtest: mmap-rwx skipped (no W^X)\nwxtest: mprotect-rwx skipped (no W^X)\nwxtest: note skipped (no W^X)\n");
    }
    unsigned char *code = mmap(0, 4096, PROT_READ | PROT_WRITE, MAP_PRIVATE | MAP_ANONYMOUS, -1, 0);
    int jit = code != MAP_FAILED;
    if (jit) {
        static const unsigned char ret42[] = {0xB8, 42, 0, 0, 0, 0xC3}; /* mov eax, 42; ret */
        memcpy(code, ret42, sizeof ret42);
        jit = mprotect(code, 4096, PROT_READ | PROT_EXEC) == 0 && ((int (*)(void))code)() == 42;
    }
    say("jit", jit);
    volatile unsigned char *p = mmap(0, 4096, PROT_READ | PROT_WRITE, MAP_PRIVATE | MAP_ANONYMOUS, -1, 0);
    p[0] = 7; /* touched */
    signal(SIGSEGV, segv);
    int faulted = 0;
    if (mprotect((void *)p, 4096, PROT_NONE) == 0) {
        if (sigsetjmp(back, 1) == 0)
            (void)p[0];
        else
            faulted = 1;
    }
    signal(SIGSEGV, SIG_DFL);
    int back_ok = mprotect((void *)p, 4096, PROT_READ) == 0;
    int kept = back_ok && p[0] == 7;
    if (!(faulted && kept))
        printf("wxtest: prot-none: faulted %d, mprotect back %d, value kept %d\n", faulted, back_ok, kept);
    say("prot-none", faulted && kept);
    printf("wxtest: %s\n", failures ? "FAIL" : "ok");
    return failures != 0;
}
