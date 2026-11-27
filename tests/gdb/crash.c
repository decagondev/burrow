/* crash.c - the program that crashes for the gdb scripts (W35-S05): built
 * -g -O0, it writes through a null pointer three calls down, so gdb stops
 * at SIGSEGV and bt shows main, outer, inner. "crash spin N" instead sleeps
 * 50 ms N times and prints a line, for gdb -p to attach to and detach from
 * (it lets any process trace it first, as Yama on the host wants). It must
 * never depend on the time, the environment or the machine.
 * Docs: docs/04-plan/waves/WAVE-35-debugging.md (S05, S06). */
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/prctl.h>
#include <time.h>

int *target;

void inner(int depth) { *target = depth; }

void outer(int depth) { inner(depth + 1); }

static int spin(int count) {
  prctl(PR_SET_PTRACER, PR_SET_PTRACER_ANY);
  struct timespec ts = {0, 50 * 1000 * 1000};
  for (int i = 0; i < count; i++)
    nanosleep(&ts, 0);
  printf("crash: spin done\n");
  return 0;
}

int main(int argc, char **argv) {
  if (argc > 2 && strcmp(argv[1], "spin") == 0)
    return spin(atoi(argv[2]));
  outer(1);
  printf("crash: not reached\n");
  return 0;
}
