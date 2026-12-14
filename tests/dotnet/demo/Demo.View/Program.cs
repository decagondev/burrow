// Program.cs - Demo.View, the M48 demo's window (W48-S10): polls Demo.Web's
// <url> each second and shows the report's numbers; the window is grey
// (#404040) until a report comes, then green (#20a060) when both counts
// agree and a worker ran for every CPU, red (#a02020) when not. Prints
// "dndemo: view shown agreed|disagreed" once (and, agreed, tells the server
// at /seen/view), and "dndemo: view done" and
// closes when the server stops answering after that. Writes no file.
// Usage: dotnet Demo.View.dll <url>
// Docs: docs/04-plan/waves/WAVE-48-dotnet.md (S10).
using System.Text.Json;
using Avalonia;
using Avalonia.Controls;
using Avalonia.Controls.ApplicationLifetimes;
using Avalonia.Media;
using Avalonia.Styling;
using Avalonia.Themes.Fluent;
using Avalonia.Threading;

AppBuilder.Configure<App>().UsePlatformDetect().WithInterFont().StartWithClassicDesktopLifetime(args);

class App : Application
{
    public override void Initialize()
    {
        Styles.Add(new FluentTheme());
        RequestedThemeVariant = ThemeVariant.Dark;
    }

    public override void OnFrameworkInitializationCompleted()
    {
        if (ApplicationLifetime is IClassicDesktopStyleApplicationLifetime desktop)
            desktop.MainWindow = ReportWindow.Make(desktop.Args?.FirstOrDefault() ?? "http://127.0.0.1:8000/report.json");
        base.OnFrameworkInitializationCompleted();
    }
}

static class ReportWindow
{
    public static Window Make(string url)
    {
        var text = new TextBlock { FontSize = 28, Foreground = Brushes.White, Margin = new Thickness(32), Text = "waiting for the report" };
        var window = new Window { Title = "dndemo", Width = 800, Height = 500, Background = new SolidColorBrush(Color.Parse("#404040")), Content = text };
        var client = new HttpClient { Timeout = TimeSpan.FromSeconds(5) };
        bool shown = false;
        var timer = new DispatcherTimer { Interval = TimeSpan.FromSeconds(1) };
        timer.Tick += async (_, _) =>
        {
            timer.Stop();
            try
            {
                using var doc = JsonDocument.Parse(await client.GetStringAsync(url));
                var r = doc.RootElement;
                int Num(string k) => r.GetProperty(k).GetInt32();
                bool agreed = Num("sequential") == Num("parallel") && Num("threads") == Num("cpus");
                text.Text = $"{Num("parallel"):N0} primes below {Num("limit"):N0}\n"
                    + $"{Num("sequential_ms")} ms on one thread, {Num("parallel_ms")} ms on {Num("cpus")} cpus\n"
                    + $"{r.GetProperty("bytes").GetInt32():N0} bytes over HTTPS\nfor {r.GetProperty("user").GetString()} on {r.GetProperty("os").GetString()}";
                window.Background = new SolidColorBrush(Color.Parse(agreed ? "#20a060" : "#a02020"));
                if (!shown)
                {
                    Console.WriteLine($"dndemo: view shown {(agreed ? "agreed" : "disagreed")}");
                    if (agreed) await client.GetStringAsync(url.Replace("report.json", "seen/view"));
                }
                shown = true;
            }
            catch (Exception) when (shown)
            {
                Console.WriteLine("dndemo: view done");
                window.Close();
                return;
            }
            catch (Exception) { }
            timer.Start();
        };
        window.Opened += (_, _) => { Console.WriteLine("dndemo: view up"); timer.Start(); };
        return window;
    }
}
