// Primes.java - the demo's work (W45-S06, S08): counts primes below a limit
// one way on one thread and another split across a ForkJoinPool, so the
// pool's speed-up on every CPU is measured with the same answer. Pure:
// never touches files, the network or the clock.
// Docs: docs/04-plan/waves/WAVE-45-java.md.
package burrow.demo;

import java.util.concurrent.ForkJoinPool;
import java.util.stream.LongStream;

public final class Primes {
    private Primes() {}

    public static boolean isPrime(long n) {
        if (n < 2) return false;
        if (n % 2 == 0) return n == 2;
        for (long d = 3; d * d <= n; d += 2)
            if (n % d == 0) return false;
        return true;
    }

    /** The primes below limit, counted on the calling thread. */
    public static long count(long limit) {
        long c = 0;
        for (long n = 0; n < limit; n++)
            if (isPrime(n)) c++;
        return c;
    }

    /** The same count, the range split over pool's workers. */
    public static long countParallel(long limit, ForkJoinPool pool) throws Exception {
        return pool.submit(() -> LongStream.range(0, limit).parallel().filter(Primes::isPrime).count()).get();
    }
}
