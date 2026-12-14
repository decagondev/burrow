// Primes.cs - the M48 demo's work (W48-S10): the primes below a limit,
// counted on one thread and by one worker thread per CPU, each taking every
// workers-th chunk (so every worker counts its share however busy the
// machine is), noting which CPUs and threads took part. Pure: no I/O.
// Docs: docs/04-plan/waves/WAVE-48-dotnet.md (S10).
using System.Collections.Concurrent;

namespace Demo.Core;

public static class Primes
{
    public const int Limit = 2_000_000;

    public static bool IsPrime(int n)
    {
        if (n < 2) return false;
        if (n % 2 == 0) return n == 2;
        for (int d = 3; (long)d * d <= n; d += 2)
            if (n % d == 0) return false;
        return true;
    }

    public static int CountBelow(int limit) => CountRange(0, limit);

    static int CountRange(int from, int to)
    {
        int count = 0;
        for (int n = from; n < to; n++)
            if (IsPrime(n)) count++;
        return count;
    }

    public sealed record ParallelCount(int Count, int Processors, int Threads);

    public static ParallelCount CountParallel(int limit, int chunks, int workers)
    {
        var processors = new ConcurrentDictionary<int, bool>();
        var threads = new ConcurrentDictionary<int, bool>();
        int total = 0;
        int size = (limit + chunks - 1) / chunks;
        var all = new Thread[workers];
        for (int w = 0; w < workers; w++)
        {
            int first = w;
            all[w] = new Thread(() =>
            {
                for (int c = first; c < chunks; c += workers)
                {
                    processors[Thread.GetCurrentProcessorId()] = true;
                    threads[Environment.CurrentManagedThreadId] = true;
                    Interlocked.Add(ref total, CountRange(c * size, Math.Min(limit, (c + 1) * size)));
                }
            });
            all[w].Start();
        }
        foreach (var t in all) t.Join();
        return new ParallelCount(total, processors.Count, threads.Count);
    }
}
