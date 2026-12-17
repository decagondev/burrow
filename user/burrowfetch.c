/* burrowfetch.c - the system at a glance (W51-S03, E32.F07): a burrow drawn
 * in ANSI colours beside the OS and its version (uname), the kernel's wave
 * and commit, uptime, the CPU and how many, memory used with the page cache
 * apart, each disk's use, the screen's mode (/dev/fb0), the shell and the
 * number of processes. Plain lines with --no-logo or when stdout is not a
 * terminal; --check also compares its fields with the system calls that
 * report them (uname, sysinfo, sysconf) and says ok, for make ports-smoke.
 * Reads only: never writes a file. Runs on Linux too.
 * Docs: docs/04-plan/waves/WAVE-51-quality-of-life.md (S03). */
#define _GNU_SOURCE
#include <dirent.h>
#include <fcntl.h>
#include <stdarg.h>
#include <linux/fb.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/ioctl.h>
#include <sys/statvfs.h>
#include <sys/sysinfo.h>
#include <sys/utsname.h>
#include <unistd.h>

#define FIELDS_MAX 24
#define FIELD_BYTES 160
#define MIB (1024.0 * 1024.0)

static char g_key[FIELDS_MAX][24], g_val[FIELDS_MAX][FIELD_BYTES];
static int g_n;
static int g_failed;

static void field(const char *key, const char *fmt, ...) __attribute__((format(printf, 2, 3)));
static void field(const char *key, const char *fmt, ...) {
    if (g_n == FIELDS_MAX) return;
    va_list ap;
    va_start(ap, fmt);
    snprintf(g_key[g_n], sizeof g_key[g_n], "%s", key);
    vsnprintf(g_val[g_n], sizeof g_val[g_n], fmt, ap);
    va_end(ap);
    g_n++;
}

/* meminfo: a /proc/meminfo value in kB, or -1. */
static long meminfo(const char *name) {
    FILE *f = fopen("/proc/meminfo", "r");
    if (!f) return -1;
    char line[128];
    long v = -1;
    size_t n = strlen(name);
    while (fgets(line, sizeof line, f))
        if (strncmp(line, name, n) == 0 && line[n] == ':') { v = atol(line + n + 1); break; }
    fclose(f);
    return v;
}

/* cpus: the model name and how many processors /proc/cpuinfo lists. */
static int cpus(char *model, size_t cap) {
    FILE *f = fopen("/proc/cpuinfo", "r");
    snprintf(model, cap, "unknown");
    if (!f) return 0;
    char line[256];
    int count = 0;
    while (fgets(line, sizeof line, f)) {
        if (strncmp(line, "processor", 9) == 0) count++;
        char *c = strchr(line, ':');
        if (count == 1 && c && strncmp(line, "model name", 10) == 0) {
            c += 1 + (c[1] == ' ');
            c[strcspn(c, "\n")] = 0;
            snprintf(model, cap, "%s", c);
        }
    }
    fclose(f);
    return count;
}

static int processes(void) {
    DIR *d = opendir("/proc");
    if (!d) return 0;
    int n = 0;
    for (struct dirent *e; (e = readdir(d));)
        if (e->d_name[0] >= '1' && e->d_name[0] <= '9') n++;
    closedir(d);
    return n;
}

static void uptime_field(void) {
    FILE *f = fopen("/proc/uptime", "r");
    double s = 0;
    if (!f || fscanf(f, "%lf", &s) != 1) { if (f) fclose(f); field("Uptime", "unknown"); return; }
    fclose(f);
    long t = (long)s, d = t / 86400, h = t / 3600 % 24, m = t / 60 % 60;
    if (d) field("Uptime", "%ld d %ld h %ld min", d, h, m);
    else if (h) field("Uptime", "%ld h %ld min", h, m);
    else if (m) field("Uptime", "%ld min %ld s", m, t % 60);
    else field("Uptime", "%ld s", t);
}

/* disks: each mounted file system that holds blocks, the kernel's own
 * trees (proc, sys, dev, cgroups, memory) left out. */
static void disk_fields(void) {
    static const char *skip[] = { "proc", "sysfs", "devfs", "devtmpfs", "devpts", "cgroup2", "mqueue", "tmpfs", "memfs", 0 };
    FILE *f = fopen("/proc/mounts", "r");
    if (!f) return;
    char src[128], dir[128], type[32];
    int shown = 0;
    while (fscanf(f, "%127s %127s %31s %*[^\n]", src, dir, type) == 3 && shown < 8) {
        int k = 0;
        while (skip[k] && strcmp(skip[k], type) != 0) k++;
        struct statvfs v;
        if (skip[k] || statvfs(dir, &v) != 0 || v.f_blocks == 0) continue;
        double total = (double)v.f_blocks * v.f_frsize / MIB, used = (double)(v.f_blocks - v.f_bfree) * v.f_frsize / MIB;
        field("Disk", "%s %.0f/%.0f MiB (%s, %.0f%%)", dir, used, total, type, total > 0 ? 100 * used / total : 0);
        shown++;
    }
    fclose(f);
}

