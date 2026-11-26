/* hello.c - the program Geany builds and runs on Burrow (W34-S05): F9 builds
 * it with Geany's own command for C (gcc -Wall -o hello hello.c), and
 * Shift+F9 runs the Makefile beside it, which builds it again and runs it.
 * It must never read input: Geany's Make has no terminal.
 * Docs: docs/04-plan/waves/WAVE-34-dev-tools.md (S05). */
#include <stdio.h>

int main(void)
{
    printf("geany: made %d\n", 6 * 7);
    return 0;
}
