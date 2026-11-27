/* threads.c - the threaded program the gdb scripts debug (W35-S05): built
 * -g -O0, so every line is a stop. Two workers wait at a barrier while
 * main calls add (break, step, finish), writes watched twice (a
 * watchpoint), puts 1.5 in every lane of ymm0 (info registers with an AVX
 * register) and then lets the workers end. Its output and the values gdb
 * prints are the same on every machine; only addresses and thread ids
 * differ, which tests/gdb's comparison masks. It must never depend on the
 * time, the environment or the CPU count.
 * Docs: docs/04-plan/waves/WAVE-35-debugging.md (S05, S06). */
#include <pthread.h>
#include <stdio.h>

volatile int watched;
static pthread_barrier_t bar;

int add(int a, int b) {
  int sum = a + b;
  return sum;
}

static void *worker(void *arg) {
  pthread_barrier_wait(&bar); /* every thread exists */
  pthread_barrier_wait(&bar); /* main is done */
  return arg;
}

void ymm_set(void) {
  float f = 1.5f;
  __asm__ volatile("vbroadcastss %0, %%ymm0" : : "m"(f) : "xmm0");
}

void ymm_done(void) {}

int main(void) {
  pthread_t t[2];
  pthread_barrier_init(&bar, 0, 3);
  for (long i = 0; i < 2; i++)
    pthread_create(&t[i], 0, worker, (void *)i);
  pthread_barrier_wait(&bar);
  int r = add(2, 3);
  watched = r;
  watched = r * 2;
  ymm_set();
  ymm_done();
  pthread_barrier_wait(&bar);
  for (int i = 0; i < 2; i++)
    pthread_join(t[i], 0);
  printf("threads: watched %d\n", watched);
  return 0;
}
