// Census.java - what a JVM does on a small, ordinary run (W44-S02): four
// platform threads and a virtual thread, a loop hot enough for C1 and C2
// to compile, a file written and read back, and an HTTP GET through
// java.net.http to the URL given first (the census's local server). Prints
// one line per step and "java: done"; the census counts the system calls.
// Must never reach beyond the URL it is given.
// Docs: docs/04-plan/waves/WAVE-44-runtime-groundwork.md (S02).
import java.net.URI;
import java.net.http.HttpClient;
import java.net.http.HttpRequest;
import java.net.http.HttpResponse;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.concurrent.atomic.AtomicLong;

public class Census {
    static long mix(long x) {
        x ^= x >>> 33;
        x *= 0xff51afd7ed558ccdL;
        return x ^ (x >>> 29);
    }

    public static void main(String[] args) throws Exception {
        AtomicLong sum = new AtomicLong();
        Thread[] ts = new Thread[4];
        for (int i = 0; i < ts.length; i++) {
            final int id = i;
            ts[i] = new Thread(() -> {
                long s = 0;
                for (int j = 0; j < 2_000_000; j++) s += mix(j + id);
                sum.addAndGet(s & 0xff);
            });
            ts[i].start();
        }
        for (Thread t : ts) t.join();
        System.out.println("java: threads " + ts.length);

        Thread v = Thread.ofVirtual().start(() -> sum.incrementAndGet());
        v.join();
        System.out.println("java: virtual thread joined");

        long s = 0;
        for (int round = 0; round < 50; round++)
            for (int j = 0; j < 200_000; j++) s += mix(j * 31L + round);
        System.out.println("java: jit loop " + (s != 0));

        Path p = Files.createTempFile("census", ".txt");
        Files.writeString(p, "burrow\n");
        System.out.println("java: file " + Files.readString(p).trim());
        Files.delete(p);

        if (args.length > 0) {
            HttpClient c = HttpClient.newHttpClient();
            HttpResponse<String> r = c.send(HttpRequest.newBuilder(URI.create(args[0])).build(),
                    HttpResponse.BodyHandlers.ofString());
            System.out.println("java: http " + r.statusCode() + " " + r.body().trim());
        }
        System.out.println("java: done");
    }
}
