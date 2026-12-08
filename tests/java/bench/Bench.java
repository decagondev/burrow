// Bench.java - Java's speed on Burrow beside the host's (W45-S09, make
// java-bench). Run with the same JDK on Burrow (go-busybox.img, the
// JAVADATA and JAVABENCH disks) and on the host (build/runtimes-root):
// start-up (java -version, the best of a few runs), a loop the JIT
// compiles, each collector's mean pause over the same allocation churn in
// a VM of its own (Serial, Parallel, G1, ZGC, Shenandoah), HTTP round trips
// over loopback (java.net.http against com.sun.net.httpserver in the same
// VM), and a ForkJoinPool's speed-up on up to four CPUs. Run from source:
// java Bench.java Bench.java (the collectors' VMs run the same file). Prints one
// "javabench: <name> <value> <unit>" line each and "javabench: done";
// tests/smoke/java-budgets.py compares the two runs. Writes nothing.
// Docs: docs/04-plan/waves/WAVE-45-java.md (S09).
import com.sun.net.httpserver.HttpServer;
import java.lang.management.GarbageCollectorMXBean;
import java.lang.management.ManagementFactory;
import java.net.InetSocketAddress;
import java.net.URI;
import java.net.http.HttpClient;
import java.net.http.HttpRequest;
import java.net.http.HttpResponse;
import java.nio.file.Path;
import java.util.ArrayList;
import java.util.List;
import java.util.concurrent.ForkJoinPool;
import java.util.concurrent.Future;

public class Bench {
    static final int STARTUP_RUNS = 5;
    static final int LOOP_ROUNDS = 20_000_000;
    static final int HTTP_ROUNDS = 2000;
    static final int POOL_TASKS = 16;
    static final int POOL_LOOPS = 100_000_000;
    static final int MAX_WORKERS = 4;
    static final String[][] COLLECTORS = {
        {"serial", "-XX:+UseSerialGC"}, {"parallel", "-XX:+UseParallelGC"}, {"g1", "-XX:+UseG1GC"},
        {"zgc", "-XX:+UseZGC"}, {"shenandoah", "-XX:+UseShenandoahGC"},
    };

    static String java() {
        return Path.of(System.getProperty("java.home"), "bin", "java").toString();
    }

    static long run(List<String> cmd) throws Exception {
        Process p = new ProcessBuilder(cmd).redirectErrorStream(true).start();
        String out = new String(p.getInputStream().readAllBytes());
        if (p.waitFor() != 0) throw new IllegalStateException(cmd + ": " + out);
        return out.length();
    }

    static void startup() throws Exception {
        double best = Double.MAX_VALUE;
        for (int i = 0; i < STARTUP_RUNS; i++) {
            long t = System.nanoTime();
            run(List.of(java(), "-version"));
            best = Math.min(best, (System.nanoTime() - t) / 1e6);
        }
        System.out.printf("javabench: startup %.3f ms%n", best);
    }

    static long mix(int rounds) {
        long h = 1469598103934665603L;
        for (int i = 0; i < rounds; i++) {
            h ^= i * 0x9E3779B97F4A7C15L;
            h = Long.rotateLeft(h, 17) * 1099511628211L;
        }
        return h;
    }

    static void loop() {
        long sink = mix(LOOP_ROUNDS);  // warm: the JIT compiles mix
        long t = System.nanoTime();
        sink ^= mix(LOOP_ROUNDS);
        System.out.printf("javabench: loop %.3f ms%n", (System.nanoTime() - t) / 1e6);
        if (sink == 42) System.out.println();
    }

    // The child VM's side of a collector's run: churns through short- and
    // long-lived arrays and prints its collectors' mean pause.
    static void churn() {
        List<byte[]> keep = new ArrayList<>();
        long sink = 0;
        for (int i = 0; i < 400_000; i++) {
            byte[] b = new byte[1024 + (i % 64) * 64];
            sink += b.length;
            if (i % 50 == 0) keep.add(b);
            if (keep.size() > 4000) keep.subList(0, 2000).clear();
        }
        long count = 0, ms = 0;
        for (GarbageCollectorMXBean gc : ManagementFactory.getGarbageCollectorMXBeans()) {
            // ZGC and Shenandoah report their cycles apart from their pauses
            if (gc.getName().contains("Cycles")) continue;
            count += Math.max(gc.getCollectionCount(), 0);
            ms += Math.max(gc.getCollectionTime(), 0);
        }
        System.out.printf("%d %d %d%n", count, ms, sink);
    }

    static void collectors(String source) throws Exception {
        for (String[] c : COLLECTORS) {
            Process p = new ProcessBuilder(java(), c[1], "-Xmx256m", "-Xms256m", "-Dbench.churn=true", source)
                    .redirectErrorStream(true).start();
            String[] f = new String(p.getInputStream().readAllBytes()).trim().split("\\s+");
            p.waitFor();
            long count = Long.parseLong(f[f.length - 3]), ms = Long.parseLong(f[f.length - 2]);
            System.out.printf("javabench: gc-%s %.3f ms (%d pauses)%n", c[0], count == 0 ? 0.0 : (double) ms / count, count);
        }
    }

    static void http() throws Exception {
        HttpServer srv = HttpServer.create(new InetSocketAddress("127.0.0.1", 0), 0);
        byte[] body = "burrow\n".getBytes();
        srv.createContext("/", ex -> {
            ex.sendResponseHeaders(200, body.length);
            ex.getResponseBody().write(body);
            ex.close();
        });
        srv.start();
        HttpClient c = HttpClient.newBuilder().version(HttpClient.Version.HTTP_1_1).build();
        HttpRequest r = HttpRequest.newBuilder(URI.create("http://127.0.0.1:" + srv.getAddress().getPort() + "/")).build();
        for (int i = 0; i < 200; i++) c.send(r, HttpResponse.BodyHandlers.ofByteArray());
        long t = System.nanoTime();
        for (int i = 0; i < HTTP_ROUNDS; i++) c.send(r, HttpResponse.BodyHandlers.ofByteArray());
        System.out.printf("javabench: http %.3f ms%n", (System.nanoTime() - t) / 1e6 / HTTP_ROUNDS);
        srv.stop(0);
    }

    static long spin(int n) {
        long total = 0;
        for (int i = 0; i < POOL_LOOPS; i++) total += (i ^ n) & 7;
        return total;
    }

    static double pool(int workers) throws Exception {
        try (ForkJoinPool p = new ForkJoinPool(workers)) {
            long t = System.nanoTime();
            List<Future<Long>> fs = new ArrayList<>();
            for (int n = 0; n < POOL_TASKS; n++) {
                int k = n;
                fs.add(p.submit(() -> spin(k)));
            }
            long sum = 0;
            for (Future<Long> f : fs) sum += f.get();
            if (sum == 42) System.out.println();
            return (System.nanoTime() - t) / 1e6;
        }
    }

    public static void main(String[] args) throws Exception {
        if (Boolean.getBoolean("bench.churn")) {
            churn();
            return;
        }
        startup();
        loop();
        collectors(args[0]);
        http();
        int workers = Math.min(Runtime.getRuntime().availableProcessors(), MAX_WORKERS);
        pool(1);  // warm
        double one = pool(1), many = pool(workers);
        System.out.printf("javabench: pool1 %.3f ms%n", one);
        System.out.printf("javabench: speedup %.2f x on %d CPUs%n", one / many, workers);
        System.out.println("javabench: done");
    }
}
