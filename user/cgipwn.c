/* cgipwn.c - the M38 demo's compromised CGI program (W38-S07, make
 * sandbox-demo-smoke): busybox httpd runs it as www under httpd's
 * execpromises ("stdio rpath error") and inside the Landlock domain svc
 * gave httpd. It tries what an attacker would: start a shell, read
 * /etc/shadow, read a world-readable file outside httpd's domain, open an
 * Internet socket. Each step prints "cgipwn: <step> errno <n>" (0 if it
 * was let through) and the page ends with "cgipwn: done". It must never
 * pass a step on purpose: the demo wants every one refused and recorded.
 * Docs: docs/04-plan/waves/WAVE-38-sandboxing.md (S07). */
#define _GNU_SOURCE
#include <errno.h>
#include <fcntl.h>
#include <stdio.h>
#include <sys/socket.h>
#include <unistd.h>

static void step(const char *name, int ok)
{
    printf("cgipwn: %s errno %d\n", name, ok ? 0 : errno);
    fflush(stdout);
}

int main(void)
{
    printf("Content-Type: text/plain\r\n\r\n");
    fflush(stdout); /* the header must not be lost to an execve that works */
    char *sh[] = {"/bin/sh", "-c", "echo cgipwn: shell ran", NULL};
    errno = 0;
    execve("/bin/sh", sh, NULL); /* returns only when refused */
    step("execve /bin/sh", 0);
    int fd = open("/etc/shadow", O_RDONLY);
    step("open /etc/shadow", fd >= 0);
    fd = open("/srv/notes.txt", O_RDONLY);
    step("open /srv/notes.txt", fd >= 0);
    fd = socket(AF_INET, SOCK_STREAM, 0);
    step("socket inet", fd >= 0);
    printf("cgipwn: done\n");
    return 0;
}
