// Program.cs - what .NET does on a small, ordinary run (W44-S02): four
// threads, a loop of tasks on the thread pool with async waits, a loop hot
// enough for tiered compilation to recompile, a file written and read
// back, a number in German from ICU (W48-S01), and an HTTP GET to the URL
// given first (the census's local server). Prints one line per step and
// "dotnet: done"; the census counts the system calls. Must never reach beyond the URL it is given.
// Docs: docs/04-plan/waves/WAVE-44-runtime-groundwork.md (S02).
using System;
using System.Globalization;
using System.IO;
using System.Linq;
using System.Net.Http;
using System.Threading;
using System.Threading.Tasks;

static ulong Mix(ulong x)
{
    x ^= x >> 33;
    x *= 0xff51afd7ed558ccdUL;
    return x ^ (x >> 29);
}

long sum = 0;
var threads = Enumerable.Range(0, 4).Select(id => new Thread(() =>
{
    ulong s = 0;
    for (ulong j = 0; j < 2_000_000; j++) s += Mix(j + (ulong)id);
    Interlocked.Add(ref sum, (long)(s & 0xff));
})).ToArray();
foreach (var t in threads) t.Start();
foreach (var t in threads) t.Join();
Console.WriteLine($"dotnet: threads {threads.Length}");

var tasks = Enumerable.Range(0, 64).Select(async i =>
{
    await Task.Delay(1 + i % 5);
    return Mix((ulong)i);
}).ToArray();
await Task.WhenAll(tasks);
Console.WriteLine($"dotnet: tasks {tasks.Length}");

ulong acc = 0;
for (int round = 0; round < 50; round++)
    for (ulong j = 0; j < 200_000; j++) acc += Mix(j * 31 + (ulong)round);
Console.WriteLine($"dotnet: jit loop {acc != 0}");

try
{
    // W48-S01: cultures from ICU; invariant mode refuses to make de-DE.
    var de = new CultureInfo("de-DE");
    Console.WriteLine($"dotnet: culture {1234.5.ToString("N1", de)}");
}
catch (CultureNotFoundException)
{
    Console.WriteLine("dotnet: culture invariant");
}

var path = Path.GetTempFileName();
File.WriteAllText(path, "burrow\n");
Console.WriteLine($"dotnet: file {File.ReadAllText(path).Trim()}");
File.Delete(path);

if (args.Length > 0)
{
    using var client = new HttpClient();
    var body = await client.GetStringAsync(args[0]);
    Console.WriteLine($"dotnet: http {body.Trim()}");
}
Console.WriteLine("dotnet: done");
