/* loader.c - dlopen, dlsym and dlclose on a plugin built in the list
 * (W30-S04): what a dynamic python3 does with its extension modules (S05).
 * Prints one "gcc: ..." line. Docs: docs/04-plan/waves/WAVE-30-gcc.md. */
#include <dlfcn.h>
#include <stdio.h>

int main(int argc, char **argv)
{
    if (argc < 2) {
        fprintf(stderr, "usage: loader <plugin.so>\n");
        return 2;
    }
    void *h = dlopen(argv[1], RTLD_NOW);
    if (!h) {
        printf("gcc: dlopen failed: %s\n", dlerror());
        return 1;
    }
    int (*twice)(int) = (int (*)(int))dlsym(h, "plugin_twice");
    int (*calls)(void) = (int (*)(void))dlsym(h, "plugin_calls");
    void *missing = dlsym(h, "no_such_symbol");
    if (!twice || !calls) {
        printf("gcc: dlsym failed: %s\n", dlerror());
        return 1;
    }
    int r = twice(21) + twice(0);
    printf("gcc: dlopen plugin twice %d calls %d missing %s\n", r, calls(), missing ? "found" : "absent");
    return dlclose(h) == 0 ? 0 : 1;
}
