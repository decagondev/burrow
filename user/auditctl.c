/* auditctl.c - Burrow's auditctl (W37-S03): sends Linux auditctl's
 * rule lines to the kernel over /dev/audit and prints the kernel's
 * answer. The kernel parses and lists rules (kernel/audit), so this
 * program only turns user and group names into numbers, reads -R files
 * line by line and reports refusals. Usage:
 *   auditctl -l | -s | -D | -e 0|1|2 | -R <file>
 *   auditctl -a|-A|-d always|never,exit [-S call,..] [-F f<op>v] [-C a<op>b] [-k key]
 *   auditctl -a|-A|-d always,deny -S call,.. [-F f<op>v] [-k key]   (W37-S06)
 *   auditctl -w|-W <path> [-p rwxa] [-k key]
 *   auditctl -m <text>   (a user record, W37-S06)
 * Root's alone, as /dev/audit is. Never retries a refused line.
 * Docs: docs/04-plan/waves/WAVE-37-audit.md. */
#include <errno.h>
#include <fcntl.h>
#include <grp.h>
#include <pwd.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <unistd.h>

#define LINE_BYTES 4096
#define REPLY_BYTES (256 * 1024)

static int dev = -1;
static char reply[REPLY_BYTES];

static const char *const user_fields[] = { "uid", "euid", "suid", "fsuid", "auid", "loginuid", 0 };
static const char *const group_fields[] = { "gid", "egid", "sgid", "fsgid", 0 };

static int in(const char *const *names, const char *s, size_t n) {
    for (; *names; names++)
        if (strlen(*names) == n && strncmp(*names, s, n) == 0) return 1;
    return 0;
}

/* name: "-F uid>=alice" becomes "uid>=1000"; anything else stays. */
static void translate(const char *word, char *out, size_t outsz) {
    size_t n = strcspn(word, "!<>=&");
    const char *val = word + n + strspn(word + n, "!<>=&");
    snprintf(out, outsz, "%s", word);
    if (!*val || (*val >= '0' && *val <= '9') || *val == '-' || strcmp(val, "unset") == 0) return;
    long id = -1;
    if (in(user_fields, word, n)) {
        struct passwd *pw = getpwnam(val);
        if (pw) id = pw->pw_uid;
    } else if (in(group_fields, word, n)) {
        struct group *gr = getgrnam(val);
        if (gr) id = gr->gr_gid;
    }
    if (id >= 0) snprintf(out, outsz, "%.*s%ld", (int)(val - word), word, id);
}

/* send writes one line; on success with want_reply, or on a refusal,
 * the kernel's answer is printed. Returns 0 or -1. */
static int send(const char *line, int want_reply) {
    char buf[LINE_BYTES + 2];
    int n = snprintf(buf, sizeof buf, "%s\n", line);
    if (n >= (int)sizeof buf) {
        fprintf(stderr, "auditctl: line too long\n");
        return -1;
    }
    int ok = write(dev, buf, n) == n;
    int err = errno;
    if (ok && !want_reply) return 0;
    ssize_t r = read(dev, reply, sizeof reply - 1);
    if (r > 0) {
        reply[r] = 0;
        fputs(reply, ok ? stdout : stderr);
    }
    if (!ok && r <= 0) fprintf(stderr, "auditctl: %s\n", strerror(err));
    return ok ? 0 : -1;
}

/* load sends a rule file's lines; the first refused stops it. */
static int load(const char *path) {
    FILE *f = fopen(path, "r");
    if (!f) {
        fprintf(stderr, "auditctl: %s: %s\n", path, strerror(errno));
        return -1;
    }
    char line[LINE_BYTES];
    for (int nr = 1; fgets(line, sizeof line, f); nr++) {
        line[strcspn(line, "\r\n")] = 0;
        char *s = line + strspn(line, " \t");
        if (!*s || *s == '#') continue;
        char out[LINE_BYTES] = "", word[LINE_BYTES];
        for (char *w = strtok(s, " \t"); w; w = strtok(0, " \t")) {
            translate(w, word, sizeof word);
            if (strlen(out) + strlen(word) + 2 >= sizeof out) break;
            if (*out) strcat(out, " ");
            strcat(out, word);
        }
        if (send(out, 0) != 0) {
            fprintf(stderr, "There was an error in line %d of %s\n", nr, path);
            fclose(f);
            return -1;
        }
    }
    fclose(f);
    return 0;
}

int main(int argc, char **argv) {
    if (argc < 2) {
        fprintf(stderr, "usage: auditctl -l | -s | -D | -e 0|1|2 | -R file | -m text | -a|-A|-d|-w|-W ...\n");
        return 2;
    }
    dev = open("/dev/audit", O_RDWR | O_NONBLOCK);
    if (dev < 0) {
        fprintf(stderr, "auditctl: /dev/audit: %s\n", strerror(errno));
        return 1;
    }
    if (strcmp(argv[1], "-R") == 0 && argc == 3) return load(argv[2]) ? 1 : 0;
    if ((strcmp(argv[1], "-l") == 0 || strcmp(argv[1], "-s") == 0) && argc == 2)
        return send(argv[1], 1) ? 1 : 0;
    char line[LINE_BYTES] = "", word[LINE_BYTES];
    for (int i = 1; i < argc; i++) {
        translate(argv[i], word, sizeof word);
        if (strlen(line) + strlen(word) + 2 >= sizeof line) {
            fprintf(stderr, "auditctl: rule too long\n");
            return 1;
        }
        if (*line) strcat(line, " ");
        strcat(line, word);
    }
    if (send(line, 0) != 0) return 1;
    if (strcmp(argv[1], "-e") == 0) return send("-s", 1) ? 1 : 0; /* as Linux: the status after -e */
    return 0;
}
