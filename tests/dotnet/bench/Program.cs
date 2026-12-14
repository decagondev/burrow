// Program.cs - make dotnet-bench's measurements (W48-S10), printed as
// "dnbench: <name> <value> ms" or "dnbench: speedup <x> x on <n> CPUs":
// startup (the best of five starts of this program doing nothing, from
// Process.Start to its exit), loop (a JIT-compiled integer loop), gc-
// workstation and gc-server (a child allocating trees with survivors under
// each collector: the mean pause, GC.GetTotalPauseDuration over the
// collections), http (the mean of 500 GETs from HttpClient to Kestrel on
// loopback, after 50 to warm up), and speedup (a prime count on one thread
// against Parallel.For on every CPU). Writes no file.
// Usage: dotnet Bench.dll [noop|gc]
// Docs: docs/04-plan/waves/WAVE-48-dotnet.md (S10).
using System.Diagnostics;

if (args.Length > 0 && args[0] == "noop") return 0;
if (args.Length > 0 && args[0] == "gc") { GcChild(); return 0; }
string self = typeof(Bench).Assembly.Location;
string dotnet = Environment.ProcessPath!;

double best = double.MaxValue;
for (int i = 0; i < 5; i++)
{
    var w = Stopwatch.StartNew();
    using var p = Process.Start(new ProcessStartInfo(dotnet) { ArgumentList = { self, "noop" } })!;
    p.WaitForExit();
    best = Math.Min(best, w.Elapsed.TotalMilliseconds);
}
Bench.Line("startup", best);

var loop = Stopwatch.StartNew();
ulong h = 1469598103934665603;
for (uint i = 0; i < 400_000_000; i++) h = (h ^ i) * 1099511628211;
Bench.Line("loop", loop.Elapsed.TotalMilliseconds);
if (h == 42) Console.WriteLine("unlikely");

foreach (var (name, server) in new[] { ("gc-workstation", "0"), ("gc-server", "1") })
{
    var psi = new ProcessStartInfo(dotnet) { ArgumentList = { self, "gc" }, RedirectStandardOutput = true };
    psi.Environment["DOTNET_gcServer"] = server;
    using var p = Process.Start(psi)!;
    string output = p.StandardOutput.ReadToEnd();
    p.WaitForExit();
    Bench.Line(name, double.Parse(output.Trim(), System.Globalization.CultureInfo.InvariantCulture));
}

Bench.Line("http", await Bench.Http());

int limit = 3_000_000;
var one = Stopwatch.StartNew();
int a = Bench.Count(0, limit);
double oneMs = one.Elapsed.TotalMilliseconds;
var all = Stopwatch.StartNew();
int chunks = 64 * Environment.ProcessorCount, size = limit / chunks, b = 0;
Parallel.For(0, chunks, c => Interlocked.Add(ref b, Bench.Count(c * size, c == chunks - 1 ? limit : (c + 1) * size)));
double allMs = all.Elapsed.TotalMilliseconds;
if (a != b) { Console.WriteLine($"dnbench: FAIL counts {a} {b}"); return 1; }
Console.WriteLine($"dnbench: speedup {oneMs / allMs:F2} x on {Environment.ProcessorCount} CPUs");
return 0;

static void GcChild()
{
    var keep = new List<object>();
    var rng = new Random(7);
    for (int round = 0; round < 400; round++)
    {
        var tree = new List<int[]>();
        for (int i = 0; i < 20_000; i++) tree.Add(new int[rng.Next(4, 64)]);
        if (round % 4 == 0) keep.Add(tree);
        if (keep.Count > 40) keep.RemoveAt(0);
    }
    int count = GC.CollectionCount(0);
    double mean = GC.GetTotalPauseDuration().TotalMilliseconds / Math.Max(1, count);
    Console.WriteLine(mean.ToString("F3", System.Globalization.CultureInfo.InvariantCulture));
}

static partial class Bench
{
    public static void Line(string name, double ms) =>
        Console.WriteLine(FormattableString.Invariant($"dnbench: {name} {ms:F2} ms"));

    public static int Count(int from, int to)
    {
        int n = 0;
        for (int i = Math.Max(from, 2); i < to; i++)
        {
            bool prime = i % 2 != 0 || i == 2;
            for (int d = 3; prime && (long)d * d <= i; d += 2) prime = i % d != 0;
            if (prime) n++;
        }
        return n;
    }

    public static async Task<double> Http()
    {
        Environment.SetEnvironmentVariable("DOTNET_hostBuilder__reloadConfigOnChange", "false");
        var builder = WebApplication.CreateSlimBuilder(new WebApplicationOptions { ContentRootPath = AppContext.BaseDirectory });
        builder.Logging.ClearProviders();
        builder.WebHost.ConfigureKestrel(k => k.Listen(System.Net.IPAddress.Loopback, 0));
        var app = builder.Build();
        app.MapGet("/", () => "hello");
        await app.StartAsync();
        string url = app.Urls.First();
        using var client = new HttpClient();
        for (int i = 0; i < 50; i++) await client.GetStringAsync(url);
        var w = Stopwatch.StartNew();
        for (int i = 0; i < 500; i++) await client.GetStringAsync(url);
        double mean = w.Elapsed.TotalMilliseconds / 500;
        await app.StopAsync();
        return mean;
    }
}
