/* buggy.c - the M35 demo's program (W35-S07, make debug-demo-smoke): two
 * worker threads fill their halves of a table with squares and main adds
 * them up through st.out. The bug: fill's bound is `i <= end`, so the
 * second worker writes table[8], one past the end, over st.out, and main
 * crashes writing the sum there after both workers are done: gdb's
 * backtrace shows where it died (main), a watchpoint on st.out shows who
 * broke it (fill, in the second worker). Fixed (`i < end`), it prints
 * "buggy: sum 140". It must never depend on the time or the machine.
 * Docs: docs/04-plan/waves/WAVE-35-debugging.md (S07). */
#include <pthread.h>
#include <stdio.h>

#define N 8

struct state {
  int table[N];
  int *out; /* right after the table */
} st;

static int result;

static void *fill(void *arg) {
  int start = (int)(long)arg * (N / 2), end = start + N / 2;
  for (int i = start; i <= end; i++)
    st.table[i] = i * i;
  return 0;
}

int main(void) {
  pthread_t t[2];
  st.out = &result;
  for (long w = 0; w < 2; w++)
    pthread_create(&t[w], 0, fill, (void *)w);
  for (int w = 0; w < 2; w++)
    pthread_join(t[w], 0);
  int sum = 0;
  for (int i = 0; i < N; i++)
    sum += st.table[i];
  *st.out = sum;
  printf("buggy: sum %d\n", result);
  return 0;
}