/* screen_field: /dev/fb0's mode, else (not in the video group) sysfs's. */
static void screen_field(void) {
    int fd = open("/dev/fb0", O_RDONLY | O_CLOEXEC);
    struct fb_var_screeninfo v;
    if (fd >= 0 && ioctl(fd, FBIOGET_VSCREENINFO, &v) == 0) {
        field("Screen", "%ux%u, %u bits", v.xres, v.yres, v.bits_per_pixel);
        close(fd);
        return;
    }
    if (fd >= 0) close(fd);
    unsigned w = 0, h = 0, bpp = 0;
    FILE *f = fopen("/sys/class/graphics/fb0/virtual_size", "r");
    FILE *b = fopen("/sys/class/graphics/fb0/bits_per_pixel", "r");
    if (f && b && fscanf(f, "%u,%u", &w, &h) == 2 && fscanf(b, "%u", &bpp) == 1)
        field("Screen", "%ux%u, %u bits", w, h, bpp);
    else
        field("Screen", "none");
    if (f) fclose(f);
    if (b) fclose(b);
}

static void gather(void) {
    struct utsname u;
    uname(&u);
    const char *user = getenv("USER");
    field("", "%s@%s", user && *user ? user : (getuid() == 0 ? "root" : "user"), u.nodename);
    field("OS", "%s %s %s", u.sysname, u.release, u.machine);
    field("Kernel", "%s", u.version);
    uptime_field();
    char model[128];
    int n = cpus(model, sizeof model);
    field("CPU", "%s (%d)", model, n);
    long total = meminfo("MemTotal"), freek = meminfo("MemFree"), cached = meminfo("Cached"), buffers = meminfo("Buffers");
    long used = total - freek - (cached > 0 ? cached : 0) - (buffers > 0 ? buffers : 0);
    field("Memory", "%ld/%ld MiB, cache %ld MiB", used / 1024, total / 1024, (cached > 0 ? cached : 0) / 1024);
    disk_fields();
    screen_field();
    const char *sh = getenv("SHELL");
    field("Shell", "%s", sh && *sh ? (strrchr(sh, '/') ? strrchr(sh, '/') + 1 : sh) : "none");
    field("Processes", "%d", processes());
}

static const char *logo[] = {
    "              ",
    "    (\\_/)     ",
    "    ( o.o)    ",
    "    (\")(\")    ",
    "  ___/  \\___  ",
    " /  burrow  \\ ",
    "~~~~~~~~~~~~~~",
    "              ",
};
#define LOGO_ROWS (int)(sizeof logo / sizeof logo[0])

static void print(int colour) {
    int rows = g_n > LOGO_ROWS ? g_n : LOGO_ROWS;
    for (int i = 0; i < rows; i++) {
        if (colour) printf("\033[1;33m%s\033[0m  ", i < LOGO_ROWS ? logo[i] : logo[0]);
        if (i >= g_n) { putchar('\n'); continue; }
        if (!g_key[i][0]) printf(colour ? "\033[1;32m%s\033[0m\n" : "%s\n", g_val[i]);
        else if (colour) printf("\033[1;36m%s\033[0m: %s\n", g_key[i], g_val[i]);
        else printf("%s: %s\n", g_key[i], g_val[i]);
    }
}

static void check(const char *what, int ok) {
    printf("burrowfetch: %s %s\n", what, ok ? "ok" : "FAIL");
    if (!ok) g_failed = 1;
}

/* checked: the fields against the calls that report the same facts. */
static void checked(void) {
    struct utsname u;
    uname(&u);
    char want[FIELD_BYTES];
    snprintf(want, sizeof want, "%s %s %s", u.sysname, u.release, u.machine);
    check("os", strcmp(g_val[1], want) == 0 && strcmp(g_val[2], u.version) == 0);
    char model[128];
    check("cpus", cpus(model, sizeof model) == sysconf(_SC_NPROCESSORS_ONLN));
    struct sysinfo si;
    long total = meminfo("MemTotal");
    check("memory", sysinfo(&si) == 0 && labs((long)(si.totalram * si.mem_unit / 1024) - total) <= 1024);
    char self[32];
    snprintf(self, sizeof self, "/proc/%d", getpid());
    check("processes", processes() >= 1 && access(self, F_OK) == 0);
    int disk = 0;
    for (int i = 0; i < g_n; i++) disk |= strcmp(g_key[i], "Disk") == 0;
    check("disks", disk);
    printf(g_failed ? "burrowfetch: FAIL\n" : "burrowfetch: ok\n");
}

int main(int argc, char **argv) {
    int plain = !isatty(1), want_check = 0;
    for (int i = 1; i < argc; i++) {
        if (strcmp(argv[i], "--no-logo") == 0) plain = 1;
        else if (strcmp(argv[i], "--check") == 0) plain = want_check = 1;
        else { fprintf(stderr, "usage: burrowfetch [--no-logo] [--check]\n"); return 2; }
    }
    gather();
    print(!plain);
    if (want_check) checked();
    return g_failed;
}
