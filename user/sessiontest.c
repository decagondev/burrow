// sessiontest.c - sessions and their terminal (W59-S02, BUG-0328): who gets
// a controlling terminal, by TIOCSCTTY or by opening one, and who hears of
// it when the session's leader ends, lets go of the terminal, or when the
// terminal's other end closes. Each case runs in a session of its own on a
// new pseudo-terminal; never touches the console. The same binary runs on
// the host's Linux first (make ports-smoke), then on Burrow.
// Docs: docs/04-plan/waves/WAVE-59-loose-ends.md.
#define _GNU_SOURCE
#include <errno.h>
#include <fcntl.h>
#include <pty.h>
#include <signal.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/ioctl.h>
#include <sys/prctl.h>
#include <sys/wait.h>
#include <termios.h>
#include <unistd.h>

enum { WAIT_S = 5, ALIVE = -1 };

static int fails, master, slave;
static char name[64];

static void check(int ok, const char *what) {
    printf("sessiontest: %s %s\n", what, ok ? "ok" : "FAIL");
    fflush(stdout);
    if (!ok)
        fails++;
}

static void pair(void) {
    if (openpty(&master, &slave, name, NULL, NULL) < 0) {
        printf("sessiontest: openpty FAIL (errno %d)\n", errno);
        exit(1);
    }
}

static void unpair(void) {
    if (master >= 0)
        close(master);
    close(slave);
}

// tty_errno is what opening /dev/tty says (0: it opens).
static int tty_errno(void) {
    int t = open("/dev/tty", O_RDWR | O_NOCTTY);
    if (t < 0)
        return errno;
    close(t);
    return 0;
}

// result runs fn in a new session and returns its exit status, 0 for right.
static int result(int (*fn)(void)) {
    pid_t p = fork();
    if (p == 0) {
        setsid();
        _exit(fn());
    }
    int st = 0;
    waitpid(p, &st, 0);
    return WIFEXITED(st) ? WEXITSTATUS(st) : 128 + WTERMSIG(st);
}

static int by_opening(void) {
    if (tty_errno() != ENXIO)
        return 1;
    int a = open(name, O_RDWR | O_NOCTTY);
    if (a < 0 || tty_errno() != ENXIO)
        return 2;
    if (open(name, O_WRONLY) < 0 || tty_errno() != ENXIO)
        return 3; // write only: none
    int b = open(name, O_RDWR);
    if (b < 0 || tty_errno() != 0)
        return 4;
    if (tcgetsid(b) != getpid() || tcgetpgrp(b) != getpid())
        return 5;
    return 0;
}

static int child_opens(void) { // not a leader: opening gives nothing
    pid_t p = fork();
    if (p == 0) {
        int fd = open(name, O_RDWR);
        int e = ioctl(slave, TIOCSCTTY, 0) < 0 ? errno : 0;
        _exit(fd >= 0 && tty_errno() == ENXIO && e == EPERM ? 0 : 1);
    }
    int st;
    waitpid(p, &st, 0);
    return st != 0;
}

static int rules(void) {
    int m2, s2;
    if (tcgetsid(slave) != -1 || errno != ENOTTY || tcgetpgrp(slave) != -1 || errno != ENOTTY)
        return 1;
    if (ioctl(slave, TIOCSCTTY, 0) != 0 || ioctl(slave, TIOCSCTTY, 0) != 0)
        return 2; // its own again is fine
    if (openpty(&m2, &s2, NULL, NULL, NULL) < 0 || ioctl(s2, TIOCSCTTY, 0) == 0 || errno != EPERM)
        return 3; // one terminal for a session
    pid_t p = fork();
    if (p == 0) {
        setsid();
        _exit(ioctl(slave, TIOCSCTTY, 0) < 0 && errno == EPERM ? 0 : 1); // somebody else's
    }
    int st;
    waitpid(p, &st, 0);
    return st == 0 ? 0 : 4;
}

// ---- who hears of the end ----

static int pids[2]; // a pipe: the leader tells its jobs' numbers through it

