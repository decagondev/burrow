/* hello.c - the M34 demo's program (W34-S07): it prints the message msg.h
 * holds. The demo clones it from the host, changes msg.h in Geany and the
 * README in Neovim, builds and runs it with Burrow's gcc, commits and pushes
 * it back; the host builds the pushed tree and runs it too.
 * Docs: docs/04-plan/waves/WAVE-34-dev-tools.md (S07). */
#include <stdio.h>
#include "msg.h"

int main(void)
{
    printf("hello: %s\n", MSG);
    return 0;
}
