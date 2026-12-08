// NetCheck.java - Java on the network (W45-S05, make java-net-smoke): with
// net-smoke.sh's servers on the host (http.server on <port>, the TLS server
// on <tlsport> with its test CA, "host" in /etc/hosts), java.net.http's
// HttpClient fetches over HTTP and HTTPS with a truststore keytool made
// from the CA (args[3]), a 1 MiB file whose md5 is <sum>; another name and
// an unknown CA (the JDK's own cacerts) are refused; echo servers over TCP
// (ServerSocketChannel) and a Unix-domain channel each serve 64 clients on
// virtual threads; InetAddress resolves through /etc/hosts and fails
// quickly for a name that cannot exist. One "javanet: <check> ok" line, or
// FAIL with what was seen, per check; "javanet: all ok" last. Reaches only
// the host and the loopback.
// Docs: docs/04-plan/waves/WAVE-45-java.md (S05).
import java.io.FileInputStream;
import java.net.InetAddress;
import java.net.InetSocketAddress;
import java.net.StandardProtocolFamily;
import java.net.URI;
import java.net.UnixDomainSocketAddress;
import java.net.http.HttpClient;
import java.net.http.HttpRequest;
import java.net.http.HttpResponse;
import java.nio.ByteBuffer;
import java.nio.channels.ServerSocketChannel;
import java.nio.channels.SocketChannel;
import java.nio.file.Files;
import java.nio.file.Path;
import java.security.KeyStore;
import java.security.MessageDigest;
import java.time.Duration;
import java.util.HexFormat;
import java.util.concurrent.Executors;
import java.util.concurrent.atomic.AtomicInteger;
import java.net.SocketAddress;
import javax.net.ssl.SSLContext;
import javax.net.ssl.TrustManagerFactory;

public class NetCheck {
    static final int CLIENTS = 64;
    static boolean failed;

    static void check(String name, boolean ok, Object seen) {
        System.out.println("javanet: " + name + (ok ? " ok" : " FAIL " + seen));
        failed |= !ok;
    }

    static SSLContext trusting(String store, String type, char[] pass) throws Exception {
        KeyStore ks = KeyStore.getInstance(type);
        try (var in = new FileInputStream(store)) { ks.load(in, pass); }
        TrustManagerFactory tmf = TrustManagerFactory.getInstance(TrustManagerFactory.getDefaultAlgorithm());
        tmf.init(ks);
        SSLContext c = SSLContext.getInstance("TLS");
        c.init(null, tmf.getTrustManagers(), null);
        return c;
    }

    static HttpResponse<byte[]> get(HttpClient c, String url) throws Exception {
        return c.send(HttpRequest.newBuilder(URI.create(url)).timeout(Duration.ofSeconds(30)).build(),
                HttpResponse.BodyHandlers.ofByteArray());
    }

    static String refused(HttpClient c, String url) {
        try {
            get(c, url);
            return null;
        } catch (Exception e) {
            return e.getClass().getSimpleName() + ": " + e.getMessage();
        }
    }

    static void web(String port, String tlsport, String sum, String store) throws Exception {
        HttpClient plain = HttpClient.newHttpClient();
        var r = get(plain, "http://host:" + port + "/hello.txt");
        String body = new String(r.body()).trim();
        check("http", r.statusCode() == 200 && body.equals("burrow fetched this from the host"), body);
        var big = get(plain, "http://host:" + port + "/big.bin");
        String md5 = HexFormat.of().formatHex(MessageDigest.getInstance("MD5").digest(big.body()));
        check("http big file", big.body().length == 1 << 20 && md5.equals(sum), big.body().length + " " + md5);

        HttpClient tls = HttpClient.newBuilder().sslContext(trusting(store, "PKCS12", "burrow".toCharArray())).build();
        var s = get(tls, "https://host:" + tlsport + "/hello.txt");
        check("https", s.statusCode() == 200 && new String(s.body()).trim().startsWith("burrow fetched"), s.statusCode());
        var sbig = get(tls, "https://host:" + tlsport + "/big.bin");
        check("https big file", sbig.body().length == 1 << 20, sbig.body().length);
        String other = refused(tls, "https://10.0.2.2:" + tlsport + "/hello.txt");
        check("another name refused", other != null, "fetched");
        String cacerts = System.getProperty("java.home") + "/lib/security/cacerts";
        HttpClient roots = HttpClient.newBuilder().sslContext(trusting(cacerts, "PKCS12", "changeit".toCharArray())).build();
        String unknown = refused(roots, "https://host:" + tlsport + "/hello.txt");
        check("unknown ca refused", unknown != null, "fetched");
    }

