// main.go - cgo on Burrow (W43-S06, tests/go/cgo/cgo.sh): C called from Go,
// Go called back from C, a C static library (libsum.a, sum.c) linked in, C
// strings and memory, and C called from many goroutines at once, each line
// printed as `cgo: <what> <value>` so tests/go/compare.py can want the
// host's lines. Must never print anything that differs between machines
// (no addresses, times or thread ids).
// Docs: docs/04-plan/waves/WAVE-43-go-toolchain.md (S06).
package main

/*
#cgo LDFLAGS: -L${SRCDIR}/lib -lsum
#include <stdlib.h>
#include <string.h>
#include <stdio.h>
#include <pthread.h>
#include "sum.h"

extern long goSquare(long);

static long callBack(long n) {
	long s = 0;
	for (long i = 1; i <= n; i++) s += goSquare(i);
	return s;
}

static void *thread(void *arg) {
	long *n = arg;
	*n = sum_to(*n);
	return NULL;
}

// A thread C makes itself, joined before it returns.
static long inThread(long n) {
	pthread_t t;
	if (pthread_create(&t, NULL, thread, &n) != 0) return -1;
	pthread_join(t, NULL);
	return n;
}

static char *upper(const char *s) {
	char *out = strdup(s);
	for (char *p = out; *p; p++) if (*p >= 'a' && *p <= 'z') *p -= 32;
	return out;
}

static int format(char *buf, size_t n, long v) {
	return snprintf(buf, n, "v=%ld", v);
}
*/
import "C"

import (
	"fmt"
	"sync"
	"unsafe"
)

//export goSquare
func goSquare(n C.long) C.long { return n * n }

func main() {
	fmt.Println("cgo: sum_to(100)", C.sum_to(100))
	fmt.Println("cgo: callback squares(10)", C.callBack(10))
	fmt.Println("cgo: pthread sum_to(1000)", C.inThread(1000))

	cs := C.CString("hello, burrow")
	up := C.upper(cs)
	fmt.Println("cgo: upper", C.GoString(up))
	C.free(unsafe.Pointer(cs))
	C.free(unsafe.Pointer(up))

	buf := (*C.char)(C.malloc(32))
	C.format(buf, 32, 42)
	fmt.Println("cgo: snprintf", C.GoString(buf))
	C.free(unsafe.Pointer(buf))

	var wg sync.WaitGroup
	total := make([]int64, 64)
	for i := range total {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			for j := 0; j < 200; j++ {
				total[i] += int64(C.sum_to(C.long(i)))
			}
		}(i)
	}
	wg.Wait()
	var all int64
	for _, t := range total {
		all += t
	}
	fmt.Println("cgo: goroutines", all)
}
