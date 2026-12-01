/* xattrtest.c - extended attributes (W41-S02): set, get (with the size
 * asked first, and a buffer too small), list, remove; XATTR_CREATE and
 * XATTR_REPLACE; a name too long (ERANGE), a value too big (E2BIG), an
 * unknown namespace (EOPNOTSUPP); trusted.* for root only; on a
 * directory, through a symbolic link and of the link itself, by
 * descriptor; a hard link sharing them, a rename keeping them. Works in a
 * fresh directory (argv[1], default /tmp/xattrtest) that it removes after.
 * Where the file system keeps none it says so and passes. "-keep DIR"
 * leaves DIR/xattr-small and DIR/xattr-big with attributes, "-check DIR"
 * reads them back (a second boot; the host's debugfs too). Prints
 * "xattrtest: <case> ok|FAIL", then "xattrtest: ok" or "FAIL".
 * Docs: docs/04-plan/waves/WAVE-41-oci-podman.md (S02). */
#define _GNU_SOURCE
#include <errno.h>
#include <fcntl.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/stat.h>
#include <sys/xattr.h>
#include <unistd.h>

static const char *D = "/tmp/xattrtest";
static int failures;

static const char *at(const char *sub) {
    static char buf[4][512];
    static int i;
    i = (i + 1) % 4;
    snprintf(buf[i], sizeof buf[i], "%s/%s", D, sub);
    return buf[i];
}

static void check(const char *name, int ok) {
    printf("xattrtest: %s %s\n", name, ok ? "ok" : "FAIL");
    if (!ok)
        failures++;
}

static int fails(long r, int err) { return r == -1 && errno == err; }

static int is(const char *path, const char *name, const char *want) {
    char v[256];
    ssize_t n = getxattr(path, name, v, sizeof v);
    return n == (ssize_t)strlen(want) && memcmp(v, want, n) == 0;
}

static void touch(const char *path) {
    int fd = open(path, O_WRONLY | O_CREAT | O_TRUNC, 0644);
    if (fd >= 0) {
        write(fd, "x", 1);
        close(fd);
    }
}

/* listed says whether name is in path's list, and the list's size matches */
static int listed(const char *path, const char *name) {
    char l[1024];
    ssize_t want = listxattr(path, NULL, 0), n = listxattr(path, l, sizeof l);
    if (want != n || n < 0)
        return 0;
    for (char *p = l; p < l + n; p += strlen(p) + 1)
        if (strcmp(p, name) == 0)
            return 1;
    return 0;
}

static void basics(void) {
    const char *f = at("f");
    char v[8];
    check("set-get", setxattr(f, "user.a", "hello", 5, 0) == 0 && is(f, "user.a", "hello"));
    check("size-first", getxattr(f, "user.a", NULL, 0) == 5);
    check("too-small", fails(getxattr(f, "user.a", v, 2), ERANGE));
    check("missing", fails(getxattr(f, "user.none", v, sizeof v), ENODATA));
    check("create-over-one", fails(setxattr(f, "user.a", "x", 1, XATTR_CREATE), EEXIST));
    check("replace-missing", fails(setxattr(f, "user.b", "x", 1, XATTR_REPLACE), ENODATA));
    check("replace", setxattr(f, "user.a", "bye", 3, XATTR_REPLACE) == 0 && is(f, "user.a", "bye"));
    check("empty-value", setxattr(f, "user.e", "", 0, 0) == 0 && getxattr(f, "user.e", v, sizeof v) == 0);
    check("list", listed(f, "user.a") && listed(f, "user.e"));
    check("remove", removexattr(f, "user.e") == 0 && fails(getxattr(f, "user.e", v, sizeof v), ENODATA) &&
                        !listed(f, "user.e") && fails(removexattr(f, "user.e"), ENODATA));
}

