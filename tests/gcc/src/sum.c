/* sum.c - one half of the static library in the toolchain's list (W30). */
#include "calc.h"

long calc_sum(const long *v, int n) {
    long s = 0;
    for (int i = 0; i < n; i++)
        s += v[i];
    return s;
}
