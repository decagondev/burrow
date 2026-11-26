/* stoptest.c - stopped processes (W35-S01): SIGSTOP and SIGCONT on a
 * computing child (waitpid's WUNTRACED and WCONTINUED, /proc's state T,
 * SIGKILL ending it while stopped); a child stopped in a blocking read whose
 * read completes after SIGCONT; SIGCHLD with CLD_STOPPED to a parent with
 * an SA_SIGINFO handler and none with SA_NOCLDSTOP; waitid's WSTOPPED; a
 * child with a second thread spinning on a shared counter, which stands
 * still while the child is stopped. Prints "stoptest: ok" when every check
 * holds; passes on the host's Linux too. Never leaves a child behind: each
 * is killed and reaped. Docs: docs/04-plan/waves/WAVE-35-debugging.md. */
#define _GNU_SOURCE
#include <pthread.h>
#include <signal.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/mman.h>
#include <sys/wait.h>
#include <time.h>
#include <unistd.h>

static int failures;
static volatile sig_atomic_t chld_code, chld_status, chld_count;

static void check(int ok, const char *what) {
    printf("stoptest: %s %s\n", what, ok ? "ok" : "FAIL");
    failures += !ok;
}

static void nap(long ms) {
    struct timespec ts = {ms / 1000, (ms % 1000) * 1000000};
    while (nanosleep(&ts, &ts) != 0) {
    }
}

static char proc_state(pid_t pid) { /* the field after "(comm)" in /proc/<pid>/stat */
    char path[64], buf[512];
    snprintf(path, sizeof path, "/proc/%d/stat", (int)pid);
    FILE *f = fopen(path, "r");
    if (!f) return '?';
    size_t n = fread(buf, 1, sizeof buf - 1, f);
    fclose(f);
    buf[n] = 0;
    char *p = strrchr(buf, ')');
    return p && p[1] && p[2] ? p[2] : '?';
}

static void on_chld(int sig, siginfo_t *si, void *uc) {
    (void)sig, (void)uc;
    chld_code = si->si_code, chld_status = si->si_status, chld_count++;
}

static pid_t spinner(void) {
    pid_t pid = fork();
    if (pid == 0) {
        for (;;) {
        }
    }
    return pid;
}

static void stop_and_continue(void) {
    pid_t pid = spinner();
    int st = 0;
    kill(pid, SIGSTOP);
    check(waitpid(pid, &st, WUNTRACED) == pid && WIFSTOPPED(st) && WSTOPSIG(st) == SIGSTOP, "stopped");
    check(proc_state(pid) == 'T', "proc state T");
    check(waitpid(pid, &st, WUNTRACED | WNOHANG) == 0, "stop reported once");
    kill(pid, SIGCONT);
    check(waitpid(pid, &st, WCONTINUED) == pid && WIFCONTINUED(st), "continued");
    kill(pid, SIGSTOP);
    waitpid(pid, &st, WUNTRACED);
    kill(pid, SIGKILL);
    check(waitpid(pid, &st, 0) == pid && WIFSIGNALED(st) && WTERMSIG(st) == SIGKILL, "killed while stopped");
}

static void stopped_read(void) {
    int fds[2], st = 0;
    pipe(fds);
    pid_t pid = fork();
    if (pid == 0) {
        char c = 0;
        close(fds[1]);
        _exit(read(fds[0], &c, 1) == 1 ? c : 99);
    }
    close(fds[0]);
    nap(50); /* in read */
    kill(pid, SIGSTOP);
    waitpid(pid, &st, WUNTRACED);
    kill(pid, SIGCONT);
    waitpid(pid, &st, WCONTINUED);
    write(fds[1], "\x2a", 1);
    close(fds[1]);
    check(waitpid(pid, &st, 0) == pid && WIFEXITED(st) && WEXITSTATUS(st) == 42, "read after a stop");
}

static void sigchld_and_waitid(void) {
    struct sigaction sa = {0};
    sa.sa_sigaction = on_chld;
    sa.sa_flags = SA_SIGINFO | SA_RESTART;
    sigaction(SIGCHLD, &sa, NULL);
    pid_t pid = spinner();
    setpgid(pid, pid); /* a job of its own, as a shell makes it: SIGTSTP stops */
    kill(pid, SIGTSTP);
    siginfo_t si = {0};
    check(waitid(P_PID, pid, &si, WSTOPPED) == 0 && si.si_code == CLD_STOPPED && si.si_status == SIGTSTP, "waitid stopped");
    for (int i = 0; i < 100 && chld_count == 0; i++) nap(10);
    check(chld_count == 1 && chld_code == CLD_STOPPED && chld_status == SIGTSTP, "SIGCHLD CLD_STOPPED");
    sa.sa_flags |= SA_NOCLDSTOP;
    sigaction(SIGCHLD, &sa, NULL);
    kill(pid, SIGCONT);
    nap(100);
    check(chld_count == 1, "SA_NOCLDSTOP");
    kill(pid, SIGKILL);
    waitpid(pid, NULL, 0);
    signal(SIGCHLD, SIG_DFL);
}

static volatile unsigned long *counter;

static void *spin(void *arg) {
    (void)arg;
    for (;;) (*counter)++;
    return NULL;
}

static void stopped_threads(void) {
    counter = mmap(NULL, 4096, PROT_READ | PROT_WRITE, MAP_SHARED | MAP_ANONYMOUS, -1, 0);
    pid_t pid = fork();
    if (pid == 0) {
        pthread_t th;
        pthread_create(&th, NULL, spin, NULL);
        for (;;) pause();
    }
    nap(100);
    kill(pid, SIGSTOP);
    waitpid(pid, NULL, WUNTRACED);
    nap(50);
    unsigned long a = *counter;
    nap(200);
    unsigned long b = *counter;
    check(a != 0 && a == b, "thread stands still");
    kill(pid, SIGCONT);
    nap(200);
    check(*counter > b, "thread runs again");
    kill(pid, SIGKILL);
    waitpid(pid, NULL, 0);
}

int main(void) {
    setvbuf(stdout, NULL, _IONBF, 0);
    stop_and_continue();
    stopped_read();
    sigchld_and_waitid();
    stopped_threads();
    printf(failures ? "stoptest: FAIL (%d)\n" : "stoptest: ok\n", failures);
    return failures != 0;
}
