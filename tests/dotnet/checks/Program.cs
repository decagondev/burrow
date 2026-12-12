// Program.cs - .NET's runtime services as a program uses them (W48-S02,
// make dotnet-smoke): one check per first argument, each printing lines
// that must be the same on the host and on Burrow (tests/dotnet/check.sh
// compares them), nothing timed and nothing machine-specific.
//   gc      allocation churn with a survivor set, three full collections
//   watch   a FileSystemWatcher over a new directory sees a create, a
//           change, a rename and a delete (inotify)
//   proc    child processes: exit codes, stdout and stdin redirected, a
//           kill, Environment.ProcessId against /proc/self
//   nre     a NullReferenceException from a fault, caught, and a
//           DivideByZeroException, caught (CoreCLR's fault handling)
//   culture numbers, dates and sorting in four cultures through ICU
//   tz      a conversion through Europe/Berlin and America/New_York
//   mmap    a memory-mapped file written through one view, read by another
//   mutex   a named Mutex held by one process, waited on by another
//   crash   Environment.FailFast: with DOTNET_DbgEnableMiniDump the runtime
//           starts createdump on itself (ptrace, /proc/<pid>/mem)
// Never writes outside the directory it is given or the temporary folder.
// Docs: docs/04-plan/waves/WAVE-48-dotnet.md (S02).
using System;
using System.Collections.Generic;
using System.Diagnostics;
using System.Globalization;
using System.IO;
using System.IO.MemoryMappedFiles;
using System.Linq;
using System.Runtime;
using System.Threading;

switch (args.Length > 0 ? args[0] : "")
{
    case "gc": Gc(); break;
    case "watch": Watch(args[1]); break;
    case "proc": Proc(); break;
    case "nre": Nre(); break;
    case "culture": Culture(); break;
    case "tz": Tz(); break;
    case "mmap": Mmap(args[1]); break;
    case "mutex": MutexCheck(args.Length > 1 ? args[1] : ""); break;
    case "crash": Environment.FailFast("checks: crash on purpose"); break;
    default: Console.Error.WriteLine("usage: checks gc|watch|proc|nre|culture|tz|mmap|mutex|crash"); return 2;
}
return 0;

static void Gc()
{
    var keep = new List<byte[]>();
    long sum = 0;
    for (int i = 0; i < 200_000; i++)
    {
        var b = new byte[64 + i % 4096];
        b[0] = (byte)i;
        sum += b[0];
        if (i % 100 == 0) keep.Add(b);
    }
    for (int i = 0; i < 3; i++) GC.Collect(2, GCCollectionMode.Forced, true, true);
    Console.WriteLine($"gc: kept {keep.Count} sum {sum}");
    Console.WriteLine($"gc: server {GCSettings.IsServerGC == (Environment.GetEnvironmentVariable("DOTNET_gcServer") == "1")}");
    Console.WriteLine($"gc: collections {GC.CollectionCount(2) >= 3}");
}

static void Watch(string dir)
{
    Directory.CreateDirectory(dir);
    var seen = new List<string>();
    var got = new AutoResetEvent(false);
    using var w = new FileSystemWatcher(dir) { NotifyFilter = NotifyFilters.FileName | NotifyFilters.LastWrite };
    void Add(string s) { lock (seen) { if (!seen.Contains(s)) seen.Add(s); } got.Set(); }
    w.Created += (_, e) => Add($"created {e.Name}");
    w.Changed += (_, e) => Add($"changed {e.Name}");
    w.Renamed += (_, e) => Add($"renamed {e.OldName} {e.Name}");
    w.Deleted += (_, e) => Add($"deleted {e.Name}");
    w.EnableRaisingEvents = true;
    var a = Path.Combine(dir, "a.txt");
    File.WriteAllText(a, "one");
    Wait("created a.txt");
    File.AppendAllText(a, "two");
    Wait("changed a.txt");
    File.Move(a, Path.Combine(dir, "b.txt"));
    Wait("renamed a.txt b.txt");
    File.Delete(Path.Combine(dir, "b.txt"));
    Wait("deleted b.txt");

    void Wait(string what)
    {
        for (int i = 0; i < 100; i++)
        {
            lock (seen) if (seen.Contains(what)) { Console.WriteLine($"watch: {what}"); return; }
            got.WaitOne(100);
        }
        Console.WriteLine($"watch: no {what}");
    }
}

