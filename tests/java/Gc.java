// Gc.java - one collector at work (W45-S02): builds and drops trees of
// objects for a while with a part kept live across collections, so the
// collector chosen on the command line runs many young and some full
// cycles (ZGC its multi-mapped heap, Shenandoah its barriers), and prints
// one line that is the same under every collector: a checksum of what
// stayed live. It then prints how many collections ran, which must be
// some. Must never depend on timing or the heap's size beyond -Xmx.
// Docs: docs/04-plan/waves/WAVE-45-java.md (S02).
import java.lang.management.GarbageCollectorMXBean;
import java.lang.management.ManagementFactory;

public class Gc {
    static final class Node {
        final Node left, right;
        final long value;
        Node(Node l, Node r, long v) { left = l; right = r; value = v; }
    }

    static Node tree(int depth, long seed) {
        if (depth == 0) return new Node(null, null, seed);
        return new Node(tree(depth - 1, seed * 31 + 1), tree(depth - 1, seed * 17 + 3), seed);
    }

    static long sum(Node n) {
        return n == null ? 0 : n.value + 7 * sum(n.left) + 13 * sum(n.right);
    }

    public static void main(String[] args) {
        Node[] kept = new Node[64];
        long check = 0;
        for (int round = 0; round < 2000; round++) {
            Node t = tree(10, round);
            if (round % 31 == 0) kept[round % kept.length] = t;
            check += sum(t) & 0xffff;
            byte[] waste = new byte[64 * 1024];
            waste[round % waste.length] = (byte) round;
            check += waste[round % waste.length] & 0xff;
        }
        for (Node n : kept) check ^= sum(n);
        System.out.println("gc: checksum " + Long.toHexString(check));
        long cycles = 0;
        for (GarbageCollectorMXBean b : ManagementFactory.getGarbageCollectorMXBeans())
            cycles += Math.max(0, b.getCollectionCount());
        System.out.println("gc: collected " + (cycles > 0));
    }
}
