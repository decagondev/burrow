/* bug0241.c - BUG-0241's test: rdptestd's rt_say (user/emu/rdp/rdptestd-say.c)
 * from many threads at once must write whole lines. Each of THREADS threads
 * says LINES lines into stdout (a file, so fully buffered, as the smoke's
 * log is); the parent reads the file back and wants every line to be
 * "rdptestd: t<thread> <n>", each once. Prints BUG-0241 PASS or FAIL.
 * Built by tests/regression/bug0241.sh. Docs: docs/living/BUGS_AND_MITIGATIONS.md. */
#include <pthread.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>

#include "rdptestd-say.h"

#define THREADS 8
#define LINES 20000

static void* talk(void* arg)
{
	long t = (long)arg;
	for (int n = 0; n < LINES; n++)
		rt_say("t%ld %d", t, n);
	return NULL;
}

static int check(const char* path)
{
	FILE* f = fopen(path, "r");
	static unsigned char seen[THREADS][LINES];
	char line[256];
	long count = 0;
	while (f && fgets(line, sizeof line, f)) {
		long t;
		int n;
		char tail;
		if (sscanf(line, "rdptestd: t%ld %d%c", &t, &n, &tail) != 3 || tail != '\n' || t < 0 || t >= THREADS ||
		    n < 0 || n >= LINES || seen[t][n]++) {
			fprintf(stderr, "BUG-0241 FAIL: line %ld is \"%.*s\"\n", count + 1, (int)strcspn(line, "\n"), line);
			return 1;
		}
		count++;
	}
	if (count != (long)THREADS * LINES) {
		fprintf(stderr, "BUG-0241 FAIL: %ld lines, want %d\n", count, THREADS * LINES);
		return 1;
	}
	return 0;
}

int main(int argc, char** argv)
{
	if (argc != 2 || !freopen(argv[1], "w", stdout))
		return 2;
	pthread_t th[THREADS];
	for (long t = 0; t < THREADS; t++)
		pthread_create(&th[t], NULL, talk, (void*)t);
	for (int t = 0; t < THREADS; t++)
		pthread_join(th[t], NULL);
	fclose(stdout);
	if (check(argv[1]))
		return 1;
	fprintf(stderr, "BUG-0241 PASS (%d threads' %d lines each, every one whole)\n", THREADS, LINES);
	return 0;
}
