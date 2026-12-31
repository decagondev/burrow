/* oci-enter.c - burrow-oci-enter NS READY-FD PROG ARGV0 [ARGS...]: joins
 * the user namespace at NS while this process has one thread, becomes its
 * root, and executes PROG (burrow-oci -exec) with ARGV0 and ARGS. A failure
 * is written to READY-FD, where burrow-oci exec reads -exec's own, and the
 * program exits 70. burrow-oci cannot join a user namespace itself: Linux,
 * and Burrow as it, refuse setns(CLONE_NEWUSER) to a process with more than
 * one thread, and a Go program always has several (runc's nsexec, in C, is
 * there for the same reason). Never does anything else: the other
 * namespaces, the cgroup and the process's own ids are burrow-oci's.
 * Docs: docs/04-plan/waves/WAVE-52-alpine-containers.md (S03). */
#define _GNU_SOURCE
#include <errno.h>
#include <fcntl.h>
#include <grp.h>
#include <sched.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <unistd.h>

enum { EXIT_SETUP = 70 };

static int fail(int ready, const char *what, const char *detail) {
	dprintf(ready, "burrow-oci-enter: %s %s: %s", what, detail, strerror(errno));
	return EXIT_SETUP;
}

int main(int argc, char **argv) {
	if (argc < 5) {
		fprintf(stderr, "usage: burrow-oci-enter NS READY-FD PROG ARGV0 [ARGS...]\n");
		return EXIT_SETUP;
	}
	int ready = atoi(argv[2]);
	int ns = open(argv[1], O_RDONLY | O_CLOEXEC);
	if (ns < 0)
		return fail(ready, "open", argv[1]);
	if (setns(ns, CLONE_NEWUSER) != 0)
		return fail(ready, "setns", argv[1]);
	close(ns);
	/* the runtime's groups mean nothing here; a namespace whose setgroups
	 * is "deny" keeps them, as Linux does. With BURROW_OCI_KEEP_GROUPS the
	 * container keeps its caller's (W60-S04: podman's keep-groups) */
	if (!getenv("BURROW_OCI_KEEP_GROUPS") && setgroups(0, NULL) != 0 && errno != EPERM)
		return fail(ready, "setgroups", "none");
	if (setresgid(0, 0, 0) != 0)
		return fail(ready, "setresgid", "0");
	if (setresuid(0, 0, 0) != 0)
		return fail(ready, "setresuid", "0");
	execv(argv[3], argv + 4);
	return fail(ready, "execute", argv[3]);
}