// job starts one and waits until it has taken its place, so that their
// numbers come in the order they were started in (BUG-0344).
static pid_t job(int foreground, int stop) {
    int ready[2];
    char c = 0;
    pipe(ready);
    pid_t p = fork();
    if (p == 0) {
        setpgid(0, 0);
        signal(SIGTTOU, SIG_IGN);
        if (foreground)
            tcsetpgrp(slave, getpid());
        signal(SIGTTOU, SIG_DFL);
        close(master);
        write(ready[1], &c, 1);
        if (stop)
            raise(SIGSTOP);
        for (;;)
            pause();
    }
    int st;
    if (stop)
        waitpid(p, &st, WUNTRACED);
    read(ready[0], &c, 1);
    close(ready[0]);
    close(ready[1]);
    write(pids[1], &p, sizeof p);
    return p;
}

// ended is the signal that ended p within a while, or ALIVE.
static int ended(pid_t p, int while_ms) {
    for (int ms = 0; ms <= while_ms; ms += 10) {
        int st;
        if (waitpid(p, &st, WNOHANG) == p)
            return WIFSIGNALED(st) ? WTERMSIG(st) : 1000 + WEXITSTATUS(st);
        usleep(10000);
    }
    return ALIVE;
}

enum how { EXITS, LETS_GO, MASTER_CLOSES };

// jobs starts a session with a job in the foreground, one that is stopped
// and one that runs in the background, ends it as how says, and gives what
// became of the leader and the three.
static void jobs(enum how how, int got[4]) {
    pair();
    pipe(pids);
    int go[2];
    pipe(go);
    pid_t leader = fork();
    if (leader == 0) {
        close(go[1]); // the jobs must not hold it: the read below would never end
        setsid();
        ioctl(slave, TIOCSCTTY, 0);
        pid_t front = job(1, 0);
        job(0, 1);
        job(0, 0);
        close(master);
        char c;
        read(go[0], &c, 1); // the parent has all the numbers
        if (how == EXITS)
            _exit(0);
        if (how == LETS_GO)
            _exit(ioctl(slave, TIOCNOTTY) == 0 && tty_errno() == ENXIO && ended(front, WAIT_S * 1000) == SIGHUP ? 0 : 1);
        for (;;)
            pause();
    }
    close(go[0]);
    pid_t p[4] = {leader};
    for (int i = 1; i < 4; i++)
        read(pids[0], &p[i], sizeof p[i]);
    usleep(100000);
    close(go[1]);
    if (how == MASTER_CLOSES) {
        close(master);
        master = -1;
    }
    got[0] = ended(p[0], WAIT_S * 1000);
    got[1] = how == LETS_GO ? ALIVE : ended(p[1], WAIT_S * 1000); // the leader has seen it end
    got[2] = ended(p[2], WAIT_S * 1000);
    got[3] = ended(p[3], 200);
    for (int i = 1; i < 4; i++)
        if (kill(p[i], SIGKILL) == 0)
            waitpid(p[i], NULL, 0);
    unpair();
    close(pids[0]);
    close(pids[1]);
}

int main(void) {
    int g[4];
    alarm(60);
    prctl(PR_SET_CHILD_SUBREAPER, 1); // the jobs come to us when their leader ends
    pair();
    check(result(by_opening) == 0, "opening-gives-it");
    unpair();
    pair();
    check(result(child_opens) == 0, "leaders-only");
    unpair();
    pair();
    check(result(rules) == 0, "tiocsctty-rules");
    unpair();
    jobs(EXITS, g);
    check(g[0] == 1000 && g[1] == SIGHUP, "exit-foreground");
    check(g[2] == SIGHUP, "exit-stopped");
    check(g[3] == ALIVE, "exit-background");
    jobs(LETS_GO, g);
    check(g[0] == 1000 && g[2] == SIGHUP && g[3] == ALIVE, "tiocnotty");
    jobs(MASTER_CLOSES, g);
    check(g[0] == SIGHUP && g[1] == SIGHUP, "hangup");
    check(g[2] == SIGHUP && g[3] == ALIVE, "hangup-jobs");
    if (fails)
        return 1;
    printf("sessiontest: ok\n");
    return 0;
}
