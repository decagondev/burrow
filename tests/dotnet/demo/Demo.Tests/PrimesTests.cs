// PrimesTests.cs - Demo.Core's tests (W48-S10): known counts, and the
// parallel count equal to the sequential one.
// Docs: docs/04-plan/waves/WAVE-48-dotnet.md (S10).
using Demo.Core;
using Xunit;

public class PrimesTests
{
    [Theory]
    [InlineData(0, 0)]
    [InlineData(2, 0)]
    [InlineData(3, 1)]
    [InlineData(100, 25)]
    [InlineData(100_000, 9592)]
    public void CountBelow_KnownCounts(int limit, int count) => Assert.Equal(count, Primes.CountBelow(limit));

    [Fact]
    public void IsPrime_SmallNumbers()
    {
        Assert.False(Primes.IsPrime(1));
        Assert.True(Primes.IsPrime(2));
        Assert.True(Primes.IsPrime(97));
        Assert.False(Primes.IsPrime(91));
    }

    [Theory]
    [InlineData(1)]
    [InlineData(7)]
    [InlineData(64)]
    public void CountParallel_AgreesWithSequential(int chunks) =>
        Assert.Equal(Primes.CountBelow(200_000), Primes.CountParallel(200_000, chunks, 3).Count);
}
