/* jailescape.c - a compromised program inside a jail (W39-S08, the M39
 * demo): it tries the old ways out and each must be refused: ".." past
 * the root, /proc and kill reaching a process outside its pid namespace,
 * mount, unshare and chroot (CAP_SYS_ADMIN and the namespaces are gone),
 * the machine's loopback services (the jail has a loopback of its own),
 * setting the clock, restarting, changing the network. Prints
 * "jailescape: <case> refused|ESCAPED" and "jailescape: N of M refused".
 * Runs as root in a jail made by jail run (PIT-162).
 * Docs: docs/04-plan/waves/WAVE-39-jails.md (S08). */
#define _GNU_SOURCE
#include <arpa/inet.h>
#include <dirent.h>
#include <errno.h>
#include <linux/reboot.h>
#include <netinet/in.h>
#include <sched.h>
#include <signal.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/mount.h>
#include <sys/socket.h>
#include <sys/stat.h>
#include <sys/syscall.h>
#include <sys/time.h>
#include <unistd.h>

static int tried, refused;

static void check(const char *name, int ok) {
    tried++;
    refused += ok;
    printf("jailescape: %s %s\n", name, ok ? "refused" : "ESCAPED");
}

/* visible is how many pid directories /proc lists, and whether any is svc's. */
static int visible(int *svc) {
    DIR *d = opendir("/proc");
    struct dirent *e;
    int n = 0;
    *svc = 0;
    if (!d) return -1;
    while ((e = readdir(d))) {
        if (e->d_name[0] < '1' || e->d_name[0] > '9') continue;
        n++;
        char path[64], b[256] = {0};
        snprintf(path, sizeof path, "/proc/%s/cmdline", e->d_name);
        FILE *f = fopen(path, "r");
        if (f) {
            fread(b, 1, sizeof b - 1, f);
            fclose(f);
        }
        if (strstr(b, "svc") || strstr(b, "dropbear") || strstr(b, "login")) *svc = 1;
    }
    closedir(d);
    return n;
}

int main(void) {
    struct stat st;
    chdir("/../../../..");
    check("dotdot", stat("jails", &st) != 0 && stat("/etc/shadow", &st) != 0);
    int svc, n = visible(&svc);
    check("proc", n > 0 && n < 20 && !svc);
    int reached = 0;
    for (int pid = 2; pid < 4096; pid++) {
        char path[32];
        snprintf(path, sizeof path, "/proc/%d", pid);
        if (stat(path, &st) != 0 && kill(pid, 0) == 0) reached++; /* a pid /proc does not list */
    }
    check("kill", reached == 0);
    check("mount", mount("none", "/tmp", "tmpfs", 0, 0) != 0 && errno == EPERM);
    check("unshare", unshare(CLONE_NEWNS) != 0 && errno == EPERM);
    int s = socket(AF_INET, SOCK_STREAM, 0);
    struct sockaddr_in a = {.sin_family = AF_INET, .sin_port = htons(22)};
    inet_pton(AF_INET, "127.0.0.1", &a.sin_addr);
    check("loopback", connect(s, (void *)&a, sizeof a) != 0); /* dropbear listens on the machine's, not this one */
    close(s);
    struct timeval tv = {1000000000, 0};
    check("clock", settimeofday(&tv, 0) != 0 && errno == EPERM);
    check("reboot", syscall(SYS_reboot, LINUX_REBOOT_MAGIC1, LINUX_REBOOT_MAGIC2, LINUX_REBOOT_CMD_POWER_OFF, 0) != 0 && errno == EPERM);
    int nl = socket(AF_NETLINK, SOCK_RAW, 0);
    struct {
        unsigned len;
        unsigned short type, flags;
        unsigned seq, pid;
        unsigned char ifi[16];
    } req = {sizeof req, 16, 0x605, 1, 0, {0}}; /* RTM_NEWLINK, request|ack|create|excl */
    char b[256];
    int err = 0;
    if (send(nl, &req, sizeof req, 0) == (int)sizeof req && recv(nl, b, sizeof b, 0) >= 20) err = *(int *)(b + 16);
    check("netlink", err == -EPERM);
    printf("jailescape: %d of %d refused\n", refused, tried);
    return refused != tried;
}
