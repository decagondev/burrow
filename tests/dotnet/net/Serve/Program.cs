// Program.cs - a Kestrel server built on Burrow (W48-S06, make
// dotnet-net-smoke): serves the files under <dir> over HTTP on <port> and
// HTTPS on <tlsport>, with a self-signed certificate for CN=burrow-kestrel
// made at start (the host checks its name, not a chain). Each request is
// logged as "dotnetnet: GET <path> <status> <scheme>"; GET /dotnetnet-done
// answers 404 and stops the server. Only regular files under <dir>; never
// writes anything.
// Usage: dotnet Serve.dll <dir> <port> <tlsport>
// Docs: docs/04-plan/waves/WAVE-48-dotnet.md (S06).
using System.Net;
using System.Security.Cryptography;
using System.Security.Cryptography.X509Certificates;

var root = Path.GetFullPath(args[0]);
int port = int.Parse(args[1]), tlsport = int.Parse(args[2]);

using var key = RSA.Create(2048);
var req = new CertificateRequest("CN=burrow-kestrel", key, HashAlgorithmName.SHA256, RSASignaturePadding.Pkcs1);
var san = new SubjectAlternativeNameBuilder();
san.AddDnsName("burrow-kestrel");
req.CertificateExtensions.Add(san.Build());
var cert = req.CreateSelfSigned(DateTimeOffset.UtcNow.AddDays(-1), DateTimeOffset.UtcNow.AddDays(1));

// The content root is the program's own folder and nothing is watched:
// by default it is the current directory, whose whole tree the host would
// walk and watch for configuration changes before serving.
Environment.SetEnvironmentVariable("DOTNET_hostBuilder__reloadConfigOnChange", "false");
var builder = WebApplication.CreateSlimBuilder(new WebApplicationOptions { Args = args, ContentRootPath = AppContext.BaseDirectory });
builder.Logging.ClearProviders();
builder.WebHost.ConfigureKestrel(k =>
{
    k.Listen(IPAddress.Any, port);
    k.Listen(IPAddress.Any, tlsport, l => l.UseHttps(cert));
});
var app = builder.Build();

app.MapGet("/{**path}", (HttpContext ctx, string? path) =>
{
    path ??= "";
    IResult result;
    int status;
    var full = Path.GetFullPath(Path.Combine(root, path));
    if (path == "dotnetnet-done")
    {
        (result, status) = (Results.NotFound(), 404);
        app.Lifetime.StopApplication();
    }
    else if (full.StartsWith(root + "/") && File.Exists(full))
        (result, status) = (Results.File(full, "application/octet-stream"), 200);
    else
        (result, status) = (Results.NotFound(), 404);
    Console.WriteLine($"dotnetnet: GET /{path} {status} {ctx.Request.Scheme}");
    return result;
});

app.Lifetime.ApplicationStarted.Register(() => Console.WriteLine($"dotnetnet: serving {root} on {port} and {tlsport}"));
app.Run();
