// Idle.java - a JVM that waits to be looked at (W45-S01): writes its pid to
// the file named first, then sleeps until killed or 120 s pass, so jcmd can
// attach to it (the perf data file in /tmp/hsperfdata_<user>, the attach
// socket the JVM opens on SIGQUIT). Must never do anything but wait.
// Docs: docs/04-plan/waves/WAVE-45-java.md (S01).
import java.nio.file.Files;
import java.nio.file.Path;

public class Idle {
    public static void main(String[] args) throws Exception {
        Path tmp = Path.of(args[0] + ".part");
        Files.writeString(tmp, Long.toString(ProcessHandle.current().pid()));
        Files.move(tmp, Path.of(args[0]));
        Thread.sleep(120_000);
    }
}
