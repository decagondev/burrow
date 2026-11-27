/* dbench.c - make debug-bench's measurements (W35-S07): what tracing costs.
 *   dbench calls N LABEL  N getppid calls, "db: LABEL <us> us" per call
 *                         (run plain, and under strace -o /dev/null)
 *   dbench traced N       a child makes N getppid calls under this
 *                         program's own PTRACE_SYSCALL loop (two stops a
 *                         call): "db: traced <us> us" per call
 *   dbench steps N        N PTRACE_SINGLESTEPs of a child spinning in
 *                         ring 3: "db: steps <n> /s"
 * Built static with musl and run as it is on the host and on Burrow;
 * tests/smoke/debug-budgets.py compares the two. It must never leave a
 * child behind: each traced child is killed and reaped.
 * Docs: docs/04-plan/waves/WAVE-35-debugging.md (S07). */
#include <signal.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/ptrace.h>
#include <sys/syscall.h>
#include <sys/wait.h>
#include <time.h>
#include <unistd.h>

static double now_us(void) {
  struct timespec ts;
  clock_gettime(CLOCK_MONOTONIC, &ts);
  return ts.tv_sec * 1e6 + ts.tv_nsec / 1e3;
}

static void calls(long n) {
  for (long i = 0; i < n; i++)
    syscall(SYS_getppid);
}

/* child: stops for its tracer, then runs body */
static pid_t traced_child(void (*body)(long), long n) {
  pid_t pid = fork();
  if (pid == 0) {
    ptrace(PTRACE_TRACEME, 0, 0, 0);
    raise(SIGSTOP);
    body(n);
    _exit(0);
  }
  int st;
  waitpid(pid, &st, 0);
  return pid;
}

static void spin(long n) {
  (void)n;
  for (volatile long i = 0;; i++) {
  }
}

static double traced(long n) {
  pid_t pid = traced_child(calls, n);
  int st;
  double t0 = now_us();
  for (;;) {
    ptrace(PTRACE_SYSCALL, pid, 0, 0);
    if (waitpid(pid, &st, 0) != pid || WIFEXITED(st) || WIFSIGNALED(st))
      break;
  }
  return (now_us() - t0) / n;
}

static double steps(long n) {
  pid_t pid = traced_child(spin, 0);
  int st;
  double t0 = now_us();
  for (long i = 0; i < n; i++) {
    ptrace(PTRACE_SINGLESTEP, pid, 0, 0);
    waitpid(pid, &st, 0);
  }
  double s = (now_us() - t0) / 1e6;
  kill(pid, SIGKILL);
  waitpid(pid, &st, 0);
  return n / s;
}

int main(int argc, char **argv) {
  long n = argc > 2 ? atol(argv[2]) : 0;
  if (argc > 3 && strcmp(argv[1], "calls") == 0) {
    double t0 = now_us();
    calls(n);
    printf("db: %s %.2f us\n", argv[3], (now_us() - t0) / n);
  } else if (argc > 2 && strcmp(argv[1], "traced") == 0) {
    printf("db: traced %.2f us\n", traced(n));
  } else if (argc > 2 && strcmp(argv[1], "steps") == 0) {
    printf("db: steps %.0f /s\n", steps(n));
  } else {
    fprintf(stderr, "usage: dbench calls N LABEL | traced N | steps N\n");
    return 2;
  }
  return 0;
}
