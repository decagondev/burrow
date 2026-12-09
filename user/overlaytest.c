/* overlaytest.c - overlayfs (W41-S03), as Linux's behaves: two lower
 * layers and an upper one mounted with mount(2) (userxattr, so it also
 * runs unprivileged in a user namespace: unshare -rm on the host); lookups
 * through the layers, a whiteout and an opaque directory in a layer, the
 * merged listing, copy-up keeping data, mode and attributes, writes going
 * to the upper layer only, whiteouts left by unlink and rmdir, a directory
 * made again opaque, renames (EXDEV for a lower directory), the overlay's
 * own attributes hidden (escaped instead on Linux 6.7+), /proc/mounts,
 * a read-only overlay. Works in a
 * fresh directory (argv[1], default /tmp/overlaytest), unmounted and
 * removed after. Prints "overlaytest: <case> ok|FAIL", then
 * "overlaytest: ok" or "FAIL". Docs: docs/04-plan/waves/WAVE-41-oci-podman.md. */
#define _GNU_SOURCE
#include <dirent.h>
#include <errno.h>
#include <fcntl.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/mount.h>
#include <sys/stat.h>
#include <sys/sysmacros.h>
#include <sys/utsname.h>
#include <sys/xattr.h>
#include <unistd.h>

static int failures;

static void check(const char *name, int ok) {
    printf("overlaytest: %s %s\n", name, ok ? "ok" : "FAIL");
    if (!ok)
        failures++;
}

/* escapes_xattrs says whether this kernel is Linux 6.7 or later, whose
 * overlay escapes user.overlay.* names instead of refusing them; Burrow's
 * release is 0.<wave> and keeps the older answer. */
static int escapes_xattrs(void) {
    struct utsname u;
    int major = 0, minor = 0;
    if (uname(&u) != 0 || sscanf(u.release, "%d.%d", &major, &minor) != 2)
        return 0;
    return major > 6 || (major == 6 && minor >= 7);
}

static void put(const char *path, const char *data) {
    int fd = open(path, O_WRONLY | O_CREAT | O_TRUNC, 0640);
    if (fd >= 0) {
        write(fd, data, strlen(data));
        close(fd);
    }
}

static int has(const char *path, const char *want) {
    char b[64] = {0};
    int fd = open(path, O_RDONLY);
    if (fd < 0)
        return 0;
    ssize_t n = read(fd, b, sizeof b - 1);
    close(fd);
    return n == (ssize_t)strlen(want) && memcmp(b, want, n) == 0;
}

static int gone(const char *path) {
    struct stat st;
    return lstat(path, &st) == -1 && errno == ENOENT;
}

static int whiteout(const char *path) {
    struct stat st;
    return lstat(path, &st) == 0 && S_ISCHR(st.st_mode) && st.st_rdev == 0;
}

/* listing is a directory's names, sorted, space-separated, without . and .. */
static const char *listing(const char *dir) {
    static char out[256];
    char names[16][32];
    int n = 0;
    DIR *d = opendir(dir);
    struct dirent *e;
    out[0] = 0;
    if (!d)
        return "(error)";
    while ((e = readdir(d)) && n < 16)
        if (strcmp(e->d_name, ".") && strcmp(e->d_name, ".."))
            snprintf(names[n++], sizeof names[0], "%.31s", e->d_name);
    closedir(d);
    for (int i = 0; i < n; i++)
        for (int j = i + 1; j < n; j++)
            if (strcmp(names[j], names[i]) < 0) {
                char t[32];
                memcpy(t, names[i], 32), memcpy(names[i], names[j], 32), memcpy(names[j], t, 32);
            }
    for (int i = 0; i < n; i++)
        snprintf(out + strlen(out), sizeof out - strlen(out), "%s%s", i ? " " : "", names[i]);
    return out;
}

static void layers(void) {
    const char *dirs[] = {"l1", "l2", "up", "wk", "m", "ro", "l2/d", "l1/d", "l2/dir2", "l1/sub", "l2/o", "up/o"};
    for (unsigned i = 0; i < sizeof dirs / sizeof *dirs; i++)
        mkdir(dirs[i], 0755);
    put("l2/a", "a2"), put("l2/d/x", "x2"), put("l2/d/y", "y2"), put("l2/gone", "g"), put("l2/dir2/z", "z");
    put("l1/a", "a1"), put("l1/d/x", "x1"), put("l1/d/w", "w1"), put("l1/f1", "f1"), put("l1/sub/s", "s");
    put("l2/o/z", "z");
    check("setup", mknod("l1/gone", S_IFCHR, 0) == 0 && setxattr("l1/a", "user.k", "v", 1, 0) == 0 &&
                       setxattr("up/o", "user.overlay.opaque", "y", 1, 0) == 0 && symlink("a", "l1/ln") == 0);
}

