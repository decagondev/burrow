/* main.c - links libcalc.a (ar, ranlib) and checks what it returns (W30). */
#include <stdio.h>
#include <stdlib.h>
#include "calc.h"

int main(int argc, char **argv) {
    long v[100];
    for (int i = 0; i < 100; i++)
        v[i] = i + 1;
    int n = argc > 1 ? atoi(argv[1]) : 50;
    printf("gcc: libcalc sum %ld fib %ld\n", calc_sum(v, 100), calc_fib(n));
    return 0;
}
