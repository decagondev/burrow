// Program.cs - .NET on the network (W48-S06, make dotnet-net-smoke): with
// net-smoke.sh's servers on the host (http.server on <port>, the TLS server
// on <tlsport>, whose self-signed certificate is <ca> and names "host";
// "host" is in /etc/hosts), HttpClient fetches over HTTP and HTTPS, a
// 1 MiB file whose md5 is <sum>, trusting only <ca>; another name and the
// system's roots (which lack it) are refused; echo servers over TCP and a
// Unix socket each serve 64 clients at once with async sockets; Dns
// resolves through /etc/hosts and fails quickly for a name that cannot
// exist. One "dotnetnet: <check> ok" line, or FAIL with what was seen, per
// check; "dotnetnet: all ok" last. Reaches only the host and the loopback.
// Usage: dotnet NetCheck.dll <port> <tlsport> <sum> <ca.pem>
// Docs: docs/04-plan/waves/WAVE-48-dotnet.md (S06).
using System.Diagnostics;
using System.Net;
using System.Net.Security;
using System.Net.Sockets;
using System.Security.Cryptography;
using System.Security.Cryptography.X509Certificates;
using System.Text;

const int Clients = 64;
bool failed = false;

void Check(string name, bool ok, object? seen)
{
    Console.WriteLine($"dotnetnet: {name}" + (ok ? " ok" : $" FAIL {seen}"));
    failed |= !ok;
}

async Task<string?> Refused(HttpClient c, string url)
{
    try { await c.GetByteArrayAsync(url); return null; }
    catch (Exception e) { return e.GetType().Name + ": " + e.Message; }
}

async Task Web(string port, string tlsport, string sum, string caFile)
{
    using var plain = new HttpClient { Timeout = TimeSpan.FromSeconds(30) };
    var r = await plain.GetAsync($"http://host:{port}/hello.txt");
    var body = (await r.Content.ReadAsStringAsync()).Trim();
    Check("http", r.StatusCode == HttpStatusCode.OK && body == "burrow fetched this from the host", body);
    var big = await plain.GetByteArrayAsync($"http://host:{port}/big.bin");
    var md5 = Convert.ToHexStringLower(MD5.HashData(big));
    Check("http big file", big.Length == 1 << 20 && md5 == sum, $"{big.Length} {md5}");

    var ca = X509Certificate2.CreateFromPem(File.ReadAllText(caFile));
    var policy = new X509ChainPolicy { TrustMode = X509ChainTrustMode.CustomRootTrust, RevocationMode = X509RevocationMode.NoCheck };
    policy.CustomTrustStore.Add(ca);
    var handler = new SocketsHttpHandler { SslOptions = new SslClientAuthenticationOptions { CertificateChainPolicy = policy } };
    using var tls = new HttpClient(handler) { Timeout = TimeSpan.FromSeconds(30) };
    var s = await tls.GetAsync($"https://host:{tlsport}/hello.txt");
    var sbody = (await s.Content.ReadAsStringAsync()).Trim();
    Check("https", s.StatusCode == HttpStatusCode.OK && sbody.StartsWith("burrow fetched"), s.StatusCode);
    var sbig = await tls.GetByteArrayAsync($"https://host:{tlsport}/big.bin");
    Check("https big file", sbig.Length == 1 << 20 && Convert.ToHexStringLower(MD5.HashData(sbig)) == sum, sbig.Length);
    Check("another name refused", await Refused(tls, $"https://10.0.2.2:{tlsport}/hello.txt") != null, "fetched");
    using var roots = new HttpClient { Timeout = TimeSpan.FromSeconds(30) };
    Check("unknown ca refused", await Refused(roots, $"https://host:{tlsport}/hello.txt") != null, "fetched");
}

async Task Echo(Socket c)
{
    using (c)
    {
        var b = new byte[4096];
        try
        {
            int n;
            while ((n = await c.ReceiveAsync(b)) > 0)
                for (int off = 0; off < n;) off += await c.SendAsync(b.AsMemory(off, n - off));
        }
        catch (SocketException) { } // the client went: its count says whether it was served
    }
}

async Task<int> ServeClients(Socket srv, EndPoint at, AddressFamily family, ProtocolType proto)
{
    var accepting = Task.Run(async () =>
    {
        var conns = new List<Task>();
        try { while (true) { var c = await srv.AcceptAsync(); conns.Add(Echo(c)); } }
        catch (Exception) { } // closed once the clients are done
        await Task.WhenAll(conns);
    });
    int good = 0;
    var clients = Enumerable.Range(0, Clients).Select(async i =>
    {
        var msg = Encoding.ASCII.GetBytes(string.Concat(Enumerable.Repeat($"client {i} ", 200)));
        using var c = new Socket(family, SocketType.Stream, proto);
        await c.ConnectAsync(at);
        for (int off = 0; off < msg.Length;) off += await c.SendAsync(msg.AsMemory(off));
        c.Shutdown(SocketShutdown.Send);
        var back = new byte[msg.Length + 1];
        int got = 0, n;
        while (got < back.Length && (n = await c.ReceiveAsync(back.AsMemory(got))) > 0) got += n;
        if (got == msg.Length && back.AsSpan(0, got).SequenceEqual(msg)) Interlocked.Increment(ref good);
    }).ToList();
    try { await Task.WhenAll(clients); }
    finally { srv.Close(); } // a failed client must not leave the accept loop waiting
    await accepting;
    return good;
}

async Task EchoServers()
{
    var tcp = new Socket(AddressFamily.InterNetwork, SocketType.Stream, ProtocolType.Tcp);
    tcp.Bind(new IPEndPoint(IPAddress.Loopback, 0));
    tcp.Listen(2 * Clients);
    int good = await ServeClients(tcp, tcp.LocalEndPoint!, AddressFamily.InterNetwork, ProtocolType.Tcp);
    Check($"tcp {Clients} clients", good == Clients, $"{good} echoed");
    var path = "/tmp/dotnetnet.sock";
    File.Delete(path);
    var unix = new Socket(AddressFamily.Unix, SocketType.Stream, ProtocolType.Unspecified);
    unix.Bind(new UnixDomainSocketEndPoint(path));
    unix.Listen(2 * Clients);
    int ugood = await ServeClients(unix, new UnixDomainSocketEndPoint(path), AddressFamily.Unix, ProtocolType.Unspecified);
    Check($"unix {Clients} clients", ugood == Clients, $"{ugood} echoed");
}

async Task Names()
{
    var host = (await Dns.GetHostAddressesAsync("host")).Select(a => a.ToString()).ToArray();
    Check("lookup hosts", host.Contains("10.0.2.2"), string.Join(",", host));
    var local = (await Dns.GetHostAddressesAsync("localhost")).Select(a => a.ToString()).ToArray();
    Check("lookup localhost", local.Contains("127.0.0.1") || local.Contains("::1"), string.Join(",", local));
    var watch = Stopwatch.StartNew();
    string? got;
    try { got = string.Join(",", await Dns.GetHostAddressesAsync("burrow-check.invalid")); }
    catch (SocketException) { got = null; }
    Check("lookup dns", got == null && watch.ElapsedMilliseconds < 20_000, $"{got} in {watch.ElapsedMilliseconds} ms");
}

await Web(args[0], args[1], args[2], args[3]);
await EchoServers();
await Names();
Console.WriteLine(failed ? "dotnetnet: FAILED" : "dotnetnet: all ok");
return failed ? 1 : 0;
