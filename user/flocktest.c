/* flocktest.c - flock(2) locks kept with Linux's rules (W43-S02): shared
 * beside shared; exclusive refused with LOCK_NB (EWOULDBLOCK); a blocked
 * waiter woken by LOCK_UN and by the holder's last close; conversion both
 * ways; EINTR from a signal without SA_RESTART and the wait going on with
 * it; fork and dup sharing one description's lock; a hard link the same
 * file; fcntl's record locks apart. Each case prints "flocktest: <case>
 * ok", then "flocktest: ok"; a failed check prints FAIL and exits 1. Runs
 * on the host's Linux and on Burrow (make ports-smoke) in the directory
 * named first (default /tmp). Never leaves a child running.
 * Docs: docs/04-plan/waves/WAVE-43-go-toolchain.md. */
#define _GNU_SOURCE
#include <errno.h>
#include <fcntl.h>
#include <signal.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/file.h>
#include <sys/time.h>
#include <sys/wait.h>
#include <time.h>
#include <unistd.h>

static char path[256], link_path[256];

static void fail(const char *what) {
    printf("flocktest: FAIL %s (errno %d)\n", what, errno);
    exit(1);
}

static int opened(const char *p) {
    int fd = open(p, O_RDWR | O_CREAT, 0644);
    if (fd < 0) fail("open");
    return fd;
}

static void nap_ms(long ms) {
    struct timespec ts = {ms / 1000, (ms % 1000) * 1000000};
    while (nanosleep(&ts, &ts) < 0 && errno == EINTR) {}
}

static int refused(int fd, int op) {
    return flock(fd, op | LOCK_NB) < 0 && errno == EWOULDBLOCK;
}

/* waiter forks a child that closes its copy of held (the holder's
 * description), opens the file itself and takes op blocking, then reports
 * through a pipe; it returns the child and the pipe's read end. */
static pid_t waiter(int op, int held, int *rd) {
    int p[2];
    if (pipe(p) < 0) fail("pipe");
    pid_t kid = fork();
    if (kid < 0) fail("fork");
    if (kid == 0) {
        close(p[0]);
        close(held);
        int fd = opened(path);
        char c = flock(fd, op) == 0 ? 'y' : 'n';
        if (write(p[1], &c, 1) != 1) _exit(2);
        _exit(0);
    }
    close(p[1]);
    *rd = p[0];
    return kid;
}

/* granted says whether the waiter has answered within ms (y: locked). */
static int answered(int rd, long ms) {
    fcntl(rd, F_SETFL, O_NONBLOCK);
    for (long t = 0; t < ms; t += 10) {
        char c;
        if (read(rd, &c, 1) == 1) return c == 'y' ? 1 : -1;
        nap_ms(10);
    }
    return 0;
}

static void shared_and_exclusive(void) {
    int a = opened(path), b = opened(path);
    if (flock(a, LOCK_SH) < 0 || flock(b, LOCK_SH | LOCK_NB) < 0) fail("shared beside shared");
    if (!refused(b, LOCK_EX)) fail("exclusive beside another's shared was not EWOULDBLOCK");
    /* the refused conversion dropped b's shared lock (not atomic, as Linux) */
    if (flock(a, LOCK_EX | LOCK_NB) < 0) fail("upgrade after the other went");
    if (!refused(b, LOCK_SH)) fail("shared beside an exclusive was not EWOULDBLOCK");
    if (flock(a, LOCK_SH) < 0 || flock(b, LOCK_SH | LOCK_NB) < 0) fail("downgrade lets another share");
    if (flock(a, LOCK_SH | LOCK_EX) == 0 || errno != EINVAL) fail("LOCK_SH|LOCK_EX was not EINVAL");
    close(a), close(b);
    printf("flocktest: shared-exclusive ok\n");
}

static void woken(void) {
    int a = opened(path), rd;
    if (flock(a, LOCK_EX) < 0) fail("lock");
    pid_t kid = waiter(LOCK_EX, a, &rd);
    if (answered(rd, 200) != 0) fail("the waiter did not wait");
    flock(a, LOCK_UN);
    if (answered(rd, 3000) != 1) fail("the waiter was not woken by LOCK_UN");
    waitpid(kid, 0, 0);
    close(rd);
    if (flock(a, LOCK_EX | LOCK_NB) < 0) fail("the waiter's exit did not free the lock");
    kid = waiter(LOCK_SH, a, &rd);
    if (answered(rd, 200) != 0) fail("the second waiter did not wait");
    close(a);
    if (answered(rd, 3000) != 1) fail("the waiter was not woken by the last close");
    waitpid(kid, 0, 0);
    close(rd);
    printf("flocktest: woken ok\n");
}

