/* fib.c - the other half of the static library in the toolchain's list. */
#include "calc.h"

long calc_fib(int n) {
    long a = 0, b = 1;
    while (n-- > 0) {
        long t = a + b;
        a = b;
        b = t;
    }
    return a;
}
