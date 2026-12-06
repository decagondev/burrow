// Hoard.java - W44-S06's deliberate crash (make runtime-groundwork-smoke):
// it keeps every array it makes until the heap is full; run with
// -XX:+CrashOnOutOfMemoryError, HotSpot then writes hs_err_pid<N>.log and
// aborts, and the SIGABRT leaves a core (W44-S05) that gdb opens. Prints
// "hoard: start" first. Docs: docs/04-plan/waves/WAVE-44-runtime-groundwork.md (S06).
import java.util.ArrayList;
import java.util.List;

public class Hoard {
    public static void main(String[] args) {
        System.out.println("hoard: start");
        List<long[]> kept = new ArrayList<>();
        while (true) {
            kept.add(new long[1 << 16]);
        }
    }
}
