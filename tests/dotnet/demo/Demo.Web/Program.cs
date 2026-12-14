// Program.cs - Demo.Web, the M48 demo's server (W48-S10): fetches
// https://<host>:<tlsport>/big.bin trusting only <ca.pem> and hashes it,
// counts the primes below Primes.Limit on one thread and with Parallel.For
// on every CPU, then serves the report as /report.json on <port> (all
// addresses: the host reaches it through QEMU's hostfwd) until something
// asks for /demo-done. /seen/<who> notes that demo.ps1 or Demo.View has
// done its part, and /seen lists them, so the host stops the demo only
// after both. Prints "dndemo: ..." lines. Writes no file.
// Usage: dotnet Demo.Web.dll <port> <host> <tlsport> <ca.pem>
// Docs: docs/04-plan/waves/WAVE-48-dotnet.md (S10).
using System.Diagnostics;
using System.Runtime.InteropServices;
using System.Security.Cryptography;
using System.Security.Cryptography.X509Certificates;
using Demo.Core;

int port = int.Parse(args[0]);
string host = args[1];
int tlsPort = int.Parse(args[2]);
var ca = X509Certificate2.CreateFromPem(File.ReadAllText(args[3]));

var handler = new HttpClientHandler
{
    ServerCertificateCustomValidationCallback = (_, cert, _, _) =>
    {
        if (cert == null) return false;
        using var chain = new X509Chain();
        chain.ChainPolicy.TrustMode = X509ChainTrustMode.CustomRootTrust;
        chain.ChainPolicy.CustomTrustStore.Add(ca);
        chain.ChainPolicy.RevocationMode = X509RevocationMode.NoCheck;
        return chain.Build(cert);
    },
};
using var client = new HttpClient(handler) { Timeout = TimeSpan.FromMinutes(5) };
byte[] body = await client.GetByteArrayAsync($"https://{host}:{tlsPort}/big.bin");
string sha = Convert.ToHexStringLower(SHA256.HashData(body));
Console.WriteLine($"dndemo: fetched {body.Length} bytes over https");

var watch = Stopwatch.StartNew();
int sequential = Primes.CountBelow(Primes.Limit);
long seqMs = watch.ElapsedMilliseconds;
watch.Restart();
var parallel = Primes.CountParallel(Primes.Limit, 64 * Environment.ProcessorCount, Environment.ProcessorCount);
long parMs = watch.ElapsedMilliseconds;
Console.WriteLine($"dndemo: counted {sequential} and {parallel.Count} by {parallel.Threads} workers on {parallel.Processors} of {Environment.ProcessorCount} cpus");

var report = new Dictionary<string, object>
{
    ["user"] = Environment.UserName,
    ["dotnet"] = Environment.Version.ToString(),
    ["os"] = RuntimeInformation.OSDescription,
    ["bytes"] = body.Length,
    ["sha256"] = sha,
    ["cpus"] = Environment.ProcessorCount,
    ["processors"] = parallel.Processors,
    ["threads"] = parallel.Threads,
    ["limit"] = Primes.Limit,
    ["sequential"] = sequential,
    ["parallel"] = parallel.Count,
    ["sequential_ms"] = seqMs,
    ["parallel_ms"] = parMs,
};

Environment.SetEnvironmentVariable("DOTNET_hostBuilder__reloadConfigOnChange", "false");
var builder = WebApplication.CreateSlimBuilder(new WebApplicationOptions { Args = args, ContentRootPath = AppContext.BaseDirectory });
builder.Logging.ClearProviders();
builder.WebHost.ConfigureKestrel(k => k.ListenAnyIP(port));
var app = builder.Build();
app.MapGet("/report.json", () => Results.Json(report));
var seen = new System.Collections.Concurrent.ConcurrentDictionary<string, bool>();
app.MapGet("/seen/{who}", (string who) =>
{
    if (seen.TryAdd(who, true)) Console.WriteLine($"dndemo: seen {who}");
    return Results.Text("ok\n");
});
app.MapGet("/seen", () => Results.Text(string.Join(" ", seen.Keys.Order()) + "\n"));
app.MapGet("/demo-done", () =>
{
    Console.WriteLine("dndemo: done asked");
    _ = Task.Delay(500).ContinueWith(_ => app.Lifetime.StopApplication());
    return Results.Text("bye\n");
});
app.Lifetime.ApplicationStarted.Register(() => Console.WriteLine($"dndemo: serving on {port}"));
await app.RunAsync();
Console.WriteLine("dndemo: server stopped");
