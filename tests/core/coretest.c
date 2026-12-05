/* coretest.c - core dumps on Burrow (W44-S05, make core-smoke): the
 * programs that dump and the checks of what they leave. Modes:
 *   coretest info            RLIMIT_CORE, core_pattern and coredump_filter
 *   coretest segv            three threads (one blocked in read, one
 *                            spinning), a page marked MADV_DONTDUMP, then a
 *                            write through NULL in crash_here()
 *   coretest abort           abort()
 *   coretest run MODE LIMIT  forks, sets RLIMIT_CORE to LIMIT bytes in the
 *                            child, runs coretest MODE there and reports
 *                            WTERMSIG, WCOREDUMP and waitid's si_code
 *   coretest inspect FILE    reads a core: ELF type, threads (NT_PRSTATUS),
 *                            NT_SIGINFO's signal, the markers in it
 * Every line starts "ct:". Built -g -O0 so that gdb names the functions
 * (tests/core/check.sh on Burrow, the host's gdb on the copy). Must never
 * leave a child running. */
#define _GNU_SOURCE
#include <elf.h>
#include <fcntl.h>
#include <pthread.h>
#include <signal.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/mman.h>
#include <sys/resource.h>
#include <sys/stat.h>
#include <sys/wait.h>
#include <unistd.h>

/* the markers are made at run time, so that no copy of them lies in the
 * program's own pages: "kept-marker-44" on the heap, "dontdump-secret-
 * marker-44" in the page marked MADV_DONTDUMP */
static void marker(char *dst, const char *what) { sprintf(dst, "%s-%s-%d", what, "marker", 44); }

/* secret_into writes "dontdump-secret-marker-44" straight into dst, a byte
 * at a time from its letters shifted by one, so that no copy is left on the
 * stack (sprintf's leaves one there, which a core rightly holds) */
static void secret_into(volatile char *dst) {
    static const char shifted[] = "epouevnq.tfdsfu.nbslfs.55";
    for (int i = 0; shifted[i]; i++)
        dst[i] = shifted[i] - 1;
    dst[sizeof shifted - 1] = 0;
}
static volatile int spinning;
static int fds[2];

static void show(const char *path) {
    char b[200] = "";
    int fd = open(path, O_RDONLY);
    if (fd >= 0) {
        ssize_t n = read(fd, b, sizeof b - 1);
        b[n > 0 ? n : 0] = 0;
        close(fd);
    }
    b[strcspn(b, "\n")] = 0;
    printf("ct: %s %s\n", path, b);
}

static int info(void) {
    struct rlimit r;
    getrlimit(RLIMIT_CORE, &r);
    printf("ct: limit soft %s hard %s\n", r.rlim_cur == 0 ? "0" : "other",
           r.rlim_max == RLIM_INFINITY ? "unlimited" : "other");
    show("/proc/sys/kernel/core_pattern");
    show("/proc/self/coredump_filter");
    return 0;
}

void *blocked_reader(void *arg) {
    char c;
    (void)arg;
    read(fds[0], &c, 1); /* nobody writes: blocked until the end */
    return 0;
}

void *spinning_worker(void *arg) {
    (void)arg;
    for (spinning = 1;;)
        spinning++;
    return 0;
}

void crash_here(volatile int *where) { *where = 1; }

static int segv(void) {
    pthread_t a, b;
    char *heap = malloc(4096);
    marker(heap, "kept");
    char *hidden = mmap(0, 4096, PROT_READ | PROT_WRITE, MAP_PRIVATE | MAP_ANONYMOUS, -1, 0);
    secret_into(hidden);
    madvise(hidden, 4096, MADV_DONTDUMP);
    pipe(fds);
    pthread_create(&a, 0, blocked_reader, 0);
    pthread_create(&b, 0, spinning_worker, 0);
    while (spinning < 1000)
        ;
    usleep(100000); /* the reader is in read by now */
    crash_here(0);
    return 1;
}

static int run(const char *self, const char *mode, const char *limit) {
    pid_t pid = fork();
    if (pid == 0) {
        struct rlimit r = {strtoull(limit, 0, 0), RLIM_INFINITY};
        setrlimit(RLIMIT_CORE, &r);
        execl(self, self, mode, (char *)0);
        _exit(127);
    }
    siginfo_t si = {0};
    int st;
    waitid(P_PID, pid, &si, WEXITED | WNOWAIT);
    waitpid(pid, &st, 0);
    printf("ct: run %s limit %s sig %d core %d code %d\n", mode, limit, WIFSIGNALED(st) ? WTERMSIG(st) : 0,
           WIFSIGNALED(st) && WCOREDUMP(st) ? 1 : 0, si.si_code);
    return 0;
}

static int contains(const char *b, size_t n, const char *s) { return memmem(b, n, s, strlen(s)) != 0; }

static int inspect(const char *path) {
    int fd = open(path, O_RDONLY);
    struct stat sb;
    if (fd < 0 || fstat(fd, &sb) < 0) {
        printf("ct: inspect %s missing\n", path);
        return 1;
    }
    char *b = malloc(sb.st_size + 1);
    size_t n = 0;
    for (ssize_t k; n < (size_t)sb.st_size && (k = read(fd, b + n, sb.st_size - n)) > 0;)
        n += k;
    close(fd);
    Elf64_Ehdr *eh = (Elf64_Ehdr *)b;
    if (n < sizeof *eh || memcmp(eh->e_ident, ELFMAG, SELFMAG) || eh->e_type != ET_CORE) {
        printf("ct: inspect %s not a core\n", path);
        return 1;
    }
    int threads = 0, sig = 0, loads = 0;
    Elf64_Phdr *ph = (Elf64_Phdr *)(b + eh->e_phoff);
    for (int i = 0; i < eh->e_phnum; i++) {
        if (ph[i].p_type == PT_LOAD)
            loads++;
        if (ph[i].p_type != PT_NOTE)
            continue;
        for (size_t o = ph[i].p_offset; o + 12 <= ph[i].p_offset + ph[i].p_filesz;) {
            Elf64_Nhdr *nh = (Elf64_Nhdr *)(b + o);
            char *desc = b + o + 12 + ((nh->n_namesz + 3) & ~3);
            if (nh->n_type == NT_PRSTATUS)
                threads++;
            if (nh->n_type == NT_SIGINFO)
                sig = ((siginfo_t *)desc)->si_signo;
            o += 12 + ((nh->n_namesz + 3) & ~3) + ((nh->n_descsz + 3) & ~3);
        }
    }
    char kept[40], secret[40];
    marker(kept, "kept");
    marker(secret, "dontdump-secret");
    printf("ct: inspect %s threads %d sig %d loads %s kept %d secret %d\n", path, threads, sig,
           loads > 3 ? "many" : "few", contains(b, n, kept), contains(b, n, secret));
    return 0;
}

int main(int argc, char **argv) {
    setvbuf(stdout, 0, _IONBF, 0);
    if (argc == 2 && !strcmp(argv[1], "info"))
        return info();
    if (argc == 2 && !strcmp(argv[1], "segv"))
        return segv();
    if (argc == 2 && !strcmp(argv[1], "abort"))
        abort();
    if (argc == 4 && !strcmp(argv[1], "run"))
        return run(argv[0], argv[2], argv[3]);
    if (argc == 3 && !strcmp(argv[1], "inspect"))
        return inspect(argv[2]);
    fprintf(stderr, "usage: coretest info|segv|abort|run MODE LIMIT|inspect FILE\n");
    return 2;
}