static void limits(void) {
    const char *f = at("f");
    char name[300], *big = calloc(1, 65537);
    snprintf(name, sizeof name, "user.%0250d", 0); /* 255 bytes, then 256 */
    check("name-255", setxattr(f, name, "n", 1, 0) == 0 && removexattr(f, name) == 0);
    strcat(name, "1");
    check("name-256", fails(setxattr(f, name, "n", 1, 0), ERANGE));
    check("value-over-64k", fails(setxattr(f, "user.big", big, 65537, 0), E2BIG));
    check("unknown-namespace", fails(setxattr(f, "other.x", "x", 1, 0), EOPNOTSUPP));
    check("bad-flags", fails(setxattr(f, "user.x", "x", 1, 4), EINVAL));
    int r = setxattr(f, "trusted.t", "t", 1, 0);
    check("trusted", geteuid() == 0 ? r == 0 && is(f, "trusted.t", "t") : fails(r, EPERM));
    check("value-600", setxattr(f, "user.pad", big, 600, 0) == 0 && getxattr(f, "user.pad", NULL, 0) == 600);
    free(big);
}

static void places(void) {
    const char *f = at("f"), *d = at("d"), *l = at("l"), *h = at("h");
    char v[8];
    check("directory", mkdir(d, 0755) == 0 && setxattr(d, "user.dir", "yes", 3, 0) == 0 && is(d, "user.dir", "yes"));
    check("symlink", symlink("f", l) == 0);
    check("through-a-link", setxattr(l, "user.via", "link", 4, 0) == 0 && is(f, "user.via", "link"));
    check("link-itself", fails(lsetxattr(l, "user.own", "x", 1, 0), EPERM) &&
                             fails(lgetxattr(l, "user.via", v, sizeof v), ENODATA));
    int fd = open(f, O_RDONLY);
    check("by-descriptor", fd >= 0 && fsetxattr(fd, "user.fd", "fd", 2, 0) == 0 &&
                               fgetxattr(fd, "user.fd", v, sizeof v) == 2 && flistxattr(fd, NULL, 0) > 0 &&
                               fremovexattr(fd, "user.fd") == 0);
    close(fd);
    check("hard-link-shares", link(f, h) == 0 && is(h, "user.via", "link"));
    check("rename-keeps", rename(h, at("moved")) == 0 && is(at("moved"), "user.via", "link"));
}

static void rmall(void) {
    const char *names[] = {"f", "l", "moved"};
    for (unsigned i = 0; i < sizeof names / sizeof *names; i++)
        unlink(at(names[i]));
    rmdir(at("d"));
    rmdir(D);
}

static int keep(int checking) {
    static char pad[600];
    memset(pad, 'p', sizeof pad);
    const char *s = at("xattr-small"), *b = at("xattr-big");
    if (fails(getxattr(D, "user.probe", NULL, 0), EOPNOTSUPP)) { /* the directory: ENODATA where they are kept */
        printf("xattrtest: no extended attributes on %s\n", D);
        puts("xattrtest: ok");
        return 0;
    }
    if (!checking) {
        touch(s);
        touch(b);
        check("keep", setxattr(s, "user.note", "small", 5, 0) == 0 && setxattr(b, "user.note", "big", 3, 0) == 0 &&
                          setxattr(b, "user.pad", pad, sizeof pad, 0) == 0);
    } else {
        char v[600];
        check("kept", is(s, "user.note", "small") && is(b, "user.note", "big") &&
                          getxattr(b, "user.pad", v, sizeof v) == 600 && memcmp(v, pad, 600) == 0);
    }
    puts(failures ? "xattrtest: FAIL" : "xattrtest: ok");
    return failures != 0;
}

int main(int argc, char **argv) {
    if (argc > 2 && (strcmp(argv[1], "-keep") == 0 || strcmp(argv[1], "-check") == 0)) {
        D = argv[2];
        return keep(argv[1][1] == 'c');
    }
    if (argc > 1)
        D = argv[1];
    mkdir(D, 0755);
    touch(at("f"));
    if (fails(setxattr(at("f"), "user.probe", "p", 1, 0), EOPNOTSUPP)) {
        printf("xattrtest: no extended attributes on %s\n", D);
        unlink(at("f"));
        rmdir(D);
        puts("xattrtest: ok");
        return 0;
    }
    removexattr(at("f"), "user.probe");
    basics();
    limits();
    places();
    rmall();
    puts(failures ? "xattrtest: FAIL" : "xattrtest: ok");
    return failures != 0;
}
