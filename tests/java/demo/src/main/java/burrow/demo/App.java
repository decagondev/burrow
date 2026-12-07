// App.java - the demo's main (W45-S06): counts the primes below a limit
// (args[0], 2,000,000 by default) on one thread and on a pool of every CPU
// and prints the count, which must agree, and the CPUs used. Prints only.
// Docs: docs/04-plan/waves/WAVE-45-java.md.
package burrow.demo;

import java.util.concurrent.ForkJoinPool;

public final class App {
    public static void main(String[] args) throws Exception {
        long limit = args.length > 0 ? Long.parseLong(args[0]) : 2_000_000;
        int cpus = Runtime.getRuntime().availableProcessors();
        long one = Primes.count(limit);
        long many;
        try (ForkJoinPool pool = new ForkJoinPool(cpus)) {
            many = Primes.countParallel(limit, pool);
        }
        System.out.println("demo: primes below " + limit + ": " + one + (one == many ? " (pool agrees)" : " (pool says " + many + ")"));
    }
}
