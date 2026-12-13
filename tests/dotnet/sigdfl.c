/* sigdfl.c - run a program with every signal at its default action and
 * none blocked (W48-S04). tests/dotnet/run-tests.sh starts each test
 * assembly through it, so a test starts as it does in dotnet/runtime's own
 * CI: a shell's background job inherits SIGINT and SIGQUIT ignored, .NET
 * then leaves them ignored on purpose (pal_signal.c respects SIG_IGN), and
 * the tests that send them to themselves wait for nothing. On the host,
 * GNU timeout happened to reset them by installing handlers of its own;
 * busybox timeout on Burrow does not. Never changes anything but the
 * signal actions and mask it hands on.
 * Usage: sigdfl <program> [args...]
 * Docs: docs/04-plan/waves/WAVE-48-dotnet.md (S04). */
#include <signal.h>
#include <stdio.h>
#include <unistd.h>

int main(int argc, char **argv)
{
	sigset_t none;
	int sig;

	if (argc < 2) {
		fprintf(stderr, "usage: sigdfl <program> [args...]\n");
		return 2;
	}
	for (sig = 1; sig < NSIG; sig++)
		if (sig != SIGKILL && sig != SIGSTOP)
			signal(sig, SIG_DFL);
	sigemptyset(&none);
	sigprocmask(SIG_SETMASK, &none, NULL);
	execvp(argv[1], argv + 1);
	perror(argv[1]);
	return 127;
}