static void reads(void) {
    check("lookup", has("m/a", "a1") && has("m/d/x", "x1") && has("m/d/y", "y2") && gone("m/gone") && has("m/ln", "a1"));
    check("merged-listing", strcmp(listing("m"), "a d dir2 f1 ln o sub") == 0 && strcmp(listing("m/d"), "w x y") == 0);
    check("opaque-dir", strcmp(listing("m/o"), "") == 0);
}

static void changes(void) {
    struct stat st;
    char v[8];
    check("copy-up", chmod("m/a", 0600) == 0 && has("up/a", "a1") && stat("up/a", &st) == 0 &&
                         (st.st_mode & 07777) == 0600 && getxattr("up/a", "user.k", v, sizeof v) == 1 && has("l1/a", "a1"));
    put("m/d/y", "new");
    check("write-goes-up", has("m/d/y", "new") && has("up/d/y", "new") && has("l2/d/y", "y2"));
    check("unlink-whiteout", unlink("m/d/y") == 0 && whiteout("up/d/y") && strcmp(listing("m/d"), "w x") == 0);
    check("rmdir-not-empty", rmdir("m/dir2") == -1 && errno == ENOTEMPTY);
    check("rmdir-whiteout", unlink("m/dir2/z") == 0 && rmdir("m/dir2") == 0 && whiteout("up/dir2") &&
                                strstr(listing("m"), "dir2") == NULL);
    check("mkdir-opaque", mkdir("m/dir2", 0755) == 0 && getxattr("up/dir2", "user.overlay.opaque", v, sizeof v) == 1 &&
                              strcmp(listing("m/dir2"), "") == 0);
    /* get and set only: Linux 6.6 still lists user.overlay.* with userxattr, Burrow does not */
    errno = 0;
    long got = getxattr("m/dir2", "user.overlay.opaque", v, sizeof v);
    int get_errno = errno;
    errno = 0;
    long set = setxattr("m/dir2", "user.overlay.x", "1", 1, 0);
    int set_errno = errno;
    int hidden;
    if (escapes_xattrs())
        /* Linux 6.7+ escapes them: user.overlay.x is a plain attribute
         * stored in the upper layer as user.overlay.overlay.x */
        hidden = got == -1 && get_errno == ENODATA && set == 0 &&
                 getxattr("up/dir2", "user.overlay.overlay.x", v, sizeof v) == 1;
    else
        hidden = got == -1 && get_errno == EOPNOTSUPP && set == -1 && set_errno == EOPNOTSUPP;
    check("own-xattrs-hidden", hidden);
    if (!hidden)
        printf("overlaytest: own-xattrs-hidden get %ld (errno %d), set %ld (errno %d)\n", got, get_errno, set, set_errno);
    check("rename-file", rename("m/f1", "m/g") == 0 && has("m/g", "f1") && gone("m/f1"));
    check("rename-lower-dir", rename("m/sub", "m/sub2") == -1 && errno == EXDEV);
    check("rename-merged-dir", rename("m/d", "m/d2") == -1 && errno == EXDEV);
    put("m/new", "n");
    check("new-file", has("up/new", "n"));
    check("upper-dir-rename", mkdir("m/n", 0755) == 0 && rename("m/n", "m/nn") == 0 && stat("up/nn", &st) == 0);
    check("over-lower-whiteout", (put("m/gone", "back"), has("m/gone", "back")));
}

static void mounts(void) {
    char line[1024];
    int found = 0;
    FILE *f = fopen("/proc/mounts", "r");
    while (f && fgets(line, sizeof line, f))
        found |= strstr(line, " overlay ") && strstr(line, "lowerdir=l1:l2") && strstr(line, "userxattr");
    if (f)
        fclose(f);
    check("proc-mounts", found);
    check("read-only", mount("overlay", "ro", "overlay", 0, "lowerdir=l1:l2,userxattr") == 0 && has("ro/a", "a1") &&
                           open("ro/x", O_WRONLY | O_CREAT, 0644) == -1 && errno == EROFS);
    umount("ro");
}

int main(int argc, char **argv) {
    const char *dir = argc > 1 ? argv[1] : "/tmp/overlaytest";
    char cmd[600];
    snprintf(cmd, sizeof cmd, "rm -rf '%s'", dir);
    system(cmd);
    if (mkdir(dir, 0755) || chdir(dir)) {
        puts("overlaytest: FAIL (no directory)");
        return 1;
    }
    layers();
    if (mount("overlay", "m", "overlay", 0, "lowerdir=l1:l2,upperdir=up,workdir=wk,userxattr")) {
        printf("overlaytest: mount FAIL (%s)\n", strerror(errno));
        return 1;
    }
    check("mount", 1);
    reads();
    changes();
    mounts();
    check("umount", umount("m") == 0);
    chdir("/");
    system(cmd);
    puts(failures ? "overlaytest: FAIL" : "overlaytest: ok");
    return failures != 0;
}
