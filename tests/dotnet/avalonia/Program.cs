// Program.cs - avdemo, an Avalonia window for W48-S08 (make avalonia-census,
// on the host's Xvfb) and S09 (make avalonia-smoke, in dwm on Burrow): a
// text box, a Go button and a panel filling the rest. The panel is grey
// (#404040), orange (#a06020) once the box holds text, and green (#2e8b57)
// after a click on Go, which prints "avdemo: typed <text>"; the window
// prints "avdemo: shown" once it is open, with the box focused. With --test (S08's census) it fills the box with "census" itself,
// clicks Go through XTest at the button's place on the screen, reads the
// panel's pixel back with XGetImage, prints "avdemo: pixel #rrggbb" and
// closes. Code only, no XAML; the Fluent theme and the Inter font from
// their packages, so no system font is needed. Never writes a file.
// Docs: docs/04-plan/waves/WAVE-48-dotnet.md (S08, S09).
using Avalonia;
using Avalonia.Controls;
using Avalonia.Controls.ApplicationLifetimes;
using Avalonia.Layout;
using Avalonia.Media;
using Avalonia.Styling;
using Avalonia.Threading;
using Avalonia.Themes.Fluent;
using System.Runtime.InteropServices;

// No X session management: it needs libICE and libSM, which Burrow's X
// libraries (the GTK disk) leave out, and a lone window has no session.
AppBuilder.Configure<App>().UsePlatformDetect().WithInterFont()
    .With(new X11PlatformOptions { EnableSessionManagement = false })
    .StartWithClassicDesktopLifetime(args);

class App : Application
{
    public override void Initialize()
    {
        Styles.Add(new FluentTheme());
        RequestedThemeVariant = ThemeVariant.Light;
    }

    public override void OnFrameworkInitializationCompleted()
    {
        if (ApplicationLifetime is IClassicDesktopStyleApplicationLifetime desktop)
            desktop.MainWindow = DemoWindow.Make(desktop.Args?.Contains("--test") == true);
        base.OnFrameworkInitializationCompleted();
    }
}

static class DemoWindow
{
    public static Window Make(bool test)
    {
        var input = new TextBox { Width = 300, Watermark = "type here" };
        var go = new Button { Content = "Go", Margin = new Thickness(12, 0, 0, 0) };
        var said = new TextBlock { Foreground = Brushes.White, FontSize = 20, Margin = new Thickness(16) };
        var panel = new Border { Background = new SolidColorBrush(Color.Parse("#404040")), Child = said };
        input.TextChanged += (_, _) =>
        {
            if (!string.IsNullOrEmpty(input.Text) && said.Text == null)
                panel.Background = new SolidColorBrush(Color.Parse("#a06020"));
        };
        go.Click += (_, _) =>
        {
            panel.Background = new SolidColorBrush(Color.Parse("#2e8b57"));
            said.Text = "typed: " + input.Text;
            Console.WriteLine($"avdemo: typed {input.Text}");
        };
        var row = new StackPanel { Orientation = Orientation.Horizontal, Margin = new Thickness(16), Children = { input, go } };
        var window = new Window
        {
            Title = "avdemo",
            Width = 640,
            Height = 320,
            Position = new PixelPoint(0, 0),
            Background = new SolidColorBrush(Color.Parse("#dfe6ee")),
            Content = new DockPanel { Children = { row, panel } },
        };
        DockPanel.SetDock(row, Dock.Top);
        window.Opened += (_, _) =>
        {
            Console.WriteLine("avdemo: shown");
            input.Focus();
            if (test)
            {
                input.Text = "census";
                DispatcherTimer.RunOnce(() => SelfTest.Run(window, go, panel), TimeSpan.FromSeconds(1));
            }
        };
        return window;
    }
}

// The census's own click and pixel: XTest moves the pointer to the middle
// of Go and clicks it, then the middle of the panel is read off the root
// window, from a thread of its own so the UI thread can redraw meanwhile.
static class SelfTest
{
    [DllImport("libX11.so.6")] static extern IntPtr XOpenDisplay(IntPtr name);
    [DllImport("libX11.so.6")] static extern IntPtr XDefaultRootWindow(IntPtr dpy);
    [DllImport("libX11.so.6")] static extern int XFlush(IntPtr dpy);
    [DllImport("libX11.so.6")] static extern int XSync(IntPtr dpy, bool discard);
    [DllImport("libX11.so.6")] static extern IntPtr XGetImage(IntPtr dpy, IntPtr d, int x, int y, uint w, uint h, ulong planes, int format);
    [DllImport("libX11.so.6")] static extern ulong XGetPixel(IntPtr image, int x, int y);
    [DllImport("libX11.so.6")] static extern int XCloseDisplay(IntPtr dpy);
    [DllImport("libXtst.so.6")] static extern int XTestFakeMotionEvent(IntPtr dpy, int screen, int x, int y, ulong delay);
    [DllImport("libXtst.so.6")] static extern int XTestFakeButtonEvent(IntPtr dpy, uint button, bool press, ulong delay);

    static PixelPoint Middle(Window w, Control c) =>
        w.PointToScreen(c.TranslatePoint(new Point(c.Bounds.Width / 2, c.Bounds.Height / 2), w) ?? default);

    public static void Run(Window window, Control go, Control panel)
    {
        var click = Middle(window, go);
        var look = Middle(window, panel);
        new Thread(() =>
        {
            var dpy = XOpenDisplay(IntPtr.Zero);
            XTestFakeMotionEvent(dpy, -1, click.X, click.Y, 0);
            XTestFakeButtonEvent(dpy, 1, true, 0);
            XTestFakeButtonEvent(dpy, 1, false, 50);
            XSync(dpy, false);
            Thread.Sleep(2000);
            var image = XGetImage(dpy, XDefaultRootWindow(dpy), look.X, look.Y, 1, 1, ulong.MaxValue, 2);
            var rgb = image == IntPtr.Zero ? 0 : XGetPixel(image, 0, 0) & 0xffffff;
            XCloseDisplay(dpy);
            Console.WriteLine($"avdemo: pixel #{rgb:x6}");
            Dispatcher.UIThread.Post(window.Close);
        }) { IsBackground = true }.Start();
    }
}
