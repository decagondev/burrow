/* opt.c - built with -O2 -g, then read back by objdump and nm (W30): a
 * loop the optimiser may vectorise, a static function it may inline, and
 * a thread so -pthread links. */
#include <pthread.h>
#include <stdio.h>
#include <string.h>

static unsigned mix(unsigned h, unsigned char c) { return (h ^ c) * 16777619u; }

unsigned opt_hash(const char *s) {
    unsigned h = 2166136261u;
    for (size_t i = 0; i < strlen(s); i++)
        h = mix(h, (unsigned char)s[i]);
    return h;
}

static void *worker(void *arg) {
    unsigned *out = arg;
    *out = opt_hash("burrow");
    return NULL;
}

int main(void) {
    pthread_t t;
    unsigned h = 0;
    pthread_create(&t, NULL, worker, &h);
    pthread_join(t, NULL);
    printf("gcc: opt hash %08x\n", h);
    return 0;
}
