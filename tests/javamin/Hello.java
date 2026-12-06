// Hello.java - W44-S06's Java program (make runtime-groundwork-smoke): a
// loop long enough for HotSpot's JIT to compile it, a few objects, a
// string built and a thread joined, then one line that must be the same
// on Burrow as on the host, with the JIT and with -Xint. Never reads or
// writes a file. Docs: docs/04-plan/waves/WAVE-44-runtime-groundwork.md (S06).
import java.util.ArrayList;
import java.util.List;

public class Hello {
    public static void main(String[] args) throws Exception {
        long sum = 0;
        for (int i = 0; i < 2_000_000; i++) {
            sum += i % 7;
        }
        List<String> words = new ArrayList<>();
        for (int i = 0; i < 1000; i++) {
            words.add(Integer.toString(i * i, 36));
        }
        long[] fromThread = new long[1];
        Thread t = new Thread(() -> {
            for (String w : words) {
                fromThread[0] += w.hashCode();
            }
        });
        t.start();
        t.join();
        System.out.println("hello from java " + System.getProperty("java.version")
                + " sum " + sum + " words " + words.size() + " hash " + fromThread[0]);
    }
}
