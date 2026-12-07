// Serve.java - Java serving the host (W45-S05, make java-net-smoke):
// com.sun.net.httpserver on <port> serves the files of <dir>, logs each
// request as "javanet: GET <path> <code>", and stops after a request for
// /javanet-done (404: it is no file), which the host's fetch.py sends once
// it has checked a file's sha256 through hostfwd. Serves only <dir>.
// Docs: docs/04-plan/waves/WAVE-45-java.md (S05).
import com.sun.net.httpserver.HttpServer;
import java.net.InetSocketAddress;
import java.nio.file.Files;
import java.nio.file.Path;
import java.util.concurrent.CountDownLatch;

public class Serve {
    public static void main(String[] a) throws Exception {
        int port = Integer.parseInt(a[0]);
        Path root = Path.of(a[1]).toRealPath();
        CountDownLatch done = new CountDownLatch(1);
        HttpServer srv = HttpServer.create(new InetSocketAddress(port), 16);
        srv.createContext("/", ex -> {
            String path = ex.getRequestURI().getPath();
            Path f = root.resolve(path.substring(1)).normalize();
            int code;
            if (f.startsWith(root) && Files.isRegularFile(f)) {
                byte[] body = Files.readAllBytes(f);
                ex.sendResponseHeaders(code = 200, body.length);
                try (var out = ex.getResponseBody()) { out.write(body); }
            } else {
                ex.sendResponseHeaders(code = 404, -1);
                ex.close();
            }
            System.out.println("javanet: GET " + path + " " + code);
            if (path.equals("/javanet-done")) done.countDown();
        });
        srv.start();
        System.out.println("javanet: serving " + root + " on " + port);
        done.await();
        srv.stop(0);
    }
}
