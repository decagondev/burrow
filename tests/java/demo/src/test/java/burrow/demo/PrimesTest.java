// PrimesTest.java - JUnit 5 tests of the demo (W45-S06): surefire runs
// them in its own forked JVM on Burrow as on the host.
// Docs: docs/04-plan/waves/WAVE-45-java.md.
package burrow.demo;

import static org.junit.jupiter.api.Assertions.assertEquals;
import static org.junit.jupiter.api.Assertions.assertFalse;
import static org.junit.jupiter.api.Assertions.assertTrue;

import java.util.concurrent.ForkJoinPool;
import org.junit.jupiter.api.Test;
import org.junit.jupiter.params.ParameterizedTest;
import org.junit.jupiter.params.provider.CsvSource;

class PrimesTest {
    @Test
    void smallNumbers() {
        assertFalse(Primes.isPrime(0));
        assertFalse(Primes.isPrime(1));
        assertTrue(Primes.isPrime(2));
        assertFalse(Primes.isPrime(9));
        assertTrue(Primes.isPrime(97));
    }

    @ParameterizedTest
    @CsvSource({"10, 4", "100, 25", "1000, 168", "100000, 9592"})
    void countsBelow(long limit, long want) {
        assertEquals(want, Primes.count(limit));
    }

    @Test
    void poolAgrees() throws Exception {
        try (ForkJoinPool pool = new ForkJoinPool(4)) {
            assertEquals(Primes.count(200_000), Primes.countParallel(200_000, pool));
        }
    }
}