static void Proc()
{
    var p = Process.Start(new ProcessStartInfo("/bin/sh", "-c \"echo child; exit 3\"") { RedirectStandardOutput = true })!;
    var line = p.StandardOutput.ReadToEnd().Trim();
    p.WaitForExit();
    Console.WriteLine($"proc: {line} exit {p.ExitCode}");
    var cat = Process.Start(new ProcessStartInfo("/bin/cat") { RedirectStandardInput = true, RedirectStandardOutput = true })!;
    cat.StandardInput.WriteLine("through cat");
    cat.StandardInput.Close();
    Console.WriteLine($"proc: {cat.StandardOutput.ReadToEnd().Trim()}");
    cat.WaitForExit();
    var sleeper = Process.Start("/bin/sleep", "30");
    sleeper.Kill();
    sleeper.WaitForExit();
    Console.WriteLine($"proc: killed {sleeper.HasExited} exit {sleeper.ExitCode}");
    var self = new DirectoryInfo("/proc/self").LinkTarget;
    Console.WriteLine($"proc: pid matches {self == Environment.ProcessId.ToString()}");
    Console.WriteLine($"proc: processes {Process.GetProcesses().Any(x => x.Id == Environment.ProcessId)}");
}

static void Nre()
{
    string? s = Environment.GetEnvironmentVariable("BURROW_NO_SUCH_VARIABLE");
    try { Console.WriteLine(s!.Length); }
    catch (NullReferenceException) { Console.WriteLine("nre: null reference caught"); }
    int zero = args0();
    try { Console.WriteLine(10 / zero); }
    catch (DivideByZeroException) { Console.WriteLine("nre: divide by zero caught"); }
    static int args0() => Environment.GetCommandLineArgs().Length - Environment.GetCommandLineArgs().Length;
}

static void Culture()
{
    var when = new DateTime(2026, 12, 11, 15, 30, 0);
    foreach (var name in new[] { "en-US", "de-DE", "fr-FR", "ja-JP" })
    {
        var c = new CultureInfo(name);
        Console.WriteLine($"culture: {name} {1234567.891.ToString("N2", c)} {when.ToString("D", c)}");
    }
    var words = new List<string> { "zebra", "Äpfel", "apple", "Zürich", "école" };
    words.Sort(StringComparer.Create(new CultureInfo("de-DE"), false));
    Console.WriteLine($"culture: sorted {string.Join(" ", words)}");
    Console.WriteLine($"culture: upper {"straße".ToUpper(new CultureInfo("de-DE"))} {"i".ToUpper(new CultureInfo("tr-TR"))}");
}

static void Tz()
{
    var utc = new DateTime(2026, 7, 1, 12, 0, 0, DateTimeKind.Utc);
    foreach (var id in new[] { "Europe/Berlin", "America/New_York" })
    {
        var z = TimeZoneInfo.FindSystemTimeZoneById(id);
        Console.WriteLine($"tz: {id} {TimeZoneInfo.ConvertTimeFromUtc(utc, z):yyyy-MM-dd HH:mm} dst {z.IsDaylightSavingTime(utc)}");
    }
}

static void Mmap(string dir)
{
    Directory.CreateDirectory(dir);
    var path = Path.Combine(dir, "map.bin");
    using (var mmf = MemoryMappedFile.CreateFromFile(path, FileMode.Create, null, 1 << 20))
    {
        using (var w = mmf.CreateViewAccessor(4096, 8192)) w.Write(100, 0x1234567890L);
        using var r = mmf.CreateViewAccessor(0, 1 << 20, MemoryMappedFileAccess.Read);
        Console.WriteLine($"mmap: read {r.ReadInt64(4196):x}");
    }
    using var f = File.OpenRead(path);
    f.Seek(4196, SeekOrigin.Begin);
    var buf = new byte[8];
    f.ReadExactly(buf);
    Console.WriteLine($"mmap: file {BitConverter.ToInt64(buf):x} size {f.Length}");
}

static void MutexCheck(string role)
{
    const string name = "Global\\burrow-checks";
    if (role == "child")
    {
        using var m = new Mutex(false, name);
        var got = m.WaitOne(0);
        Console.WriteLine($"mutex: child got it at once {got}");
        if (!got) got = m.WaitOne(20_000);
        Console.WriteLine($"mutex: child got it later {got}");
        if (got) m.ReleaseMutex();
        return;
    }
    using var held = new Mutex(true, name, out bool created);
    Console.WriteLine($"mutex: created {created}");
    // Under the dotnet muxer the program is its first argument.
    var self = Environment.ProcessPath!;
    var start = Path.GetFileName(self) == "dotnet"
        ? new ProcessStartInfo(self, $"{Environment.GetCommandLineArgs()[0]} mutex child")
        : new ProcessStartInfo(self, "mutex child");
    start.RedirectStandardOutput = true;
    var child = Process.Start(start)!;
    // Release only once the child has tried: its start-up can take longer
    // than any fixed wait on one busy CPU.
    Console.WriteLine(child.StandardOutput.ReadLine());
    Thread.Sleep(200); // the child is in its long wait
    held.ReleaseMutex();
    Console.Write(child.StandardOutput.ReadToEnd());
    child.WaitForExit();
}
