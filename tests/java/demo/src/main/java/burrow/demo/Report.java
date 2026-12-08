// Report.java - the M45 demo's program (W45-S09, make java-demo-smoke):
// fetches https://host:<tlsport>/big.bin with a truststore of the test CA
// (java.net.http), counts the primes below 2,000,000 on one thread and on
// a pool of every CPU, shows the results in a Swing window (its panel
// #2060a0 while working, #20a060 when every part agreed, #a02020 when one
// did not) and serves them as /report.json on <port> until the host asks
// for /demo-done. Prints "javademo: ..." lines; writes nothing to disk.
// Docs: docs/04-plan/waves/WAVE-45-java.md (S09).
package burrow.demo;

import com.sun.net.httpserver.HttpExchange;
import com.sun.net.httpserver.HttpServer;
import java.awt.Color;
import java.awt.GridLayout;
import java.io.FileInputStream;
import java.net.InetSocketAddress;
import java.net.URI;
import java.net.http.HttpClient;
import java.net.http.HttpRequest;
import java.net.http.HttpResponse;
import java.nio.charset.StandardCharsets;
import java.security.KeyStore;
import java.security.MessageDigest;
import java.util.HexFormat;
import java.util.concurrent.ForkJoinPool;
import javax.net.ssl.SSLContext;
import javax.net.ssl.TrustManagerFactory;
import javax.swing.BorderFactory;
import javax.swing.JFrame;
import javax.swing.JLabel;
import javax.swing.JPanel;
import javax.swing.SwingUtilities;

public final class Report {
    static final long LIMIT = 2_000_000;

    static SSLContext trusting(String store, String pass) throws Exception {
        KeyStore ks = KeyStore.getInstance("PKCS12");
        try (FileInputStream in = new FileInputStream(store)) {
            ks.load(in, pass.toCharArray());
        }
        TrustManagerFactory tmf = TrustManagerFactory.getInstance(TrustManagerFactory.getDefaultAlgorithm());
        tmf.init(ks);
        SSLContext ctx = SSLContext.getInstance("TLS");
        ctx.init(null, tmf.getTrustManagers(), null);
        return ctx;
    }

    static String fetchSha(int tlsPort, String store) throws Exception {
        HttpClient c = HttpClient.newBuilder().sslContext(trusting(store, "burrow")).build();
        HttpRequest r = HttpRequest.newBuilder(URI.create("https://host:" + tlsPort + "/big.bin")).build();
        byte[] body = c.send(r, HttpResponse.BodyHandlers.ofByteArray()).body();
        return HexFormat.of().formatHex(MessageDigest.getInstance("SHA-256").digest(body));
    }

    static void reply(HttpExchange ex, String type, String body) throws java.io.IOException {
        byte[] b = body.getBytes(StandardCharsets.UTF_8);
        ex.getResponseHeaders().set("Content-Type", type);
        ex.sendResponseHeaders(200, b.length);
        ex.getResponseBody().write(b);
        ex.close();
    }

    public static void main(String[] args) throws Exception {
        int port = Integer.parseInt(args[0]), tlsPort = Integer.parseInt(args[1]);
        String store = args[2];
        JPanel panel = new JPanel(new GridLayout(0, 1));
        JLabel[] lines = new JLabel[4];
        SwingUtilities.invokeAndWait(() -> {
            JFrame f = new JFrame("javademo");
            panel.setBackground(new Color(0x2060a0));
            panel.setBorder(BorderFactory.createEmptyBorder(40, 60, 40, 60));
            for (int i = 0; i < lines.length; i++) {
                lines[i] = new JLabel("...");
                lines[i].setForeground(Color.WHITE);
                lines[i].setFont(lines[i].getFont().deriveFont(22f));
                panel.add(lines[i]);
            }
            f.setContentPane(panel);
            f.setSize(640, 400);
            f.setVisible(true);
        });
        System.out.println("javademo: window up");

        String sha = fetchSha(tlsPort, store);
        int cpus = Runtime.getRuntime().availableProcessors();
        long t0 = System.nanoTime();
        long one = Primes.count(LIMIT);
        long t1 = System.nanoTime();
        long many;
        try (ForkJoinPool pool = new ForkJoinPool(cpus)) {
            many = Primes.countParallel(LIMIT, pool);
        }
        long t2 = System.nanoTime();
        long oneMs = (t1 - t0) / 1_000_000, poolMs = (t2 - t1) / 1_000_000;
        boolean agree = one == many;
        String json = String.format("{\"user\": \"%s\", \"java\": \"%s\", \"sha256\": \"%s\", \"cpus\": %d,"
                + " \"primes\": %d, \"pool_primes\": %d, \"one_ms\": %d, \"pool_ms\": %d}",
                System.getProperty("user.name"), Runtime.version(), sha, cpus, one, many, oneMs, poolMs);
        System.out.println("javademo: " + json);

        SwingUtilities.invokeAndWait(() -> {
            lines[0].setText("Java " + Runtime.version() + " as " + System.getProperty("user.name"));
            lines[1].setText("big.bin over HTTPS: sha256 " + sha.substring(0, 16) + "...");
            lines[2].setText("primes below " + LIMIT + ": " + one + " in " + oneMs + " ms");
            lines[3].setText("on " + cpus + " CPUs: " + many + " in " + poolMs + " ms");
            panel.setBackground(new Color(agree ? 0x20a060 : 0xa02020));
        });
        System.out.println("javademo: shown " + (agree ? "agreed" : "DISAGREED"));

        HttpServer srv = HttpServer.create(new InetSocketAddress(port), 0);
        srv.createContext("/report.json", ex -> reply(ex, "application/json", json));
        srv.createContext("/demo-done", ex -> {
            reply(ex, "text/plain", "bye\n");
            System.out.println("javademo: done");
            System.exit(0);
        });
        srv.start();
        System.out.println("javademo: serving on " + port);
    }
}