static void shared_description(void) {
    int a = opened(path), other = opened(path);
    if (flock(a, LOCK_EX) < 0) fail("lock");
    int d = dup(a);
    close(a);
    if (!refused(other, LOCK_SH)) fail("closing one of two descriptors dropped the lock");
    pid_t kid = fork();
    if (kid == 0) /* the same description: held already, and converted for both */
        _exit(flock(d, LOCK_EX | LOCK_NB) == 0 ? 0 : 1);
    int st;
    waitpid(kid, &st, 0);
    if (!WIFEXITED(st) || WEXITSTATUS(st) != 0) fail("a fork's copy of the description did not hold the lock");
    if (!refused(other, LOCK_SH)) fail("the child's exit dropped a lock its parent's descriptor still holds");
    close(d);
    if (flock(other, LOCK_SH | LOCK_NB) < 0) fail("the last close did not drop the lock");
    close(other);
    printf("flocktest: fork-dup ok\n");
}

static void same_file(void) {
    unlink(link_path);
    if (link(path, link_path) < 0) fail("link");
    int a = opened(path), b = opened(link_path);
    if (flock(a, LOCK_EX) < 0) fail("lock");
    if (!refused(b, LOCK_SH)) fail("a hard link was another file");
    int c = opened(path); /* two opens in one process: two descriptions */
    if (!refused(c, LOCK_EX)) fail("a second open in the same process did not conflict");
    close(a), close(b), close(c);
    unlink(link_path);
    printf("flocktest: same-file ok\n");
}

static void apart_from_fcntl(void) {
    int a = opened(path), b = opened(path);
    if (flock(a, LOCK_EX) < 0) fail("lock");
    struct flock fl = {.l_type = F_WRLCK, .l_whence = SEEK_SET};
    if (fcntl(b, F_SETLK, &fl) < 0) fail("a record lock beside a flock");
    fl.l_type = F_UNLCK;
    fcntl(b, F_SETLK, &fl);
    close(a), close(b);
    printf("flocktest: apart-from-fcntl ok\n");
}

static volatile int rang;
static void ring(int sig) { (void)sig, rang++; }

/* interrupted: a timer's signal ends a blocked flock with EINTR, unless
 * SA_RESTART: then the handler runs and the wait goes on. */
static void interrupted(int restart) {
    int a = opened(path);
    if (flock(a, LOCK_EX) < 0) fail("lock");
    pid_t kid = fork();
    if (kid == 0) {
        close(a);
        struct sigaction sa = {.sa_handler = ring, .sa_flags = restart ? SA_RESTART : 0};
        sigaction(SIGALRM, &sa, 0);
        struct itimerval it = {.it_value = {0, 100000}};
        setitimer(ITIMER_REAL, &it, 0);
        int fd = opened(path);
        int r = flock(fd, LOCK_EX);
        if (restart) _exit(r == 0 && rang == 1 ? 0 : 1);
        _exit(r < 0 && errno == EINTR && rang == 1 ? 0 : 1);
    }
    if (restart) {
        nap_ms(400); /* the signal has come and gone; the child still waits */
        flock(a, LOCK_UN);
    }
    int st;
    waitpid(kid, &st, 0);
    if (!WIFEXITED(st) || WEXITSTATUS(st) != 0) fail(restart ? "SA_RESTART did not go on waiting" : "a signal did not end the wait with EINTR");
    close(a);
    printf("flocktest: %s ok\n", restart ? "restart" : "eintr");
}

int main(int argc, char **argv) {
    const char *dir = argc > 1 ? argv[1] : "/tmp";
    snprintf(path, sizeof path, "%s/flocktest.lk", dir);
    snprintf(link_path, sizeof link_path, "%s/flocktest.ln", dir);
    setvbuf(stdout, 0, _IONBF, 0);
    shared_and_exclusive();
    woken();
    shared_description();
    same_file();
    apart_from_fcntl();
    interrupted(0);
    interrupted(1);
    unlink(path);
    printf("flocktest: ok\n");
    return 0;
}