    static void echo(SocketChannel c) {
        try (c) {
            ByteBuffer b = ByteBuffer.allocate(4096);
            while (c.read(b) >= 0) {
                b.flip();
                while (b.hasRemaining()) c.write(b);
                b.clear();
            }
        } catch (Exception e) {
            // the client went: its count says whether it was served
        }
    }

    static int serveClients(ServerSocketChannel srv, SocketAddress at, StandardProtocolFamily family) throws Exception {
        try (var pool = Executors.newVirtualThreadPerTaskExecutor()) {
            pool.submit(() -> {
                try {
                    while (true) { SocketChannel c = srv.accept(); pool.submit(() -> echo(c)); }
                } catch (Exception e) {
                    return null; // closed once the clients are done
                }
            });
            AtomicInteger good = new AtomicInteger();
            var clients = new java.util.ArrayList<java.util.concurrent.Future<?>>();
            for (int i = 0; i < CLIENTS; i++) {
                byte[] msg = ("client " + i + " ").repeat(200).getBytes();
                clients.add(pool.submit(() -> {
                    try (SocketChannel c = SocketChannel.open(family)) {
                        c.connect(at);
                        c.write(ByteBuffer.wrap(msg));
                        c.shutdownOutput();
                        ByteBuffer back = ByteBuffer.allocate(msg.length + 1);
                        while (c.read(back) >= 0 && back.hasRemaining()) { }
                        if (back.position() == msg.length && java.util.Arrays.equals(back.array(), 0, msg.length, msg, 0, msg.length))
                            good.incrementAndGet();
                    }
                    return null;
                }));
            }
            try {
                for (var f : clients) f.get();
            } finally {
                srv.close(); // a failed client must not leave the pool waiting on accept
            }
            return good.get();
        }
    }

    static void echoServers() throws Exception {
        ServerSocketChannel tcp = ServerSocketChannel.open();
        tcp.bind(new InetSocketAddress("127.0.0.1", 0), 2 * CLIENTS);
        int good = serveClients(tcp, tcp.getLocalAddress(), StandardProtocolFamily.INET);
        check("tcp " + CLIENTS + " clients", good == CLIENTS, good + " echoed");
        Path sock = Path.of("/tmp/javanet.sock");
        Files.deleteIfExists(sock);
        ServerSocketChannel unix = ServerSocketChannel.open(StandardProtocolFamily.UNIX);
        unix.bind(UnixDomainSocketAddress.of(sock), 2 * CLIENTS); // the default 50 fills on one CPU: EAGAIN
        int ugood = serveClients(unix, UnixDomainSocketAddress.of(sock), StandardProtocolFamily.UNIX);
        check("unix " + CLIENTS + " clients", ugood == CLIENTS, ugood + " echoed");
    }

    static void names() throws Exception {
        String host = InetAddress.getByName("host").getHostAddress();
        check("lookup hosts", host.equals("10.0.2.2"), host);
        String local = InetAddress.getByName("localhost").getHostAddress();
        check("lookup localhost", local.equals("127.0.0.1") || local.equals("0:0:0:0:0:0:0:1"), local);
        long start = System.nanoTime();
        String got;
        try {
            got = InetAddress.getByName("burrow-check.invalid").getHostAddress();
        } catch (java.net.UnknownHostException e) {
            got = null;
        }
        long ms = (System.nanoTime() - start) / 1_000_000;
        check("lookup dns", got == null && ms < 20_000, got + " in " + ms + " ms");
    }

    public static void main(String[] a) throws Exception {
        web(a[0], a[1], a[2], a[3]);
        echoServers();
        names();
        System.out.println(failed ? "javanet: FAILED" : "javanet: all ok");
    }
}
