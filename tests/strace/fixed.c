/* fixed.c - the program make strace-smoke traces on the host and on Burrow
 * (W35-S04): a fixed list of system calls whose arguments and results do
 * not depend on the machine (relative paths in the current directory, fixed
 * modes and sizes, a failing open, a pipe, a signal to itself), so that
 * tests/strace/compare.py can want Burrow's trace line for line, only
 * addresses, ids and times told apart. Built static with musl, so both sides
 * run the same instructions from execve to exit_group.
 * "fixed spin N" sleeps 50 ms N times and prints a line, for strace -p
 * (it lets any process trace it first, as Yama on the host wants).
 * "fixed fork" forks a child that sleeps 100 ms and writes a line, and waits
 * for it (asleep in wait4 by then: BUG-0281).
 * It must never read anything outside its working directory or depend on
 * the environment, the time or the user.
 * Docs: docs/04-plan/waves/WAVE-35-debugging.md (S04). */
#include <fcntl.h>
#include <signal.h>
#include <stdio.h>
#include <stdlib.h>
#include <string.h>
#include <sys/prctl.h>
#include <sys/stat.h>
#include <sys/wait.h>
#include <time.h>
#include <unistd.h>

static void say(const char *s) { write(1, s, strlen(s)); }

static void on_usr1(int sig) { (void)sig; write(1, "fixed: usr1\n", 12); }

static int spin(int count) {
  prctl(PR_SET_PTRACER, PR_SET_PTRACER_ANY); /* Yama on the host: strace -p is a sibling */
  struct timespec ts = {0, 50 * 1000 * 1000};
  for (int i = 0; i < count; i++)
    nanosleep(&ts, 0);
  say("fixed: spin done\n");
  return 0;
}

static int forked(void) {
  pid_t pid = fork();
  if (pid == 0) {
    struct timespec t = {0, 100000000};
    nanosleep(&t, 0);
    say("fixed: child\n");
    _exit(3);
  }
  int status = 0;
  waitpid(pid, &status, 0);
  say(WIFEXITED(status) && WEXITSTATUS(status) == 3 ? "fixed: child exited 3\n" : "fixed: child FAIL\n");
  return 0;
}

int main(int argc, char **argv) {
  if (argc > 2 && strcmp(argv[1], "spin") == 0)
    return spin(atoi(argv[2]));
  if (argc > 1 && strcmp(argv[1], "fork") == 0)
    return forked();
  char buf[64];
  say("fixed: hello\n");
  int fd = open("st.txt", O_WRONLY | O_CREAT | O_TRUNC, 0644);
  write(fd, "0123456789", 10);
  fchmod(fd, 0600);
  close(fd);
  fd = open("st.txt", O_RDONLY);
  struct stat st;
  fstat(fd, &st);
  read(fd, buf, sizeof buf);
  lseek(fd, 2, SEEK_SET);
  read(fd, buf, 4);
  close(fd);
  open("no-such-file", O_RDONLY);
  int p[2];
  pipe2(p, O_CLOEXEC);
  write(p[1], "pipe", 4);
  read(p[0], buf, sizeof buf);
  close(p[0]);
  close(p[1]);
  mkdir("st.dir", 0755);
  rename("st.txt", "st.dir/moved.txt");
  unlink("st.dir/moved.txt");
  rmdir("st.dir");
  struct sigaction sa;
  memset(&sa, 0, sizeof sa);
  sa.sa_handler = on_usr1;
  sigaction(SIGUSR1, &sa, 0);
  kill(getpid(), SIGUSR1);
  struct timespec ts = {0, 1000 * 1000};
  nanosleep(&ts, 0);
  say("fixed: done\n");
  return 0;
}
